package backoffice

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/hoststats"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

const base = "/trackbatch-admin"

func TestMain(m *testing.M) {
	hashIterations = 1000
	os.Exit(m.Run())
}

type office struct {
	t        *testing.T
	office   *Office
	store    *storage.Store
	settings *sitesettings.Service
	members  *members.Service
	chat     *chat.Service
	now      time.Time
	host     hoststats.Host
	backups  string
	quota    func() (ProviderQuota, error)
}

func newOffice(t *testing.T) *office {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "office.db")
	store, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	catalog, err := web.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	env := &office{t: t, store: store, settings: sitesettings.New(store), now: time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC), backups: t.TempDir()}
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "main.dart.js"), bytes.Repeat([]byte("a"), 3*1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(t.TempDir(), "server")
	if err := os.WriteFile(program, bytes.Repeat([]byte("p"), 1024*1024), 0o755); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return env.now }
	location := time.FixedZone("ICT", 7*3600)
	env.members = members.New(members.Options{Store: store, Settings: env.settings, Location: location})
	env.members.SetClock(clock)
	env.chat = chat.New(store, false)
	env.chat.SetClock(clock)
	values := sitesettings.Defaults()
	values.CreditPool = 1000
	values.Packages = []sitesettings.Package{{Credits: 100, PriceBaht: 99}}
	if err := env.settings.Save(ctx, values); err != nil {
		t.Fatal(err)
	}
	env.office, err = New(Options{
		Base: base, Store: store, Members: env.members, Settings: env.settings, Chat: env.chat, Catalog: catalog,
		ClientKey: func(*http.Request) string { return "client" }, Location: location,
		DatabasePath: dbPath, WebDir: webDir, BackupDir: env.backups, ProgramPath: program, StartedAt: env.now.Add(-3 * time.Hour),
		Host: func() hoststats.Host { return env.host },
		ProviderQuota: func(context.Context) (ProviderQuota, error) {
			if env.quota == nil {
				return ProviderQuota{Total: 1000, Remaining: 1000}, nil
			}
			return env.quota()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	env.office.SetClock(clock)
	return env
}

func (e *office) addUser(username, password, role string) storage.AdminUser {
	e.t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		e.t.Fatal(err)
	}
	user, err := e.store.CreateAdmin(context.Background(), username, hash, role, e.now)
	if err != nil {
		e.t.Fatal(err)
	}
	return user
}

func (e *office) do(method, path string, form url.Values, session *http.Cookie) *httptest.ResponseRecorder {
	e.t.Helper()
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	if session != nil {
		req.AddCookie(session)
	}
	rec := httptest.NewRecorder()
	e.office.ServeHTTP(rec, req)
	return rec
}

func (e *office) login(username, password string) (*http.Cookie, *httptest.ResponseRecorder) {
	e.t.Helper()
	rec := e.do(http.MethodPost, base+"/login", url.Values{"username": {username}, "password": {password}}, nil)
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookie && c.Value != "" {
			return c, rec
		}
	}
	return nil, rec
}

func (e *office) mustLogin(username, password string) *http.Cookie {
	e.t.Helper()
	cookie, rec := e.login(username, password)
	if cookie == nil {
		e.t.Fatalf("login %s failed: %d %s", username, rec.Code, rec.Body.String())
	}
	return cookie
}

func location(rec *httptest.ResponseRecorder) string {
	return rec.Header().Get("Location")
}

func TestSignedOutVisitorsOnlySeeTheLoginPage(t *testing.T) {
	env := newOffice(t)

	rec := env.do(http.MethodGet, base, nil, nil)
	if rec.Code != http.StatusMovedPermanently || location(rec) != base+"/" {
		t.Fatalf("bare base path = %d %q", rec.Code, location(rec))
	}
	for _, path := range []string{"/", "/credits", "/members", "/members/ABCD2345", "/log", "/sales", "/sales/1", "/chat", "/ads", "/server", "/system", "/settings", "/users", "/password"} {
		rec := env.do(http.MethodGet, base+path, nil, nil)
		if rec.Code != http.StatusSeeOther || location(rec) != base+"/login" {
			t.Fatalf("GET %s signed out = %d %q", path, rec.Code, location(rec))
		}
	}
	for _, path := range []string{"/credits/grant", "/members/ABCD2345/compensate"} {
		if rec := env.do(http.MethodPost, base+path, url.Values{"code": {"X"}}, nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("signed-out POST %s = %d", path, rec.Code)
		}
	}

	rec = env.do(http.MethodGet, base+"/login", nil, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `action="`+base+`/login"`) || strings.Contains(body, "register") {
		t.Fatalf("login page = %d\n%s", rec.Code, body)
	}
	h := rec.Header()
	if h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") != "noindex, nofollow" || h.Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("login headers = %v", h)
	}
	if strings.Contains(body, " style=") {
		t.Fatal("inline styles break the CSP")
	}
	if rec := env.do(http.MethodGet, base+"/static/admin.css", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("admin.css = %d", rec.Code)
	}
}

func TestLoginLocksAfterRepeatedFailures(t *testing.T) {
	env := newOffice(t)
	env.addUser("OwnerOne", "correct horse battery", RoleOwner)

	for i := 0; i < maxFailures; i++ {
		if cookie, rec := env.login("ownerone", "wrong password!"); cookie != nil || rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d", i, rec.Code)
		}
	}
	if cookie, rec := env.login("OwnerOne", "correct horse battery"); cookie != nil || rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked account must refuse even the right password, got %d", rec.Code)
	}
	env.now = env.now.Add(lockoutPeriod + time.Minute)
	cookie, rec := env.login("ownerone", "correct horse battery")
	if cookie == nil || rec.Code != http.StatusSeeOther || location(rec) != base+"/" {
		t.Fatalf("login after lockout = %d %q", rec.Code, location(rec))
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != base {
		t.Fatalf("session cookie = %+v", cookie)
	}
	if cookie, rec := env.login("nobody", "whatever12345"); cookie != nil || rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown user = %d", rec.Code)
	}

	rec = env.do(http.MethodGet, base+"/", nil, cookie)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "OwnerOne") {
		t.Fatalf("dashboard = %d", rec.Code)
	}
	env.do(http.MethodPost, base+"/logout", url.Values{}, cookie)
	if rec := env.do(http.MethodGet, base+"/", nil, cookie); rec.Code != http.StatusSeeOther {
		t.Fatalf("session should end on logout, got %d", rec.Code)
	}
}

func TestRolesLimitWhatStaffCanOpen(t *testing.T) {
	env := newOffice(t)
	env.addUser("owner", "owner password", RoleOwner)
	env.addUser("admin", "admin password", RoleAdmin)
	env.addUser("support", "support password", RoleSupport)
	owner := env.mustLogin("owner", "owner password")
	admin := env.mustLogin("admin", "admin password")
	support := env.mustLogin("support", "support password")

	cases := []struct {
		session *http.Cookie
		path    string
		want    int
	}{
		{owner, "/settings", http.StatusOK},
		{owner, "/users", http.StatusOK},
		{admin, "/credits", http.StatusOK},
		{admin, "/sales", http.StatusOK},
		{support, "/sales", http.StatusForbidden},
		{support, "/sales/1", http.StatusForbidden},
		{admin, "/ads", http.StatusOK},
		{admin, "/server", http.StatusOK},
		{support, "/server", http.StatusForbidden},
		{admin, "/system", http.StatusOK},
		{support, "/system", http.StatusForbidden},
		{admin, "/settings", http.StatusForbidden},
		{admin, "/users", http.StatusForbidden},
		{support, "/chat", http.StatusOK},
		{support, "/password", http.StatusOK},
		{support, "/credits", http.StatusForbidden},
		{support, "/ads", http.StatusForbidden},
	}
	for _, c := range cases {
		if rec := env.do(http.MethodGet, base+c.path, nil, c.session); rec.Code != c.want {
			t.Fatalf("GET %s = %d, want %d", c.path, rec.Code, c.want)
		}
	}
	if rec := env.do(http.MethodPost, base+"/settings", url.Values{"credit_expiry_months": {"12"}}, admin); rec.Code != http.StatusForbidden {
		t.Fatalf("admin saving settings = %d", rec.Code)
	}
	body := env.do(http.MethodGet, base+"/", nil, support).Body.String()
	if strings.Contains(body, base+"/credits") || !strings.Contains(body, base+"/chat") {
		t.Fatal("support nav should only show what support can open")
	}
}

func TestStaffAddAndRevokeCustomerCredits(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	user := env.addUser("admin", "admin password", RoleAdmin)
	session := env.mustLogin("admin", "admin password")
	member, err := env.store.CreateMember(ctx, "google-key", "ABCD2345", env.now)
	if err != nil {
		t.Fatal(err)
	}

	rec := env.do(http.MethodPost, base+"/credits/grant", url.Values{"code": {"abcd-2345"}, "package": {"100"}}, session)
	if rec.Code != http.StatusSeeOther || !strings.Contains(location(rec), "ok=granted") {
		t.Fatalf("grant package = %d %q", rec.Code, location(rec))
	}
	rec = env.do(http.MethodPost, base+"/credits/grant", url.Values{"code": {"ABCD2345"}, "package": {"custom"}, "credits": {"5"}, "amount": {"12.50"}}, session)
	if !strings.Contains(location(rec), "ok=granted") {
		t.Fatalf("grant custom = %q", location(rec))
	}
	balance, _ := env.store.CreditBalance(ctx, member.ID, env.now)
	if balance.Credits != 105 {
		t.Fatalf("balance = %+v", balance)
	}
	lots, _ := env.store.MemberLots(ctx, member.ID, 10)
	if len(lots) != 2 || lots[0].AdminName != user.Username || lots[0].AmountSatang != 1250 || lots[1].AmountSatang != 9900 {
		t.Fatalf("lots = %+v", lots)
	}

	for _, c := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"code": {"ZZZZ9999"}, "package": {"100"}}, "err=unknown_member"},
		{url.Values{"code": {"ABCD2345"}, "package": {"999"}}, "err=bad_amount"},
		{url.Values{"code": {"ABCD2345"}, "package": {"custom"}, "credits": {"-3"}}, "err=bad_amount"},
	} {
		if rec := env.do(http.MethodPost, base+"/credits/grant", c.form, session); !strings.Contains(location(rec), c.want) {
			t.Fatalf("grant %v = %q, want %s", c.form, location(rec), c.want)
		}
	}

	page := env.do(http.MethodGet, base+"/credits?code=abcd-2345", nil, session).Body.String()
	if !strings.Contains(page, "ABCD2345") || !strings.Contains(page, "105") {
		t.Fatalf("lookup page does not show the member:\n%s", page)
	}

	rec = env.do(http.MethodPost, base+"/credits/revoke", url.Values{"lot": {itoa(lots[0].ID)}, "code": {"ABCD2345"}}, session)
	if !strings.Contains(location(rec), "ok=revoked") {
		t.Fatalf("revoke = %q", location(rec))
	}
	if balance, _ := env.store.CreditBalance(ctx, member.ID, env.now); balance.Credits != 100 {
		t.Fatalf("balance after revoke = %+v", balance)
	}
}

func TestSalesPastThePoolShowHowMuchToBuy(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	env.addUser("admin", "admin password", RoleAdmin)
	session := env.mustLogin("admin", "admin password")
	if _, err := env.store.CreateMember(ctx, "google-key", "ABCD2345", env.now); err != nil {
		t.Fatal(err)
	}
	alert := "ขายเกินโควตาแล้ว ซื้อจาก 17TRACK เพิ่มอย่างน้อย 200 เลข แล้วบวกโควตาในหน้าตั้งค่า"

	page := env.do(http.MethodGet, base+"/credits", nil, session).Body.String()
	if !strings.Contains(page, `<div class="stat" data-for-sale="1000">`) || strings.Contains(page, "data-pool-over") {
		t.Fatalf("within the pool the card shows what is left and no warning:\n%s", page)
	}

	rec := env.do(http.MethodPost, base+"/credits/grant", url.Values{"code": {"ABCD2345"}, "package": {"custom"}, "credits": {"1200"}}, session)
	if !strings.Contains(location(rec), "ok=granted") {
		t.Fatalf("a grant past the pool should go through: %q", location(rec))
	}
	page = env.do(http.MethodGet, base+"/credits", nil, session).Body.String()
	for _, want := range []string{
		`<div class="stat needs-action" data-for-sale="-200">`, "<strong>-200</strong>", "ขายแล้ว 1,200 จากโควตา 1,000",
		`<small class="stat-alert" data-pool-over>` + alert + `</small>`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("missing %q on the credits page:\n%s", want, page)
		}
	}

	dashboard := env.do(http.MethodGet, base+"/", nil, session).Body.String()
	for _, want := range []string{`<p class="chart-alert" data-chart-alert>` + alert + `</p>`, "ยังขายได้: -200 เครดิต"} {
		if !strings.Contains(dashboard, want) {
			t.Fatalf("missing %q on the dashboard:\n%s", want, dashboard)
		}
	}
}

func TestOwnerChangesPaymentAndSupportSettings(t *testing.T) {
	env := newOffice(t)
	env.addUser("owner", "owner password", RoleOwner)
	session := env.mustLogin("owner", "owner password")
	form := url.Values{
		"auto_top_up": {"1"}, "chat_enabled": {"1"}, "promptpay_account": {"0812345678"}, "promptpay_name": {"Test Shop"},
		"packages": {"100:99, 500:399"}, "credit_pool": {"2000"}, "custom_min": {"80"}, "credit_expiry_months": {"6"},
		"support_phone": {"090-000-0000"}, "support_hours": {"09.00–17.00"}, "support_days": {sitesettings.DaysMonSat},
		"receipt_name": {" Test Shop Co. "}, "receipt_address": {" 1 Test Road \r\n\r\n Bangkok 10100 "}, "receipt_tax_id": {"0105500000000"},
		"number_cost": {"0.7825"}, "free_numbers": {"200"}, "other_costs": {"350"},
		"show_members": {"1"}, "members_min": {"50"}, "members_adjust": {"-2"},
	}
	rec := env.do(http.MethodPost, base+"/settings", form, session)
	if !strings.Contains(location(rec), "ok=saved") {
		t.Fatalf("save = %d %q", rec.Code, location(rec))
	}
	values, _ := env.settings.Get(context.Background())
	if !values.AutoTopUp || values.PromptPayAccount != "0812345678" || len(values.Packages) != 2 || values.CreditPool != 2000 ||
		values.CreditExpiryMonths != 6 || values.SupportPhone != "090-000-0000" || !values.ChatEnabled || values.CustomMinCredits != 80 ||
		values.ReceiptName != "Test Shop Co." || values.ReceiptAddress != "1 Test Road\nBangkok 10100" || values.ReceiptTaxID != "0105500000000" ||
		values.NumberCost != 7825 || values.FreeNumbers != 200 || values.OtherCostsBaht != 350 || !values.ShowMembers || values.MembersMin != 50 || values.MembersAdjust != -2 {
		t.Fatalf("saved values = %+v", values)
	}

	form.Del("auto_top_up")
	form.Del("chat_enabled")
	form.Del("show_members")
	env.do(http.MethodPost, base+"/settings", form, session)
	if values, _ := env.settings.Get(context.Background()); values.AutoTopUp || values.ChatEnabled || values.ShowMembers {
		t.Fatalf("unchecked boxes should switch off, got %+v", values)
	}

	bad := url.Values{}
	for k, v := range form {
		bad[k] = v
	}
	bad.Set("custom_min", "-5")
	if rec := env.do(http.MethodPost, base+"/settings", bad, session); !strings.Contains(location(rec), "err=bad_settings") {
		t.Fatalf("a negative custom minimum = %q", location(rec))
	}
	bad.Set("custom_min", "80")
	for field, value := range map[string]string{"number_cost": "0.78251", "free_numbers": "-1", "other_costs": "1.5", "members_min": "0", "members_adjust": "2.5"} {
		kept := bad.Get(field)
		bad.Set(field, value)
		if rec := env.do(http.MethodPost, base+"/settings", bad, session); !strings.Contains(location(rec), "err=bad_settings") {
			t.Fatalf("%s=%s was accepted: %q", field, value, location(rec))
		}
		bad.Set(field, kept)
	}
	bad.Set("packages", "lots")
	if rec := env.do(http.MethodPost, base+"/settings", bad, session); !strings.Contains(location(rec), "err=bad_packages") {
		t.Fatalf("bad packages = %q", location(rec))
	}
	bad.Set("packages", "100:99")
	bad.Set("receipt_address", strings.Repeat("ก", sitesettings.MaxReceiptAddress+1))
	if rec := env.do(http.MethodPost, base+"/settings", bad, session); !strings.Contains(location(rec), "err=bad_settings") {
		t.Fatalf("a too long receipt address = %q", location(rec))
	}
	bad.Set("receipt_address", "")
	bad.Set("packages", "")
	bad.Set("credit_expiry_months", "0")
	if rec := env.do(http.MethodPost, base+"/settings", bad, session); !strings.Contains(location(rec), "err=bad_settings") {
		t.Fatalf("bad expiry = %q", location(rec))
	}
	page := env.do(http.MethodGet, base+"/settings", nil, session).Body.String()
	if !strings.Contains(page, `value="0812345678"`) || !strings.Contains(page, "100:99, 500:399") || !strings.Contains(page, ">1 Test Road\nBangkok 10100</textarea>") || !strings.Contains(page, `value="0.7825"`) {
		t.Fatalf("settings page does not show saved values:\n%s", page)
	}
}

func TestOwnerManagesStaffAccounts(t *testing.T) {
	env := newOffice(t)
	ctx := context.Background()
	owner := env.addUser("owner", "owner password", RoleOwner)
	session := env.mustLogin("owner", "owner password")

	for _, c := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"username": {"helper"}, "password": {"helper password"}, "role": {RoleSupport}}, "ok=user_created"},
		{url.Values{"username": {"HELPER"}, "password": {"helper password"}, "role": {RoleSupport}}, "err=duplicate"},
		{url.Values{"username": {"x"}, "password": {"helper password"}, "role": {RoleSupport}}, "err=bad_username"},
		{url.Values{"username": {"other"}, "password": {"short"}, "role": {RoleSupport}}, "err=weak_password"},
		{url.Values{"username": {"other"}, "password": {"helper password"}, "role": {"root"}}, "err=bad_role"},
	} {
		if rec := env.do(http.MethodPost, base+"/users", c.form, session); !strings.Contains(location(rec), c.want) {
			t.Fatalf("create %v = %q, want %s", c.form, location(rec), c.want)
		}
	}
	helper, ok, _ := env.store.AdminByUsername(ctx, "helper")
	if !ok || helper.Role != RoleSupport || strings.Contains(helper.PasswordHash, "helper password") {
		t.Fatalf("helper = %+v", helper)
	}
	helperSession := env.mustLogin("helper", "helper password")

	if rec := env.do(http.MethodPost, base+"/users/"+itoa(owner.ID), url.Values{"role": {RoleAdmin}}, session); !strings.Contains(location(rec), "err=self") {
		t.Fatalf("demoting yourself = %q", location(rec))
	}
	if rec := env.do(http.MethodPost, base+"/users/"+itoa(owner.ID), url.Values{"role": {RoleOwner}, "disabled": {"1"}}, session); !strings.Contains(location(rec), "err=self") {
		t.Fatalf("disabling yourself = %q", location(rec))
	}
	if rec := env.do(http.MethodPost, base+"/users/"+itoa(helper.ID), url.Values{"role": {"root"}}, session); !strings.Contains(location(rec), "err=bad_role") {
		t.Fatalf("bad role = %q", location(rec))
	}

	if rec := env.do(http.MethodPost, base+"/users/"+itoa(helper.ID)+"/password", url.Values{"password": {"brand new password"}}, session); !strings.Contains(location(rec), "ok=password_reset") {
		t.Fatalf("reset = %q", location(rec))
	}
	if rec := env.do(http.MethodGet, base+"/chat", nil, helperSession); rec.Code != http.StatusSeeOther {
		t.Fatalf("a reset must sign the user out, got %d", rec.Code)
	}
	helperSession = env.mustLogin("helper", "brand new password")

	if rec := env.do(http.MethodPost, base+"/users/"+itoa(helper.ID), url.Values{"role": {RoleSupport}, "disabled": {"1"}}, session); !strings.Contains(location(rec), "ok=user_updated") {
		t.Fatalf("disable = %q", location(rec))
	}
	if rec := env.do(http.MethodGet, base+"/chat", nil, helperSession); rec.Code != http.StatusSeeOther {
		t.Fatalf("a disabled user must be signed out, got %d", rec.Code)
	}
	if cookie, _ := env.login("helper", "brand new password"); cookie != nil {
		t.Fatal("a disabled user must not sign in")
	}
}

func TestStaffChangeTheirOwnPassword(t *testing.T) {
	env := newOffice(t)
	env.addUser("admin", "first password", RoleAdmin)
	session := env.mustLogin("admin", "first password")
	other := env.mustLogin("admin", "first password")

	for _, c := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"current": {"nope nope nope"}, "password": {"second password"}, "confirm": {"second password"}}, "err=wrong_password"},
		{url.Values{"current": {"first password"}, "password": {"second password"}, "confirm": {"second passwordX"}}, "err=mismatch"},
		{url.Values{"current": {"first password"}, "password": {"short"}, "confirm": {"short"}}, "err=weak_password"},
		{url.Values{"current": {"first password"}, "password": {"second password"}, "confirm": {"second password"}}, "ok=password_changed"},
	} {
		if rec := env.do(http.MethodPost, base+"/password", c.form, session); !strings.Contains(location(rec), c.want) {
			t.Fatalf("change %v = %q, want %s", c.form, location(rec), c.want)
		}
	}
	if rec := env.do(http.MethodGet, base+"/", nil, session); rec.Code != http.StatusOK {
		t.Fatalf("the current session should stay, got %d", rec.Code)
	}
	if rec := env.do(http.MethodGet, base+"/", nil, other); rec.Code != http.StatusSeeOther {
		t.Fatalf("other sessions should end, got %d", rec.Code)
	}
	if cookie, _ := env.login("admin", "first password"); cookie != nil {
		t.Fatal("the old password must stop working")
	}
	env.mustLogin("admin", "second password")
}

func TestStaffAnswerVisitorChats(t *testing.T) {
	env := newOffice(t)
	env.addUser("support", "support password", RoleSupport)
	session := env.mustLogin("support", "support password")

	visitorReq := httptest.NewRequest(http.MethodPost, "/chat/messages", nil)
	visitorRec := httptest.NewRecorder()
	if _, err := env.chat.Send(visitorRec, visitorReq, "visitor", 0, "สวัสดีครับ เติมเครดิตยังไง"); err != nil {
		t.Fatal(err)
	}
	visitorCookie := visitorRec.Result().Cookies()[0]
	thread, _ := env.chat.Thread(withCookie(visitorCookie))

	list := env.do(http.MethodGet, base+"/chat", nil, session).Body.String()
	if !strings.Contains(list, "สวัสดีครับ เติมเครดิตยังไง") || !strings.Contains(list, `data-unread>1<`) {
		t.Fatalf("chat list:\n%s", list)
	}
	page := env.do(http.MethodGet, base+"/chat/"+itoa(thread.ID), nil, session).Body.String()
	if !strings.Contains(page, "สวัสดีครับ เติมเครดิตยังไง") {
		t.Fatalf("thread page:\n%s", page)
	}
	if unread, _ := env.chat.Unread(context.Background()); unread != 0 {
		t.Fatalf("opening a thread should mark it read, unread = %d", unread)
	}

	if rec := env.do(http.MethodPost, base+"/chat/"+itoa(thread.ID)+"/reply", url.Values{"body": {"  "}}, session); !strings.Contains(location(rec), "err=empty") {
		t.Fatalf("empty reply = %q", location(rec))
	}
	rec := env.do(http.MethodPost, base+"/chat/"+itoa(thread.ID)+"/reply", url.Values{"body": {"โอนแล้วส่งสลิปพร้อมรหัสสมาชิกได้เลยครับ"}}, session)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("reply = %d", rec.Code)
	}
	messages, _, _ := env.chat.VisitorMessages(withCookie(visitorCookie), 0)
	if len(messages) != 2 || messages[1].Sender != storage.SenderAdmin || messages[1].AdminName != "support" {
		t.Fatalf("visitor sees = %+v", messages)
	}

	rec = env.do(http.MethodGet, base+"/chat/"+itoa(thread.ID)+"/messages?after="+itoa(messages[0].ID), nil, session)
	var poll struct {
		Messages []struct {
			ID   int64  `json:"id"`
			From string `json:"from"`
			Body string `json:"body"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &poll); err != nil || len(poll.Messages) != 1 || poll.Messages[0].From != "admin" {
		t.Fatalf("poll = %s, %v", rec.Body.String(), err)
	}
	if rec := env.do(http.MethodGet, base+"/chat/"+itoa(thread.ID)+"/messages", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out poll = %d", rec.Code)
	}

	env.do(http.MethodPost, base+"/chat/"+itoa(thread.ID)+"/status", url.Values{"status": {storage.ChatClosed}}, session)
	if closed := env.do(http.MethodGet, base+"/chat?status=closed", nil, session).Body.String(); !strings.Contains(closed, "/chat/"+itoa(thread.ID)) {
		t.Fatal("closed thread should be listed under closed")
	}
}

func TestStaffSeeServerStatus(t *testing.T) {
	env := newOffice(t)
	env.addUser("owner", "owner password", RoleOwner)
	env.addUser("support", "support password", RoleSupport)
	owner := env.mustLogin("owner", "owner password")
	support := env.mustLogin("support", "support password")
	const gb = uint64(1 << 30)
	env.host = hoststats.Host{
		Disk:   hoststats.Usage{Total: 57 * gb, Used: 5 * gb, Free: 45 * gb},
		Memory: hoststats.Usage{Total: 4 * gb, Used: gb, Free: 3 * gb},
		Load:   0.5, LoadKnown: true, CPUs: 2, Uptime: 26*time.Hour + 5*time.Minute,
	}
	env.backup("trackbatch-20261208-0230.db.gz", 2048, env.now.Add(-30*time.Minute))
	env.backup("trackbatch-20261207-0230.db.gz", 1024, env.now.Add(-24*time.Hour-30*time.Minute))
	env.backup("notes.txt", 99, env.now)

	page := func(session *http.Cookie) string {
		t.Helper()
		rec := env.do(http.MethodGet, base+"/server", nil, session)
		if rec.Code != http.StatusOK {
			t.Fatalf("server page = %d", rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, " style=") {
			t.Fatal("inline styles break the CSP")
		}
		return body
	}
	expect := func(body string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Fatalf("server page lacks %q\n%s", want, body)
			}
		}
	}

	body := page(owner)
	expect(body,
		`data-server-level="ok"`, "ทุกอย่างปกติ", `data-refresh="60"`,
		`<li class="meter level-ok" data-gauge="disk">`, "10%", "ใช้ 5.0 GB จาก 57 GB", "45 GB", "จาก 57 GB",
		`<li class="meter level-ok" data-gauge="memory">`, "25%", "ใช้ 1.0 GB จาก 4.0 GB",
		`<li class="meter level-ok" data-gauge="cpu">`, "ค่าเฉลี่ย 0.50", "2 คอร์",
		"1 วัน 2 ชม.", "3 ชม. 0 นาที",
		`data-backup-state="fresh"`, "สำรองล่าสุดเมื่อ 30 นาที ที่แล้ว", "ตอนนี้มี 2 ไฟล์ รวม 3.0 KB",
		`data-part="web"`, "3.0 MB", `data-part="program"`, `data-part="database"`, `data-part="backups"`,
		`<svg width="10.0%" height="10">`, `<svg width="100.0%" height="12">`, `<svg width="33.3%" height="12">`, "1.0 MB",
	)
	if web, program, db := strings.Index(body, `data-part="web"`), strings.Index(body, `data-part="program"`), strings.Index(body, `data-part="database"`); web > program || program > db {
		t.Fatal("storage parts should be listed largest first")
	}

	env.host.Disk = hoststats.Usage{Total: 57 * gb, Used: 47 * gb, Free: 10 * gb}
	env.host.Memory = hoststats.Usage{Total: 4 * gb, Used: 37 * gb / 10, Free: 3 * gb / 10}
	env.backup("trackbatch-20261208-0230.db.gz", 2048, env.now.Add(-50*time.Hour))
	env.backup("trackbatch-20261207-0230.db.gz", 1024, env.now.Add(-74*time.Hour))
	expect(page(owner),
		`data-server-level="critical"`, "ต้องรีบแก้: ดิสก์, แรม, ไฟล์สำรอง",
		`<li class="meter level-warn" data-gauge="disk">`, `<li class="meter level-critical" data-gauge="memory">`,
		`data-backup-state="stale"`, "ไม่ได้สำรองมา 2 วัน 2 ชม. แล้ว",
	)

	env.host.Memory = hoststats.Usage{Total: 4 * gb, Used: gb, Free: 3 * gb}
	for _, name := range []string{"trackbatch-20261208-0230.db.gz", "trackbatch-20261207-0230.db.gz"} {
		if err := os.Remove(filepath.Join(env.backups, name)); err != nil {
			t.Fatal(err)
		}
	}
	expect(page(owner), `data-server-level="warn"`, "มีเรื่องที่ควรดู: ดิสก์, ไฟล์สำรอง", `data-backup-state="none"`)

	env.office.options.BackupDir = ""
	env.host = hoststats.Host{CPUs: 1}
	expect(page(owner),
		`data-server-level="unknown"`, "ยังอ่านข้อมูลเซิร์ฟเวอร์ไม่ได้", `data-backup-state="unset"`, "BACKUP_DIR",
		`<li class="meter level-unknown" data-gauge="disk">`, "อ่านได้เฉพาะบนเซิร์ฟเวอร์ Linux",
	)

	env.host.Disk = hoststats.Usage{Total: 57 * gb, Used: 5 * gb, Free: 45 * gb}
	dash := env.do(http.MethodGet, base+"/", nil, owner).Body.String()
	expect(dash, `href="`+base+`/server" data-server-tile`, "ดิสก์ 10% · แรม —")
	if body := env.do(http.MethodGet, base+"/", nil, support).Body.String(); strings.Contains(body, "data-server-tile") || strings.Contains(body, base+"/server") {
		t.Fatal("support must not see the server status")
	}
}

func (e *office) backup(name string, size int, at time.Time) {
	e.t.Helper()
	path := filepath.Join(e.backups, name)
	if err := os.WriteFile(path, bytes.Repeat([]byte("b"), size), 0o600); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		e.t.Fatal(err)
	}
}

func TestStaffUploadSponsorAds(t *testing.T) {
	env := newOffice(t)
	env.addUser("admin", "admin password", RoleAdmin)
	session := env.mustLogin("admin", "admin password")
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

	upload := func(title, link string, image []byte) *httptest.ResponseRecorder {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		mw.WriteField("title", title)
		mw.WriteField("link", link)
		part, _ := mw.CreateFormFile("image", "ad.png")
		part.Write(image)
		mw.Close()
		req := httptest.NewRequest(http.MethodPost, base+"/ads", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(session)
		rec := httptest.NewRecorder()
		env.office.ServeHTTP(rec, req)
		return rec
	}

	if rec := upload("Shop", "http://shop.example", png); !strings.Contains(location(rec), "err=bad_ad") {
		t.Fatalf("http link = %q", location(rec))
	}
	if rec := upload("Shop", "https://shop.example", []byte("<svg onload=alert(1)>")); !strings.Contains(location(rec), "err=bad_image") {
		t.Fatalf("svg = %q", location(rec))
	}
	if rec := upload("Shop", "https://shop.example", bytes.Repeat(png, 20000)); !strings.Contains(location(rec), "err=bad_image") {
		t.Fatalf("large image = %q", location(rec))
	}
	if rec := upload("Shop", "https://shop.example/promo", png); !strings.Contains(location(rec), "ok=ad_created") {
		t.Fatalf("upload = %q", location(rec))
	}
	ads, _ := env.store.SponsorAds(context.Background(), true)
	if len(ads) != 1 || ads[0].ImageType != "image/png" || ads[0].LinkURL != "https://shop.example/promo" {
		t.Fatalf("ads = %+v", ads)
	}
	id := itoa(ads[0].ID)
	if rec := env.do(http.MethodGet, base+"/ads/"+id+"/image", nil, session); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("preview = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	env.do(http.MethodPost, base+"/ads/"+id+"/toggle", url.Values{"active": {"0"}}, session)
	if ads, _ := env.store.SponsorAds(context.Background(), true); len(ads) != 0 {
		t.Fatal("hidden ad should not be active")
	}
	env.do(http.MethodPost, base+"/ads/"+id+"/delete", url.Values{}, session)
	if ads, _ := env.store.SponsorAds(context.Background(), false); len(ads) != 0 {
		t.Fatal("ad should be deleted")
	}
}

func TestPostsFromOtherSitesAreRefused(t *testing.T) {
	env := newOffice(t)
	env.addUser("owner", "owner password", RoleOwner)
	session := env.mustLogin("owner", "owner password")
	for _, path := range []string{"/login", "/settings", "/credits/grant", "/users"} {
		req := httptest.NewRequest(http.MethodPost, base+path, strings.NewReader("x=1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		req.AddCookie(session)
		rec := httptest.NewRecorder()
		env.office.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("cross-site POST %s = %d", path, rec.Code)
		}
	}
}

func TestPasswordHashesVerifyAndRejectTampering(t *testing.T) {
	hash, err := HashPassword("a long enough password")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "pbkdf2-sha256$") || strings.Contains(hash, "a long enough password") {
		t.Fatalf("hash = %q", hash)
	}
	if !CheckPassword(hash, "a long enough password") || CheckPassword(hash, "a long enough passwore") {
		t.Fatal("check password")
	}
	again, _ := HashPassword("a long enough password")
	if again == hash {
		t.Fatal("hashes must be salted")
	}
	for _, broken := range []string{"", "plain", "pbkdf2-sha256$x$y$z", strings.Replace(hash, "$1000$", "$1$", 1)} {
		if CheckPassword(broken, "a long enough password") {
			t.Fatalf("broken hash %q accepted", broken)
		}
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short passwords must be refused")
	}
}

func withCookie(c *http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/chat/messages", nil)
	req.AddCookie(c)
	return req
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}

func TestStaffPlaceAdsOnTheBoard(t *testing.T) {
	env := newOffice(t)
	env.office.options.GoogleAdsEnabled = true
	env.office.options.AdSenseClient = "ca-pub-1234567890123456"
	env.addUser("admin", "admin password", RoleAdmin)
	env.addUser("helper", "helper password", RoleSupport)
	session := env.mustLogin("admin", "admin password")
	ctx := context.Background()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("title", "Banner")
	mw.WriteField("link", "https://shop.example/")
	mw.WriteField("zone", "top")
	part, _ := mw.CreateFormFile("image", "ad.png")
	part.Write(append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...))
	mw.Close()
	req := httptest.NewRequest(http.MethodPost, base+"/ads", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(session)
	rec := httptest.NewRecorder()
	env.office.ServeHTTP(rec, req)
	if !strings.Contains(location(rec), "ok=ad_created") {
		t.Fatalf("upload = %q", location(rec))
	}
	sponsors, _ := env.store.SponsorAds(ctx, false)
	placed, _ := env.store.AdPlacements(ctx)
	if len(sponsors) != 1 || len(placed) != 1 || placed[0].Zone != "top" || placed[0].Page != "*" {
		t.Fatalf("upload with a zone should place the banner on every page: %+v", placed)
	}
	banner := "sponsor:" + itoa(sponsors[0].ID)

	for _, slot := range []string{"", "12ab", "123"} {
		if rec := env.do(http.MethodPost, base+"/ads/google", url.Values{"title": {"Unit"}, "slot": {slot}}, session); !strings.Contains(location(rec), "err=bad_google") {
			t.Errorf("slot %q = %q", slot, location(rec))
		}
	}
	if rec := env.do(http.MethodPost, base+"/ads/google", url.Values{"title": {"Home unit"}, "slot": {"1234567890"}}, session); !strings.Contains(location(rec), "ok=google_created") {
		t.Fatalf("google = %q", location(rec))
	}
	units, _ := env.store.GoogleAds(ctx)
	unit := "google:" + itoa(units[0].ID)

	place := func(ad, page, zone string) string {
		return location(env.do(http.MethodPost, base+"/ads/placements", url.Values{"ad": {ad}, "page": {page}, "zone": {zone}}, session))
	}
	for _, c := range []struct{ ad, page, zone, want string }{
		{unit, "track", "left", "err=google_track"},
		{unit, "home", "top", "err=zone_google"},
		{unit, "home", "corner", "ok=placed"},
		{banner, "all", "corner", "err=zone_google"},
		{banner, "guide", "corner", "ok=placed"},
		{banner, "home", "middle", "ok=placed"},
		{banner, "home", "nowhere", "err=bad_place"},
		{"sponsor:999", "home", "left", "err=bad_place"},
		{"video:1", "home", "left", "err=bad_place"},
	} {
		got := place(c.ad, c.page, c.zone)
		if !strings.Contains(got, c.want) {
			t.Errorf("place %s on %s/%s = %q, want %s", c.ad, c.page, c.zone, got, c.want)
		}
		if !strings.Contains(got, "#board") {
			t.Errorf("place should return to the board: %q", got)
		}
	}
	if got := place(banner, "home", "left"); !strings.Contains(got, "page=home") {
		t.Errorf("place should stay on the page tab: %q", got)
	}

	placed, _ = env.store.AdPlacements(ctx)
	ids := map[string]int64{}
	for _, p := range placed {
		ids[p.Kind+"/"+p.Page+"/"+p.Zone] = p.ID
	}
	move := func(key, zone string) string {
		return location(env.do(http.MethodPost, base+"/ads/placements/"+itoa(ids[key])+"/move", url.Values{"zone": {zone}, "page": {"home"}}, session))
	}
	if got := move("sponsor/home/left", "corner"); !strings.Contains(got, "err=zone_google") {
		t.Errorf("moving next to a Google unit = %q", got)
	}
	if got := move("google/home/corner", "bottom"); !strings.Contains(got, "ok=moved") {
		t.Errorf("move google = %q", got)
	}
	if got := move("sponsor/home/left", "corner"); !strings.Contains(got, "ok=moved") {
		t.Errorf("move into the freed corner = %q", got)
	}
	if got := move("sponsor/home/left", "sideways"); !strings.Contains(got, "err=bad_place") {
		t.Errorf("move to an unknown zone = %q", got)
	}

	home := env.do(http.MethodGet, base+"/ads?page=home", nil, session).Body.String()
	for _, want := range []string{`data-ad-board`, `data-zone="corner"`, `data-zone="middle"`, `data-placement="` + itoa(ids["sponsor/*/top"]) + `"`, "ทุกหน้า", `data-ad="` + unit + `"`, "Home unit", "ca-pub-1234567890123456"} {
		if !strings.Contains(home, want) {
			t.Errorf("home board should contain %s", want)
		}
	}
	all := env.do(http.MethodGet, base+"/ads?page=all", nil, session).Body.String()
	if strings.Contains(all, `data-placement="`+itoa(ids["sponsor/home/middle"])+`"`) {
		t.Error("the all-pages tab shows only all-page placements")
	}
	track := env.do(http.MethodGet, base+"/ads?page=track", nil, session).Body.String()
	if strings.Contains(track, `data-ad="`+unit+`"`) {
		t.Error("Google units cannot be dragged onto the tracking page")
	}

	if got := location(env.do(http.MethodPost, base+"/ads/placements/"+itoa(ids["sponsor/home/middle"])+"/delete", url.Values{"page": {"home"}}, session)); !strings.Contains(got, "ok=unplaced") {
		t.Errorf("unplace = %q", got)
	}
	env.do(http.MethodPost, base+"/ads/google/"+itoa(units[0].ID)+"/toggle", url.Values{"active": {"0"}}, session)
	if units, _ := env.store.GoogleAds(ctx); units[0].Active {
		t.Error("toggle should pause the unit")
	}
	env.do(http.MethodPost, base+"/ads/google/"+itoa(units[0].ID)+"/delete", url.Values{}, session)
	if units, _ := env.store.GoogleAds(ctx); len(units) != 0 {
		t.Error("unit should be deleted")
	}
	placed, _ = env.store.AdPlacements(ctx)
	for _, p := range placed {
		if p.Kind == "google" {
			t.Errorf("deleted unit left a placement: %+v", p)
		}
	}

	helper := env.mustLogin("helper", "helper password")
	if rec := env.do(http.MethodPost, base+"/ads/placements", url.Values{"ad": {banner}, "page": {"all"}, "zone": {"left"}}, helper); rec.Code != http.StatusForbidden {
		t.Errorf("support placing ads = %d", rec.Code)
	}
}
