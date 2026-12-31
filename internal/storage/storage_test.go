package storage

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestMigrateIsRepeatable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "repeat.db")
	for range 3 {
		store, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		if err := store.Migrate(ctx); err != nil {
			t.Fatalf("migrate again: %v", err)
		}
		versions, err := store.AppliedMigrations(ctx)
		if err != nil {
			t.Fatalf("applied migrations: %v", err)
		}
		if len(versions) != len(migrations) {
			t.Fatalf("applied %v, want %d migrations", versions, len(migrations))
		}
		store.Close()
	}
}

func TestCacheRoundTripAndExpiry(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })

	key := CacheKey{Carrier: carrier.Flash, Number: "TH0123456789AB"}
	report := shipment.NewReport([]shipment.Event{
		{Time: now.Add(-time.Hour), Status: shipment.StatusInTransit, Description: "out of hub"},
	}, "")
	if err := store.SaveReport(ctx, key, report, now, 30*time.Minute); err != nil {
		t.Fatalf("save: %v", err)
	}

	found, err := store.CachedReports(ctx, []CacheKey{key, {Carrier: carrier.Flash, Number: "TH999"}})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	cached, ok := found[key]
	if !ok || cached.Report.Status != shipment.StatusInTransit || len(found) != 1 {
		t.Fatalf("unexpected cache contents: %+v", found)
	}

	now = now.Add(31 * time.Minute)
	found, err = store.CachedReports(ctx, []CacheKey{key})
	if err != nil {
		t.Fatalf("read after expiry: %v", err)
	}
	if len(found) != 0 {
		t.Fatalf("expired entry should not be returned: %+v", found)
	}

	removed, err := store.PurgeExpired(ctx, "2026-12-01", "2026-10-29")
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if removed != 1 {
		t.Fatalf("purge removed %d rows, want 1", removed)
	}
}

func TestReserveQuotaRespectsEveryScope(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	day := "2026-12-07"
	scopes := []QuotaRequest{{Scope: "global", Limit: 10}, {Scope: "client:a", Limit: 4}}

	granted, err := store.ReserveQuota(ctx, day, 3, scopes)
	if err != nil || granted != 3 {
		t.Fatalf("first reservation granted %d, err %v", granted, err)
	}
	granted, err = store.ReserveQuota(ctx, day, 3, scopes)
	if err != nil || granted != 1 {
		t.Fatalf("second reservation granted %d, want 1 (client limit), err %v", granted, err)
	}
	granted, err = store.ReserveQuota(ctx, day, 2, scopes)
	if err != nil || granted != 0 {
		t.Fatalf("third reservation granted %d, want 0, err %v", granted, err)
	}

	if err := store.ReleaseQuota(ctx, day, 2, []string{"global", "client:a"}); err != nil {
		t.Fatalf("release: %v", err)
	}
	used, _ := store.QuotaUsed(ctx, day, "global")
	if used != 2 {
		t.Fatalf("global used %d after release, want 2", used)
	}
}

func TestReserveQuotaConcurrentNeverExceedsLimit(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	day := "2026-12-07"
	scopes := []QuotaRequest{{Scope: "global", Limit: 25}}

	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			granted, err := store.ReserveQuota(ctx, day, 3, scopes)
			if err != nil {
				t.Errorf("reserve: %v", err)
				return
			}
			mu.Lock()
			total += granted
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 25 {
		t.Fatalf("granted %d in total, want exactly the limit 25", total)
	}
}

func TestQuotaUsedBetweenSumsDaysAndPurgeKeepsTotalsLonger(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	for _, day := range []string{"2026-11-30", "2026-12-01", "2026-12-05", "2026-12-08"} {
		requests := []QuotaRequest{{Scope: "metered", Limit: 100}, {Scope: "client:a:metered", Limit: 100}}
		if _, err := store.ReserveQuota(ctx, day, 2, requests); err != nil {
			t.Fatalf("reserve %s: %v", day, err)
		}
	}
	used, err := store.QuotaUsedBetween(ctx, "metered", "2026-12-01", "2026-12-08")
	if err != nil || used != 4 {
		t.Fatalf("used between = %d, %v; want 4 (Dec 1 and Dec 5 only)", used, err)
	}
	if used, _ := store.QuotaUsedBetween(ctx, "metered", "2026-12-01", "2026-12-01"); used != 0 {
		t.Fatalf("empty range = %d, want 0", used)
	}

	if _, err := store.PurgeExpired(ctx, "2026-12-02", "2026-11-01"); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if used, _ := store.QuotaUsed(ctx, "2026-12-01", "client:a:metered"); used != 0 {
		t.Fatalf("per-client rows older than the client cutoff should be gone, got %d", used)
	}
	if used, _ := store.QuotaUsed(ctx, "2026-12-05", "client:a:metered"); used != 2 {
		t.Fatalf("recent per-client rows should stay, got %d", used)
	}
	if used, _ := store.QuotaUsedBetween(ctx, "metered", "2026-11-01", "2026-12-09"); used != 8 {
		t.Fatalf("site totals newer than the long cutoff should stay, got %d", used)
	}
}

func TestClientHashSaltIsStable(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	first, err := store.ClientHashSalt(ctx)
	if err != nil || len(first) != 64 {
		t.Fatalf("salt %q, err %v", first, err)
	}
	second, _ := store.ClientHashSalt(ctx)
	if first != second {
		t.Fatal("salt should be stable")
	}
}

func TestDailyVisitorsAddUpAndSurvivePurge(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	if total, err := store.TotalVisitors(ctx); err != nil || total != 0 {
		t.Fatalf("empty total = %d, %v", total, err)
	}
	for _, day := range []string{"2026-01-01", "2026-01-01", "2026-12-07"} {
		if err := store.AddDailyVisitor(ctx, day); err != nil {
			t.Fatalf("add visitor: %v", err)
		}
	}
	if _, err := store.PurgeExpired(ctx, "2026-12-01", "2026-10-29"); err != nil {
		t.Fatalf("purge: %v", err)
	}
	total, err := store.TotalVisitors(ctx)
	if err != nil || total != 3 {
		t.Fatalf("total = %d, %v; want 3", total, err)
	}
}

func TestVisitorKindsAreCountedPerDay(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	for _, day := range []string{"2026-12-06", "2026-12-07", "2026-12-07", "2026-12-07"} {
		if err := store.AddDailyVisitor(ctx, day); err != nil {
			t.Fatalf("add visitor: %v", err)
		}
	}
	for _, returning := range []bool{false, true} {
		if err := store.AddVisitorKind(ctx, "2026-12-07", returning); err != nil {
			t.Fatalf("add kind: %v", err)
		}
	}
	if err := store.AddVisitorKind(ctx, "2026-12-08", false); err != nil {
		t.Fatalf("a kind may arrive before its visitor: %v", err)
	}

	total, err := store.VisitorsByDay(ctx, "2026-12-06", "2026-12-08")
	if err != nil || total["2026-12-06"] != 1 || total["2026-12-07"] != 3 || total["2026-12-08"] != 0 {
		t.Fatalf("visitors = %v, %v", total, err)
	}
	fresh, err := store.NewVisitorsByDay(ctx, "2026-12-06", "2026-12-08")
	if err != nil || fresh["2026-12-06"] != 0 || fresh["2026-12-07"] != 1 || fresh["2026-12-08"] != 1 {
		t.Fatalf("new = %v, %v", fresh, err)
	}
	returning, err := store.ReturningVisitorsByDay(ctx, "2026-12-07", "2026-12-07")
	if err != nil || len(returning) != 1 || returning["2026-12-07"] != 1 {
		t.Fatalf("returning = %v, %v", returning, err)
	}
}
