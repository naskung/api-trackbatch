package storage

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestTransferReportsWaitForStaffAndCreditOnce(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	member, _ := store.CreateMember(ctx, "key", "CODE0001", now)
	other, _ := store.CreateMember(ctx, "key-2", "CODE0002", now)
	admin, err := store.CreateAdmin(ctx, "staff", "hash", "admin", now)
	if err != nil {
		t.Fatal(err)
	}

	report := func(m Member, credits int, at time.Time) (Transfer, error) {
		return store.CreateTransfer(ctx, NewTransfer{MemberID: m.ID, Credits: credits, AmountSatang: int64(credits) * 100,
			TransferredAt: at.Add(-time.Hour), CreatedAt: at}, 3)
	}
	first, err := report(member, 100, now)
	if err != nil || first.Status != TransferPending || first.MemberCode != "CODE0001" || first.Credits != 100 || first.AmountSatang != 10000 {
		t.Fatalf("first report = %+v, %v", first, err)
	}
	if !first.TransferredAt.Equal(now.Add(-time.Hour)) || first.LotID != 0 || !first.ResolvedAt.IsZero() {
		t.Fatalf("first report times = %+v", first)
	}
	second, _ := report(member, 50, now.Add(time.Minute))
	third, _ := report(member, 20, now.Add(2*time.Minute))
	if _, err := report(member, 10, now.Add(3*time.Minute)); !errors.Is(err, ErrTooManyTransfers) {
		t.Fatalf("a fourth waiting report should be refused, got %v", err)
	}
	if _, err := report(other, 10, now.Add(4*time.Minute)); err != nil {
		t.Fatalf("the limit is per member: %v", err)
	}
	if n, _ := store.CountPendingTransfers(ctx, member.ID); n != 3 {
		t.Fatalf("member pending = %d", n)
	}
	if n, _ := store.CountPendingTransfers(ctx, 0); n != 4 {
		t.Fatalf("all pending = %d", n)
	}
	mine, _ := store.MemberTransfers(ctx, member.ID, 10)
	if len(mine) != 3 || mine[0].ID != third.ID || mine[2].ID != first.ID {
		t.Fatalf("member transfers should be newest first: %+v", mine)
	}
	queue, _ := store.PendingTransfers(ctx, 10)
	if len(queue) != 4 || queue[0].ID != first.ID {
		t.Fatalf("the staff queue should be oldest first: %+v", queue)
	}

	approved, err := store.ApproveTransfer(ctx, first.ID, NewLot{Source: "transfer", AdminID: admin.ID, CreatedAt: now.Add(time.Hour),
		ExpiresAt: now.AddDate(1, 0, 0)}, 120)
	if err != nil || approved.Status != TransferApproved || approved.LotID == 0 || approved.AdminName != "staff" || approved.ResolvedAt.IsZero() {
		t.Fatalf("approve = %+v, %v", approved, err)
	}
	lots, _ := store.MemberLots(ctx, member.ID, 10)
	if len(lots) != 1 || lots[0].ID != approved.LotID || lots[0].Credits != 100 || lots[0].AmountSatang != 10000 || lots[0].Source != "transfer" {
		t.Fatalf("approval should add one lot from the report: %+v", lots)
	}
	if _, err := store.ApproveTransfer(ctx, first.ID, NewLot{Source: "transfer", CreatedAt: now, ExpiresAt: now.AddDate(1, 0, 0)}, 1000); !errors.Is(err, ErrTransferResolved) {
		t.Fatalf("approving twice must not credit twice, got %v", err)
	}
	if _, err := store.ApproveTransfer(ctx, second.ID, NewLot{Source: "transfer", CreatedAt: now, ExpiresAt: now.AddDate(1, 0, 0)}, 120); !errors.Is(err, ErrPoolExhausted) {
		t.Fatalf("approval past the pool should fail, got %v", err)
	}
	if still, _ := store.Transfer(ctx, second.ID); still.Status != TransferPending {
		t.Fatalf("a refused approval leaves the report waiting: %+v", still)
	}
	if balance, _ := store.CreditBalance(ctx, member.ID, now); balance.Credits != 100 {
		t.Fatalf("balance = %+v", balance)
	}

	rejected, err := store.RejectTransfer(ctx, second.ID, admin.ID, now.Add(2*time.Hour))
	if err != nil || rejected.Status != TransferRejected || rejected.LotID != 0 {
		t.Fatalf("reject = %+v, %v", rejected, err)
	}
	if _, err := store.RejectTransfer(ctx, first.ID, admin.ID, now); !errors.Is(err, ErrTransferResolved) {
		t.Fatalf("rejecting an approved report should fail, got %v", err)
	}
	if _, err := store.RejectTransfer(ctx, 9999, admin.ID, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown report = %v", err)
	}
	if _, err := store.ApproveTransfer(ctx, 9999, NewLot{CreatedAt: now, ExpiresAt: now}, 1000); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown report = %v", err)
	}

	if err := store.PurgeTransfers(ctx, now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	mine, _ = store.MemberTransfers(ctx, member.ID, 10)
	if len(mine) != 1 || mine[0].ID != third.ID {
		t.Fatalf("purge should drop only handled reports: %+v", mine)
	}

	if err := store.DeleteMember(ctx, member.ID, now); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.CountPendingTransfers(ctx, 0); n != 1 {
		t.Fatalf("deleting a member should drop their reports, %d left", n)
	}
}
