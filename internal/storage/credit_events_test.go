package storage

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestCreditLogRecordsEveryChange(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	alice, _ := store.CreateMember(ctx, "a", "ALICE234", now)
	bob, _ := store.CreateMember(ctx, "b", "BOBB5678", now)
	admin, err := store.CreateAdmin(ctx, "staffer", "hash", "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	lot := func(member Member, credits int, source string, satang int64, at time.Time) NewLot {
		return NewLot{MemberID: member.ID, Credits: credits, Source: source, AmountSatang: satang, CreatedAt: at, ExpiresAt: at.AddDate(0, 6, 0)}
	}
	bought, err := store.GrantCredits(ctx, lot(alice, 10, "transfer", 1990, now))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GrantCredits(ctx, lot(bob, 3, "manual", 0, now)); err != nil {
		t.Fatal(err)
	}

	res, err := store.ReserveCredits(ctx, alice.ID, 4, 2, now.Add(time.Minute), "2026-12-08")
	if err != nil || res.Granted() != 4 {
		t.Fatalf("reserve = %+v, %v", res, err)
	}
	open, _ := store.CreditEvent(ctx, res.EventID)
	if open.Kind != EventCheck || open.Credits != -4 || open.Numbers != 6 || open.Free != 2 || !open.Open || open.Net() != -4 {
		t.Fatalf("an open check = %+v", open)
	}
	if err := store.ReleaseCredits(ctx, alice.ID, res, 1, EncodeReasons(map[string]int{"provider_pending": 1}), false, now.Add(2*time.Minute), "2026-12-08"); err != nil {
		t.Fatal(err)
	}
	done, _ := store.CreditEvent(ctx, res.EventID)
	if done.Open || done.Refunded != 1 || done.Net() != -3 || done.Charged() != 4 || done.SettledAt.IsZero() ||
		!slices.Equal(done.Reasons(), []ReasonCount{{Code: "provider_pending", Count: 1}}) {
		t.Fatalf("a settled check = %+v", done)
	}

	short, _ := store.ReserveCredits(ctx, bob.ID, 5, 0, now.Add(3*time.Minute), "2026-12-08")
	if short.Granted() != 3 {
		t.Fatalf("bob has 3 credits, reserved %d", short.Granted())
	}
	if e, _ := store.CreditEvent(ctx, short.EventID); e.Short() != 2 || e.Charged() != 3 {
		t.Fatalf("two numbers had no credit: %+v", e)
	}
	if none, _ := store.ReserveCredits(ctx, bob.ID, 2, 0, now.Add(4*time.Minute), "2026-12-08"); none.EventID != 0 {
		t.Fatal("a check with nothing charged and nothing free leaves no log entry")
	}
	if n, _ := store.CountStuckChecks(ctx, now.Add(10*time.Minute)); n != 0 {
		t.Fatalf("a check still running is not stuck yet, got %d", n)
	}
	later := now.Add(time.Hour)
	if n, _ := store.CountStuckChecks(ctx, later); n != 1 {
		t.Fatalf("a check never settled is stuck after %v, got %d", StuckCheckAfter, n)
	}

	comp := lot(bob, 3, "compensation", 0, later)
	comp.AdminID, comp.Reason, comp.Note, comp.Settles = admin.ID, "system_error", "server restarted", short.EventID
	if _, err := store.GrantCredits(ctx, comp); err != nil {
		t.Fatalf("return credits: %v", err)
	}
	if _, err := store.GrantCredits(ctx, comp); !errors.Is(err, ErrCheckSettled) {
		t.Fatalf("returning credits for the same check twice must fail, got %v", err)
	}
	if err := store.ReleaseCredits(ctx, bob.ID, short, 3, "", false, later, "2026-12-08"); !errors.Is(err, ErrCheckSettled) {
		t.Fatalf("a late release after staff returned the credits must not pay twice, got %v", err)
	}
	if n, _ := store.CountStuckChecks(ctx, later); n != 0 {
		t.Fatalf("returning the credits clears the stuck check, %d left", n)
	}
	if _, err := store.RevokeLot(ctx, bought.ID, admin.ID, later); err != nil {
		t.Fatal(err)
	}

	all, err := store.CreditEvents(ctx, EventQuery{Now: later})
	if err != nil {
		t.Fatal(err)
	}
	kinds := make([]string, len(all))
	for i, e := range all {
		kinds[i] = e.Kind + ":" + e.MemberCode
	}
	want := []string{"revoke:ALICE234", "add:BOBB5678", "check:BOBB5678", "check:ALICE234", "add:BOBB5678", "add:ALICE234"}
	if !slices.Equal(kinds, want) {
		t.Fatalf("log = %v, want %v", kinds, want)
	}
	revoke, give := all[0], all[1]
	if revoke.Credits != -7 || revoke.AdminName != "staffer" || revoke.LotID != bought.ID {
		t.Fatalf("revoke entry = %+v", revoke)
	}
	if give.LotSource != "compensation" || give.Credits != 3 || give.Reason != "system_error" || give.Note != "server restarted" ||
		give.RefID != short.EventID || give.AdminName != "staffer" || give.ReceiptNo != 0 {
		t.Fatalf("return entry = %+v", give)
	}
	if all[5].ReceiptNo != 1 || all[5].LotSource != "transfer" {
		t.Fatalf("a paid top-up links its receipt: %+v", all[5])
	}

	count := func(q EventQuery) int {
		t.Helper()
		q.Now = later
		events, err := store.CreditEvents(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return len(events)
	}
	for filter, n := range map[string]int{
		EventFilterChecks: 2, EventFilterRefunds: 1, EventFilterStuck: 0, EventFilterAdded: 3, EventFilterStaff: 2, "": 6,
	} {
		if got := count(EventQuery{Filter: filter}); got != n {
			t.Errorf("filter %q = %d, want %d", filter, got, n)
		}
	}
	if got := count(EventQuery{MemberID: alice.ID}); got != 3 {
		t.Errorf("alice's log has %d entries, want 3", got)
	}
	if got := count(EventQuery{BeforeID: all[2].ID, Limit: 2}); got != 2 {
		t.Errorf("paging returns %d, want 2", got)
	}

	rows, total, err := store.MemberCredits(ctx, MemberQuery{Sort: MemberSortUsed, Now: later})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("member credits = %+v, %d, %v", rows, total, err)
	}
	byCode := map[string]MemberCredits{rows[0].Code: rows[0], rows[1].Code: rows[1]}
	a, b := byCode["ALICE234"], byCode["BOBB5678"]
	if a.Code != "ALICE234" || a.Received != 10 || a.Used != 3 || a.Balance != 0 || a.Revoked != 7 || a.Lost() != 7 || a.PaidSatang != 1990 || a.Refunded != 1 || a.LastUsedDay != "2026-12-08" {
		t.Fatalf("alice = %+v", a)
	}
	if b.Code != "BOBB5678" || b.Received != 6 || b.Used != 3 || b.Balance != 3 || b.Compensated != 3 {
		t.Fatalf("bob = %+v", b)
	}
	if a.Received != a.Used+a.Balance+a.Lost() || b.Received != b.Used+b.Balance+b.Lost() {
		t.Fatal("received must equal used + left + expired or revoked")
	}
	if rows, total, _ := store.MemberCredits(ctx, MemberQuery{Code: "BOBB", Now: later}); total != 1 || len(rows) != 1 || rows[0].ID != bob.ID {
		t.Fatalf("search by code = %+v, %d", rows, total)
	}
	if rows, _, _ := store.MemberCredits(ctx, MemberQuery{Sort: MemberSortBalance, Now: later}); rows[0].ID != bob.ID {
		t.Fatal("sorting by credits left puts bob first")
	}
	if expired, _ := store.MemberCreditsByID(ctx, bob.ID, later.AddDate(1, 0, 0)); expired.Balance != 0 || expired.Expired != 3 {
		t.Fatalf("after expiry = %+v", expired)
	}

	if err := store.PurgeMembers(ctx, later, "2026-01-01", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := count(EventQuery{}); got != 3 {
		t.Fatalf("purge should drop entries older than the cut-off, %d left", got)
	}
}

func TestMigrationLogsTopUpsMadeBeforeTheLog(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	member, _ := store.CreateMember(ctx, "a", "OLDM2345", now)
	if _, err := store.GrantCredits(ctx, NewLot{MemberID: member.ID, Credits: 100, Source: "stripe", AmountSatang: 9900, CreatedAt: now, ExpiresAt: now.AddDate(1, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx,
		`INSERT INTO credit_lots (member_id, credits, remaining, source, created_at, expires_at) VALUES (999, 5, 5, 'manual', ?, ?)`,
		now.Unix(), now.AddDate(1, 0, 0).Unix()); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{`DROP TABLE credit_events`, `DELETE FROM schema_migrations WHERE version = 9`} {
		if _, err := store.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	events, err := store.CreditEvents(ctx, EventQuery{})
	if err != nil || len(events) != 1 {
		t.Fatalf("only the live member's top-up is logged: %+v, %v", events, err)
	}
	if e := events[0]; e.Kind != EventAdd || e.Credits != 100 || e.LotSource != "stripe" || e.ReceiptNo != 1 || !e.CreatedAt.Equal(now) {
		t.Fatalf("backfilled entry = %+v", e)
	}
}

func TestAQuietRecheckLeavesNoTraceAndNoCharge(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	alice, _ := store.CreateMember(ctx, "a", "ALICE234", now)
	if _, err := store.GrantCredits(ctx, NewLot{MemberID: alice.ID, Credits: 10, Source: "manual", CreatedAt: now, ExpiresAt: now.AddDate(0, 6, 0)}); err != nil {
		t.Fatal(err)
	}
	pending := EncodeReasons(map[string]int{"provider_pending": 3})
	check := func(want, free, refund int, quiet bool) Reservation {
		t.Helper()
		res, err := store.ReserveCredits(ctx, alice.ID, want, free, now, "2026-12-08")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.ReleaseCredits(ctx, alice.ID, res, refund, pending, quiet, now, "2026-12-08"); err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := check(3, 0, 3, false)
	if e, err := store.CreditEvent(ctx, first.EventID); err != nil || e.Refunded != 3 {
		t.Fatalf("the first check stays in the log: %+v, %v", e, err)
	}
	for _, res := range []Reservation{check(3, 0, 3, true), check(0, 2, 0, true), check(2, 1, 2, true)} {
		if e, err := store.CreditEvent(ctx, res.EventID); err == nil {
			t.Fatalf("a quiet re-check stayed in the log: %+v", e)
		}
	}
	partly := check(3, 0, 2, true)
	if e, err := store.CreditEvent(ctx, partly.EventID); err != nil || e.Net() != -1 {
		t.Fatalf("a re-check that charged stays in the log: %+v, %v", e, err)
	}
	balance, err := store.CreditBalance(ctx, alice.ID, now)
	if err != nil || balance.Credits != 9 {
		t.Fatalf("balance = %+v, %v, want 9", balance, err)
	}
	if n, _ := store.CountStuckChecks(ctx, now.Add(time.Hour)); n != 0 {
		t.Fatalf("%d checks look stuck", n)
	}
}
