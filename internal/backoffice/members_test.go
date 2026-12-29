package backoffice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

func TestOnlyOwnersDeleteAMemberAfterTypingTheCode(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("owner", "owner password", RoleOwner)
	env.addUser("admin", "admin password", RoleAdmin)
	owner, admin := env.mustLogin("owner", "owner password"), env.mustLogin("admin", "admin password")
	alice, _ := env.store.CreateMember(ctx, "a", "ALICE234", env.now)
	env.store.CreateMember(ctx, "b", "BOBB5678", env.now)
	if _, err := env.store.GrantCredits(ctx, storage.NewLot{MemberID: alice.ID, Credits: 40, Source: "transfer", AmountSatang: 9900, CreatedAt: env.now, ExpiresAt: env.now.AddDate(1, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	exists := func(code string) bool {
		_, ok, err := env.store.MemberByCode(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}

	if page := env.do(http.MethodGet, base+"/members/ALICE234", nil, owner).Body.String(); !strings.Contains(page, "data-delete-member") || !strings.Contains(page, "เครดิตที่เหลือ 40 เครดิต") {
		t.Fatal("owners should see the delete form with the credits that would be lost")
	}
	if page := env.do(http.MethodGet, base+"/members/ALICE234", nil, admin).Body.String(); strings.Contains(page, "data-delete-member") {
		t.Fatal("admins should not see the delete form")
	}
	if rec := env.do(http.MethodPost, base+"/members/ALICE234/delete", url.Values{"confirm": {"ALICE234"}}, admin); rec.Code != http.StatusForbidden || !exists("ALICE234") {
		t.Fatalf("admin delete = %d", rec.Code)
	}
	for _, typed := range []string{"", "BOBB5678", "ALICE23"} {
		rec := env.do(http.MethodPost, base+"/members/ALICE234/delete", url.Values{"confirm": {typed}}, owner)
		if !strings.Contains(location(rec), "err=confirm_code") || !exists("ALICE234") {
			t.Fatalf("typing %q = %q", typed, location(rec))
		}
	}
	rec := env.do(http.MethodPost, base+"/members/ALICE234/delete", url.Values{"confirm": {" alice-234 "}}, owner)
	if !strings.Contains(location(rec), "ok=member_deleted") || exists("ALICE234") || !exists("BOBB5678") {
		t.Fatalf("delete = %q", location(rec))
	}
	if rec := env.do(http.MethodPost, base+"/members/ALICE234/delete", url.Values{"confirm": {"ALICE234"}}, owner); !strings.Contains(location(rec), "err=unknown_member") {
		t.Fatalf("deleting twice = %q", location(rec))
	}
	for query, want := range map[string]string{"?ok=member_deleted": "ลบบัญชีสมาชิกแล้ว", "?err=confirm_code": "รหัสที่พิมพ์ไม่ตรงกับบัญชีนี้ ยังไม่ได้ลบ"} {
		if page := env.do(http.MethodGet, base+"/members"+query, nil, owner).Body.String(); !strings.Contains(page, want) {
			t.Errorf("%s should show %q", query, want)
		}
	}
	if sales := env.do(http.MethodGet, base+"/sales", nil, owner).Body.String(); !strings.Contains(sales, "99 บาท") {
		t.Fatal("the sale should stay in the books")
	}
}

func TestStaffSeeEachMembersCreditsAndReturnThem(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("owner", "owner password", RoleOwner)
	env.addUser("support", "support password", RoleSupport)
	owner := env.mustLogin("owner", "owner password")
	support := env.mustLogin("support", "support password")
	alice, _ := env.store.CreateMember(ctx, "a", "ALICE234", env.now)
	bob, _ := env.store.CreateMember(ctx, "b", "BOBB5678", env.now)
	expect := func(page string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Fatalf("missing %q in:\n%s", want, page)
			}
		}
	}
	get := func(path string) string {
		t.Helper()
		rec := env.do(http.MethodGet, base+path, nil, owner)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, ` style="`) {
			t.Fatalf("GET %s has an inline style", path)
		}
		return body
	}

	if _, err := env.store.GrantCredits(ctx, storage.NewLot{MemberID: alice.ID, Credits: 100, Source: "transfer", AmountSatang: 9900, CreatedAt: env.now, ExpiresAt: env.now.AddDate(1, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.GrantCredits(ctx, storage.NewLot{MemberID: bob.ID, Credits: 5, Source: "manual", CreatedAt: env.now, ExpiresAt: env.now.AddDate(1, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	granted, release, err := env.members.Reserve(ctx, alice.ID, 6, 2)
	if err != nil || granted != 6 {
		t.Fatalf("reserve = %d, %v", granted, err)
	}
	if err := release(ctx, 2, map[string]int{"provider_rejected": 1, "timeout": 1}, false); err != nil {
		t.Fatal(err)
	}
	if granted, _, err := env.members.Reserve(ctx, bob.ID, 3, 0); err != nil || granted != 3 {
		t.Fatalf("reserve = %d, %v", granted, err)
	}

	page := get("/members")
	expect(page,
		`href="`+base+`/members" aria-current="page"`, `data-member="ALICE234"`, `data-member="BOBB5678"`,
		`<td class="num" data-col="received">100</td>`, `<td class="num" data-col="used">4</td>`, `<td class="num" data-col="balance"><strong>96</strong></td>`,
		"1–2 จาก 2 คน", `<td class="num">99 บาท</td>`, `href="`+base+`/members/ALICE234"`, `<option value="balance">คงเหลือมากสุด</option>`,
	)
	if strings.Contains(page, "data-stuck-alert") || strings.Contains(page, `data-badge="log"`) {
		t.Fatal("a check that just started is not stuck")
	}
	if page := get("/members?code=bobb"); !strings.Contains(page, `data-member="BOBB5678"`) || strings.Contains(page, `data-member="ALICE234"`) {
		t.Fatal("searching by part of a code filters the list")
	}
	expect(get("/members?code=ZZZZ"), "ไม่พบสมาชิกที่ตรงกับรหัสนี้")

	env.now = env.now.Add(20 * time.Minute)
	expect(get("/members"), "data-stuck-alert", `data-badge="log">1</span>`)

	page = get("/members/alice-234")
	expect(page,
		"<title>ALIC-E234 — ", "สมาชิก ALIC-E234", `<div class="stat" data-stat="balance"><span>คงเหลือ</span><strong>96</strong>`,
		"ระบบคืนอัตโนมัติแล้ว 2 เครดิต", "ได้รับ 100 = ใช้ไป 4 &#43; คงเหลือ 96 &#43; หมดอายุหรือยกเลิก 0",
		`action="`+base+`/members/ALICE234/compensate"`, `<option value="system_error">ระบบผิดพลาด (เช็กไม่ได้แต่ถูกหัก)</option>`,
		"ห้ามใส่เลขพัสดุ", `href="`+base+`/credits?code=ALIC-E234"`,
		`data-kind="check"`, "เช็ก 8 เลข", `data-net="-4"`, "−4", "หัก 6", "คืน 2: ผู้ให้บริการไม่รับเลข 1 · หมดเวลารอ 1", "เช็กซ้ำฟรี 2",
		`data-kind="add"`, "เพิ่มเครดิต · แจ้งโอน", "&#43;100", "RC-000001", `<input type="hidden" name="back" value="member">`,
	)
	if strings.Contains(page, "data-stuck") {
		t.Fatal("alice's check finished")
	}

	stuck, _ := env.members.CreditEvents(ctx, storage.EventQuery{Filter: storage.EventFilterStuck})
	if len(stuck) != 1 {
		t.Fatalf("stuck = %+v", stuck)
	}
	check := itoa(stuck[0].ID)
	page = get("/log?show=stuck")
	expect(page, `data-filter="stuck" aria-current="page"`, `data-event="`+check+`"`, "data-stuck",
		"ค้าง: ยังไม่ได้คืน 3 เครดิต", `href="`+base+`/members/BOBB5678?check=`+check+`#compensate" data-stuck-action`)
	if strings.Contains(page, `data-member-link`) || strings.Count(page, "data-event=") != 1 {
		t.Fatal("the stuck filter lists only the stuck check")
	}
	expect(get("/members/BOBB5678?check="+check), `data-give-check="`+check+`"`, `<input type="hidden" name="check" value="`+check+`">`, `value="3"`)
	if page := get("/members/BOBB5678?check=" + itoa(stuck[0].ID-1)); strings.Contains(page, "data-give-check") {
		t.Fatal("only an open check of this member can be paid back")
	}

	post := func(path string, form url.Values, session *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return env.do(http.MethodPost, base+path, form, session)
	}
	give := url.Values{"credits": {"3"}, "reason": {"system_error"}, "note": {"server restarted"}, "check": {check}}
	if rec := post("/members/BOBB5678/compensate", give, support); rec.Code != http.StatusForbidden {
		t.Fatalf("support returning credits = %d", rec.Code)
	}
	bad := url.Values{"credits": {"3"}, "reason": {"system_error"}, "note": {"เลข 12345678901"}, "check": {check}}
	if rec := post("/members/BOBB5678/compensate", bad, owner); location(rec) != base+"/members/BOBB5678?check="+check+"&credits=3&err=note_numbers#compensate" {
		t.Fatalf("note with numbers = %q", location(rec))
	}
	if rec := post("/members/BOBB5678/compensate", give, owner); rec.Code != http.StatusSeeOther || location(rec) != base+"/members/BOBB5678?ok=compensated#log" {
		t.Fatalf("return credits = %d %q", rec.Code, location(rec))
	}
	if rec := post("/members/BOBB5678/compensate", give, owner); location(rec) != base+"/members/BOBB5678?check="+check+"&credits=3&err=check_settled#compensate" {
		t.Fatalf("returning twice = %q", location(rec))
	}
	if rec := post("/members/NOPENOPE/compensate", give, owner); location(rec) != base+"/members?err=unknown_member" {
		t.Fatalf("unknown member = %q", location(rec))
	}
	if rec := env.do(http.MethodGet, base+"/members/NOPENOPE", nil, owner); location(rec) != base+"/members?err=unknown_member" {
		t.Fatalf("unknown member page = %q", location(rec))
	}

	page = get("/members/BOBB5678?ok=compensated")
	expect(page, "คืนเครดิตให้ลูกค้าแล้ว", "เพิ่มเครดิต · ทีมงานคืนให้", "&#43;3", "ระบบผิดพลาด (เช็กไม่ได้แต่ถูกหัก)",
		"สำหรับการเช็ก #"+check, "“server restarted”", "<td>owner</td>", "ทีมงานคืนให้ 3 เครดิต",
		`<div class="stat" data-stat="balance"><span>คงเหลือ</span><strong>5</strong>`)
	if strings.Contains(page, "data-stuck") || strings.Contains(get("/log"), `data-badge="log"`) {
		t.Fatal("the paid-back check is no longer stuck")
	}

	lots, _ := env.store.MemberLots(ctx, bob.ID, 10)
	revoke := url.Values{"lot": {itoa(lots[0].ID)}, "code": {"BOBB5678"}, "back": {"member"}}
	if rec := post("/credits/revoke", revoke, owner); location(rec) != base+"/members/BOBB5678?ok=revoked#lots" {
		t.Fatalf("revoke from the member page = %q", location(rec))
	}
	page = get("/log?show=staff")
	expect(page, `data-kind="revoke"`, "ยกเลิกเครดิต", "−3", `href="`+base+`/members/BOBB5678"`, "<td>owner</td>")
	if strings.Count(page, "data-event=") != 2 {
		t.Fatal("staff filter lists the return and the revoke")
	}
	page = get("/log")
	if n := strings.Count(page, "data-event="); n != 6 {
		t.Fatalf("the full log has %d entries, want 6", n)
	}
	expect(page, `<a href="`+base+`/log" aria-current="page">ทั้งหมด</a>`, "ลูกค้า", "ระบบ")
	expect(get("/credits?code=ALICE234"), `href="`+base+`/members/ALICE234" data-member-link`)

	for _, path := range []string{"/members", "/members/ALICE234", "/log"} {
		if rec := env.do(http.MethodGet, base+path, nil, support); rec.Code != http.StatusForbidden {
			t.Fatalf("support GET %s = %d", path, rec.Code)
		}
	}
	if strings.Contains(env.do(http.MethodGet, base+"/", nil, support).Body.String(), base+"/members") {
		t.Fatal("support nav does not show members")
	}

	req := httptest.NewRequest(http.MethodGet, base+"/members/ALICE234", nil)
	req.AddCookie(owner)
	req.AddCookie(&http.Cookie{Name: web.LanguageCookie, Value: "en"})
	rec := httptest.NewRecorder()
	env.office.ServeHTTP(rec, req)
	expect(rec.Body.String(), "Member ALIC-E234", "Return credits", "returned 2: number refused 1 · timed out 1", "Checked 8 numbers")
}
