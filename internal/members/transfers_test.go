package members

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/sitesettings"
)

func TestTransferReportsAreCheckedThenCreditedByStaff(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member, _ := e.signIn(t)

	if _, err := e.svc.ReportTransfer(ctx, member, 100, e.now); !errors.Is(err, ErrTransferOff) {
		t.Fatalf("without a receiving account reports are off, got %v", err)
	}
	values, _ := e.settings.Get(ctx)
	values.PromptPayAccount = "0812345678"
	values.CreditPool = 550
	e.settings.Save(ctx, values)

	summary, err := e.svc.Summary(ctx, member.ID)
	if err != nil || !summary.TransferOpen || summary.PendingTransfers != 0 || summary.Balance.Credits != 0 {
		t.Fatalf("summary = %+v, %v", summary, err)
	}
	if _, err := e.svc.ReportTransfer(ctx, member, 42, e.now); !errors.Is(err, ErrUnknownPackage) {
		t.Fatalf("credits below the custom minimum must be refused, got %v", err)
	}
	for _, at := range []time.Time{e.now.Add(11 * time.Minute), e.now.Add(-TransferWindow - time.Minute)} {
		if _, err := e.svc.ReportTransfer(ctx, member, 100, at); !errors.Is(err, ErrTransferTime) {
			t.Fatalf("transfer at %s should be refused, got %v", at, err)
		}
	}
	report, err := e.svc.ReportTransfer(ctx, member, 100, e.now.Add(-time.Hour))
	if err != nil || report.AmountSatang != 9900 || report.Credits != 100 || report.Status != "pending" {
		t.Fatalf("report = %+v, %v", report, err)
	}
	big, err := e.svc.ReportTransfer(ctx, member, 500, e.now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("a transfer a few minutes ahead of the server clock is allowed: %v", err)
	}
	e.svc.ReportTransfer(ctx, member, 100, e.now)
	if _, err := e.svc.ReportTransfer(ctx, member, 100, e.now); !errors.Is(err, ErrTooManyTransfers) {
		t.Fatalf("only %d reports may wait, got %v", MaxPendingTransfers, err)
	}
	if n, _ := e.svc.CountPendingTransfers(ctx); n != 3 {
		t.Fatalf("pending = %d", n)
	}

	approved, err := e.svc.ApproveTransfer(ctx, report.ID, 0)
	if err != nil || approved.Status != "approved" {
		t.Fatalf("approve = %+v, %v", approved, err)
	}
	overview, _ := e.svc.Overview(ctx, &member)
	if overview.Balance.Credits != 100 || len(overview.Lots) != 1 || overview.Lots[0].Source != SourceTransfer ||
		!overview.Lots[0].ExpiresAt.Equal(e.now.AddDate(1, 0, 0)) || len(overview.Transfers) != 3 || !overview.TransferOpen {
		t.Fatalf("overview after approval = %+v", overview)
	}
	if _, err := e.svc.ApproveTransfer(ctx, report.ID, 0); !errors.Is(err, ErrTransferResolved) {
		t.Fatalf("second approval = %v", err)
	}
	if _, err := e.svc.ApproveTransfer(ctx, big.ID, 0); err != nil {
		t.Fatalf("approval past the pool should go through, got %v", err)
	}
	extra, err := e.svc.ReportTransfer(ctx, member, 500, e.now)
	if err != nil {
		t.Fatalf("reports past the pool should go through, got %v", err)
	}
	if _, err := e.svc.RejectTransfer(ctx, extra.ID, 0); err != nil {
		t.Fatal(err)
	}
	if totals, _ := e.svc.Totals(ctx); totals.Sold != 600 || totals.ForSale != -50 || totals.Shortfall() != 50 {
		t.Fatalf("totals past the pool = %+v", totals)
	}
	if _, err := e.svc.RejectTransfer(ctx, 9999, 0); !errors.Is(err, ErrUnknownTransfer) {
		t.Fatalf("unknown report = %v", err)
	}
	summary, _ = e.svc.Summary(ctx, member.ID)
	if summary.PendingTransfers != 1 || summary.Balance.Credits != 600 {
		t.Fatalf("summary after review = %+v", summary)
	}

	e.now = e.now.Add(transferRetention + 24*time.Hour)
	if err := e.svc.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if left, _ := e.svc.MemberTransfers(ctx, member.ID, 10); len(left) != 1 || left[0].Status != "pending" {
		t.Fatalf("purge should keep only the waiting report: %+v", left)
	}
}

func TestCustomAmountsArePricedByTheServer(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member, _ := e.signIn(t)
	values, _ := e.settings.Get(ctx)
	values.PromptPayAccount = "0812345678"
	values.CreditPool = 300
	e.settings.Save(ctx, values)

	overview, err := e.svc.Overview(ctx, &member)
	if err != nil || overview.Custom == nil || overview.Custom.Min != 50 || overview.Custom.Max != sitesettings.MaxCustomCredits {
		t.Fatalf("custom offer = %+v, %v", overview.Custom, err)
	}
	report, err := e.svc.ReportTransfer(ctx, member, 123, e.now)
	if err != nil || report.Credits != 123 || report.AmountSatang != 12200 {
		t.Fatalf("123 credits at the 100-credit rate should cost 122 baht: %+v, %v", report, err)
	}
	if past, err := e.svc.ReportTransfer(ctx, member, 301, e.now); err != nil || past.AmountSatang != 29800 {
		t.Fatalf("custom amounts may pass the pool: %+v, %v", past, err)
	}
	if _, err := e.svc.StartCheckout(ctx, member, 77, "x", "th"); err != nil {
		t.Fatalf("checkout should take a custom amount: %v", err)
	}
	if payment, _, _ := e.store.LatestPayment(ctx, member.ID); payment.Credits != 77 || payment.AmountSatang != 7700 {
		t.Fatalf("custom checkout = %+v", payment)
	}

	values.CustomMinCredits = 0
	e.settings.Save(ctx, values)
	if overview, _ := e.svc.Overview(ctx, &member); overview.Custom != nil {
		t.Fatalf("a switched-off custom pack must not be offered: %+v", overview.Custom)
	}
	if _, err := e.svc.ReportTransfer(ctx, member, 123, e.now); !errors.Is(err, ErrUnknownPackage) {
		t.Fatalf("a switched-off custom pack must refuse custom amounts, got %v", err)
	}

	values.CustomMinCredits = 50
	values.CreditPool = 40
	e.settings.Save(ctx, values)
	if overview, _ := e.svc.Overview(ctx, &member); overview.Custom == nil || overview.Custom.Max != sitesettings.MaxCustomCredits {
		t.Fatalf("a pool below the minimum still offers the custom pack: %+v", overview.Custom)
	}
}
