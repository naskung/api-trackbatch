package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMembersAndSessions(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)

	member, err := store.CreateMember(ctx, "key-a", "AAAA1111", now)
	if err != nil || member.ID == 0 || member.Code != "AAAA1111" {
		t.Fatalf("create member = %+v, %v", member, err)
	}
	again, err := store.CreateMember(ctx, "key-a", "BBBB2222", now)
	if err != nil || again.ID != member.ID || again.Code != "AAAA1111" {
		t.Fatalf("second sign-in must return the same member, got %+v, %v", again, err)
	}
	if _, err := store.CreateMember(ctx, "key-b", "AAAA1111", now); !errors.Is(err, ErrDuplicateCode) {
		t.Fatalf("duplicate code should be reported, got %v", err)
	}
	if found, ok, _ := store.MemberByCode(ctx, "AAAA1111"); !ok || found.ID != member.ID {
		t.Fatalf("member by code = %+v, %v", found, ok)
	}

	if err := store.CreateSession(ctx, "hash-1", member.ID, SessionProfile{Name: "Shop Owner", PictureKey: "k1", PictureType: "image/png", Picture: []byte("png")}, now.Add(time.Hour)); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if found, ok, _ := store.SessionMember(ctx, "hash-1", now); !ok || found.ID != member.ID || found.Name != "Shop Owner" || found.PictureKey != "k1" {
		t.Fatalf("session member = %+v, %v", found, ok)
	}
	if p, ok, err := store.SessionPicture(ctx, "hash-1", now); err != nil || !ok || p.PictureType != "image/png" || string(p.Picture) != "png" {
		t.Fatalf("session picture = %+v, %v, %v", p, ok, err)
	}
	if _, ok, _ := store.SessionPicture(ctx, "hash-1", now.Add(2*time.Hour)); ok {
		t.Fatal("an expired session must not hand out a picture")
	}
	if found, _, _ := store.MemberByCode(ctx, "AAAA1111"); found.Name != "" || found.PictureKey != "" {
		t.Fatalf("the name and picture belong to the session only, staff lookups must not carry them: %+v", found)
	}
	if _, ok, _ := store.SessionMember(ctx, "hash-1", now.Add(2*time.Hour)); ok {
		t.Fatal("expired session must not sign in")
	}
	if err := store.PurgeMembers(ctx, now.Add(2*time.Hour), "2026-01-01", now.AddDate(-1, 0, 0)); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, ok, _ := store.SessionMember(ctx, "hash-1", now); ok {
		t.Fatal("purge should remove expired sessions")
	}
}

func TestCreditsAreSpentOldestExpiryFirstAndGivenBack(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	member, _ := store.CreateMember(ctx, "key", "CODE0001", now)

	late, err := store.GrantCredits(ctx, NewLot{MemberID: member.ID, Credits: 10, Source: "manual", AmountSatang: 9900,
		CreatedAt: now, ExpiresAt: now.AddDate(1, 0, 0)})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	early, err := store.GrantCredits(ctx, NewLot{MemberID: member.ID, Credits: 3, Source: "manual",
		CreatedAt: now, ExpiresAt: now.AddDate(0, 1, 0)})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	balance, _ := store.CreditBalance(ctx, member.ID, now)
	if balance.Credits != 13 || balance.ExpiringCredits != 3 || !balance.NextExpiry.Equal(early.ExpiresAt) {
		t.Fatalf("balance = %+v", balance)
	}

	res, err := store.ReserveCredits(ctx, member.ID, 5, 0, now, "2026-12-08")
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	takes := res.Takes
	if len(takes) != 2 || takes[0] != (CreditTake{LotID: early.ID, Amount: 3}) || takes[1] != (CreditTake{LotID: late.ID, Amount: 2}) || res.EventID == 0 {
		t.Fatalf("reservation = %+v", res)
	}
	if err := store.ReleaseCredits(ctx, member.ID, res, 3, "provider_rejected:2,timeout:1", false, now, "2026-12-08"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := store.ReleaseCredits(ctx, member.ID, res, 3, "", false, now, "2026-12-08"); !errors.Is(err, ErrCheckSettled) {
		t.Fatalf("a second release must not refund twice, got %v", err)
	}
	balance, _ = store.CreditBalance(ctx, member.ID, now)
	if balance.Credits != 11 || balance.ExpiringCredits != 1 {
		t.Fatalf("release should refill the later lot first, balance = %+v", balance)
	}
	usage, _ := store.MemberUsage(ctx, member.ID, "2026-12-01")
	if len(usage) != 1 || usage[0] != (DayUsage{Day: "2026-12-08", Used: 2}) {
		t.Fatalf("usage = %+v", usage)
	}

	res, _ = store.ReserveCredits(ctx, member.ID, 50, 0, now, "2026-12-08")
	if granted := res.Granted(); granted != 11 {
		t.Fatalf("reserve more than the balance granted %d, want 11", res.Granted())
	}
	afterExpiry := now.AddDate(2, 0, 0)
	if balance, _ := store.CreditBalance(ctx, member.ID, afterExpiry); balance.Credits != 0 {
		t.Fatalf("expired credits still counted: %+v", balance)
	}
}

func TestCreditsForSaleCountsGrantsAndPendingPayments(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	member, _ := store.CreateMember(ctx, "key", "CODE0001", now)
	lot := func(credits int) NewLot {
		return NewLot{MemberID: member.ID, Credits: credits, Source: "manual", CreatedAt: now, ExpiresAt: now.AddDate(1, 0, 0)}
	}

	if _, err := store.GrantCredits(ctx, lot(60)); err != nil {
		t.Fatalf("grant: %v", err)
	}
	payment := Payment{ID: "pay-1", MemberID: member.ID, Provider: "stripe", Credits: 30, AmountSatang: 2900, CreatedAt: now}
	if err := store.CreatePayment(ctx, payment); err != nil {
		t.Fatalf("create payment: %v", err)
	}
	if forSale, _ := store.CreditsForSale(ctx, 100, now); forSale != 10 {
		t.Fatalf("for sale = %d, want 10 (100 - 60 sold - 30 pending)", forSale)
	}
	if err := store.CreatePayment(ctx, Payment{ID: "pay-2", MemberID: member.ID, Provider: "stripe", Credits: 11, CreatedAt: now}); err != nil {
		t.Fatalf("a payment past the pool should go through, got %v", err)
	}
	if forSale, _ := store.CreditsForSale(ctx, 100, now); forSale != -1 {
		t.Fatalf("for sale = %d, want -1 (100 - 60 sold - 41 pending)", forSale)
	}
	if forSale, _ := store.CreditsForSale(ctx, 100, now.Add(PendingPaymentWindow+time.Minute)); forSale != 40 {
		t.Fatalf("abandoned payments should stop holding credits, for sale = %d", forSale)
	}

	granted, err := store.CompletePayment(ctx, "pay-1", now, now.AddDate(1, 0, 0))
	if err != nil || !granted {
		t.Fatalf("complete payment = %v, %v", granted, err)
	}
	granted, err = store.CompletePayment(ctx, "pay-1", now, now.AddDate(1, 0, 0))
	if err != nil || granted {
		t.Fatalf("completing twice must not grant twice: %v, %v", granted, err)
	}
	if balance, _ := store.CreditBalance(ctx, member.ID, now); balance.Credits != 90 {
		t.Fatalf("balance = %+v, want 90", balance)
	}
	paid, ok, _ := store.PaymentByID(ctx, "pay-1")
	if !ok || paid.Status != PaymentPaid {
		t.Fatalf("payment = %+v", paid)
	}

	lots, _ := store.MemberLots(ctx, member.ID, 10)
	if len(lots) != 2 || lots[0].PaymentID != "pay-1" || lots[0].MemberCode != "CODE0001" {
		t.Fatalf("lots = %+v", lots)
	}
	if _, err := store.RevokeLot(ctx, lots[1].ID, 0, now); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	totals, _ := store.CreditTotals(ctx, now, "2026-12-01", "2027-01-01")
	if totals.Sold != 30 || totals.Outstanding != 30 || totals.RevenueSatang != 2900 {
		t.Fatalf("totals = %+v", totals)
	}
	if _, err := store.GrantCredits(ctx, lot(200)); err != nil {
		t.Fatalf("a grant past the pool should go through, got %v", err)
	}
	if forSale, _ := store.CreditsForSale(ctx, 100, now); forSale != -141 {
		t.Fatalf("for sale = %d, want -141 (100 - 230 sold - 11 pending)", forSale)
	}
}

func TestDeletingAMemberKeepsSalesButDropsEverythingPersonal(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	member, _ := store.CreateMember(ctx, "key", "CODE0001", now)
	store.CreateSession(ctx, "hash", member.ID, SessionProfile{}, now.Add(time.Hour))
	store.GrantCredits(ctx, NewLot{MemberID: member.ID, Credits: 5, Source: "manual", AmountSatang: 500, CreatedAt: now, ExpiresAt: now.AddDate(1, 0, 0)})
	store.ReserveCredits(ctx, member.ID, 2, 1, now, "2026-12-08")
	store.CreatePayment(ctx, Payment{ID: "pay", MemberID: member.ID, Provider: "stripe", Credits: 10, CreatedAt: now})
	store.RememberPaidNumbers(ctx, member.ID, []string{"h1"}, now, now.Add(time.Hour))

	if err := store.DeleteMember(ctx, member.ID, now); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, _ := store.MemberByGoogleKey(ctx, "key"); ok {
		t.Fatal("member row should be gone")
	}
	if _, ok, _ := store.SessionMember(ctx, "hash", now); ok {
		t.Fatal("sessions should be gone")
	}
	if usage, _ := store.MemberUsage(ctx, member.ID, "2026-01-01"); len(usage) != 0 {
		t.Fatalf("usage should be gone: %+v", usage)
	}
	if events, _ := store.CreditEvents(ctx, EventQuery{MemberID: member.ID}); len(events) != 0 {
		t.Fatalf("the credit log should be gone: %+v", events)
	}
	if paid, _ := store.PaidNumbers(ctx, member.ID, []string{"h1"}, now); len(paid) != 0 {
		t.Fatalf("paid numbers should be gone: %+v", paid)
	}
	if p, _, _ := store.PaymentByID(ctx, "pay"); p.Status != PaymentExpired {
		t.Fatalf("pending payment should end, got %q", p.Status)
	}
	if granted, err := store.CompletePayment(ctx, "pay", now, now.AddDate(1, 0, 0)); err != nil || granted {
		t.Fatalf("a late payment for a deleted member must not create credits: %v, %v", granted, err)
	}
	totals, _ := store.CreditTotals(ctx, now, "2026-12-01", "2027-01-01")
	if totals.Sold != 5 || totals.Outstanding != 0 || totals.RevenueSatang != 500 {
		t.Fatalf("sales should stay for accounting, totals = %+v", totals)
	}
}

func TestPaidNumbersLastUntilTheirWindowEnds(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	window := 30 * 24 * time.Hour

	if err := store.RememberPaidNumbers(ctx, 1, []string{"a", "b"}, now, now.Add(window)); err != nil {
		t.Fatalf("remember: %v", err)
	}
	paid, err := store.PaidNumbers(ctx, 1, []string{"a", "b", "c"}, now.Add(time.Hour))
	if err != nil || !paid["a"] || !paid["b"] || paid["c"] {
		t.Fatalf("paid = %+v, %v", paid, err)
	}
	if other, _ := store.PaidNumbers(ctx, 2, []string{"a"}, now); len(other) != 0 {
		t.Fatalf("another member must not share paid numbers: %+v", other)
	}
	if n, err := store.CountPaidNumbers(ctx, 1, now.Add(time.Hour)); err != nil || n != 2 {
		t.Fatalf("count = %d, %v, want 2", n, err)
	}
	if n, _ := store.CountPaidNumbers(ctx, 2, now); n != 0 {
		t.Fatalf("another member counts %d paid numbers, want 0", n)
	}
	if n, _ := store.CountPaidNumbers(ctx, 1, now.Add(window)); n != 0 {
		t.Fatalf("count at the end of the window = %d, want 0", n)
	}

	later := now.Add(10 * 24 * time.Hour)
	store.RememberPaidNumbers(ctx, 1, []string{"a"}, later, later.Add(window))
	if paid, _ := store.PaidNumbers(ctx, 1, []string{"a"}, now.Add(window)); paid["a"] {
		t.Fatal("paying again inside the window must not stretch it")
	}

	store.RememberPaidNumbers(ctx, 1, []string{"a"}, now.Add(window), now.Add(2*window))
	if paid, _ := store.PaidNumbers(ctx, 1, []string{"a"}, now.Add(window+time.Hour)); !paid["a"] {
		t.Fatal("paying after the window ends must start a new one")
	}

	if err := store.PurgeMembers(ctx, now.Add(window), "2026-01-01", now.AddDate(-1, 0, 0)); err != nil {
		t.Fatalf("purge: %v", err)
	}
	var left int
	store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM member_paid_numbers`).Scan(&left)
	if left != 1 {
		t.Fatalf("purge should drop ended windows only, %d rows left", left)
	}
}
