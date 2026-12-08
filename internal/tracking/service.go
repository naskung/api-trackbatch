package tracking

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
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
}

type QuotaInfo struct {
	DailyLimit      int
	UsedToday       int
	ClientLimit     int
	ClientUsedToday int
	Metered         *MeteredQuota
}

type MeteredQuota struct {
	MonthlyLimit    int
	UsedThisMonth   int
	TodayLimit      int
	UsedToday       int
	ClientLimit     int
	ClientUsedToday int
	Available       int
}

type Service struct {
	store    Store
	router   *provider.Router
	settings Settings
	logger   *slog.Logger
	now      func() time.Time

	mu       sync.Mutex
	inflight map[storage.CacheKey]*pendingLookup
}

type pendingLookup struct {
	key    storage.CacheKey
	done   chan struct{}
	once   sync.Once
	result Result
}

const (
	globalQuotaScope  = "global"
	meteredQuotaScope = "metered"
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

func (s *Service) CarrierConfigured(code carrier.Code) bool {
	return s.router.Configured(code) && (!s.router.Metered(code) || s.settings.MeteredMonthlyLimit > 0)
}

func (s *Service) CarrierMetered(code carrier.Code) bool {
	return s.CarrierConfigured(code) && s.router.Metered(code)
}

func (s *Service) QuotaDay() string {
	return s.now().In(s.settings.QuotaLocation).Format(time.DateOnly)
}

func (s *Service) Quota(ctx context.Context, clientID string) (QuotaInfo, error) {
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
	if s.settings.MeteredMonthlyLimit <= 0 || !s.router.AnyMetered() {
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

func (s *Service) Check(ctx context.Context, clientID string, items []Item) ([]Result, error) {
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
		for key, result := range s.lookup(ctx, clientID, misses) {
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

func (s *Service) lookup(ctx context.Context, clientID string, keys []storage.CacheKey) map[storage.CacheKey]Result {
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
	freeScopes := s.baseScopes(clientID)
	granted := s.reserve(ctx, day, free, freeScopes, nil)
	var meteredScopes, meteredOnly []storage.QuotaRequest
	if len(metered) > 0 {
		var err error
		meteredOnly, err = s.meteredOnlyScopes(ctx, clientID, now)
		if err != nil {
			s.logger.Error("read metered quota failed", "error", err)
		}
		meteredScopes = append(slices.Clone(freeScopes), meteredOnly...)
		granted = append(granted, s.reserve(ctx, day, metered, meteredScopes, err)...)
	}

	usage := s.fetch(granted)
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
	release(usage.freeUnused, freeScopes)
	release(usage.meteredUnused, meteredScopes)
	release(usage.meteredUncharged, meteredOnly)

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

type usage struct {
	freeUnused       int
	meteredUnused    int
	meteredUncharged int
}

func (s *Service) fetch(lookups []*pendingLookup) usage {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var total usage
	for _, b := range s.batches(lookups) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unused, uncharged := s.fetchBatch(b)
			mu.Lock()
			defer mu.Unlock()
			if provider.IsMetered(b.provider) {
				total.meteredUnused += unused
				total.meteredUncharged += uncharged
			} else {
				total.freeUnused += unused
			}
		}()
	}
	wg.Wait()
	return total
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

func (s *Service) fetchBatch(b batch) (int, int) {
	ctx, cancel := context.WithTimeout(context.Background(), s.settings.ProviderTimeout)
	defer cancel()

	numbers := make([]string, len(b.lookups))
	for i, p := range b.lookups {
		numbers[i] = p.key.Number
	}
	checkedAt := s.now().UTC()
	outcomes, err := b.provider.Track(ctx, b.carrier, numbers)
	if err != nil {
		code := provider.ErrorCodeOf(err)
		s.logger.Warn("tracking provider failed",
			"provider", b.provider.Name(), "carrier", b.carrier, "count", len(numbers), "code", code, "error", err)
		for _, p := range b.lookups {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: code})
		}
		return len(b.lookups), 0
	}

	unused, uncharged := 0, 0
	for _, p := range b.lookups {
		outcome, ok := outcomes[p.key.Number]
		if !ok {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrProviderUnavailable})
			unused++
			continue
		}
		if outcome.Uncharged {
			uncharged++
		}
		if outcome.Report == nil {
			code := outcome.Error
			if code == "" {
				code = shipment.ErrProviderUnavailable
			}
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: code, CheckedAt: checkedAt})
			continue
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
	return unused, uncharged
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
