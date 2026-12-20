package backoffice

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestPurchasesListPaidTopUpsWithPrintableReceipts(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("owner", "owner password", RoleOwner)
	owner := env.mustLogin("owner", "owner password")
	alice, _ := env.store.CreateMember(ctx, "a", "ABCD2345", env.now)
	bob, _ := env.store.CreateMember(ctx, "b", "WXYZ6789", env.now)
	grant := func(member storage.Member, credits int, satang int64, at time.Time) storage.CreditLot {
		t.Helper()
		lot, err := env.store.GrantCredits(ctx, storage.NewLot{MemberID: member.ID, Credits: credits, Source: "manual", AmountSatang: satang, CreatedAt: at, ExpiresAt: at.AddDate(0, 6, 0)})
		if err != nil {
			t.Fatal(err)
		}
		return lot
	}
	expect := func(page string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Fatalf("missing %q in:\n%s", want, page)
			}
		}
	}

	november := grant(alice, 100, 19900, time.Date(2026, 11, 20, 5, 0, 0, 0, time.UTC))
	free := grant(alice, 5, 0, env.now.Add(-time.Hour))
	cash := grant(bob, 500, 89050, env.now.Add(-2*time.Hour))
	report, err := env.store.CreateTransfer(ctx, storage.NewTransfer{MemberID: alice.ID, Credits: 100, AmountSatang: 19900,
		TransferredAt: env.now.Add(-50 * time.Minute), CreatedAt: env.now.Add(-45 * time.Minute)}, 3)
	if err != nil {
		t.Fatal(err)
	}
	approved, err := env.store.ApproveTransfer(ctx, report.ID, storage.NewLot{Source: "transfer", CreatedAt: env.now.Add(-30 * time.Minute), ExpiresAt: env.now.AddDate(0, 6, 0)})
	if err != nil {
		t.Fatal(err)
	}

	page := env.do(http.MethodGet, base+"/sales", nil, owner).Body.String()
	expect(page,
		`href="`+base+`/sales" aria-current="page"`, `name="month" value="2026-12"`,
		`data-sale="3"`, `data-sale="2"`, "RC-000003", "RC-000002", `href="`+base+`/sales/`+itoa(approved.LotID)+`"`,
		"1 ธ.ค. 2569 – 31 ธ.ค. 2569", "2 รายการ · รวม 1,089.50 บาท", "890.50 บาท",
		`href="`+base+`/sales?month=2026-11" data-sales-prev`,
	)
	if n := strings.Count(page, "data-sale="); n != 2 || strings.Contains(page, "RC-000001") || strings.Contains(page, "data-sales-next") {
		t.Fatalf("December lists only its two paid top-ups and no next month (%d rows)", n)
	}
	if strings.Contains(page, ` style="`) {
		t.Fatal("the back office CSP forbids inline styles")
	}

	previous := env.do(http.MethodGet, base+"/sales?month=2026-11", nil, owner).Body.String()
	expect(previous, `data-sale="1"`, "RC-000001", "1 รายการ · รวม 199 บาท", `href="`+base+`/sales?month=2026-12" data-sales-next`)
	if future := env.do(http.MethodGet, base+"/sales?month=2027-05", nil, owner).Body.String(); !strings.Contains(future, `value="2026-12"`) {
		t.Fatal("a month in the future falls back to this month")
	}
	filtered := env.do(http.MethodGet, base+"/sales?code=wxyz-6789", nil, owner).Body.String()
	expect(filtered, `name="code" value="WXYZ-6789"`, "RC-000002", `href="`+base+`/sales?code=WXYZ-6789&amp;month=2026-11"`)
	if strings.Count(filtered, "data-sale=") != 1 {
		t.Fatal("the member code filter keeps only that member's top-ups")
	}

	receipt := env.do(http.MethodGet, base+"/sales/"+itoa(approved.LotID), nil, owner)
	if receipt.Code != http.StatusOK {
		t.Fatalf("receipt = %d", receipt.Code)
	}
	body := receipt.Body.String()
	expect(body,
		"<title>RC-000003 — ", `href="`+base+`/sales" aria-current="page"`, `data-receipt="RC-000003"`, "<h1>ใบเสร็จรับเงิน</h1>",
		`data-receipt-no>RC-000003<`, "8 ธ.ค. 2569 09:30", `data-receipt-seller>เช็กยกบิล<`, "โทร 090-9966818",
		"รหัสสมาชิก ABCD-2345", "เครดิตเช็กสถานะพัสดุ", "ใช้ได้ถึง 8 มิ.ย. 2570", "100 เครดิต", `data-receipt-total>199.00<`,
		"โอนเงินเข้าบัญชี · โอนเมื่อ 8 ธ.ค. 2569 09:10", `data-print hidden`, `href="`+base+`/sales?month=2026-12"`,
	)
	if strings.Contains(body, "เลขประจำตัวผู้เสียภาษี") || strings.Contains(body, ` style="`) {
		t.Fatal("no tax ID line until one is set, and no inline styles")
	}

	values, _ := env.settings.Get(ctx)
	values.ReceiptName = "ร้านทดสอบ"
	values.ReceiptAddress = "1 ถนนทดสอบ\nกรุงเทพ 10100"
	values.ReceiptTaxID = "0105500000000"
	if err := env.settings.Save(ctx, values); err != nil {
		t.Fatal(err)
	}
	if err := env.store.DeleteMember(ctx, bob.ID, env.now); err != nil {
		t.Fatal(err)
	}
	other := env.do(http.MethodGet, base+"/sales/"+itoa(cash.ID), nil, owner).Body.String()
	expect(other,
		`data-receipt-seller>ร้านทดสอบ<`, "<p class=\"receipt-address\">1 ถนนทดสอบ\nกรุงเทพ 10100</p>", "เลขประจำตัวผู้เสียภาษี 0105500000000",
		`data-receipt-no>RC-000002<`, "500 เครดิต", `data-receipt-total>890.50<`, "ชำระกับทีมงาน", "บัญชีถูกลบแล้ว",
	)
	if strings.Contains(other, "โอนเมื่อ") {
		t.Fatal("only bank transfers show a transfer time")
	}
	if previous := env.do(http.MethodGet, base+"/sales/"+itoa(november.ID), nil, owner).Body.String(); !strings.Contains(previous, `href="`+base+`/sales?month=2026-11"`) {
		t.Fatal("the back link returns to the receipt's month")
	}

	for _, path := range []string{"/sales/" + itoa(free.ID), "/sales/9999", "/sales/abc"} {
		if rec := env.do(http.MethodGet, base+path, nil, owner); rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404: free credits and unknown lots have no receipt", path, rec.Code)
		}
	}
}
