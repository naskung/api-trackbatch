package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/members"
)

func TestHeaderMenuShowsBalanceWarningsAndShortcuts(t *testing.T) {
	e := newMemberSite(t)
	ctx := context.Background()
	if got := accountMenu(get(e.site, "/").Body.String()); got != "" {
		t.Fatalf("signed-out visitors get the plain sign-in link, not the menu: %q", got)
	}
	session := e.signIn(t)
	home := e.do(http.MethodGet, "/", "", session)
	if cc := home.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("pages showing a balance must not be stored, Cache-Control = %q", cc)
	}
	menu := accountMenu(home.Body.String())
	for _, want := range []string{
		"account-badge-warn", `data-warning="empty"`, "เครดิตหมดแล้ว", `href="/account"`, `href="/account#topup"`, `href="/account#transfer"`,
		`action="/account/logout"`, "ออกจากระบบ", "0 เครดิต",
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("menu with no credits should contain %q:\n%s", want, menu)
		}
	}
	if strings.Contains(menu, "เช็กขนส่งเอกชนได้อีก") || strings.Contains(menu, "data-menu-pending") {
		t.Errorf("an empty account has nothing to check and nothing waiting:\n%s", menu)
	}

	member := e.member(t, session)
	e.members.SetClock(func() time.Time { return time.Now().AddDate(-1, 0, 5) })
	_, err := e.members.Grant(ctx, member.Code, 15, 1500, 0)
	e.members.SetClock(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	page := e.do(http.MethodGet, "/account", "", session).Body.String()
	menu = accountMenu(page)
	for _, want := range []string{`data-warning="low"`, "เครดิตใกล้หมด เหลือเช็กได้อีก 15 เลข", "เช็กขนส่งเอกชนได้อีก 15 เลข", "15 เครดิต"} {
		if !strings.Contains(menu, want) {
			t.Errorf("menu with few credits should contain %q:\n%s", want, menu)
		}
	}
	if strings.Contains(menu, `data-warning="expiring"`) {
		t.Errorf("the menu shows only the most urgent warning:\n%s", menu)
	}
	if !strings.Contains(page, `<li class="credit-warning" data-warning="low">`) || !strings.Contains(page, `<li class="credit-warning" data-warning="expiring">`) {
		t.Errorf("the account page lists every warning")
	}

	if _, err := e.members.Grant(ctx, member.Code, 200, 0, 0); err != nil {
		t.Fatal(err)
	}
	page = e.do(http.MethodGet, "/account", "", session).Body.String()
	menu = accountMenu(page)
	if strings.Contains(page, `data-warning="low"`) || !strings.Contains(menu, `data-warning="expiring"`) || !strings.Contains(menu, "215 เครดิต") {
		t.Errorf("with 215 credits only the expiry warning remains:\n%s", menu)
	}
	if n := strings.Count(page, "15 เครดิตจะหมดอายุวันที่"); n != 2 {
		t.Errorf("the expiry warning should replace the plain expiry line (once on the page, once in the menu), found %d", n)
	}

	values, _ := e.settings.Get(ctx)
	values.PromptPayAccount = ""
	e.settings.Save(ctx, values)
	if menu := accountMenu(e.do(http.MethodGet, "/", "", session).Body.String()); strings.Contains(menu, "#transfer") {
		t.Errorf("without a receiving account the menu should not offer transfer reports:\n%s", menu)
	}
}

func TestHeaderShowsTheGoogleNameAndPictureOfTheSignedInMember(t *testing.T) {
	e := newMemberSite(t)
	e.name, e.picture = "Shop <b>Owner</b> Test", e.google+"/picture"
	session := e.signIn(t)
	menu := accountMenu(e.do(http.MethodGet, "/", "", session).Body.String())
	for _, want := range []string{
		`>Shop<span class="header-member-rest"> &lt;b&gt;Owner&lt;/b&gt; Test</span></span>`, `<p class="account-menu-name" data-menu-name>Shop &lt;b&gt;Owner&lt;/b&gt; Test</p>`,
		`<span class="visually-hidden">บัญชีของฉัน: </span>`, `<img src="/account/picture?v=`, "data-header-credits",
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("the header should contain %q:\n%s", want, menu)
		}
	}

	panel := memberPanel(e.do(http.MethodGet, "/account", "", session).Body.String())
	for _, want := range []string{`data-panel-name>Shop &lt;b&gt;Owner&lt;/b&gt; Test</p>`, `<img src="/account/picture?v=`, "data-member-code>", `data-copy="`} {
		if !strings.Contains(panel, want) {
			t.Errorf("the member card should contain %q:\n%s", want, panel)
		}
	}
	if strings.Index(panel, "data-panel-name") > strings.Index(panel, "data-member-code") {
		t.Errorf("the name should come before the member code:\n%s", panel)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	req.AddCookie(session)
	info := e.site.AppInfo(req)
	if info.Member == nil || info.Member.Name != e.name || !strings.HasPrefix(info.Member.Picture, "/account/picture?v=") {
		t.Fatalf("app member = %+v", info.Member)
	}

	picture := e.do(http.MethodGet, info.Member.Picture, "", session)
	h := picture.Header()
	if picture.Code != http.StatusOK || h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "private, no-cache" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'" || picture.Body.Len() == 0 {
		t.Fatalf("picture = %d %v", picture.Code, h)
	}
	again := httptest.NewRequest(http.MethodGet, info.Member.Picture, nil)
	again.AddCookie(session)
	again.Header.Set("If-None-Match", h.Get("ETag"))
	rec := httptest.NewRecorder()
	e.site.ServeHTTP(rec, again)
	if rec.Code != http.StatusNotModified {
		t.Errorf("an unchanged picture should answer 304, got %d", rec.Code)
	}
	if got := e.do(http.MethodGet, info.Member.Picture, "").Code; got != http.StatusNotFound {
		t.Errorf("a visitor without the session must not get the picture, got %d", got)
	}
	e.do(http.MethodPost, "/account/logout", "", session)
	if got := e.do(http.MethodGet, info.Member.Picture, "", session).Code; got != http.StatusNotFound {
		t.Errorf("the picture should be gone after signing out, got %d", got)
	}

	e.name, e.picture = "", ""
	session = e.signIn(t)
	menu = accountMenu(e.do(http.MethodGet, "/", "", session).Body.String())
	if !strings.Contains(menu, `data-member-name>บัญชีของฉัน</span>`) || strings.Contains(menu, "/account/picture") || strings.Contains(menu, "data-menu-name") {
		t.Errorf("without a name the button keeps its old label and icon:\n%s", menu)
	}
	panel = memberPanel(e.do(http.MethodGet, "/account", "", session).Body.String())
	if !strings.Contains(panel, `data-panel-name>บัญชีของฉัน</p>`) || strings.Contains(panel, "/account/picture") || !strings.Contains(panel, "data-member-code>") {
		t.Errorf("without a name the member card says \"my account\" with the plain icon:\n%s", panel)
	}
}

func TestSignInPagesSayWhatGoogleShares(t *testing.T) {
	e := newMemberSite(t)
	for path, want := range map[string]string{"/account": "ชื่อกับรูปลบเมื่อคุณออกจากระบบ", "/privacy": "เราขอจาก Google แค่รหัสบัญชี ชื่อ และรูปโปรไฟล์"} {
		body := e.do(http.MethodGet, path, "").Body.String()
		if !strings.Contains(body, want) || strings.Contains(body, "ไม่ได้รับชื่อ") {
			t.Errorf("%s should say that the name and picture come from Google", path)
		}
	}
}

func TestMembersReportTransfersAndSeeTheirStatus(t *testing.T) {
	e := newMemberSite(t)
	ctx := context.Background()
	if rec := e.do(http.MethodPost, "/account/transfer", "package=100"); rec.Header().Get("Location") != "/account" {
		t.Fatalf("signed-out report should go back to sign-in, got %s", rec.Header().Get("Location"))
	}
	session := e.signIn(t)
	page := e.do(http.MethodGet, "/account", "", session).Body.String()
	for _, want := range []string{`id="transfer"`, `action="/account/transfer"`, `name="package" value="100" checked`, `type="date" name="date"`, `type="time" name="time"`, "100 เครดิต · 99 บาท"} {
		if !strings.Contains(page, want) {
			t.Errorf("account page should offer the transfer form with %q", want)
		}
	}

	now := time.Now().In(time.FixedZone("ICT", 7*3600))
	form := func(pkg string, at time.Time) string {
		return url.Values{"package": {pkg}, "date": {at.Format(time.DateOnly)}, "time": {at.Format("15:04")}}.Encode()
	}
	cases := []struct {
		body string
		want string
	}{
		{form("100", now.AddDate(0, 0, -10)), "transfer_time"},
		{form("100", now.Add(time.Hour)), "transfer_time"},
		{form("42", now), "transfer_package"},
		{"package=100&date=yesterday&time=10:00", "transfer_time"},
		{form("100", now.Add(-30*time.Minute)), "transfer_sent"},
	}
	for _, c := range cases {
		rec := e.do(http.MethodPost, "/account/transfer", c.body, session)
		if want := "/account?notice=" + c.want + "#transfer"; rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
			t.Errorf("report %q = %d %s, want %s", c.body, rec.Code, rec.Header().Get("Location"), want)
		}
	}

	cross := httptest.NewRequest(http.MethodPost, "/account/transfer", strings.NewReader(form("100", now)))
	cross.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	cross.AddCookie(session)
	rec := httptest.NewRecorder()
	e.site.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site reports must be refused, got %d", rec.Code)
	}

	page = e.do(http.MethodGet, "/account?notice=transfer_sent", "", session).Body.String()
	for _, want := range []string{"data-transfer-notice", "แจ้งโอนแล้ว", `data-transfer-row="pending"`, "รอตรวจยอด", "99 บาท"} {
		if !strings.Contains(page, want) {
			t.Errorf("after reporting, the page should contain %q", want)
		}
	}
	if !strings.Contains(accountMenu(page), "รอตรวจยอดโอน 1 รายการ") {
		t.Errorf("the header menu should count waiting reports")
	}

	member := e.member(t, session)
	reports, _ := e.members.MemberTransfers(ctx, member.ID, 10)
	if len(reports) != 1 {
		t.Fatalf("reports = %+v", reports)
	}
	if _, err := e.members.ApproveTransfer(ctx, reports[0].ID, 0); err != nil {
		t.Fatal(err)
	}
	page = e.do(http.MethodGet, "/account", "", session).Body.String()
	for _, want := range []string{`data-transfer-row="approved"`, "เติมแล้ว", "100 เครดิต", "แจ้งโอน · 99 บาท"} {
		if !strings.Contains(page, want) {
			t.Errorf("after approval, the page should contain %q", want)
		}
	}
	if strings.Contains(accountMenu(page), "data-menu-pending") {
		t.Errorf("nothing is waiting after approval")
	}

	for range members.MaxPendingTransfers {
		e.do(http.MethodPost, "/account/transfer", form("100", now), session)
	}
	rec = e.do(http.MethodPost, "/account/transfer", form("100", now), session)
	if rec.Header().Get("Location") != "/account?notice=transfer_many#transfer" {
		t.Fatalf("too many waiting = %s", rec.Header().Get("Location"))
	}
	page = e.do(http.MethodGet, "/account", "", session).Body.String()
	if strings.Contains(page, "data-transfer-form") || !strings.Contains(page, "มีรายการรอตรวจครบ 3 รายการแล้ว") {
		t.Errorf("with %d reports waiting the form should be replaced by a note", members.MaxPendingTransfers)
	}
}

func TestUsageChartDrawsTheLastThirtyDays(t *testing.T) {
	e := newMemberSite(t)
	ctx := context.Background()
	session := e.signIn(t)
	page := e.do(http.MethodGet, "/account", "", session).Body.String()
	if strings.Contains(page, "data-usage-chart") || !strings.Contains(page, "ยังไม่ได้ใช้เครดิตใน 30 วันที่ผ่านมา") {
		t.Fatal("without usage there is no chart, only a note")
	}
	member := e.member(t, session)
	if _, err := e.members.Grant(ctx, member.Code, 100, 0, 0); err != nil {
		t.Fatal(err)
	}
	granted, release, err := e.members.Reserve(ctx, member.ID, 4, 0)
	if err != nil || granted != 4 {
		t.Fatalf("reserve = %d, %v", granted, err)
	}
	release(ctx, 1, map[string]int{"provider_pending": 1}, false)
	page = e.do(http.MethodGet, "/account", "", session).Body.String()
	if n := strings.Count(page, "data-usage-day="); n != 30 {
		t.Fatalf("chart should have 30 days, got %d", n)
	}
	today := time.Now().In(time.FixedZone("ICT", 7*3600)).Format(time.DateOnly)
	for _, want := range []string{
		`data-usage-day="` + today + `" data-used="3"`, `class="usage-bar"`, "<dt>ใช้ไปทั้งหมด</dt><dd>3 เครดิต</dd>", "<dt>สูงสุดต่อวัน</dt><dd>3 เครดิต</dd>",
		"วันนี้", `role="img"`, "ใช้ 3 เครดิต</title>", "data-usage-readout", "ดูตัวเลขรายวัน", "เช็กขนส่งเอกชนได้อีก 97 เลข",
		`<dd data-stat="used">3 เครดิต</dd>`, `<dd data-stat="pending">0</dd>`, `data-copy="` + members.FormatCode(member.Code) + `"`,
		`data-lot="active"`, "&#43;100 เครดิต", "คงเหลือ 97", `class="lot-meter-fill" width="97"`, "ทีมงานเติมให้",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("usage chart should contain %q", want)
		}
	}
	if strings.Count(page, `class="usage-bar"`) != 1 {
		t.Errorf("only days with usage get a bar")
	}
	if strings.Contains(page, `style="`) {
		t.Errorf("the strict CSP forbids inline styles")
	}
}

func TestAppGetsTheMemberSummaryForItsHeaderMenu(t *testing.T) {
	e := newMemberSite(t)
	ctx := context.Background()
	if info := e.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil)); info.Member != nil {
		t.Fatalf("visitors get no member block: %+v", info.Member)
	}
	session := e.signIn(t)
	member := e.member(t, session)
	e.members.SetClock(func() time.Time { return time.Now().AddDate(-1, 0, 3) })
	e.members.Grant(ctx, member.Code, 12, 0, 0)
	e.members.SetClock(time.Now)
	e.members.ReportTransfer(ctx, member, 100, time.Now().Add(-time.Hour))
	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	req.AddCookie(session)
	raw, _ := json.Marshal(e.site.AppInfo(req))
	var got struct {
		Member map[string]any `json:"member"`
	}
	json.Unmarshal(raw, &got)
	m := got.Member
	if m["credits"] != 12.0 || m["lowCredits"] != 20.0 || m["expiringCredits"] != 12.0 || m["expiringSoon"] != true ||
		m["pendingTransfers"] != 1.0 || m["transferOpen"] != true {
		t.Fatalf("member block = %s", raw)
	}
	if on, _ := m["expiresOn"].(string); len(on) != len("2006-01-02") {
		t.Fatalf("expiresOn should be a plain date: %v", m["expiresOn"])
	}
	for _, key := range []string{"code", "email", "name", "picture", "id"} {
		if _, ok := m[key]; ok {
			t.Fatalf("the member block must not carry %q: %s", key, raw)
		}
	}
}
