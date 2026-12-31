package backoffice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestDashboardDrawsChartsForTheChosenPeriod(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("owner", "owner password", RoleOwner)
	env.addUser("support", "support password", RoleSupport)
	owner := env.mustLogin("owner", "owner password")
	support := env.mustLogin("support", "support password")

	for range 3 {
		env.store.AddDailyVisitor(ctx, "2026-12-08")
	}
	env.store.AddVisitorKind(ctx, "2026-12-08", false)
	env.store.AddVisitorKind(ctx, "2026-12-08", true)
	env.store.AddDailyVisitor(ctx, "2026-12-02")
	env.store.AddVisitorKind(ctx, "2026-12-02", false)
	env.store.AddDailyVisitor(ctx, "2026-11-20")
	env.store.ReserveQuota(ctx, "2026-12-08", 8, []storage.QuotaRequest{{Scope: storage.QuotaScopeGlobal, Limit: 100}})
	env.store.ReserveQuota(ctx, "2026-12-08", 2, []storage.QuotaRequest{{Scope: storage.QuotaScopeMetered, Limit: 100}})
	member, err := env.store.CreateMember(ctx, "key", "ABCD2345", env.now.AddDate(0, 0, -3))
	if err != nil {
		t.Fatal(err)
	}
	env.store.GrantCredits(ctx, storage.NewLot{MemberID: member.ID, Credits: 100, Source: "transfer", AmountSatang: 9900, CreatedAt: env.now.Add(-time.Hour), ExpiresAt: env.now.AddDate(1, 0, 0)})
	env.store.GrantCredits(ctx, storage.NewLot{MemberID: member.ID, Credits: 20, Source: "manual", CreatedAt: env.now.Add(-time.Hour), ExpiresAt: env.now.AddDate(1, 0, 0)})

	expect := func(page string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(page, want) {
				t.Fatalf("missing %q in:\n%s", want, page)
			}
		}
	}

	week := env.do(http.MethodGet, base+"/?days=7", nil, owner).Body.String()
	expect(week,
		`href="`+base+`/?days=7" aria-current="true"`, "ข้อมูล 7 วันล่าสุด ถึง 8 ธ.ค. 2569",
		`data-chart="visitors"`, `data-chart="checks"`, `data-chart="revenue"`, `data-chart="split"`, `data-chart="pool"`, `data-chart="sources"`,
		"ผู้เข้าชมต่อวัน 7 วันล่าสุด รวม 4 คน สูงสุดต่อวัน 3 คน",
		"8 ธ.ค. 2569: 3 คน", "2 ธ.ค. 2569: 1 คน",
		"ขนส่งที่เช็กฟรี: 6 เลข (75%)", "ขนส่งเอกชน (ใช้เครดิต): 2 เลข (25%)",
		"แจ้งโอน: 100 เครดิต (83%)", "ทีมงานเติมให้: 20 เครดิต (17%)",
		`data-chart="newcomers"`, "คนใหม่และคนเดิมต่อวัน 7 วันล่าสุด รวม 4 คน สูงสุดต่อวัน 3 คน, คนใหม่ 2 คน, คนเดิม 1 คน, ไม่ทราบ 1 คน",
		"8 ธ.ค. 2569: คนใหม่ 1 คน, คนเดิม 1 คน, ไม่ทราบ 1 คน", "2 ธ.ค. 2569: คนใหม่ 1 คน, คนเดิม 0 คน, ไม่ทราบ 0 คน",
		`<div data-today="s1"><dt>คนใหม่วันนี้</dt><dd>1 คน</dd></div>`, `<div data-today="s2"><dt>คนเดิมวันนี้</dt><dd>1 คน</dd></div>`, `<li class="legend-label">รวม 7 วัน</li>`,
		"ยอดเติมเงิน 7 วัน", "ใหม่ 1 คนใน 7 วัน", `data-kpi="visitors"`,
	)
	if n := strings.Count(week, `class="bar-day"`); n != 21 {
		t.Fatalf("three bar charts of 7 days should draw 21 days, got %d", n)
	}
	if n := strings.Count(week, `class="bar-day stack-day"`); n != 7 {
		t.Fatalf("the new and returning chart should draw 7 days, got %d", n)
	}
	if strings.Contains(week, "20 พ.ย. 2569: 1 คน") {
		t.Fatal("a day outside the period must not be drawn")
	}
	if strings.Contains(week, ` style="`) {
		t.Fatal("the back office CSP forbids inline styles")
	}

	month := env.do(http.MethodGet, base+"/?days=99", nil, owner).Body.String()
	expect(month, `href="`+base+`/?days=30" aria-current="true"`, "20 พ.ย. 2569: 1 คน")
	if n := strings.Count(month, `class="bar-day"`); n != 90 {
		t.Fatalf("an unknown period should fall back to 30 days, got %d days", n)
	}

	staffOnly := []string{`data-chart="revenue"`, `data-chart="pool"`, `data-chart="sources"`, `data-kpi="revenue"`, `data-kpi="members"`}
	limited := env.do(http.MethodGet, base+"/", nil, support).Body.String()
	expect(limited, `data-chart="visitors"`, `data-chart="newcomers"`, `data-chart="checks"`, `data-chart="split"`, "chart-full")
	for _, hidden := range staffOnly {
		if strings.Contains(limited, hidden) {
			t.Fatalf("support should not see %s", hidden)
		}
	}

	empty := newOffice(t)
	empty.addUser("owner", "owner password", RoleOwner)
	blank := empty.do(http.MethodGet, base+"/", nil, empty.mustLogin("owner", "owner password")).Body.String()
	expect(blank, "ยังไม่มีข้อมูลในช่วงนี้")
	if strings.Contains(blank, `class="bar-day"`) {
		t.Fatal("charts without data should show the empty state")
	}
}

func TestStaffAnswerChatsFromTheDockOnAnyPage(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("support", "support password", RoleSupport)
	session := env.mustLogin("support", "support password")

	member, err := env.store.CreateMember(ctx, "key", "ABCD2345", env.now)
	if err != nil {
		t.Fatal(err)
	}
	visitorRec := httptest.NewRecorder()
	if _, err := env.chat.Send(visitorRec, httptest.NewRequest(http.MethodPost, "/chat/messages", nil), "visitor", member.ID, "เครดิตยังไม่เข้าครับ"); err != nil {
		t.Fatal(err)
	}
	visitorCookie := visitorRec.Result().Cookies()[0]
	thread, _ := env.chat.Thread(withCookie(visitorCookie))

	dash := env.do(http.MethodGet, base+"/", nil, session).Body.String()
	if !strings.Contains(dash, `data-admin-chat data-inbox="`+base+`/chat/inbox"`) || !strings.Contains(dash, `id="dock-reply"`) {
		t.Fatalf("the dashboard should carry the chat dock:\n%s", dash)
	}

	type inbox struct {
		Unread  int `json:"unread"`
		Threads []struct {
			ID     int64  `json:"id"`
			Who    string `json:"who"`
			Last   string `json:"last"`
			Mine   bool   `json:"mine"`
			Unread int    `json:"unread"`
		} `json:"threads"`
	}
	read := func() inbox {
		t.Helper()
		rec := env.do(http.MethodGet, base+"/chat/inbox", nil, session)
		var out inbox
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("inbox = %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	box := read()
	if box.Unread != 1 || len(box.Threads) != 1 || box.Threads[0].ID != thread.ID || box.Threads[0].Who != "#"+itoa(thread.ID)+" · สมาชิก ABCD-2345" || box.Threads[0].Last != "เครดิตยังไม่เข้าครับ" || box.Threads[0].Unread != 1 {
		t.Fatalf("inbox = %+v", box)
	}
	if rec := env.do(http.MethodGet, base+"/chat/inbox", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out inbox = %d", rec.Code)
	}

	jsonPost := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, base+"/chat/"+itoa(thread.ID)+"/reply", strings.NewReader(url.Values{"body": {body}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		req.AddCookie(session)
		rec := httptest.NewRecorder()
		env.office.ServeHTTP(rec, req)
		return rec
	}
	if rec := jsonPost("  "); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error":"empty"`) {
		t.Fatalf("empty dock reply = %d %s", rec.Code, rec.Body.String())
	}
	if rec := jsonPost("ตรวจให้แล้วครับ"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("dock reply = %d %s", rec.Code, rec.Body.String())
	}
	messages, _, _ := env.chat.VisitorMessages(withCookie(visitorCookie), 0)
	if len(messages) != 2 || messages[1].Body != "ตรวจให้แล้วครับ" || messages[1].AdminName != "support" {
		t.Fatalf("visitor sees = %+v", messages)
	}
	env.do(http.MethodGet, base+"/chat/"+itoa(thread.ID)+"/messages", nil, session)
	if box := read(); box.Unread != 0 || !box.Threads[0].Mine || box.Threads[0].Last != "ตรวจให้แล้วครับ" {
		t.Fatalf("after the reply the inbox = %+v", box)
	}

	for _, path := range []string{"/chat", "/chat/" + itoa(thread.ID)} {
		if strings.Contains(env.do(http.MethodGet, base+path, nil, session).Body.String(), "data-admin-chat") {
			t.Fatalf("%s is the full chat page and should not add the dock", path)
		}
	}

	page := env.do(http.MethodGet, base+"/chat/"+itoa(thread.ID), nil, session).Body.String()
	if !strings.Contains(page, `<li class=" current">`) || !strings.Contains(page, `href="`+base+`/chat/`+itoa(thread.ID)+`" aria-current="page"`) {
		t.Fatalf("the thread page should list the conversations with this one marked:\n%s", page)
	}
}
