package tracking

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/shipment"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type fakeProvider struct {
	mu       sync.Mutex
	calls    [][]string
	gate     chan struct{}
	err      error
	statusOf func(number string) shipment.Status
}

func (f *fakeProvider) Name() string      { return "fake" }
func (f *fakeProvider) MaxBatchSize() int { return 2 }

func (f *fakeProvider) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), numbers...))
	f.mu.Unlock()
	if f.gate != nil {
		<-f.gate
	}
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[string]shipment.Outcome, len(numbers))
	for _, n := range numbers {
		status := shipment.StatusInTransit
		if f.statusOf != nil {
			status = f.statusOf(n)
		}
		out[n] = shipment.Found(shipment.NewReport([]shipment.Event{
			{Time: time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC), Status: status, Description: "event for " + n},
		}, ""))
	}
	return out, nil
}

func (f *fakeProvider) numbersRequested() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []string
	for _, c := range f.calls {
		all = append(all, c...)
	}
	return all
}

func newTestService(t *testing.T, p provider.Provider, settings Settings) (*Service, *storage.Store) {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "svc.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	router := provider.NewRouter()
	if p != nil {
		router.Assign(carrier.Flash, p)
	}
	if settings.DailyLookupLimit == 0 {
		settings.DailyLookupLimit = 100
	}
	if settings.CacheTTL == 0 {
		settings.CacheTTL = time.Hour
		settings.CacheTTLDelivered = time.Hour
		settings.CacheTTLNotFound = time.Hour
	}
	return NewService(store, router, settings, nil), store
}

func TestCheckDeduplicatesAndFansOutResults(t *testing.T) {
	fake := &fakeProvider{}
	svc, _ := newTestService(t, fake, Settings{})

	results, err := svc.Check(context.Background(), "client", []Item{
		{Carrier: carrier.Flash, Number: "TH0123456789AB"},
		{Carrier: carrier.Flash, Number: "th 0123456789ab"},
		{Carrier: carrier.Flash, Number: "TH0000000001AA"},
	})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if got := fake.numbersRequested(); len(got) != 2 {
		t.Fatalf("provider asked for %v, want 2 unique numbers", got)
	}
	for i, r := range results {
		if r.Report == nil || r.Error != "" {
			t.Fatalf("result %d should have a report: %+v", i, r)
		}
	}
	if results[0].Number != results[1].Number {
		t.Fatalf("duplicate rows should share the normalized number: %q vs %q", results[0].Number, results[1].Number)
	}
}

func TestCheckUsesCacheOnSecondRequest(t *testing.T) {
	fake := &fakeProvider{}
	svc, _ := newTestService(t, fake, Settings{})
	items := []Item{{Carrier: carrier.Flash, Number: "TH0123456789AB"}}

	if _, err := svc.Check(context.Background(), "client", items); err != nil {
		t.Fatalf("first check: %v", err)
	}
	results, err := svc.Check(context.Background(), "client", items)
	if err != nil {
		t.Fatalf("second check: %v", err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("provider called %d times, want 1", len(fake.calls))
	}
	if !results[0].FromCache {
		t.Fatal("second result should come from cache")
	}
}

func TestCheckValidatesInputAndConfiguration(t *testing.T) {
	svc, _ := newTestService(t, &fakeProvider{}, Settings{})
	results, err := svc.Check(context.Background(), "client", []Item{
		{Carrier: "kerry", Number: "KER123456789"},
		{Carrier: carrier.Flash, Number: "12345"},
		{Carrier: carrier.ThailandPost, Number: "EF123456789TH"},
	})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	want := []shipment.ErrorCode{shipment.ErrUnsupportedCarrier, shipment.ErrInvalidNumber, shipment.ErrNotConfigured}
	for i, code := range want {
		if results[i].Error != code {
			t.Errorf("result %d error = %q, want %q", i, results[i].Error, code)
		}
	}
}

func TestCheckStopsAtQuotaButKeepsSuccessfulItems(t *testing.T) {
	fake := &fakeProvider{}
	svc, store := newTestService(t, fake, Settings{DailyLookupLimit: 2})
	results, err := svc.Check(context.Background(), "client", []Item{
		{Carrier: carrier.Flash, Number: "TH0000000001AA"},
		{Carrier: carrier.Flash, Number: "TH0000000002AA"},
		{Carrier: carrier.Flash, Number: "TH0000000003AA"},
	})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	ok, exceeded := 0, 0
	for _, r := range results {
		switch {
		case r.Report != nil:
			ok++
		case r.Error == shipment.ErrQuotaExceeded:
			exceeded++
		}
	}
	if ok != 2 || exceeded != 1 {
		t.Fatalf("ok=%d exceeded=%d, want 2 and 1", ok, exceeded)
	}
	used, _ := store.QuotaUsed(context.Background(), svc.QuotaDay(), globalQuotaScope)
	if used != 2 {
		t.Fatalf("quota used %d, want 2", used)
	}
}

func TestCheckReleasesQuotaWhenProviderFails(t *testing.T) {
	fake := &fakeProvider{err: provider.Fail(shipment.ErrProviderUnavailable, errors.New("boom"))}
	svc, store := newTestService(t, fake, Settings{})
	results, err := svc.Check(context.Background(), "client", []Item{{Carrier: carrier.Flash, Number: "TH0000000001AA"}})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if results[0].Error != shipment.ErrProviderUnavailable {
		t.Fatalf("error = %q, want provider_unavailable", results[0].Error)
	}
	used, _ := store.QuotaUsed(context.Background(), svc.QuotaDay(), globalQuotaScope)
	if used != 0 {
		t.Fatalf("quota used %d after failure, want 0", used)
	}
}

func TestConcurrentRequestsShareOneProviderLookup(t *testing.T) {
	fake := &fakeProvider{gate: make(chan struct{})}
	svc, store := newTestService(t, fake, Settings{})
	items := []Item{{Carrier: carrier.Flash, Number: "TH0123456789AB"}}

	var wg sync.WaitGroup
	var reports atomic.Int32
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results, err := svc.Check(context.Background(), "client", items)
			if err == nil && results[0].Report != nil {
				reports.Add(1)
			}
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(fake.numbersRequested()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(fake.gate)
	wg.Wait()

	if got := len(fake.numbersRequested()); got != 1 {
		t.Fatalf("provider looked up %d numbers, want 1", got)
	}
	if reports.Load() != 5 {
		t.Fatalf("%d of 5 requests got a report", reports.Load())
	}
	used, _ := store.QuotaUsed(context.Background(), svc.QuotaDay(), globalQuotaScope)
	if used != 1 {
		t.Fatalf("quota used %d, want 1", used)
	}
}

func TestBatchesRespectProviderLimit(t *testing.T) {
	fake := &fakeProvider{}
	svc, _ := newTestService(t, fake, Settings{})
	_, err := svc.Check(context.Background(), "client", []Item{
		{Carrier: carrier.Flash, Number: "TH0000000001AA"},
		{Carrier: carrier.Flash, Number: "TH0000000002AA"},
		{Carrier: carrier.Flash, Number: "TH0000000003AA"},
	})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	for _, call := range fake.calls {
		if len(call) > 2 {
			t.Fatalf("batch of %d exceeds provider limit 2", len(call))
		}
	}
	if len(fake.calls) != 2 {
		t.Fatalf("provider called %d times, want 2", len(fake.calls))
	}
}

type meteredProvider struct {
	*fakeProvider
	uncharged map[string]bool
}

func (m *meteredProvider) Metered() bool { return true }

func (m *meteredProvider) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	out, err := m.fakeProvider.Track(ctx, code, numbers)
	for number, outcome := range out {
		outcome.Uncharged = m.uncharged[number]
		out[number] = outcome
	}
	return out, err
}

var bangkokTest = time.FixedZone("ICT", 7*60*60)

func newMeteredService(t *testing.T, free *fakeProvider, metered *meteredProvider, settings Settings) (*Service, *storage.Store) {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "metered.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	router := provider.NewRouter()
	router.Assign(carrier.ThailandPost, free)
	router.Assign(carrier.Flash, metered)
	settings.QuotaLocation = bangkokTest
	if settings.DailyLookupLimit == 0 {
		settings.DailyLookupLimit = 100
	}
	settings.CacheTTL, settings.CacheTTLDelivered, settings.CacheTTLNotFound = time.Hour, time.Hour, time.Hour
	svc := NewService(store, router, settings, nil)
	svc.SetClock(func() time.Time { return time.Date(2026, 12, 8, 10, 0, 0, 0, bangkokTest) })
	return svc, store
}

func flashItems(numbers ...string) []Item {
	items := make([]Item, len(numbers))
	for i, n := range numbers {
		items[i] = Item{Carrier: carrier.Flash, Number: n}
	}
	return items
}

func countOutcomes(results []Result) (ok, exceeded int) {
	for _, r := range results {
		switch {
		case r.Report != nil:
			ok++
		case r.Error == shipment.ErrQuotaExceeded:
			exceeded++
		}
	}
	return ok, exceeded
}

func TestMeteredBudgetIsSpreadOverTheDaysLeftInTheMonth(t *testing.T) {
	ctx := context.Background()
	svc, store := newMeteredService(t, &fakeProvider{}, &meteredProvider{fakeProvider: &fakeProvider{}}, Settings{MeteredMonthlyLimit: 72})
	for day, used := range map[string]int{"2026-11-30": 50, "2026-12-03": 24} {
		if _, err := store.ReserveQuota(ctx, day, used, []storage.QuotaRequest{{Scope: meteredQuotaScope, Limit: 100}}); err != nil {
			t.Fatalf("seed %s: %v", day, err)
		}
	}

	quota, err := svc.Quota(ctx, "a")
	if err != nil {
		t.Fatalf("quota: %v", err)
	}
	want := MeteredQuota{MonthlyLimit: 72, UsedThisMonth: 24, TodayLimit: 2, Available: 2}
	if quota.Metered == nil || *quota.Metered != want {
		t.Fatalf("metered quota = %+v, want %+v (48 left over 24 days)", quota.Metered, want)
	}

	results, err := svc.Check(ctx, "a", flashItems("TH0000000001AA", "TH0000000002AA", "TH0000000003AA"))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if ok, exceeded := countOutcomes(results); ok != 2 || exceeded != 1 {
		t.Fatalf("ok=%d exceeded=%d, want 2 and 1", ok, exceeded)
	}
	quota, _ = svc.Quota(ctx, "a")
	if quota.Metered.UsedToday != 2 || quota.Metered.UsedThisMonth != 26 || quota.Metered.Available != 0 {
		t.Fatalf("after check: %+v", quota.Metered)
	}

	svc.SetClock(func() time.Time { return time.Date(2026, 12, 31, 9, 0, 0, 0, bangkokTest) })
	if quota, _ := svc.Quota(ctx, "a"); quota.Metered.TodayLimit != 46 {
		t.Fatalf("on the last day the whole remainder is available, got %+v", quota.Metered)
	}
}

func TestMeteredClientLimitLeavesFreeCarriersAlone(t *testing.T) {
	ctx := context.Background()
	free := &fakeProvider{}
	svc, store := newMeteredService(t, free, &meteredProvider{fakeProvider: &fakeProvider{}}, Settings{MeteredMonthlyLimit: 1000, MeteredClientDailyLimit: 1})

	results, _ := svc.Check(ctx, "a", flashItems("TH0000000001AA", "TH0000000002AA"))
	if ok, exceeded := countOutcomes(results); ok != 1 || exceeded != 1 {
		t.Fatalf("client a: ok=%d exceeded=%d, want 1 and 1", ok, exceeded)
	}
	results, _ = svc.Check(ctx, "b", flashItems("TH0000000003AA"))
	if ok, _ := countOutcomes(results); ok != 1 {
		t.Fatal("the per-person limit must not block someone else")
	}

	results, _ = svc.Check(ctx, "a", []Item{
		{Carrier: carrier.ThailandPost, Number: "EF123456789TH"},
		{Carrier: carrier.ThailandPost, Number: "EF123456790TH"},
	})
	if ok, _ := countOutcomes(results); ok != 2 {
		t.Fatalf("free carriers ignore the metered limits: %+v", results)
	}
	if used, _ := store.QuotaUsed(ctx, svc.QuotaDay(), meteredQuotaScope); used != 2 {
		t.Fatalf("metered used %d, want 2", used)
	}
	if used, _ := store.QuotaUsed(ctx, svc.QuotaDay(), globalQuotaScope); used != 4 {
		t.Fatalf("every lookup counts toward the daily total: used %d, want 4", used)
	}
}

func TestUnchargedLookupsGiveMeteredQuotaBack(t *testing.T) {
	ctx := context.Background()
	metered := &meteredProvider{fakeProvider: &fakeProvider{}, uncharged: map[string]bool{"TH0000000001AA": true}}
	svc, store := newMeteredService(t, &fakeProvider{}, metered, Settings{MeteredMonthlyLimit: 1000, MeteredClientDailyLimit: 5})

	results, _ := svc.Check(ctx, "a", flashItems("TH0000000001AA", "TH0000000002AA"))
	if ok, _ := countOutcomes(results); ok != 2 {
		t.Fatalf("both numbers should be found: %+v", results)
	}
	day := svc.QuotaDay()
	for scope, want := range map[string]int{
		meteredQuotaScope:       1,
		meteredClientScope("a"): 1,
		globalQuotaScope:        2,
	} {
		if used, _ := store.QuotaUsed(ctx, day, scope); used != want {
			t.Errorf("%s used %d, want %d", scope, used, want)
		}
	}
}

func TestMeteredProviderFailureReleasesEveryScope(t *testing.T) {
	ctx := context.Background()
	metered := &meteredProvider{fakeProvider: &fakeProvider{err: provider.Fail(shipment.ErrProviderUnavailable, errors.New("boom"))}}
	svc, store := newMeteredService(t, &fakeProvider{}, metered, Settings{MeteredMonthlyLimit: 1000, MeteredClientDailyLimit: 5})

	if _, err := svc.Check(ctx, "a", flashItems("TH0000000001AA")); err != nil {
		t.Fatalf("check: %v", err)
	}
	for _, scope := range []string{globalQuotaScope, meteredQuotaScope, meteredClientScope("a")} {
		if used, _ := store.QuotaUsed(ctx, svc.QuotaDay(), scope); used != 0 {
			t.Errorf("%s used %d after a failed lookup, want 0", scope, used)
		}
	}
}

func TestMeteredCarriersAreOffWithoutAMonthlyBudget(t *testing.T) {
	ctx := context.Background()
	svc, _ := newMeteredService(t, &fakeProvider{}, &meteredProvider{fakeProvider: &fakeProvider{}}, Settings{})

	if svc.CarrierConfigured(carrier.Flash) || svc.CarrierMetered(carrier.Flash) {
		t.Fatal("a metered carrier without budget must not be offered")
	}
	if !svc.CarrierConfigured(carrier.ThailandPost) || svc.CarrierMetered(carrier.ThailandPost) {
		t.Fatal("a free carrier stays available and is not metered")
	}
	results, _ := svc.Check(ctx, "a", flashItems("TH0000000001AA"))
	if results[0].Error != shipment.ErrNotConfigured {
		t.Fatalf("error = %q, want not_configured", results[0].Error)
	}
	if quota, _ := svc.Quota(ctx, "a"); quota.Metered != nil {
		t.Fatalf("no metered quota without budget, got %+v", quota.Metered)
	}
}
