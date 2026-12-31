package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type memberSite struct {
	site     *Site
	store    *storage.Store
	settings *sitesettings.Service
	members  *members.Service
	nonces   sync.Map
	subject  string
	google   string
	name     string
	picture  string
}

func newMemberSite(t *testing.T) *memberSite {
	t.Helper()
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "site.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	env := &memberSite{store: store, settings: sitesettings.New(store), subject: "42"}

	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/picture" {
			w.Write([]byte("\x89PNG\r\n\x1a\nsynthetic"))
			return
		}
		r.ParseForm()
		nonce, ok := env.nonces.Load(r.PostForm.Get("code"))
		if !ok {
			http.Error(w, "bad code", http.StatusBadRequest)
			return
		}
		claims, _ := json.Marshal(map[string]any{"iss": "accounts.google.com", "aud": "cid", "sub": env.subject,
			"exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "name": env.name, "picture": env.picture})
		json.NewEncoder(w).Encode(map[string]string{"id_token": "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".x"})
	}))
	t.Cleanup(google.Close)
	env.google = google.URL
	stripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		ref := r.PostForm.Get("client_reference_id")
		json.NewEncoder(w).Encode(map[string]string{"id": "cs_" + ref, "url": "https://checkout.stripe.test/pay/cs_" + ref})
	}))
	t.Cleanup(stripe.Close)

	env.members = members.New(members.Options{
		Store: store, Settings: env.settings, BaseURL: "https://example.com",
		Google:   members.GoogleConfig{ClientID: "cid", ClientSecret: "secret", AuthURL: "https://accounts.test/auth", TokenURL: google.URL, PictureOrigin: google.URL},
		Stripe:   members.StripeConfig{SecretKey: "sk", WebhookSecret: "whsec", BaseURL: stripe.URL},
		Location: time.FixedZone("ICT", 7*3600),
	})
	values := sitesettings.Defaults()
	values.AutoTopUp = true
	values.CreditPool = 1000
	values.Packages = []sitesettings.Package{{Credits: 100, PriceBaht: 99}, {Credits: 500, PriceBaht: 399}}
	values.PromptPayAccount = "0812345678"
	values.PromptPayName = "Test Shop"
	values.SupportPhone = "090-000-0000"
	values.SupportHours = "09.00–17.00"
	if err := env.settings.Save(ctx, values); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)
	env.site, err = NewSite(Options{
		FlutterWebDir: dir, CacheTTL: time.Hour, TTLDelivered: time.Hour, TTLNotFound: time.Hour,
		Members: env.members, Settings: env.settings, Store: store, Chat: chat.New(store, false),
		ClientKey: func(*http.Request) string { return "client" }, CheckoutURL: "https://checkout.stripe.test",
		Location: time.FixedZone("ICT", 7*3600),
	})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func (e *memberSite) do(method, target string, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.site.ServeHTTP(rec, req)
	return rec
}

func (e *memberSite) signIn(t *testing.T) *http.Cookie {
	t.Helper()
	start := e.do(http.MethodGet, "/account/login", "")
	location, _ := url.Parse(start.Header().Get("Location"))
	if start.Code != http.StatusSeeOther || location.Host != "accounts.test" {
		t.Fatalf("login = %d %s", start.Code, location)
	}
	state := location.Query().Get("state")
	e.nonces.Store("code-"+state, location.Query().Get("nonce"))
	callback := e.do(http.MethodGet, "/account/callback?code=code-"+url.QueryEscape(state)+"&state="+url.QueryEscape(state), "", setCookie(start, "tb_oauth"))
	if callback.Code != http.StatusSeeOther || callback.Header().Get("Location") != "/account" {
		t.Fatalf("callback = %d %s", callback.Code, callback.Header().Get("Location"))
	}
	session := setCookie(callback, members.SessionCookie)
	if session == nil {
		t.Fatal("no session cookie")
	}
	return session
}

func TestAccountPageInvitesSignInAndListsPacks(t *testing.T) {
	e := newMemberSite(t)
	rec := e.do(http.MethodGet, "/account", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("account = %d, cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	for _, want := range []string{`href="/account/login"`, "เข้าสู่ระบบด้วย Google", "100 เครดิต", "99 บาท", "ตกเลขละ 0.99 บาท", `href="/account"`} {
		if !strings.Contains(body, want) {
			t.Errorf("signed-out account page should contain %q", want)
		}
	}
	if strings.Contains(body, "/account/buy") || strings.Contains(body, "0812345678") {
		t.Error("buying and the transfer account need a signed-in member")
	}
	if got := headerAccount(get(e.site, "/").Body.String()); !strings.Contains(got, `href="/account"`) || !strings.HasSuffix(got, "เข้าสู่ระบบ</a>") {
		t.Errorf("signed-out visitors should see a sign-in button in the header, got %q", got)
	}
	if got := headerAccount(body); !strings.Contains(got, `aria-current="page"`) {
		t.Errorf("the header button should be marked current on the account page, got %q", got)
	}
	plain := newTestSite(t, e.site.options.Ads, t.TempDir())
	if get(plain, "/account").Code != http.StatusNotFound {
		t.Error("without Google sign-in the account page must not exist")
	}
	if got := headerAccount(get(plain, "/").Body.String()); got != "" {
		t.Errorf("without Google sign-in the header must not offer a sign-in button, got %q", got)
	}
}

func headerAccount(body string) string {
	start := strings.Index(body, `<a class="button button-ghost header-account"`)
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</a>")
	return body[start : start+end+len("</a>")]
}

func accountMenu(body string) string {
	start := strings.Index(body, `<details class="account-menu" data-account-menu>`)
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</details>")
	return body[start : start+end+len("</details>")]
}

func memberPanel(body string) string {
	_, rest, _ := strings.Cut(body, `<div class="member-panel">`)
	panel, _, _ := strings.Cut(rest, "</dl>")
	return panel
}

func (e *memberSite) member(t *testing.T, session *http.Cookie) storage.Member {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(session)
	member, ok := e.members.Current(r)
	if !ok {
		t.Fatal("session should identify the member")
	}
	return member
}

func TestSignedInMemberSeesBalanceTopUpAndHistory(t *testing.T) {
	e := newMemberSite(t)
	session := e.signIn(t)
	if got := accountMenu(e.do(http.MethodGet, "/", "", session).Body.String()); !strings.Contains(got, "บัญชีของฉัน") || !strings.Contains(got, "data-header-credits") {
		t.Errorf("signed-in members should see their account menu in the header, got %q", got)
	}
	body := e.do(http.MethodGet, "/account", "", session).Body.String()
	for _, want := range []string{"0 เครดิต", "0812345678", "Test Shop", "/account/buy", "จ่ายผ่าน QR", "ออกจากระบบ", "ยังไม่มีการเติมเครดิต"} {
		if !strings.Contains(body, want) {
			t.Errorf("member page should contain %q", want)
		}
	}
	member, _ := e.members.Current(func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(session)
		return r
	}())
	if _, err := e.members.Grant(context.Background(), member.Code, 120, 9900, 0); err != nil {
		t.Fatal(err)
	}
	body = e.do(http.MethodGet, "/account", "", session).Body.String()
	for _, want := range []string{"120 เครดิต", members.FormatCode(member.Code), "ทีมงานเติมให้", "99 บาท", "ใช้ได้"} {
		if !strings.Contains(body, want) {
			t.Errorf("after a grant the page should contain %q", want)
		}
	}
}

func TestBuyingSendsTheMemberToCheckoutAndTheWebhookAddsCredits(t *testing.T) {
	e := newMemberSite(t)
	session := e.signIn(t)
	page := e.do(http.MethodGet, "/account", "", session)
	if csp := page.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self' https://checkout.stripe.test;") {
		t.Fatalf("CSP must allow the checkout redirect: %s", csp)
	}

	rec := e.do(http.MethodPost, "/account/buy", "package=500", session)
	location := rec.Header().Get("Location")
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(location, "https://checkout.stripe.test/pay/cs_tb_") {
		t.Fatalf("buy = %d %s", rec.Code, location)
	}
	ref := strings.TrimPrefix(location, "https://checkout.stripe.test/pay/cs_")
	payload, _ := json.Marshal(map[string]any{"type": "checkout.session.completed", "data": map[string]any{"object": map[string]any{
		"id": "cs_" + ref, "client_reference_id": ref, "payment_status": "paid", "amount_total": 39900, "currency": "thb"}}})

	bad := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(string(payload)))
	bad.Header.Set("Stripe-Signature", members.SignStripePayload(payload, "wrong", time.Now()))
	badRec := httptest.NewRecorder()
	e.site.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("forged webhook = %d", badRec.Code)
	}
	good := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(string(payload)))
	good.Header.Set("Stripe-Signature", members.SignStripePayload(payload, "whsec", time.Now()))
	goodRec := httptest.NewRecorder()
	e.site.ServeHTTP(goodRec, good)
	if goodRec.Code != http.StatusOK {
		t.Fatalf("webhook = %d %s", goodRec.Code, goodRec.Body)
	}
	body := e.do(http.MethodGet, "/account?payment=done", "", session).Body.String()
	if !strings.Contains(body, "500 เครดิต") || !strings.Contains(body, "ชำระเงินสำเร็จ เพิ่ม 500 เครดิตแล้ว") {
		t.Fatal("paid credits and the success notice should show")
	}

	cross := httptest.NewRequest(http.MethodPost, "/account/buy", strings.NewReader("package=100"))
	cross.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	cross.AddCookie(session)
	crossRec := httptest.NewRecorder()
	e.site.ServeHTTP(crossRec, cross)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross-site buy = %d, want 403", crossRec.Code)
	}
}

func TestMembersSignOutButCannotDeleteTheAccountByAccident(t *testing.T) {
	e := newMemberSite(t)
	session := e.signIn(t)
	page := e.do(http.MethodGet, "/account", "", session).Body.String()
	if strings.Contains(page, "/account/delete") || strings.Contains(page, "ลบบัญชี") {
		t.Fatal("the account page must not offer deletion")
	}
	e.do(http.MethodPost, "/account/delete", "confirm=yes", session)
	if !strings.Contains(e.do(http.MethodGet, "/account", "", session).Body.String(), "ออกจากระบบ") {
		t.Fatal("the old address must not delete the account")
	}
	for path, want := range map[string]string{"/privacy": "ถ้าต้องการลบบัญชี แจ้งทีมงาน", "/terms": "ถ้าต้องการลบบัญชี แจ้งทีมงาน"} {
		if body := get(e.site, path).Body.String(); !strings.Contains(body, want) || strings.Contains(body, "ลบบัญชีเองได้") {
			t.Errorf("%s should tell members to ask staff", path)
		}
	}
	rec := e.do(http.MethodPost, "/account/logout", "", session)
	if rec.Header().Get("Location") != "/account?notice=signed_out" {
		t.Fatalf("logout = %s", rec.Header().Get("Location"))
	}
	if !strings.Contains(e.do(http.MethodGet, "/account?notice=signed_out", "").Body.String(), "ออกจากระบบแล้ว") {
		t.Fatal("sign-out notice should show")
	}
}

func TestHomeShowsHowManyPeopleSignedUp(t *testing.T) {
	e := newMemberSite(t)
	home := func(path string) string { return e.do(http.MethodGet, path, "").Body.String() }
	if strings.Contains(home("/"), "data-member-count") {
		t.Fatal("the count must stay hidden while nobody has signed up")
	}
	e.signIn(t)
	e.subject = "43"
	session := e.signIn(t)
	e.signIn(t)
	if body := home("/"); !strings.Contains(body, "มีคนสมัครใช้บริการแล้ว 2 คน") {
		t.Fatal("home should count each member once")
	}
	for _, path := range []string{"/guide", "/privacy", "/account"} {
		if strings.Contains(home(path), "data-member-count") {
			t.Fatalf("%s should not show the member count", path)
		}
	}
	values, _ := e.settings.Get(context.Background())
	save := func(show bool, minimum int) {
		values.ShowMembers, values.MembersMin = show, minimum
		if err := e.settings.Save(context.Background(), values); err != nil {
			t.Fatal(err)
		}
	}
	save(true, 3)
	if strings.Contains(home("/"), "data-member-count") {
		t.Fatal("the count must wait for the minimum the owner set")
	}
	save(false, 1)
	if strings.Contains(home("/"), "data-member-count") {
		t.Fatal("the owner switched the count off")
	}
	save(true, 2)
	if rec := e.do(http.MethodGet, "/", ""); !strings.Contains(rec.Body.String(), "มีคนสมัครใช้บริการแล้ว 2 คน") {
		t.Fatal("the count should show from the minimum")
	}
	values.MembersAdjust = 30
	save(true, 1)
	if !strings.Contains(home("/"), "มีคนสมัครใช้บริการแล้ว 32 คน") {
		t.Fatal("the owner's adjustment should be part of the count")
	}
	values.MembersAdjust = 0
	save(true, 1)
	req := httptest.NewRequest(http.MethodGet, "/account", nil)
	req.AddCookie(session)
	member, _ := e.members.Current(req)
	if err := e.members.DeleteAccount(context.Background(), member.Code); err != nil {
		t.Fatal(err)
	}
	if body := home("/"); !strings.Contains(body, "มีคนสมัครใช้บริการแล้ว 1 คน") {
		t.Fatal("a deleted account should leave the count")
	}
}

func chatPost(e *memberSite, body string, site string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/chat/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", site)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.site.ServeHTTP(rec, req)
	return rec
}

func TestChatWidgetSendsAndReadsMessages(t *testing.T) {
	e := newMemberSite(t)
	home := get(e.site, "/").Body.String()
	if !strings.Contains(home, "data-chat-launcher") || !strings.Contains(home, "แชทกับเรา") {
		t.Fatal("pages should carry the chat launcher")
	}
	rec := chatPost(e, `{"body":"สวัสดีครับ"}`, "same-origin")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("send = %d %s", rec.Code, rec.Body)
	}
	cookie := setCookie(rec, chat.Cookie)
	if cookie == nil || !cookie.HttpOnly {
		t.Fatalf("chat cookie = %+v", cookie)
	}
	read := e.do(http.MethodGet, "/chat/messages?after=0", "", cookie)
	var body struct {
		Active   bool `json:"active"`
		Messages []struct {
			From string `json:"from"`
			Body string `json:"body"`
		} `json:"messages"`
	}
	json.Unmarshal(read.Body.Bytes(), &body)
	if !body.Active || len(body.Messages) != 1 || body.Messages[0].Body != "สวัสดีครับ" || body.Messages[0].From != "visitor" {
		t.Fatalf("read = %s", read.Body)
	}
	if !strings.Contains(e.do(http.MethodGet, "/", "", cookie).Body.String(), `data-chat-active="1"`) {
		t.Error("pages should know the visitor has a conversation")
	}
	if rec := chatPost(e, `{"body":"hi"}`, "cross-site"); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site chat = %d", rec.Code)
	}
	if rec := chatPost(e, `{"body":"hi","name":"x"}`, "same-origin"); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown fields = %d", rec.Code)
	}
	if rec := chatPost(e, `{"body":"  "}`, "same-origin"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "empty") {
		t.Errorf("empty = %d %s", rec.Code, rec.Body)
	}

	values, _ := e.settings.Get(context.Background())
	values.ChatEnabled = false
	e.settings.Save(context.Background(), values)
	if rec := chatPost(e, `{"body":"hi"}`, "same-origin"); rec.Code != http.StatusForbidden {
		t.Errorf("chat while switched off = %d", rec.Code)
	}
	if strings.Contains(get(e.site, "/").Body.String(), "data-chat-launcher") {
		t.Error("switched-off chat should not render")
	}
}

func TestSponsorRailShowsAdsOrAnInvitation(t *testing.T) {
	e := newMemberSite(t)
	body := get(e.site, "/guide").Body.String()
	for _, want := range []string{`data-ad-zone="right"`, "พื้นที่โฆษณา", "สนใจลงโฆษณากับเรา ติดต่อ support", `href="tel:0900000000"`, "data-dismiss"} {
		if !strings.Contains(body, want) {
			t.Errorf("empty sponsor slot should contain %q", want)
		}
	}
	png := []byte("\x89PNG\r\n\x1a\n0000")
	id, _ := e.store.CreateSponsorAd(context.Background(), storage.SponsorAd{Title: "ร้านทดสอบ", LinkURL: "https://shop.example/", Image: png, ImageType: "image/png", Active: true, CreatedAt: time.Now()})
	e.store.AddAdPlacement(context.Background(), storage.AdPlacement{Kind: "sponsor", AdID: id, Page: "*", Zone: "right", CreatedAt: time.Now()})
	body = get(e.site, "/").Body.String()
	if !strings.Contains(body, `alt="ร้านทดสอบ"`) || !strings.Contains(body, `rel="sponsored noopener noreferrer"`) || strings.Contains(body, "พื้นที่โฆษณา") {
		t.Fatal("an active sponsor ad should replace the invitation")
	}
	img := get(e.site, "/media/sponsor/"+itoa(id))
	if img.Code != http.StatusOK || img.Header().Get("Content-Type") != "image/png" || img.Body.String() != string(png) {
		t.Fatalf("image = %d %q", img.Code, img.Header().Get("Content-Type"))
	}
	e.store.SetSponsorAdActive(context.Background(), id, false, time.Now())
	if get(e.site, "/media/sponsor/"+itoa(id)).Code != http.StatusNotFound {
		t.Error("inactive ads must not be served")
	}
	if track := get(e.site, "/track/").Body.String(); strings.Contains(track, "sponsor") || strings.Contains(track, "chat") {
		t.Error("the tracking app must stay free of ads and chat")
	}
}

func TestClosedSponsorStaysClosedAndTheAppGetsTheSameSiteInfo(t *testing.T) {
	e := newMemberSite(t)
	closed := &http.Cookie{Name: AdsClosedCookie, Value: "ad.sponsor"}
	for _, path := range []string{"/", "/guide", "/privacy", "/account"} {
		if body := get(e.site, path, closed).Body.String(); strings.Contains(body, `data-ad-zone="right"`) {
			t.Errorf("%s should not show a sponsor box the visitor closed", path)
		}
		if body := get(e.site, path).Body.String(); !strings.Contains(body, `data-dismissible="sponsor"`) {
			t.Errorf("%s should tell the script which box is closed", path)
		}
	}

	info := e.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	if !info.MembersEnabled || info.SignedIn || info.Chat == nil || info.Chat.Active {
		t.Fatalf("unexpected site info: %+v", info)
	}
	if s := info.Support; s == nil || s.Phone != "090-000-0000" || s.Tel != "tel:0900000000" || s.Hours != "09.00–17.00" || s.Days != "mon-sat" {
		t.Fatalf("support = %+v", info.Support)
	}
	if z := info.Zones["right"]; z == nil || len(z.Items) != 0 || z.Close != "sponsor" {
		t.Fatalf("without an active ad the app should get the invitation: %+v", info.Zones)
	}
	png := []byte("\x89PNG\r\n\x1a\n0000")
	ctx := context.Background()
	id, _ := e.store.CreateSponsorAd(ctx, storage.SponsorAd{Title: "ร้านทดสอบ", LinkURL: "https://shop.example/", Image: png, ImageType: "image/png", Active: true, CreatedAt: time.Now()})
	e.store.AddAdPlacement(ctx, storage.AdPlacement{Kind: "sponsor", AdID: id, Page: "*", Zone: "right", CreatedAt: time.Now()})
	info = e.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	if z := info.Zones["right"]; z == nil || len(z.Items) != 1 || z.Items[0].Title != "ร้านทดสอบ" || z.Items[0].Link != "https://shop.example/" || !strings.HasPrefix(z.Items[0].ImageURL, "/media/sponsor/"+itoa(id)+"?v=") {
		t.Fatalf("zones = %+v", info.Zones)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	req.AddCookie(closed)
	if info := e.site.AppInfo(req); info.Zones["right"] != nil {
		t.Fatal("a closed sponsor box must stay closed in the app too")
	}
	raw, _ := json.Marshal(e.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil)))
	for _, want := range []string{`"imageUrl":"/media/sponsor/`, `"tel":"tel:0900000000"`, `"days":"mon-sat"`, `"chat":{"active":false}`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("site info JSON should contain %s: %s", want, raw)
		}
	}

	values, _ := e.settings.Get(context.Background())
	values.ChatEnabled = false
	e.settings.Save(context.Background(), values)
	if info := e.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil)); info.Chat != nil {
		t.Error("switched-off chat should not reach the app")
	}
}

func TestFooterShowsSupportContact(t *testing.T) {
	e := newMemberSite(t)
	body := get(e.site, "/privacy").Body.String()
	for _, want := range []string{"ติดต่อ support", `<a href="tel:0900000000">090-000-0000</a>`, "เวลา 09.00–17.00 วันจันทร์–เสาร์", "tb_session", "tb_chat"} {
		if !strings.Contains(body, want) {
			t.Errorf("privacy page should contain %q", want)
		}
	}
	en := get(e.site, "/", &http.Cookie{Name: LanguageCookie, Value: "en"}).Body.String()
	if !strings.Contains(en, "09.00–17.00, Monday–Saturday") {
		t.Error("support hours should be translated")
	}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
