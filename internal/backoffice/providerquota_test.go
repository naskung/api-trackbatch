package backoffice

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestStaffSeeTheRealProviderQuota(t *testing.T) {
	env := newOffice(t)
	env.addUser("owner", "owner password", RoleOwner)
	env.addUser("support", "support password", RoleSupport)
	owner := env.mustLogin("owner", "owner password")
	support := env.mustLogin("support", "support password")
	member, err := env.store.CreateMember(context.Background(), "key", "ABCD2345", env.now)
	if err != nil {
		t.Fatal(err)
	}
	env.store.GrantCredits(context.Background(), storage.NewLot{MemberID: member.ID, Credits: 120, Source: "manual", CreatedAt: env.now, ExpiresAt: env.now.AddDate(1, 0, 0)})

	calls := 0
	quota, failure := ProviderQuota{Total: 200, Used: 88, Remaining: 112}, error(nil)
	env.quota = func() (ProviderQuota, error) {
		calls++
		return quota, failure
	}
	expect := func(path string, wants ...string) {
		t.Helper()
		page := env.do(http.MethodGet, base+path, nil, owner).Body.String()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Fatalf("%s is missing %q in:\n%s", path, want, page)
			}
		}
	}

	for _, path := range []string{"/", "/credits"} {
		expect(path, `data-provider-quota="112"`, "โควตา 17TRACK คงเหลือ", "ถูกหักจริงแล้ว 88 จาก 200 เลข รวมที่เว็บออกเอง", "น้อยกว่าเครดิตของลูกค้าอยู่ 8 เลข ควรซื้อเพิ่ม",
			`href="https://admin.17track.net/api/dashboard" target="_blank" rel="noopener noreferrer" data-buy-quota>ซื้อโควตาเพิ่ม`)
	}
	if calls != 1 {
		t.Fatalf("the balance should be kept for a minute, asked %d times", calls)
	}
	if strings.Contains(env.do(http.MethodGet, base+"/", nil, support).Body.String(), "data-provider-quota") {
		t.Fatal("support staff should not see the provider balance")
	}

	env.now = env.now.Add(providerQuotaKept)
	quota = ProviderQuota{Total: 5200, Used: 93, Remaining: 5107}
	expect("/", `data-provider-quota="5107"`, "ถูกหักจริงแล้ว 93 จาก 5,200 เลข")
	if page := env.do(http.MethodGet, base+"/", nil, owner).Body.String(); strings.Contains(page, "น้อยกว่าเครดิตของลูกค้า") {
		t.Fatal("no warning is needed when the balance covers every credit")
	}

	env.now = env.now.Add(providerQuotaKept + time.Second)
	failure = errors.New("down")
	expect("/", `data-provider-quota=""`, "อ่านยอดจาก 17TRACK ไม่ได้ตอนนี้")

	env.office.options.ProviderQuota = nil
	if strings.Contains(env.do(http.MethodGet, base+"/", nil, owner).Body.String(), "data-provider-quota") {
		t.Fatal("without 17TRACK there is no balance to show")
	}
}
