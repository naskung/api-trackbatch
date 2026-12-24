package storage

import (
	"context"
	"testing"
	"time"
)

func TestDashboardReadsDailyCountsLotsAndMembers(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

	for _, day := range []string{"2026-12-01", "2026-12-07", "2026-12-07", "2026-12-08"} {
		if err := store.AddDailyVisitor(ctx, day); err != nil {
			t.Fatal(err)
		}
	}
	visitors, err := store.VisitorsByDay(ctx, "2026-12-02", "2026-12-08")
	if err != nil || len(visitors) != 2 || visitors["2026-12-07"] != 2 || visitors["2026-12-08"] != 1 {
		t.Fatalf("visitors by day = %v, %v", visitors, err)
	}

	scopes := []QuotaRequest{{Scope: QuotaScopeGlobal, Limit: 100}, {Scope: QuotaScopeMetered, Limit: 100}, {Scope: "client:abc", Limit: 100}}
	if _, err := store.ReserveQuota(ctx, "2026-12-08", 5, scopes); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReserveQuota(ctx, "2026-12-07", 3, scopes[:1]); err != nil {
		t.Fatal(err)
	}
	global, err := store.QuotaByDay(ctx, QuotaScopeGlobal, "2026-12-02", "2026-12-08")
	if err != nil || global["2026-12-08"] != 5 || global["2026-12-07"] != 3 {
		t.Fatalf("global quota by day = %v, %v", global, err)
	}
	metered, err := store.QuotaByDay(ctx, QuotaScopeMetered, "2026-12-02", "2026-12-08")
	if err != nil || len(metered) != 1 || metered["2026-12-08"] != 5 {
		t.Fatalf("metered quota by day = %v, %v", metered, err)
	}

	old, err := store.CreateMember(ctx, "key-old", "OLD11111", now.AddDate(0, 0, -40))
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := store.CreateMember(ctx, "key-new", "NEW22222", now.AddDate(0, 0, -2))
	if err != nil {
		t.Fatal(err)
	}
	since := now.AddDate(0, 0, -6)
	if total, joined, err := store.MemberCounts(ctx, since); err != nil || total != 2 || joined != 1 {
		t.Fatalf("member counts = %d, %d, %v", total, joined, err)
	}

	grant := func(member Member, credits int, source string, satang int64, at time.Time) CreditLot {
		lot, err := store.GrantCredits(ctx, NewLot{MemberID: member.ID, Credits: credits, Source: source, AmountSatang: satang, CreatedAt: at, ExpiresAt: at.AddDate(1, 0, 0)})
		if err != nil {
			t.Fatal(err)
		}
		return lot
	}
	grant(old, 50, "manual", 0, now.AddDate(0, 0, -20))
	grant(fresh, 100, "transfer", 9900, now.AddDate(0, 0, -1))
	revoked := grant(fresh, 30, "manual", 0, now)
	if _, err := store.RevokeLot(ctx, revoked.ID, 0, now); err != nil {
		t.Fatal(err)
	}
	lots, err := store.LotsSince(ctx, since)
	if err != nil || len(lots) != 2 {
		t.Fatalf("lots since = %+v, %v", lots, err)
	}
	if lots[0].Source != "transfer" || lots[0].Credits != 100 || lots[0].AmountSatang != 9900 || !lots[0].CreatedAt.Equal(now.AddDate(0, 0, -1)) {
		t.Fatalf("first lot = %+v", lots[0])
	}
	if lots[1].Credits != 0 {
		t.Fatalf("a revoked lot should count only what was kept, got %+v", lots[1])
	}
}
