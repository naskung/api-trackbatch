package tracking

import (
	"context"
	"log/slog"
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
	CacheTTL               time.Duration
	CacheTTLDelivered      time.Duration
	CacheTTLNotFound       time.Duration
	DailyLookupLimit       int
	ClientDailyLookupLimit int
	ProviderTimeout        time.Duration
	QuotaLocation          *time.Location
}

type Store interface {
	CachedReports(ctx context.Context, keys []storage.CacheKey) (map[storage.CacheKey]storage.CachedReport, error)
	SaveReport(ctx context.Context, key storage.CacheKey, report shipment.Report, fetchedAt time.Time, ttl time.Duration) error
	ReserveQuota(ctx context.Context, day string, want int, scopes []storage.QuotaRequest) (int, error)
	ReleaseQuota(ctx context.Context, day string, amount int, scopes []string) error
	QuotaUsed(ctx context.Context, day, scope string) (int, error)
}

type QuotaInfo struct {
	DailyLimit      int
	UsedToday       int
	ClientLimit     int
	ClientUsedToday int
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

const globalQuotaScope = "global"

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
	return s.router.Configured(code)
}

func (s *Service) QuotaDay() string {
	return s.now().In(s.settings.QuotaLocation).Format(time.DateOnly)
}

func (s *Service) Quota(ctx context.Context, clientID string) (QuotaInfo, error) {
	day := s.QuotaDay()
	info := QuotaInfo{DailyLimit: s.settings.DailyLookupLimit, ClientLimit: s.settings.ClientDailyLookupLimit}
	used, err := s.store.QuotaUsed(ctx, day, globalQuotaScope)
	if err != nil {
		return info, err
	}
	info.UsedToday = used
	if clientID != "" && s.settings.ClientDailyLookupLimit > 0 {
		clientUsed, err := s.store.QuotaUsed(ctx, day, clientScope(clientID))
		if err != nil {
			return info, err
		}
		info.ClientUsedToday = clientUsed
	}
	return info, nil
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
		case !s.router.Configured(item.Carrier):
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

	day := s.QuotaDay()
	scopes := []storage.QuotaRequest{{Scope: globalQuotaScope, Limit: s.settings.DailyLookupLimit}}
	scopeNames := []string{globalQuotaScope}
	if clientID != "" && s.settings.ClientDailyLookupLimit > 0 {
		scopes = append(scopes, storage.QuotaRequest{Scope: clientScope(clientID), Limit: s.settings.ClientDailyLookupLimit})
		scopeNames = append(scopeNames, clientScope(clientID))
	}

	granted := 0
	refusal := shipment.ErrQuotaExceeded
	if len(owned) > 0 {
		var err error
		granted, err = s.store.ReserveQuota(ctx, day, len(owned), scopes)
		if err != nil {
			s.logger.Error("reserve quota failed", "error", err)
			granted = 0
			refusal = shipment.ErrProviderUnavailable
		}
	}

	for _, p := range owned[granted:] {
		s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: refusal})
	}

	if unused := s.fetch(owned[:granted]); unused > 0 {
		if err := s.store.ReleaseQuota(context.WithoutCancel(ctx), day, unused, scopeNames); err != nil {
			s.logger.Error("release quota failed", "error", err)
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

type batch struct {
	provider provider.Provider
	carrier  carrier.Code
	lookups  []*pendingLookup
}

func (s *Service) fetch(lookups []*pendingLookup) int {
	var wg sync.WaitGroup
	var mu sync.Mutex
	unused := 0
	for _, b := range s.batches(lookups) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if failed := s.fetchBatch(b); failed > 0 {
				mu.Lock()
				unused += failed
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return unused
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

func (s *Service) fetchBatch(b batch) int {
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
		return len(b.lookups)
	}

	unused := 0
	for _, p := range b.lookups {
		outcome, ok := outcomes[p.key.Number]
		if !ok {
			s.finish(p, Result{Carrier: p.key.Carrier, Number: p.key.Number, Error: shipment.ErrProviderUnavailable})
			unused++
			continue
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
	return unused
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
