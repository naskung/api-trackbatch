package tracking

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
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

	results, err := svc.Check(context.Background(), Caller{ClientID: "client"}, []Item{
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

	if _, err := svc.Check(context.Background(), Caller{ClientID: "client"}, items); err != nil {
		t.Fatalf("first check: %v", err)
	}
	results, err := svc.Check(context.Background(), Caller{ClientID: "client"}, items)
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
	results, err := svc.Check(context.Background(), Caller{ClientID: "client"}, []Item{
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
	results, err := svc.Check(context.Background(), Caller{ClientID: "client"}, []Item{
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
	results, err := svc.Check(context.Background(), Caller{ClientID: "client"}, []Item{{Carrier: carrier.Flash, Number: "TH0000000001AA"}})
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
			results, err := svc.Check(context.Background(), Caller{ClientID: "client"}, items)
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
	_, err := svc.Check(context.Background(), Caller{ClientID: "client"}, []Item{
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
	failed    map[string]shipment.ErrorCode
}

func (m *meteredProvider) Metered() bool { return true }

func (m *meteredProvider) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	out, err := m.fakeProvider.Track(ctx, code, numbers)
	for number, outcome := range out {
		if code, ok := m.failed[number]; ok {
			outcome = shipment.Failed(code)
		}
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

func countErrors(results []Result, code shipment.ErrorCode) int {
	n := 0
	for _, r := range results {
		if r.Error == code {
			n++
		}
	}
	return n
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

	quota, err := svc.Quota(ctx, Caller{ClientID: "a"})
	if err != nil {
		t.Fatalf("quota: %v", err)
	}
	want := MeteredQuota{MonthlyLimit: 72, UsedThisMonth: 24, TodayLimit: 2, Available: 2, Source: SourceFree}
	if quota.Metered == nil || *quota.Metered != want {
		t.Fatalf("metered quota = %+v, want %+v (48 left over 24 days)", quota.Metered, want)
	}

	results, err := svc.Check(ctx, Caller{ClientID: "a"}, flashItems("TH0000000001AA", "TH0000000002AA", "TH0000000003AA"))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if ok, exceeded := countOutcomes(results); ok != 2 || exceeded != 1 {
		t.Fatalf("ok=%d exceeded=%d, want 2 and 1", ok, exceeded)
	}
	quota, _ = svc.Quota(ctx, Caller{ClientID: "a"})
	if quota.Metered.UsedToday != 2 || quota.Metered.UsedThisMonth != 26 || quota.Metered.Available != 0 {
		t.Fatalf("after check: %+v", quota.Metered)
	}

	svc.SetClock(func() time.Time { return time.Date(2026, 12, 31, 9, 0, 0, 0, bangkokTest) })
	if quota, _ := svc.Quota(ctx, Caller{ClientID: "a"}); quota.Metered.TodayLimit != 46 {
		t.Fatalf("on the last day the whole remainder is available, got %+v", quota.Metered)
	}
}

func TestMeteredClientLimitLeavesFreeCarriersAlone(t *testing.T) {
	ctx := context.Background()
	free := &fakeProvider{}
	svc, store := newMeteredService(t, free, &meteredProvider{fakeProvider: &fakeProvider{}}, Settings{MeteredMonthlyLimit: 1000, MeteredClientDailyLimit: 1})

	results, _ := svc.Check(ctx, Caller{ClientID: "a"}, flashItems("TH0000000001AA", "TH0000000002AA"))
	if ok, exceeded := countOutcomes(results); ok != 1 || exceeded != 1 {
		t.Fatalf("client a: ok=%d exceeded=%d, want 1 and 1", ok, exceeded)
	}
	results, _ = svc.Check(ctx, Caller{ClientID: "b"}, flashItems("TH0000000003AA"))
	if ok, _ := countOutcomes(results); ok != 1 {
		t.Fatal("the per-person limit must not block someone else")
	}

	results, _ = svc.Check(ctx, Caller{ClientID: "a"}, []Item{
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

	results, _ := svc.Check(ctx, Caller{ClientID: "a"}, flashItems("TH0000000001AA", "TH0000000002AA"))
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

	if _, err := svc.Check(ctx, Caller{ClientID: "a"}, flashItems("TH0000000001AA")); err != nil {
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
	results, _ := svc.Check(ctx, Caller{ClientID: "a"}, flashItems("TH0000000001AA"))
	if results[0].Error != shipment.ErrNotConfigured {
		t.Fatalf("error = %q, want not_configured", results[0].Error)
	}
	if quota, _ := svc.Quota(ctx, Caller{ClientID: "a"}); quota.Metered != nil {
		t.Fatalf("no metered quota without budget, got %+v", quota.Metered)
	}
}

type fakeCredits struct {
	mu      sync.Mutex
	balance map[int64]int
	fail    bool
	free    int
	reasons map[string]int
	quiet   []bool
}

func (f *fakeCredits) Available(ctx context.Context, memberID int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.balance[memberID], nil
}

func (f *fakeCredits) Reserve(ctx context.Context, memberID int64, want, free int) (int, SettleCredits, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return 0, nil, errors.New("database is down")
	}
	f.free += free
	granted := min(want, f.balance[memberID])
	f.balance[memberID] -= granted
	return granted, func(ctx context.Context, amount int, reasons map[string]int, quiet bool) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.quiet = append(f.quiet, quiet)
		f.balance[memberID] += min(amount, granted)
		if f.reasons == nil {
			f.reasons = map[string]int{}
		}
		for code, n := range reasons {
			f.reasons[code] += n
		}
		return nil
	}, nil
}

func TestMembersWithCreditsUseThemInsteadOfTheFreeQuota(t *testing.T) {
	ctx := context.Background()
	metered := &meteredProvider{fakeProvider: &fakeProvider{}, uncharged: map[string]bool{"TH0000000002AA": true}}
	svc, store := newMeteredService(t, &fakeProvider{}, metered, Settings{MeteredMonthlyLimit: 0, MeteredClientDailyLimit: 5})
	credits := &fakeCredits{balance: map[int64]int{7: 3}}
	svc.UseCredits(credits)

	if !svc.CarrierConfigured(carrier.Flash) {
		t.Fatal("credits alone should make metered carriers available")
	}
	guest, _ := svc.Quota(ctx, Caller{ClientID: "a"})
	if guest.SignedIn || guest.Metered == nil || guest.Metered.Available != 0 || guest.Metered.Source != SourceFree {
		t.Fatalf("guest without a free budget = %+v %+v", guest, guest.Metered)
	}
	member := Caller{ClientID: "a", MemberID: 7}
	quota, _ := svc.Quota(ctx, member)
	if !quota.SignedIn || quota.Credits != 3 || quota.Metered.Available != 3 || quota.Metered.Source != SourceCredits {
		t.Fatalf("member quota = %+v %+v", quota, quota.Metered)
	}

	results, err := svc.Check(ctx, member, flashItems("TH0000000001AA", "TH0000000002AA", "TH0000000003AA", "TH0000000004AA"))
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if ok, _ := countOutcomes(results); ok != 3 || countErrors(results, shipment.ErrCreditsRequired) != 1 {
		t.Fatalf("results = %+v, want 3 checked with credits and 1 refused for want of credits", results)
	}
	if left, _ := credits.Available(ctx, 7); left != 1 {
		t.Fatalf("credits left = %d, want 1 (the uncharged number is given back)", left)
	}
	for _, scope := range []string{globalQuotaScope, clientScope("a"), meteredQuotaScope, meteredClientScope("a")} {
		if used, _ := store.QuotaUsed(ctx, "2026-12-08", scope); used != 0 {
			t.Errorf("credit lookups must not touch the free quota, %s used %d", scope, used)
		}
	}

	results, _ = svc.Check(ctx, Caller{ClientID: "b"}, flashItems("TH0000000005AA"))
	if results[0].Error != shipment.ErrCreditsRequired {
		t.Fatalf("guests get no free private-carrier checks without a monthly budget, got %+v", results[0])
	}
}

func TestMembersWithoutCreditsFallBackToTheFreeQuota(t *testing.T) {
	ctx := context.Background()
	svc, store := newMeteredService(t, &fakeProvider{}, &meteredProvider{fakeProvider: &fakeProvider{}}, Settings{MeteredMonthlyLimit: 300})
	svc.UseCredits(&fakeCredits{balance: map[int64]int{}})
	member := Caller{ClientID: "a", MemberID: 9}
	quota, _ := svc.Quota(ctx, member)
	if !quota.SignedIn || quota.Credits != 0 || quota.Metered.Source != SourceFree || quota.Metered.Available != 13 {
		t.Fatalf("quota = %+v %+v", quota, quota.Metered)
	}
	results, _ := svc.Check(ctx, member, flashItems("TH0000000001AA"))
	if results[0].Report == nil {
		t.Fatalf("result = %+v", results[0])
	}
	if used, _ := store.QuotaUsed(ctx, "2026-12-08", meteredQuotaScope); used != 1 {
		t.Fatalf("metered scope used %d, want 1", used)
	}
}

func TestCreditsComeBackWhenTheProviderFails(t *testing.T) {
	ctx := context.Background()
	failing := &meteredProvider{fakeProvider: &fakeProvider{err: provider.Fail(shipment.ErrProviderUnavailable, errors.New("boom"))}}
	svc, _ := newMeteredService(t, &fakeProvider{}, failing, Settings{MeteredMonthlyLimit: 0})
	credits := &fakeCredits{balance: map[int64]int{7: 5}}
	svc.UseCredits(credits)
	results, _ := svc.Check(ctx, Caller{ClientID: "a", MemberID: 7}, flashItems("TH0000000001AA", "TH0000000002AA"))
	if results[0].Error != shipment.ErrProviderUnavailable {
		t.Fatalf("result = %+v", results[0])
	}
	if left, _ := credits.Available(ctx, 7); left != 5 {
		t.Fatalf("credits left = %d, want all 5 back", left)
	}

	credits.fail = true
	results, _ = svc.Check(ctx, Caller{ClientID: "a", MemberID: 7}, flashItems("TH0000000003AA"))
	if results[0].Error != shipment.ErrProviderUnavailable {
		t.Fatalf("credit store failure should read as unavailable, got %+v", results[0])
	}
}

func TestChargingEveryCarrierCostsACreditPerLookup(t *testing.T) {
	ctx := context.Background()
	post := &fakeProvider{}
	metered := &meteredProvider{fakeProvider: &fakeProvider{}, uncharged: map[string]bool{"TH0000000002AA": true}}
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "charged.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	router := provider.NewRouter()
	router.Assign(carrier.ThailandPost, provider.Charged(post))
	router.Assign(carrier.Flash, provider.Charged(metered))
	svc := NewService(store, router, Settings{
		DailyLookupLimit:  100,
		CacheTTL:          time.Hour,
		CacheTTLDelivered: time.Hour,
		CacheTTLNotFound:  time.Hour,
		ChargeEveryLookup: true,
		QuotaLocation:     bangkokTest,
	}, nil)
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, bangkokTest)
	svc.SetClock(func() time.Time { return now })
	store.SetClock(func() time.Time { return now })

	if svc.CarrierConfigured(carrier.ThailandPost) {
		t.Fatal("a charged carrier must not be offered without members or a free budget")
	}
	credits := &fakeCredits{balance: map[int64]int{7: 10}}
	svc.UseCredits(credits)
	if !svc.CarrierMetered(carrier.ThailandPost) || !svc.CarrierMetered(carrier.Flash) {
		t.Fatal("every carrier must read as metered when every lookup is charged")
	}

	results, _ := svc.Check(ctx, Caller{ClientID: "a"}, []Item{{Carrier: carrier.ThailandPost, Number: "EF000000001TH"}})
	if results[0].Error != shipment.ErrCreditsRequired || len(post.calls) != 0 {
		t.Fatalf("guests must not check a charged carrier for free, got %+v", results[0])
	}

	member := Caller{ClientID: "a", MemberID: 7}
	items := []Item{
		{Carrier: carrier.ThailandPost, Number: "EF000000001TH"},
		{Carrier: carrier.Flash, Number: "TH0000000001AA"},
		{Carrier: carrier.Flash, Number: "TH0000000002AA"},
	}
	results, _ = svc.Check(ctx, member, items)
	if ok, _ := countOutcomes(results); ok != 3 {
		t.Fatalf("results = %+v", results)
	}
	if left, _ := credits.Available(ctx, 7); left != 7 {
		t.Fatalf("credits left = %d, want 7: a number the provider did not bill still costs a credit", left)
	}

	svc.Check(ctx, member, items[:1])
	if left, _ := credits.Available(ctx, 7); left != 7 {
		t.Fatalf("credits left = %d, want 7: a cached result is free", left)
	}

	now = now.Add(2 * time.Hour)
	svc.Check(ctx, member, items[:1])
	if left, _ := credits.Available(ctx, 7); left != 6 {
		t.Fatalf("credits left = %d, want 6: checking the same number again costs a credit", left)
	}

	post.err = provider.Fail(shipment.ErrProviderUnavailable, errors.New("boom"))
	results, _ = svc.Check(ctx, member, []Item{{Carrier: carrier.ThailandPost, Number: "EF000000002TH"}})
	if results[0].Error != shipment.ErrProviderUnavailable {
		t.Fatalf("result = %+v", results[0])
	}
	if left, _ := credits.Available(ctx, 7); left != 6 {
		t.Fatalf("credits left = %d, want 6: a failed lookup gives its credit back", left)
	}
}

func TestNumbersTheProviderRejectsGiveTheCreditBack(t *testing.T) {
	ctx := context.Background()
	for _, everyLookup := range []bool{false, true} {
		flash := &meteredProvider{
			fakeProvider: &fakeProvider{},
			uncharged:    map[string]bool{"TH0000000002AA": true, "TH0000000003AA": true},
			failed: map[string]shipment.ErrorCode{
				"TH0000000002AA": shipment.ErrQuotaExceeded,
				"TH0000000003AA": shipment.ErrProviderRejected,
				"TH0000000004AA": shipment.ErrProviderPending,
			},
		}
		store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "rejected.db"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		t.Cleanup(func() { store.Close() })
		router := provider.NewRouter()
		router.Assign(carrier.Flash, provider.Charged(flash))
		svc := NewService(store, router, Settings{
			DailyLookupLimit:  100,
			CacheTTL:          time.Hour,
			CacheTTLDelivered: time.Hour,
			CacheTTLNotFound:  time.Hour,
			ChargeEveryLookup: everyLookup,
			FreeRecheck:       30 * 24 * time.Hour,
			RecheckKey:        []byte("test-key-test-key-test-key-test-key"),
			QuotaLocation:     bangkokTest,
		}, nil)
		now := time.Date(2026, 12, 8, 10, 0, 0, 0, bangkokTest)
		svc.SetClock(func() time.Time { return now })
		store.SetClock(func() time.Time { return now })
		credits := &fakeCredits{balance: map[int64]int{7: 10}}
		svc.UseCredits(credits)
		member := Caller{ClientID: "a", MemberID: 7}

		results, _ := svc.Check(ctx, member, flashItems("TH0000000001AA", "TH0000000002AA", "TH0000000003AA", "TH0000000004AA"))
		if results[0].Report == nil || results[1].Error != shipment.ErrQuotaExceeded || results[2].Error != shipment.ErrProviderRejected || results[3].Error != shipment.ErrProviderPending {
			t.Fatalf("every lookup %v: results = %+v", everyLookup, results)
		}
		if left, _ := credits.Available(ctx, 7); left != 9 {
			t.Fatalf("every lookup %v: credits left = %d, want 9: only the number with a result costs a credit", everyLookup, left)
		}
		wantReasons := map[string]int{"quota_exceeded": 1, "provider_rejected": 1, "provider_pending": 1}
		if !maps.Equal(credits.reasons, wantReasons) {
			t.Fatalf("every lookup %v: refund reasons = %v, want %v", everyLookup, credits.reasons, wantReasons)
		}
		rechecks := 0
		if everyLookup {
			rechecks = 1
		}
		if quota, _ := svc.Quota(ctx, member); quota.FreeRechecks != rechecks {
			t.Fatalf("every lookup %v: free re-checks = %d, want %d: refunded numbers are not counted", everyLookup, quota.FreeRechecks, rechecks)
		}

		flash.failed = nil
		now = now.Add(2 * time.Hour)
		results, _ = svc.Check(ctx, member, flashItems("TH0000000002AA", "TH0000000004AA"))
		if ok, _ := countOutcomes(results); ok != 2 {
			t.Fatalf("every lookup %v: retry results = %+v", everyLookup, results)
		}
		want := 7
		if !everyLookup {
			want = 8
		}
		if left, _ := credits.Available(ctx, 7); left != want {
			t.Fatalf("every lookup %v: credits left = %d, want %d: a refunded number is not remembered as paid", everyLookup, left, want)
		}
	}
}

func TestFreeRechecksChargeEachMemberOncePerNumber(t *testing.T) {
	ctx := context.Background()
	post := &fakeProvider{}
	flash := &meteredProvider{fakeProvider: &fakeProvider{}, uncharged: map[string]bool{"TH0000000001AA": true}}
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "rechecks.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	router := provider.NewRouter()
	router.Assign(carrier.ThailandPost, provider.Charged(post))
	router.Assign(carrier.Flash, provider.Charged(flash))
	window := 30 * 24 * time.Hour
	svc := NewService(store, router, Settings{
		DailyLookupLimit:  100,
		CacheTTL:          time.Hour,
		CacheTTLDelivered: time.Hour,
		CacheTTLNotFound:  time.Hour,
		ChargeEveryLookup: true,
		FreeRecheck:       window,
		RecheckKey:        []byte("test-key-test-key-test-key-test-key"),
		QuotaLocation:     bangkokTest,
	}, nil)
	start := time.Date(2026, 12, 8, 10, 0, 0, 0, bangkokTest)
	now := start
	svc.SetClock(func() time.Time { return now })
	store.SetClock(func() time.Time { return now })
	credits := &fakeCredits{balance: map[int64]int{7: 3, 8: 1}}
	svc.UseCredits(credits)
	if !svc.FreeRecheckOn() {
		t.Fatal("free re-checks should be on")
	}
	left := func(member int64) int {
		n, _ := credits.Available(ctx, member)
		return n
	}
	post1 := Item{Carrier: carrier.ThailandPost, Number: "EF000000001TH"}
	flash1 := Item{Carrier: carrier.Flash, Number: "TH0000000001AA"}
	alice := Caller{ClientID: "a", MemberID: 7}
	bob := Caller{ClientID: "b", MemberID: 8}
	rechecks := func(caller Caller) int {
		quota, err := svc.Quota(ctx, caller)
		if err != nil {
			t.Fatalf("quota: %v", err)
		}
		return quota.FreeRechecks
	}
	if rechecks(alice) != 0 {
		t.Fatalf("a member who never checked has %d free re-checks, want 0", rechecks(alice))
	}

	results, _ := svc.Check(ctx, alice, []Item{post1, flash1})
	if ok, _ := countOutcomes(results); ok != 2 || left(7) != 1 {
		t.Fatalf("first check costs a credit each, results %+v, credits %d", results, left(7))
	}
	if rechecks(alice) != 2 || rechecks(bob) != 0 {
		t.Fatalf("free re-checks alice %d bob %d, want 2 and 0", rechecks(alice), rechecks(bob))
	}

	now = now.Add(2 * time.Hour)
	calls := len(post.calls)
	results, _ = svc.Check(ctx, alice, []Item{post1, flash1})
	if ok, _ := countOutcomes(results); ok != 2 || left(7) != 1 || len(post.calls) != calls+1 {
		t.Fatalf("re-checking paid numbers asks the carrier again for free, results %+v, credits %d", results, left(7))
	}
	if credits.free != 2 {
		t.Fatalf("the credit log should count 2 free re-checks, got %d", credits.free)
	}

	now = now.Add(2 * time.Hour)
	post2 := Item{Carrier: carrier.ThailandPost, Number: "EF000000002TH"}
	post3 := Item{Carrier: carrier.ThailandPost, Number: "EF000000003TH"}
	results, _ = svc.Check(ctx, alice, []Item{post1, post2, post3})
	if results[0].Error != "" || results[1].Error != "" || results[2].Error != shipment.ErrCreditsRequired || left(7) != 0 {
		t.Fatalf("paid number free, one new number for the last credit, the rest refused: %+v, credits %d", results, left(7))
	}

	now = now.Add(2 * time.Hour)
	results, _ = svc.Check(ctx, alice, []Item{post1, post2})
	if ok, _ := countOutcomes(results); ok != 2 || left(7) != 0 {
		t.Fatalf("paid numbers stay free with no credits left: %+v", results)
	}

	now = now.Add(2 * time.Hour)
	results, _ = svc.Check(ctx, bob, []Item{post1})
	if results[0].Error != "" || results[0].FromCache || left(8) != 0 {
		t.Fatalf("another member pays for the same number once too: %+v, credits %d", results, left(8))
	}

	credits.balance[7] = 1
	post.err = provider.Fail(shipment.ErrProviderUnavailable, errors.New("boom"))
	svc.Check(ctx, alice, []Item{post3})
	post.err = nil
	if left(7) != 1 {
		t.Fatalf("a failed lookup gives its credit back, credits %d", left(7))
	}
	now = now.Add(2 * time.Hour)
	svc.Check(ctx, alice, []Item{post3})
	if left(7) != 0 {
		t.Fatalf("a failed lookup is not remembered as paid, credits %d", left(7))
	}

	now = start.Add(window + time.Hour)
	if rechecks(alice) != 2 {
		t.Fatalf("free re-checks after the first window = %d, want 2 (the numbers paid for later)", rechecks(alice))
	}
	results, _ = svc.Check(ctx, alice, []Item{post1})
	if results[0].Error != shipment.ErrCreditsRequired {
		t.Fatalf("after the window a number costs a credit again: %+v", results[0])
	}
}

func TestEachProviderCallIsLoggedWithCountsOnly(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&out, nil))
	flash := &meteredProvider{
		fakeProvider: &fakeProvider{statusOf: func(n string) shipment.Status {
			if n == "TH0000000005AA" {
				return shipment.StatusNotFound
			}
			return shipment.StatusInTransit
		}},
		failed: map[string]shipment.ErrorCode{
			"TH0000000002AA": shipment.ErrQuotaExceeded,
			"TH0000000003AA": shipment.ErrProviderRejected,
			"TH0000000004AA": shipment.ErrProviderPending,
		},
	}
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "logged.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	broken := &fakeProvider{err: provider.Fail(shipment.ErrTimeout, errors.New("fake timed out"))}
	router := provider.NewRouter()
	router.Assign(carrier.Flash, flash)
	router.Assign(carrier.KEX, broken)
	svc := NewService(store, router, Settings{
		DailyLookupLimit: 100, MeteredMonthlyLimit: 3100, MeteredClientDailyLimit: 100, QuotaLocation: bangkokTest,
		CacheTTL: time.Hour, CacheTTLDelivered: time.Hour, CacheTTLNotFound: time.Hour, ProviderTimeout: time.Second,
	}, logger)
	svc.SetClock(func() time.Time { return time.Date(2026, 12, 8, 10, 0, 0, 0, bangkokTest) })

	items := flashItems("TH0000000001AA", "TH0000000002AA", "TH0000000003AA", "TH0000000004AA", "TH0000000005AA")
	items = append(items, Item{Carrier: carrier.KEX, Number: "123456789012"}, Item{Carrier: carrier.KEX, Number: "123456789013"})
	if _, err := svc.Check(ctx, Caller{ClientID: "client"}, items); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		`msg="tracking batch" provider=fake carrier=flash count=2 results=1 not_found=0 pending=0 failed=1 errors=quota_exceeded:1 answers="" again=0 ms=`,
		`msg="tracking batch" provider=fake carrier=flash count=2 results=0 not_found=0 pending=1 failed=1 errors=provider_pending:1,provider_rejected:1 answers="" again=0 ms=`,
		`msg="tracking batch" provider=fake carrier=flash count=1 results=1 not_found=1 pending=0 failed=0 errors="" answers="" again=0 ms=`,
		`msg="tracking provider failed" provider=fake carrier=kex count=2 code=timeout ms=`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "TH00000000") || strings.Contains(text, "12345678901") {
		t.Fatalf("a tracking number reached the log:\n%s", text)
	}
}

type waitingProvider struct {
	mu       sync.Mutex
	outcomes map[string]shipment.Outcome
}

func (w *waitingProvider) Name() string      { return "17track" }
func (w *waitingProvider) MaxBatchSize() int { return 40 }
func (w *waitingProvider) Metered() bool     { return true }

func (w *waitingProvider) Track(ctx context.Context, code carrier.Code, numbers []string) (map[string]shipment.Outcome, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make(map[string]shipment.Outcome, len(numbers))
	for _, n := range numbers {
		out[n] = w.outcomes[n]
	}
	return out, nil
}

func TestAskingAgainForWaitingNumbersIsQuietUntilSomethingChanges(t *testing.T) {
	ctx := context.Background()
	var out bytes.Buffer
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "waiting.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	pending := func(answer string, repeat bool) shipment.Outcome {
		return shipment.Outcome{Error: shipment.ErrProviderPending, Answer: answer, Repeat: repeat, Uncharged: repeat}
	}
	slow := &waitingProvider{}
	router := provider.NewRouter()
	router.Assign(carrier.Flash, slow)
	svc := NewService(store, router, Settings{
		DailyLookupLimit: 100, ClientDailyLookupLimit: 100, MeteredMonthlyLimit: 3100, MeteredClientDailyLimit: 100, QuotaLocation: bangkokTest,
		CacheTTL: time.Hour, CacheTTLDelivered: time.Hour, CacheTTLNotFound: time.Hour, ProviderTimeout: time.Second,
		ChargeEveryLookup: true, FreeRecheck: 30 * 24 * time.Hour, RecheckKey: []byte("test-key-test-key-test-key-test-key"),
	}, slog.New(slog.NewTextHandler(&out, nil)))
	svc.SetClock(func() time.Time { return time.Date(2026, 12, 8, 10, 0, 0, 0, bangkokTest) })
	credits := &fakeCredits{balance: map[int64]int{7: 5}}
	svc.UseCredits(credits)
	member := Caller{ClientID: "a", MemberID: 7}
	check := func(caller Caller, first, second shipment.Outcome) string {
		t.Helper()
		out.Reset()
		slow.outcomes = map[string]shipment.Outcome{"TH0000000001AA": first, "TH0000000002AA": second}
		if _, err := svc.Check(ctx, caller, flashItems("TH0000000001AA", "TH0000000002AA")); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	left := func() int {
		n, _ := credits.Available(ctx, 7)
		return n
	}

	if text := check(member, pending("no_answer", false), pending("no_answer", false)); !strings.Contains(text, "pending=2 failed=0 errors=provider_pending:2 answers=no_answer:2 again=0") {
		t.Fatalf("first check logged %q", text)
	}
	if text := check(member, pending("no_answer", true), pending("no_answer", true)); text != "" {
		t.Fatalf("nothing changed, but logged %q", text)
	}
	if text := check(member, pending("no_answer", true), pending("sync_failed", false)); !strings.Contains(text, "answers=no_answer:1,sync_failed:1 again=1") {
		t.Fatalf("a new answer logged %q", text)
	}
	if left() != 5 {
		t.Fatalf("waiting costs nothing, credits left %d", left())
	}
	found := shipment.Found(shipment.Report{Status: shipment.StatusDelivered})
	found.Uncharged = true
	if text := check(member, found, pending("sync_failed", true)); !strings.Contains(text, "count=2 results=1 not_found=0 pending=1 failed=0 errors=provider_pending:1 answers=sync_failed:1 again=1") {
		t.Fatalf("a result logged %q", text)
	}
	if left() != 4 {
		t.Fatalf("only the number with a result costs a credit, credits left %d", left())
	}
	if want := []bool{false, true, false, false}; !slices.Equal(credits.quiet, want) {
		t.Fatalf("quiet settlements = %v, want %v", credits.quiet, want)
	}

	guest := Caller{ClientID: "guest"}
	used := func() (day, metered int) {
		day, _ = store.QuotaUsed(ctx, "2026-12-08", clientScope("guest"))
		metered, _ = store.QuotaUsed(ctx, "2026-12-08", meteredClientScope("guest"))
		return day, metered
	}
	out.Reset()
	slow.outcomes = map[string]shipment.Outcome{"TH0000000003AA": pending("no_answer", false)}
	svc.Check(ctx, guest, flashItems("TH0000000003AA"))
	day, metered := used()
	slow.outcomes = map[string]shipment.Outcome{"TH0000000003AA": pending("no_answer", true)}
	svc.Check(ctx, guest, flashItems("TH0000000003AA"))
	if d, m := used(); d != day || m != metered || day != 1 || metered != 1 {
		t.Fatalf("asking again used quota: %d/%d after %d/%d", d, m, day, metered)
	}
}
