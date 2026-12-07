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
