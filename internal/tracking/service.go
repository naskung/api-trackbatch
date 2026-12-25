package tracking

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/oplog"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/shipment"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type Item struct {
	Carrier carrier.Code
	Number  string
}

type Result struct {
	Carrier   carrier.Code
	Number    string
	Report    *shipment.Report
	Error     shipment.ErrorCode
	CheckedAt time.Time
	FromCache bool
}

type Settings struct {
	CacheTTL                time.Duration
	CacheTTLDelivered       time.Duration
	CacheTTLNotFound        time.Duration
	DailyLookupLimit        int
	ClientDailyLookupLimit  int
	MeteredMonthlyLimit     int
	MeteredClientDailyLimit int
	ChargeEveryLookup       bool
	FreeRecheck             time.Duration
	RecheckKey              []byte
	ProviderTimeout         time.Duration
	QuotaLocation           *time.Location
}

type Store interface {
	CachedReports(ctx context.Context, keys []storage.CacheKey) (map[storage.CacheKey]storage.CachedReport, error)
	SaveReport(ctx context.Context, key storage.CacheKey, report shipment.Report, fetchedAt time.Time, ttl time.Duration) error
	ReserveQuota(ctx context.Context, day string, want int, scopes []storage.QuotaRequest) (int, error)
	ReleaseQuota(ctx context.Context, day string, amount int, scopes []string) error
	QuotaUsed(ctx context.Context, day, scope string) (int, error)
	QuotaUsedBetween(ctx context.Context, scope, fromDay, beforeDay string) (int, error)
	PaidNumbers(ctx context.Context, memberID int64, hashes []string, now time.Time) (map[string]bool, error)
	RememberPaidNumbers(ctx context.Context, memberID int64, hashes []string, now, expiresAt time.Time) error
	CountPaidNumbers(ctx context.Context, memberID int64, now time.Time) (int, error)
}

type Caller struct {
	ClientID string
	MemberID int64
}

type SettleCredits = func(ctx context.Context, refund int, reasons map[string]int, quiet bool) error

type Credits interface {
	Available(ctx context.Context, memberID int64) (int, error)
	Reserve(ctx context.Context, memberID int64, want, free int) (int, SettleCredits, error)
}

type QuotaInfo struct {
	DailyLimit      int
	UsedToday       int
	ClientLimit     int
	ClientUsedToday int
	Metered         *MeteredQuota
	SignedIn        bool
	Credits         int
	FreeRechecks    int
}

const (
	SourceFree    = "free"
	SourceCredits = "credits"

	RefundNoResult  = "no_result"
	RefundUncharged = "uncharged"
)

type MeteredQuota struct {
	MonthlyLimit    int
	UsedThisMonth   int
	TodayLimit      int
	UsedToday       int
	ClientLimit     int
	ClientUsedToday int
	Available       int
	Source          string
}

type Service struct {
	store    Store
	router   *provider.Router
	settings Settings
	credits  Credits
	logger   *slog.Logger
	now      func() time.Time

	mu       sync.Mutex
	inflight map[storage.CacheKey]*pendingLookup
}

type pendingLookup struct {
	key       storage.CacheKey
	done      chan struct{}
	once      sync.Once
	result    Result
	unused    bool
	uncharged bool
	repeat    bool
}

type grant struct {
	lookups  []*pendingLookup
	giveBack func(unused, uncharged int)
}

const (
	globalQuotaScope  = storage.QuotaScopeGlobal
	meteredQuotaScope = storage.QuotaScopeMetered
)

func NewService(store Store, router *provider.Router, settings Settings, logger *slog.Logger) *Service {
	if settings.QuotaLocation == nil {
		settings.QuotaLocation = time.UTC
	}
	if settings.ProviderTimeout <= 0 {
		settings.ProviderTimeout = 15 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:    store,
		router:   router,
		settings: settings,
		logger:   logger,
		now:      time.Now,
		inflight: make(map[storage.CacheKey]*pendingLookup),
	}
}

func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

func (s *Service) UseCredits(credits Credits) {
	s.credits = credits
}

func (s *Service) meteredOffered() bool {
	return s.settings.MeteredMonthlyLimit > 0 || s.credits != nil
}

func (s *Service) CarrierConfigured(code carrier.Code) bool {
	return s.router.Configured(code) && (!s.router.Metered(code) || s.meteredOffered())
}

func (s *Service) CarrierMetered(code carrier.Code) bool {
	return s.CarrierConfigured(code) && s.router.Metered(code)
}

func (s *Service) QuotaDay() string {
	return s.now().In(s.settings.QuotaLocation).Format(time.DateOnly)
}

func (s *Service) Quota(ctx context.Context, caller Caller) (QuotaInfo, error) {
	info, err := s.freeQuota(ctx, caller.ClientID)
	if err != nil || caller.MemberID == 0 || s.credits == nil {
		return info, err
	}
	info.SignedIn = true
	if info.Credits, err = s.credits.Available(ctx, caller.MemberID); err != nil {
		return info, err
	}
	if s.FreeRecheckOn() {
		if info.FreeRechecks, err = s.store.CountPaidNumbers(ctx, caller.MemberID, s.now()); err != nil {
			return info, err
		}
	}
	if info.Metered != nil && info.Credits > 0 {
		info.Metered.Available = info.Credits
		info.Metered.Source = SourceCredits
	}
	return info, nil
}

func (s *Service) freeQuota(ctx context.Context, clientID string) (QuotaInfo, error) {
	now := s.now().In(s.settings.QuotaLocation)
	day := now.Format(time.DateOnly)
	info := QuotaInfo{DailyLimit: s.settings.DailyLookupLimit, ClientLimit: s.settings.ClientDailyLookupLimit}
	used, err := s.store.QuotaUsed(ctx, day, globalQuotaScope)
	if err != nil {
		return info, err
	}
	info.UsedToday = used
	perClient := clientID != "" && s.settings.ClientDailyLookupLimit > 0
	if perClient {
		clientUsed, err := s.store.QuotaUsed(ctx, day, clientScope(clientID))
		if err != nil {
			return info, err
		}
		info.ClientUsedToday = clientUsed
	}
	if !s.meteredOffered() || !s.router.AnyMetered() {
		return info, nil
	}

	todayLimit, usedBefore, err := s.meteredToday(ctx, now)
	if err != nil {
		return info, err
	}
	usedToday, err := s.store.QuotaUsed(ctx, day, meteredQuotaScope)
	if err != nil {
		return info, err
	}
	metered := &MeteredQuota{
		MonthlyLimit:  s.settings.MeteredMonthlyLimit,
		UsedThisMonth: usedBefore + usedToday,
		TodayLimit:    todayLimit,
		UsedToday:     usedToday,
		ClientLimit:   s.settings.MeteredClientDailyLimit,
		Source:        SourceFree,
	}
	available := min(todayLimit-usedToday, info.DailyLimit-info.UsedToday)
	if perClient {
		available = min(available, info.ClientLimit-info.ClientUsedToday)
	}
	if clientID != "" && s.settings.MeteredClientDailyLimit > 0 {
		clientUsed, err := s.store.QuotaUsed(ctx, day, meteredClientScope(clientID))
		if err != nil {
			return info, err
		}
		metered.ClientUsedToday = clientUsed
		available = min(available, metered.ClientLimit-clientUsed)
	}
	metered.Available = max(available, 0)
	info.Metered = metered
	return info, nil
}

func (s *Service) meteredToday(ctx context.Context, now time.Time) (int, int, error) {
	loc := s.settings.QuotaLocation
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	daysLeft := first.AddDate(0, 1, -1).Day() - now.Day() + 1
	usedBefore, err := s.store.QuotaUsedBetween(ctx, meteredQuotaScope, first.Format(time.DateOnly), now.Format(time.DateOnly))
	if err != nil {
		return 0, 0, err
	}
	remaining := max(s.settings.MeteredMonthlyLimit-usedBefore, 0)
	return (remaining + daysLeft - 1) / daysLeft, usedBefore, nil
}

func (s *Service) Check(ctx context.Context, caller Caller, items []Item) ([]Result, error) {
	results := make([]Result, len(items))
	var uniqueKeys []storage.CacheKey
	seen := make(map[storage.CacheKey]bool)

	for i, item := range items {
		number := carrier.NormalizeNumber(item.Number)
		results[i] = Result{Carrier: item.Carrier, Number: number}
		c, ok := carrier.Lookup(item.Carrier)
		switch {
		case !ok:
			results[i].Error = shipment.ErrUnsupportedCarrier
		case !c.ValidNumber(number):
			results[i].Error = shipment.ErrInvalidNumber
		case !s.CarrierConfigured(item.Carrier):
			results[i].Error = shipment.ErrNotConfigured
		default:
			key := storage.CacheKey{Carrier: item.Carrier, Number: number}
			if !seen[key] {
				seen[key] = true
				uniqueKeys = append(uniqueKeys, key)
			}
		}
	}

	resolved := make(map[storage.CacheKey]Result, len(uniqueKeys))
	if len(uniqueKeys) > 0 {
		cached, err := s.store.CachedReports(ctx, uniqueKeys)
		if err != nil {
			return nil, err
		}
		var misses []storage.CacheKey
		for _, key := range uniqueKeys {
			if hit, ok := cached[key]; ok {
				report := hit.Report
				resolved[key] = Result{Carrier: key.Carrier, Number: key.Number, Report: &report, CheckedAt: hit.FetchedAt, FromCache: true}
				continue
			}
			misses = append(misses, key)
		}
		for key, result := range s.lookup(ctx, caller, misses) {
			resolved[key] = result
		}
	}

	for i := range results {
		if results[i].Error != "" {
			continue
		}
		key := storage.CacheKey{Carrier: results[i].Carrier, Number: results[i].Number}
		if result, ok := resolved[key]; ok {
			results[i] = result
		}
	}
	return results, nil
}

func (s *Service) lookup(ctx context.Context, caller Caller, keys []storage.CacheKey) map[storage.CacheKey]Result {
	out := make(map[storage.CacheKey]Result, len(keys))
	if len(keys) == 0 {
		return out
	}

	owned, waiting := s.claim(keys)
	defer func() {
		for _, p := range owned {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrProviderUnavailable})
		}
	}()

	now := s.now().In(s.settings.QuotaLocation)
	day := now.Format(time.DateOnly)
	var free, metered []*pendingLookup
	for _, p := range owned {
		if s.router.Metered(p.key.Carrier) {
			metered = append(metered, p)
		} else {
			free = append(free, p)
		}
	}
	release := func(amount int, scopes []storage.QuotaRequest) {
		if amount <= 0 {
			return
		}
		names := make([]string, len(scopes))
		for i, scope := range scopes {
			names[i] = scope.Scope
		}
		if err := s.store.ReleaseQuota(context.WithoutCancel(ctx), day, amount, names); err != nil {
			s.logger.Error("release quota failed", "error", err)
		}
	}

	freeScopes := s.baseScopes(caller.ClientID)
	grants := []grant{{
		lookups:  s.reserve(ctx, day, free, freeScopes, nil),
		giveBack: func(unused, _ int) { release(unused, freeScopes) },
	}}
	if len(metered) > 0 {
		grants = append(grants, s.reserveMetered(ctx, caller, now, metered, freeScopes, release))
	}

	var granted []*pendingLookup
	for _, g := range grants {
		granted = append(granted, g.lookups...)
	}
	s.fetch(granted)
	for _, g := range grants {
		unused, uncharged := 0, 0
		for _, p := range g.lookups {
			if p.unused {
				unused++
			}
			if p.uncharged {
				uncharged++
			}
		}
		if g.giveBack != nil {
			g.giveBack(unused, uncharged)
		}
	}

	for _, p := range owned {
		<-p.done
		out[p.key] = p.result
	}
	for _, p := range waiting {
		select {
		case <-p.done:
			out[p.key] = p.result
		case <-ctx.Done():
			out[p.key] = Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrTimeout}
		}
	}
	return out
}

func (s *Service) reserveMetered(ctx context.Context, caller Caller, now time.Time, lookups []*pendingLookup, freeScopes []storage.QuotaRequest, release func(int, []storage.QuotaRequest)) grant {
	if caller.MemberID != 0 && s.credits != nil {
		if g, ok := s.reserveCredits(ctx, caller.MemberID, now, lookups); ok {
			return g
		}
	}
	if s.settings.MeteredMonthlyLimit <= 0 {
		for _, p := range lookups {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrCreditsRequired})
		}
		return grant{}
	}

	meteredOnly, err := s.meteredOnlyScopes(ctx, caller.ClientID, now)
	if err != nil {
		s.logger.Error("read metered quota failed", "error", err)
	}
	meteredScopes := append(slices.Clone(freeScopes), meteredOnly...)
	return grant{
		lookups: s.reserve(ctx, now.Format(time.DateOnly), lookups, meteredScopes, err),
		giveBack: func(unused, uncharged int) {
			release(unused, meteredScopes)
			release(uncharged, meteredOnly)
		},
	}
}

func (s *Service) reserveCredits(ctx context.Context, memberID int64, now time.Time, lookups []*pendingLookup) (grant, bool) {
	refuse := func(err error, what string) (grant, bool) {
		s.logger.Error(what, "error", err)
		for _, p := range lookups {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrProviderUnavailable})
		}
		return grant{}, true
	}
	prepaid, due, hashes, err := s.splitPrepaid(ctx, memberID, now, lookups)
	if err != nil {
		return refuse(err, "read paid numbers failed")
	}
	granted := 0
	giveBack := func(context.Context, int, map[string]int, bool) error { return nil }
	if len(due) > 0 || len(prepaid) > 0 {
		if granted, giveBack, err = s.credits.Reserve(ctx, memberID, len(due), len(prepaid)); err != nil {
			return refuse(err, "reserve credits failed")
		}
	}
	if granted == 0 && len(prepaid) == 0 {
		return grant{}, false
	}
	for _, p := range due[granted:] {
		s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrCreditsRequired})
	}
	charged := due[:granted:granted]
	return grant{
		lookups: append(slices.Clone(prepaid), charged...),
		giveBack: func(int, int) {
			refund := 0
			reasons := map[string]int{}
			var paid []string
			for _, p := range charged {
				if p.unused || p.result.Report == nil || (p.uncharged && !s.settings.ChargeEveryLookup) {
					refund++
					reasons[refundReason(p)]++
				} else if hashes != nil {
					paid = append(paid, hashes[p])
				}
			}
			quiet := !slices.ContainsFunc(append(slices.Clone(prepaid), charged...), func(p *pendingLookup) bool { return !p.repeat })
			keep := context.WithoutCancel(ctx)
			if err := giveBack(keep, refund, reasons, quiet); err != nil {
				s.logger.Error("release credits failed", "error", err, "refund", refund)
			}
			if err := s.store.RememberPaidNumbers(keep, memberID, paid, now, now.Add(s.settings.FreeRecheck)); err != nil {
				s.logger.Error("remember paid numbers failed", "error", err)
			}
		},
	}, true
}

func refundReason(p *pendingLookup) string {
	switch {
	case p.result.Error != "":
		return string(p.result.Error)
	case p.result.Report == nil:
		return RefundNoResult
	default:
		return RefundUncharged
	}
}

func (s *Service) FreeRecheckOn() bool {
	return s.settings.ChargeEveryLookup && s.settings.FreeRecheck > 0 && len(s.settings.RecheckKey) > 0
}

func (s *Service) splitPrepaid(ctx context.Context, memberID int64, now time.Time, lookups []*pendingLookup) ([]*pendingLookup, []*pendingLookup, map[*pendingLookup]string, error) {
	if !s.FreeRecheckOn() {
		return nil, lookups, nil, nil
	}
	hashes := make(map[*pendingLookup]string, len(lookups))
	list := make([]string, len(lookups))
	for i, p := range lookups {
		mac := hmac.New(sha256.New, s.settings.RecheckKey)
		fmt.Fprintf(mac, "%d|%s|%s", memberID, p.key.Carrier, p.key.Number)
		list[i] = hex.EncodeToString(mac.Sum(nil))
		hashes[p] = list[i]
	}
	paid, err := s.store.PaidNumbers(ctx, memberID, list, now)
	if err != nil {
		return nil, nil, nil, err
	}
	var prepaid, due []*pendingLookup
	for _, p := range lookups {
		if paid[hashes[p]] {
			prepaid = append(prepaid, p)
		} else {
			due = append(due, p)
		}
	}
	return prepaid, due, hashes, nil
}

func (s *Service) baseScopes(clientID string) []storage.QuotaRequest {
	scopes := []storage.QuotaRequest{{Scope: globalQuotaScope, Limit: s.settings.DailyLookupLimit}}
	if clientID != "" && s.settings.ClientDailyLookupLimit > 0 {
		scopes = append(scopes, storage.QuotaRequest{Scope: clientScope(clientID), Limit: s.settings.ClientDailyLookupLimit})
	}
	return scopes
}

func (s *Service) meteredOnlyScopes(ctx context.Context, clientID string, now time.Time) ([]storage.QuotaRequest, error) {
	todayLimit, _, err := s.meteredToday(ctx, now)
	scopes := []storage.QuotaRequest{{Scope: meteredQuotaScope, Limit: todayLimit}}
	if clientID != "" && s.settings.MeteredClientDailyLimit > 0 {
		scopes = append(scopes, storage.QuotaRequest{Scope: meteredClientScope(clientID), Limit: s.settings.MeteredClientDailyLimit})
	}
	return scopes, err
}

func (s *Service) reserve(ctx context.Context, day string, lookups []*pendingLookup, scopes []storage.QuotaRequest, scopesErr error) []*pendingLookup {
	if len(lookups) == 0 {
		return nil
	}
	granted := 0
	refusal := shipment.ErrQuotaExceeded
	if scopesErr != nil {
		refusal = shipment.ErrProviderUnavailable
	} else {
		var err error
		granted, err = s.store.ReserveQuota(ctx, day, len(lookups), scopes)
		if err != nil {
			s.logger.Error("reserve quota failed", "error", err)
			granted = 0
			refusal = shipment.ErrProviderUnavailable
		}
	}
	for _, p := range lookups[granted:] {
		s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: refusal})
	}
	return lookups[:granted:granted]
}

type batch struct {
	provider provider.Provider
	carrier  carrier.Code
	lookups  []*pendingLookup
}

func (s *Service) fetch(lookups []*pendingLookup) {
	var wg sync.WaitGroup
	for _, b := range s.batches(lookups) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.fetchBatch(b)
		}()
	}
	wg.Wait()
}

func (s *Service) batches(lookups []*pendingLookup) []batch {
	var out []batch
	open := make(map[carrier.Code]int)
	for _, p := range lookups {
		prov, ok := s.router.For(p.key.Carrier)
		if !ok {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrNotConfigured})
			continue
		}
		limit := max(prov.MaxBatchSize(), 1)
		i, ok := open[p.key.Carrier]
		if !ok || len(out[i].lookups) >= limit {
			out = append(out, batch{provider: prov, carrier: p.key.Carrier})
			i = len(out) - 1
			open[p.key.Carrier] = i
		}
		out[i].lookups = append(out[i].lookups, p)
	}
	return out
}

func (s *Service) fetchBatch(b batch) {
	ctx, cancel := context.WithTimeout(context.Background(), s.settings.ProviderTimeout)
	defer cancel()

	numbers := make([]string, len(b.lookups))
	for i, p := range b.lookups {
		numbers[i] = p.key.Number
	}
	checkedAt := s.now().UTC()
	started := time.Now()
	outcomes, err := b.provider.Track(ctx, b.carrier, numbers)
	if err != nil {
		code := provider.ErrorCodeOf(err)
		s.logger.Warn(oplog.MsgProviderFailed,
			"provider", b.provider.Name(), "carrier", b.carrier, "count", len(numbers), "code", code,
			"ms", time.Since(started).Milliseconds(), "error", err)
		for _, p := range b.lookups {
			p.unused = true
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: code})
		}
		return
	}

	took := time.Since(started).Milliseconds()
	results, notFound, again := 0, 0, 0
	failed, answers := make(map[string]int), make(map[string]int)
	defer func() {
		if again == len(numbers) {
			return
		}
		pending := failed[string(shipment.ErrProviderPending)]
		s.logger.Info(oplog.MsgTrackingBatch,
			"provider", b.provider.Name(), "carrier", b.carrier, "count", len(numbers), "results", results,
			"not_found", notFound, "pending", pending, "failed", len(numbers)-results-pending, "errors", oplog.SortedCounts(failed),
			"answers", oplog.SortedCounts(answers), "again", again, "ms", took)
	}()
	for _, p := range b.lookups {
		outcome, ok := outcomes[p.key.Number]
		if !ok {
			p.unused = true
			failed[string(shipment.ErrProviderUnavailable)]++
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrProviderUnavailable})
			continue
		}
		p.uncharged = outcome.Uncharged
		if outcome.Answer != "" {
			answers[outcome.Answer]++
		}
		if outcome.Repeat {
			p.repeat, p.unused, p.uncharged = true, true, false
			again++
		}
		if outcome.Report == nil {
			code := outcome.Error
			if code == "" {
				code = shipment.ErrProviderUnavailable
			}
			failed[string(code)]++
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: code, CheckedAt: checkedAt})
			continue
		}
		results++
		if outcome.Report.Status == shipment.StatusNotFound {
			notFound++
		}
		report := *outcome.Report
		if report.Events == nil {
			report.Events = []shipment.Event{}
		}
		if err := s.store.SaveReport(context.Background(), p.key, report, checkedAt, s.ttlFor(report.Status)); err != nil {
			s.logger.Error("save tracking cache failed", "error", err)
		}
		s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Report: &report, CheckedAt: checkedAt})
	}
}

func (s *Service) ttlFor(status shipment.Status) time.Duration {
	switch status {
	case shipment.StatusDelivered:
		return s.settings.CacheTTLDelivered
	case shipment.StatusNotFound:
		return s.settings.CacheTTLNotFound
	default:
		return s.settings.CacheTTL
	}
}

func (s *Service) claim(keys []storage.CacheKey) ([]*pendingLookup, []*pendingLookup) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var owned, waiting []*pendingLookup
	for _, key := range keys {
		if p, ok := s.inflight[key]; ok {
			waiting = append(waiting, p)
			continue
		}
		p := &pendingLookup{key: key, done: make(chan struct{})}
		s.inflight[key] = p
		owned = append(owned, p)
	}
	return owned, waiting
}

func (s *Service) finish(p *pendingLookup, result Result) {
	p.once.Do(func() {
		s.mu.Lock()
		if s.inflight[p.key] == p {
			delete(s.inflight, p.key)
		}
		s.mu.Unlock()
		p.result = result
		close(p.done)
	})
}

func clientScope(clientID string) string {
	return "client:" + clientID
}

func meteredClientScope(clientID string) string {
	return clientScope(clientID) + ":metered"
}
