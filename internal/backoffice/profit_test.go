package backoffice

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestProfitCountsOnlyBoughtNumbers(t *testing.T) {
	quota := func(used int) *providerQuotaTile {
		return &providerQuotaTile{ProviderQuota: ProviderQuota{Used: used}, Known: true}
	}
	costs := func(number, other int) sitesettings.Values {
		return sitesettings.Values{NumberCost: number, FreeNumbers: 200, OtherCostsBaht: other}
	}
	for name, c := range map[string]struct {
		revenue     int64
		outstanding int
		quota       *providerQuotaTile
		settings    sitesettings.Values
		cost        int64
		profit      int64
		later       int64
	}{
		"free numbers cost nothing":        {89000, 500, quota(88), costs(8000, 0), 0, 89000, 89000 - 388*80},
		"bought numbers cost money":        {89000, 100, quota(260), costs(8000, 0), 60 * 80, 89000 - 4800, 89000 - 160*80},
		"free numbers cover the rest":      {89000, 100, quota(88), costs(8000, 0), 0, 89000, 89000},
		"other costs can make a loss":      {89000, 0, quota(88), costs(8000, 1000), 0, -11000, -11000},
		"fractions of a satang round once": {0, 0, quota(203), costs(7825, 0), 235, -235, -235},
		"no provider means no quota cost":  {89000, 100, nil, costs(8000, 10), 0, 88000, 88000},
		"no cost set":                      {89000, 500, quota(300), costs(0, 0), 0, 89000, 89000},
	} {
		got := newProfit(c.revenue, c.outstanding, c.quota, c.settings)
		if !got.Known || got.QuotaCost != c.cost || got.Profit != c.profit || got.Later != c.later {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if newProfit(89000, 0, &providerQuotaTile{}, costs(8000, 0)).Known {
		t.Error("the profit is unknown while the quota cannot be read")
	}
}

func TestStaffSeeProfitAndLoss(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	for name, role := range map[string]string{"owner": RoleOwner, "admin": RoleAdmin, "support": RoleSupport} {
		env.addUser(name, name+" password", role)
	}
	owner, admin, support := env.mustLogin("owner", "owner password"), env.mustLogin("admin", "admin password"), env.mustLogin("support", "support password")
	member, err := env.store.CreateMember(ctx, "key", "ABCD2345", env.now)
	if err != nil {
		t.Fatal(err)
	}
	env.store.GrantCredits(ctx, storage.NewLot{MemberID: member.ID, Credits: 500, Source: "manual", AmountSatang: 89000, CreatedAt: env.now, ExpiresAt: env.now.AddDate(1, 0, 0)})
	quota, failure := ProviderQuota{Total: 200, Used: 88, Remaining: 112}, error(nil)
	env.quota = func() (ProviderQuota, error) { return quota, failure }
	page := func(session *http.Cookie) string {
		t.Helper()
		return env.do(http.MethodGet, base+"/", nil, session).Body.String()
	}
	expect := func(html string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(html, want) {
				t.Fatalf("missing %q in:\n%s", want, html)
			}
		}
	}

	expect(page(owner), `data-profit="89000"`, "<span>กำไร</span> <strong>890 บาท</strong>", "ถูกหักจริง 88 เลข เป็นเลขฟรี 88 เลข และเลขที่ซื้อ 0 เลข</small>", "data-cost-missing", `href="`+base+`/settings#costs"`)
	if html := page(admin); !strings.Contains(html, "data-cost-missing") || strings.Contains(html, "#costs") {
		t.Fatal("an admin sees the note but has no settings page to open")
	}
	if strings.Contains(page(support), "data-profit") {
		t.Fatal("support staff should not see the profit")
	}

	values, _ := env.settings.Get(ctx)
	values.NumberCost, values.OtherCostsBaht = 8000, 1000
	if err := env.settings.Save(ctx, values); err != nil {
		t.Fatal(err)
	}
	env.now = env.now.Add(providerQuotaKept + time.Second)
	quota = ProviderQuota{Total: 5200, Used: 260, Remaining: 4940}
	html := page(owner)
	expect(html, `data-profit="-15800"`, "<span>ขาดทุน</span> <strong>158 บาท</strong>", "เลขที่ซื้อ 60 เลข เลขละ 0.80 บาท", "− 48 บาท", "− 1,000 บาท", `data-profit-later="-55800"`, "ถ้าใช้หมด จะขาดทุนประมาณ 558 บาท")
	if strings.Contains(html, "data-cost-missing") {
		t.Fatal("the note should go once the cost is set")
	}

	env.now = env.now.Add(providerQuotaKept + time.Second)
	failure = errors.New("down")
	html = page(owner)
	expect(html, `data-profit=""`, "จึงยังคิดกำไรไม่ได้")
	if strings.Contains(html, "data-profit-later") {
		t.Fatal("no forecast without the quota")
	}
}
