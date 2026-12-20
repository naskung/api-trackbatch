package storage

import (
	"context"
	"testing"
	"time"
)

func TestPaidLotsGetReceiptNumbersInOrder(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	alice, _ := store.CreateMember(ctx, "a", "AAAA2222", now)
	bob, _ := store.CreateMember(ctx, "b", "BBBB3333", now)
	grant := func(member Member, credits int, satang int64, at time.Time) CreditLot {
		t.Helper()
		lot, err := store.GrantCredits(ctx, NewLot{MemberID: member.ID, Credits: credits, Source: "manual", AmountSatang: satang, CreatedAt: at, ExpiresAt: at.AddDate(1, 0, 0)})
		if err != nil {
			t.Fatal(err)
		}
		return lot
	}

	first := grant(alice, 100, 19900, now)
	free := grant(alice, 5, 0, now.Add(time.Hour))
	second := grant(bob, 500, 89000, now.Add(2*time.Hour))
	if first.ReceiptNo != 1 || free.ReceiptNo != 0 || second.ReceiptNo != 2 {
		t.Fatalf("receipts = %d, %d, %d; want 1, none, 2", first.ReceiptNo, free.ReceiptNo, second.ReceiptNo)
	}

	report, err := store.CreateTransfer(ctx, NewTransfer{MemberID: alice.ID, Credits: 100, AmountSatang: 19900, TransferredAt: now.Add(170 * time.Minute), CreatedAt: now.Add(175 * time.Minute)}, 3)
	if err != nil {
		t.Fatal(err)
	}
	approved, err := store.ApproveTransfer(ctx, report.ID, NewLot{Source: "transfer", CreatedAt: now.Add(3 * time.Hour), ExpiresAt: now.AddDate(1, 0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	transferLot, _ := store.Lot(ctx, approved.LotID)
	if transferLot.ReceiptNo != 3 {
		t.Fatalf("an approved transfer gets the next receipt: %+v", transferLot)
	}
	if at, ok, err := store.LotTransferTime(ctx, transferLot.ID); err != nil || !ok || !at.Equal(now.Add(170*time.Minute)) {
		t.Fatalf("transfer time = %s %v %v", at, ok, err)
	}
	if _, ok, _ := store.LotTransferTime(ctx, first.ID); ok {
		t.Fatal("a manual top-up has no transfer time")
	}

	if err := store.CreatePayment(ctx, Payment{ID: "pay-1", MemberID: bob.ID, Provider: "stripe", Credits: 100, AmountSatang: 19900, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if granted, err := store.CompletePayment(ctx, "pay-1", now.Add(4*time.Hour), now.AddDate(1, 0, 0)); err != nil || !granted {
		t.Fatalf("complete payment = %v, %v", granted, err)
	}
	next := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	late := grant(bob, 100, 19900, next.Add(time.Hour))
	if late.ReceiptNo != 5 {
		t.Fatalf("the paid Stripe lot takes 4, so the next is 5, got %d", late.ReceiptNo)
	}

	december, err := store.Sales(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), next, "")
	if err != nil {
		t.Fatal(err)
	}
	var numbers []int64
	for _, lot := range december {
		numbers = append(numbers, lot.ReceiptNo)
	}
	if len(numbers) != 4 || numbers[0] != 4 || numbers[3] != 1 || december[0].PaymentID != "pay-1" || december[0].MemberCode != "BBBB3333" {
		t.Fatalf("December sales should be receipts 4 to 1 without the free grant: %v %+v", numbers, december[0])
	}
	if mine, _ := store.Sales(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), next, "BBBB3333"); len(mine) != 2 || mine[0].ReceiptNo != 4 || mine[1].ReceiptNo != 2 {
		t.Fatalf("filtering by member code = %+v", mine)
	}

	if err := store.DeleteMember(ctx, alice.ID, now.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if kept, _ := store.Lot(ctx, first.ID); kept.ReceiptNo != 1 || kept.AmountSatang != 19900 || kept.MemberCode != "" {
		t.Fatalf("receipts stay after the member leaves, without the code: %+v", kept)
	}

	if _, err := store.db.ExecContext(ctx, `UPDATE credit_lots SET receipt_no = NULL`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, migrations[7].statements[1]); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	for id, want := range map[int64]int64{first.ID: 1, free.ID: 0, second.ID: 2, transferLot.ID: 3, late.ID: 5} {
		if lot, _ := store.Lot(ctx, id); lot.ReceiptNo != want {
			t.Errorf("backfilled lot %d = receipt %d, want %d", id, lot.ReceiptNo, want)
		}
	}
}
