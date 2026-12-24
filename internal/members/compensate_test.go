package members

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestStaffReturnCreditsWithAReasonAndALogEntry(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member, _ := e.signIn(t)
	code := FormatCode(member.Code)

	for _, c := range []struct {
		credits      int
		reason, note string
		want         error
	}{
		{0, "system_error", "", ErrBadAmount},
		{maxCompensation + 1, "system_error", "", ErrBadAmount},
		{5, "because", "", ErrBadReason},
		{5, ReasonOther, "   ", ErrNoteRequired},
		{5, "goodwill", strings.Repeat("ก", MaxNoteLength+1), ErrNoteTooLong},
		{5, "system_error", "เลข EF123456789TH ค้าง", ErrNoteNumbers},
		{5, "system_error", "โทร 0812345678", ErrNoteNumbers},
	} {
		if _, err := e.svc.Compensate(ctx, code, c.credits, c.reason, c.note, 0, 0); !errors.Is(err, c.want) {
			t.Errorf("compensate(%d, %q, %q) = %v, want %v", c.credits, c.reason, c.note, err, c.want)
		}
	}
	if _, err := e.svc.Compensate(ctx, "NOPE-NOPE", 5, "goodwill", "", 0, 0); !errors.Is(err, ErrUnknownMember) {
		t.Fatalf("unknown member = %v", err)
	}

	if _, err := e.svc.Grant(ctx, code, 10, 0, 0); err != nil {
		t.Fatal(err)
	}
	granted, _, err := e.svc.Reserve(ctx, member.ID, 4, 0)
	if err != nil || granted != 4 {
		t.Fatalf("reserve = %d, %v", granted, err)
	}
	e.now = e.now.Add(storage.StuckCheckAfter + time.Minute)
	if n, _ := e.svc.CountStuckChecks(ctx); n != 1 {
		t.Fatalf("a check that never finished is stuck, got %d", n)
	}
	stuck, _ := e.svc.CreditEvents(ctx, storage.EventQuery{Filter: storage.EventFilterStuck})
	if len(stuck) != 1 || stuck[0].Charged() != 4 {
		t.Fatalf("stuck = %+v", stuck)
	}

	lot, err := e.svc.Compensate(ctx, code, 4, "system_error", "  server  restarted  on 2026-12-21 ", 0, stuck[0].ID)
	if err != nil {
		t.Fatalf("compensate: %v", err)
	}
	if lot.Source != SourceCompensation || lot.Credits != 4 || lot.AmountSatang != 0 || lot.ReceiptNo != 0 ||
		!lot.ExpiresAt.Equal(time.Date(2027, 12, 8, 3, 15, 0, 0, time.UTC).Add(time.Minute)) {
		t.Fatalf("lot = %+v", lot)
	}
	if _, err := e.svc.Compensate(ctx, code, 4, "system_error", "", 0, stuck[0].ID); !errors.Is(err, ErrCheckSettled) {
		t.Fatalf("the same stuck check cannot be paid back twice, got %v", err)
	}
	if n, _ := e.svc.CountStuckChecks(ctx); n != 0 {
		t.Fatalf("stuck checks left = %d", n)
	}
	log, _ := e.svc.CreditEvents(ctx, storage.EventQuery{MemberID: member.ID})
	if len(log) != 3 || log[0].Reason != "system_error" || log[0].Note != "server restarted on 2026-12-21" || log[0].RefID != stuck[0].ID {
		t.Fatalf("log = %+v", log)
	}

	page, err := e.svc.MemberPage(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	c := page.Credits
	if c.Received != 14 || c.Used != 4 || c.Balance != 10 || c.Compensated != 4 || c.PaidSatang != 0 || page.Balance.Credits != 10 || len(page.Lots) != 2 {
		t.Fatalf("member page = %+v", page)
	}
	if _, err := e.svc.MemberPage(ctx, "NOPE-NOPE"); !errors.Is(err, ErrUnknownMember) {
		t.Fatalf("unknown member page = %v", err)
	}
	rows, total, err := e.svc.MemberCredits(ctx, storage.MemberQuery{Code: strings.ToLower(code)})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].Balance != 10 {
		t.Fatalf("member list = %+v, %d, %v", rows, total, err)
	}

	if _, err := e.svc.Revoke(ctx, lot.ID, 0); err != nil {
		t.Fatal(err)
	}
	totals, _ := e.svc.Totals(ctx)
	if totals.Sold != 10 || totals.Outstanding != 6 || totals.RevenueSatang != 0 {
		t.Fatalf("returned credits count as given out but not as revenue: %+v", totals)
	}
}
