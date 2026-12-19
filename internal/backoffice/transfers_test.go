package backoffice

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestStaffReviewTransferReports(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("admin", "admin password", RoleAdmin)
	env.addUser("support", "support password", RoleSupport)
	session := env.mustLogin("admin", "admin password")
	support := env.mustLogin("support", "support password")
	values, _ := env.settings.Get(ctx)
	values.PromptPayAccount = "0812345678"
	env.settings.Save(ctx, values)
	member, _ := env.store.CreateMember(ctx, "google-key", "ABCD2345", env.now)

	page := env.do(http.MethodGet, base+"/credits", nil, session).Body.String()
	if !strings.Contains(page, `id="transfers"`) || !strings.Contains(page, "ไม่มีรายการรอตรวจ") {
		t.Fatal("the credits page should say nothing is waiting")
	}
	first, err := env.members.ReportTransfer(ctx, member, 100, env.now.Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	second, _ := env.members.ReportTransfer(ctx, member, 100, env.now.Add(-time.Hour))

	page = env.do(http.MethodGet, base+"/credits", nil, session).Body.String()
	for _, want := range []string{`data-transfer="` + itoa(first.ID) + `"`, `data-transfer="` + itoa(second.ID) + `"`, "ABCD-2345", "99 บาท",
		base + "/credits/transfers/approve", base + "/credits/transfers/reject", "พบยอด 99 บาท เข้าบัญชีจริงใช่ไหม ระบบจะเติม 100 เครดิตให้ ABCD-2345"} {
		if !strings.Contains(page, want) {
			t.Errorf("credits page should list waiting reports with %q", want)
		}
	}
	dash := env.do(http.MethodGet, base+"/", nil, session).Body.String()
	if !strings.Contains(dash, "data-transfer-tile") || !strings.Contains(dash, `data-badge="credits">2</span>`) {
		t.Errorf("the dashboard tile and the credits menu should count waiting reports")
	}
	if strings.Contains(env.do(http.MethodGet, base+"/", nil, support).Body.String(), "data-transfer-tile") {
		t.Errorf("support staff cannot open credits, so the dashboard should not link there")
	}
	if rec := env.do(http.MethodPost, base+"/credits/transfers/approve", url.Values{"transfer": {itoa(first.ID)}}, support); rec.Code != http.StatusForbidden {
		t.Fatalf("support approving = %d", rec.Code)
	}

	rec := env.do(http.MethodPost, base+"/credits/transfers/approve", url.Values{"transfer": {itoa(first.ID)}}, session)
	if !strings.HasSuffix(location(rec), "/credits?ok=transfer_approved") {
		t.Fatalf("approve = %q", location(rec))
	}
	if balance, _ := env.store.CreditBalance(ctx, member.ID, env.now); balance.Credits != 100 {
		t.Fatalf("balance after approval = %+v", balance)
	}
	rec = env.do(http.MethodPost, base+"/credits/transfers/approve", url.Values{"transfer": {itoa(first.ID)}}, session)
	if !strings.HasSuffix(location(rec), "err=transfer_resolved") {
		t.Fatalf("second approve = %q", location(rec))
	}
	rec = env.do(http.MethodPost, base+"/credits/transfers/reject", url.Values{"transfer": {itoa(second.ID)}}, session)
	if !strings.HasSuffix(location(rec), "ok=transfer_rejected") {
		t.Fatalf("reject = %q", location(rec))
	}
	rec = env.do(http.MethodPost, base+"/credits/transfers/reject", url.Values{"transfer": {"9999"}}, session)
	if !strings.HasSuffix(location(rec), "err=unknown_transfer") {
		t.Fatalf("unknown = %q", location(rec))
	}
	reports, _ := env.store.MemberTransfers(ctx, member.ID, 10)
	if len(reports) != 2 || reports[0].Status != storage.TransferRejected || reports[1].Status != storage.TransferApproved || reports[1].AdminName != "admin" {
		t.Fatalf("reports = %+v", reports)
	}
	page = env.do(http.MethodGet, base+"/credits?ok=transfer_approved", nil, session).Body.String()
	if !strings.Contains(page, "เติมเครดิตจากรายการแจ้งโอนแล้ว") || !strings.Contains(page, "ไม่มีรายการรอตรวจ") || !strings.Contains(page, "แจ้งโอน") {
		t.Errorf("after review the queue is empty and the lot shows its source")
	}
}
