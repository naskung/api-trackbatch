package members

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type fakeGoogle struct {
	server  *httptest.Server
	mu      sync.Mutex
	nonces  map[string]string
	subject string
	aud     string
	name    string
	picture string
}

var pngPicture = []byte("\x89PNG\r\n\x1a\nsynthetic")

func newFakeGoogle(t *testing.T) *fakeGoogle {
	g := &fakeGoogle{nonces: map[string]string{}, subject: "1001", aud: "client-id"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		g.mu.Lock()
		nonce, ok := g.nonces[r.PostForm.Get("code")]
		g.mu.Unlock()
		if !ok || r.PostForm.Get("client_secret") != "client-secret" || r.PostForm.Get("code_verifier") == "" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		claims, _ := json.Marshal(map[string]any{
			"iss": "https://accounts.google.com", "aud": g.aud, "sub": g.subject,
			"exp": time.Now().Add(time.Hour).Unix(), "nonce": nonce, "name": g.name, "picture": g.picture,
		})
		token := "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig"
		json.NewEncoder(w).Encode(map[string]string{"id_token": token})
	})
	mux.HandleFunc("GET /picture/ok", func(w http.ResponseWriter, _ *http.Request) { w.Write(pngPicture) })
	mux.HandleFunc("GET /picture/html", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("<html><script>alert(1)</script></html>"))
	})
	mux.HandleFunc("GET /picture/huge", func(w http.ResponseWriter, _ *http.Request) {
		w.Write(append(slices.Clone(pngPicture), make([]byte, maxPictureSize)...))
	})
	mux.HandleFunc("GET /picture/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/picture/ok", http.StatusFound)
	})
	g.server = httptest.NewServer(mux)
	t.Cleanup(g.server.Close)
	return g
}

func (g *fakeGoogle) approve(authURL string) url.Values {
	u, _ := url.Parse(authURL)
	q := u.Query()
	g.mu.Lock()
	g.nonces["code-"+q.Get("state")[:6]] = q.Get("nonce")
	g.mu.Unlock()
	return url.Values{"code": {"code-" + q.Get("state")[:6]}, "state": {q.Get("state")}}
}

type fakeStripe struct {
	server   *httptest.Server
	mu       sync.Mutex
	sessions map[string]url.Values
	versions map[string]string
	fail     bool
}

func newFakeStripe(t *testing.T) *fakeStripe {
	f := &fakeStripe{sessions: map[string]url.Values{}, versions: map[string]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk_test" || r.URL.Path != "/v1/checkout/sessions" || f.fail {
			http.Error(w, `{"error":{"type":"api_error","message":"Something went wrong on Stripe's end."}}`, http.StatusBadRequest)
			return
		}
		r.ParseForm()
		if r.PostForm.Has("payment_method_types[0]") {
			http.Error(w, `{"error":{"type":"invalid_request_error","param":"payment_method_types","message":"The `+"`payment_method_types`"+` parameter is no longer supported when creating a Checkout Session."}}`, http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		id := "cs_test_" + r.PostForm.Get("client_reference_id")
		f.sessions[id] = r.PostForm
		f.versions[id] = r.Header.Get("Stripe-Version")
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]string{"id": id, "url": "https://checkout.example/" + id})
	}))
	t.Cleanup(f.server.Close)
	return f
}

type env struct {
	svc      *Service
	store    *storage.Store
	settings *sitesettings.Service
	google   *fakeGoogle
	stripe   *fakeStripe
	now      time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	e := &env{store: store, settings: sitesettings.New(store), google: newFakeGoogle(t), stripe: newFakeStripe(t),
		now: time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)}
	e.svc = New(Options{
		Store: store, Settings: e.settings, BaseURL: "https://example.com/",
		Google:        GoogleConfig{ClientID: "client-id", ClientSecret: "client-secret", AuthURL: "https://accounts.example/auth", TokenURL: e.google.server.URL + "/token", PictureOrigin: e.google.server.URL},
		Stripe:        StripeConfig{SecretKey: "sk_test", WebhookSecret: "whsec_test", BaseURL: e.stripe.server.URL},
		SecureCookies: true, Location: time.FixedZone("ICT", 7*3600),
	})
	e.svc.SetClock(func() time.Time { return e.now })
	values := sitesettings.Defaults()
	values.AutoTopUp = true
	values.CreditPool = 1000
	values.Packages = []sitesettings.Package{{Credits: 100, PriceBaht: 99}, {Credits: 500, PriceBaht: 399}}
	if err := e.settings.Save(ctx, values); err != nil {
		t.Fatal(err)
	}
	return e
}

func cookieFrom(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (e *env) signIn(t *testing.T) (storage.Member, *http.Cookie) {
	t.Helper()
	start := httptest.NewRecorder()
	authURL := e.svc.SignInURL(start)
	oauth := cookieFrom(start, oauthCookie)
	if oauth == nil || !oauth.HttpOnly || !oauth.Secure || oauth.Path != "/account" {
		t.Fatalf("oauth cookie = %+v", oauth)
	}
	callback := httptest.NewRequest(http.MethodGet, "/account/callback?"+e.google.approve(authURL).Encode(), nil)
	callback.AddCookie(oauth)
	rec := httptest.NewRecorder()
	if err := e.svc.CompleteSignIn(rec, callback); err != nil {
		t.Fatalf("complete sign-in: %v", err)
	}
	session := cookieFrom(rec, SessionCookie)
	if session == nil || !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", session)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(session)
	member, ok := e.svc.Current(req)
	if !ok {
		t.Fatal("session should identify the member")
	}
	return member, session
}

func TestGoogleSignInAsksForTheAccountIDNameAndPictureOnly(t *testing.T) {
	e := newEnv(t)
	authURL, _ := url.Parse(e.svc.SignInURL(httptest.NewRecorder()))
	q := authURL.Query()
	if q.Get("scope") != "openid profile" || q.Get("redirect_uri") != "https://example.com/account/callback" ||
		q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("nonce") == "" {
		t.Fatalf("auth url = %s", authURL)
	}

	member, _ := e.signIn(t)
	again, _ := e.signIn(t)
	if again.ID != member.ID || len(member.Code) != codeLength {
		t.Fatalf("same Google account should map to one member: %+v %+v", member, again)
	}
	e.google.subject = "2002"
	other, _ := e.signIn(t)
	if other.ID == member.ID {
		t.Fatal("another Google account must be another member")
	}
}

func TestSignInRejectsForgedOrForeignTokens(t *testing.T) {
	e := newEnv(t)
	start := httptest.NewRecorder()
	authURL := e.svc.SignInURL(start)
	values := e.google.approve(authURL)

	forged := httptest.NewRequest(http.MethodGet, "/account/callback?code="+values.Get("code")+"&state=wrong", nil)
	forged.AddCookie(cookieFrom(start, oauthCookie))
	if err := e.svc.CompleteSignIn(httptest.NewRecorder(), forged); !errors.Is(err, ErrSignInFailed) {
		t.Fatalf("state mismatch should fail, got %v", err)
	}
	noCookie := httptest.NewRequest(http.MethodGet, "/account/callback?"+values.Encode(), nil)
	if err := e.svc.CompleteSignIn(httptest.NewRecorder(), noCookie); !errors.Is(err, ErrSignInFailed) {
		t.Fatalf("missing cookie should fail, got %v", err)
	}
	cancelled := httptest.NewRequest(http.MethodGet, "/account/callback?error=access_denied", nil)
	if err := e.svc.CompleteSignIn(httptest.NewRecorder(), cancelled); !errors.Is(err, ErrSignInCancelled) {
		t.Fatalf("cancel should be reported, got %v", err)
	}

	e.google.aud = "someone-else"
	start = httptest.NewRecorder()
	authURL = e.svc.SignInURL(start)
	foreign := httptest.NewRequest(http.MethodGet, "/account/callback?"+e.google.approve(authURL).Encode(), nil)
	foreign.AddCookie(cookieFrom(start, oauthCookie))
	if err := e.svc.CompleteSignIn(httptest.NewRecorder(), foreign); !errors.Is(err, ErrSignInFailed) {
		t.Fatalf("token for another client should fail, got %v", err)
	}
}

func TestSignOutEndsTheSession(t *testing.T) {
	e := newEnv(t)
	_, session := e.signIn(t)
	req := httptest.NewRequest(http.MethodPost, "/account/logout", nil)
	req.AddCookie(session)
	rec := httptest.NewRecorder()
	e.svc.SignOut(rec, req)
	if c := cookieFrom(rec, SessionCookie); c == nil || c.MaxAge >= 0 {
		t.Fatalf("sign-out should clear the cookie, got %+v", c)
	}
	check := httptest.NewRequest(http.MethodGet, "/", nil)
	check.AddCookie(session)
	if _, ok := e.svc.Current(check); ok {
		t.Fatal("old cookie must not work after sign-out")
	}
}

func TestAdminGrantCanGoPastThePool(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member, _ := e.signIn(t)

	lot, err := e.svc.Grant(ctx, FormatCode(member.Code), 900, 79900, 0)
	if err != nil || lot.Credits != 900 || !lot.ExpiresAt.Equal(time.Date(2027, 12, 8, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("grant = %+v, %v", lot, err)
	}
	if _, err := e.svc.Grant(ctx, member.Code, 101, 0, 0); err != nil {
		t.Fatalf("a grant past the pool should go through, got %v", err)
	}
	if _, err := e.svc.Grant(ctx, "NOPE-NOPE", 1, 0, 0); !errors.Is(err, ErrUnknownMember) {
		t.Fatalf("unknown code should fail, got %v", err)
	}
	if _, err := e.svc.Grant(ctx, member.Code, 0, 0, 0); !errors.Is(err, ErrBadAmount) {
		t.Fatalf("zero credits should fail, got %v", err)
	}

	granted, release, err := e.svc.Reserve(ctx, member.ID, 5, 0)
	if err != nil || granted != 5 {
		t.Fatalf("reserve = %d, %v", granted, err)
	}
	release(ctx, 2, map[string]int{"provider_rejected": 2}, false)
	if available, _ := e.svc.Available(ctx, member.ID); available != 998 {
		t.Fatalf("available = %d, want 998", available)
	}
	overview, _ := e.svc.Overview(ctx, &member)
	if overview.Balance.Credits != 998 || len(overview.Usage) != 1 || overview.Usage[0].Used != 3 || !overview.AutoTopUp {
		t.Fatalf("overview = %+v", overview)
	}
	if len(overview.Offers) != 2 {
		t.Fatalf("every pack stays on sale past the pool: %+v", overview.Offers)
	}
	totals, _ := e.svc.Totals(ctx)
	if totals.Sold != 1001 || totals.ForSale != -1 || totals.Shortfall() != 1 || totals.UsedInPeriod != 3 || totals.RevenueSatang != 79900 {
		t.Fatalf("totals = %+v", totals)
	}
}

func webhook(e *env, event map[string]any) error {
	payload, _ := json.Marshal(event)
	return e.svc.HandleStripeWebhook(context.Background(), payload, SignStripePayload(payload, "whsec_test", e.now))
}

func sessionEvent(kind, session, ref, status string, amount int64) map[string]any {
	return map[string]any{"type": kind, "data": map[string]any{"object": map[string]any{
		"id": session, "client_reference_id": ref, "payment_status": status, "amount_total": amount, "currency": "thb",
	}}}
}

func TestPromptPayCheckoutAddsCreditsOnceWhenPaid(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member, _ := e.signIn(t)

	checkoutURL, err := e.svc.StartCheckout(ctx, member, 500, "Tracking credits 500", "en")
	if err != nil || !strings.HasPrefix(checkoutURL, "https://checkout.example/cs_test_tb_") {
		t.Fatalf("checkout = %q, %v", checkoutURL, err)
	}
	sessionID := strings.TrimPrefix(checkoutURL, "https://checkout.example/")
	sent := e.stripe.sessions[sessionID]
	ref := sent.Get("client_reference_id")
	if sent.Get("allowed_payment_method_types[0]") != "promptpay" || e.stripe.versions[sessionID] != stripeAPIVersion ||
		sent.Get("line_items[0][price_data][unit_amount]") != "39900" ||
		sent.Get("line_items[0][price_data][currency]") != "thb" || sent.Get("locale") != "en" ||
		sent.Get("success_url") != "https://example.com/account?payment=done" {
		t.Fatalf("checkout params = %v", sent)
	}
	if expires, err := strconv.ParseInt(sent.Get("expires_at"), 10, 64); err != nil || time.Unix(expires, 0).Sub(e.now) != checkoutLifetime ||
		checkoutLifetime < 30*time.Minute || storage.PendingPaymentWindow <= checkoutLifetime {
		t.Fatalf("checkout should expire after %s, well inside the pending window: expires_at %q", checkoutLifetime, sent.Get("expires_at"))
	}

	if err := webhook(e, sessionEvent("checkout.session.completed", sessionID, ref, "unpaid", 39900)); err != nil {
		t.Fatalf("unpaid completion: %v", err)
	}
	if available, _ := e.svc.Available(ctx, member.ID); available != 0 {
		t.Fatalf("credits before payment = %d", available)
	}
	if err := webhook(e, sessionEvent("checkout.session.async_payment_succeeded", sessionID, ref, "paid", 100)); err != nil {
		t.Fatalf("wrong amount: %v", err)
	}
	if available, _ := e.svc.Available(ctx, member.ID); available != 0 {
		t.Fatal("a payment with the wrong amount must not add credits")
	}
	for range 2 {
		if err := webhook(e, sessionEvent("checkout.session.async_payment_succeeded", sessionID, ref, "paid", 39900)); err != nil {
			t.Fatalf("paid: %v", err)
		}
	}
	if available, _ := e.svc.Available(ctx, member.ID); available != 500 {
		t.Fatalf("credits after payment = %d, want 500 exactly once", available)
	}
	overview, _ := e.svc.Overview(ctx, &member)
	if overview.LatestPayment == nil || overview.LatestPayment.Status != storage.PaymentPaid || overview.Lots[0].Source != "stripe" {
		t.Fatalf("overview = %+v", overview)
	}
}

func TestCheckoutRefusesWhenOffOrFailing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	member, _ := e.signIn(t)

	if _, err := e.svc.StartCheckout(ctx, member, 42, "x", "th"); !errors.Is(err, ErrUnknownPackage) {
		t.Fatalf("unknown package should fail, got %v", err)
	}
	e.stripe.fail = true
	if _, err := e.svc.StartCheckout(ctx, member, 500, "x", "th"); err == nil || !strings.Contains(err.Error(), "answered 400 (Something went wrong on Stripe's end.)") {
		t.Fatalf("provider failure should be reported with Stripe's reason, got %v", err)
	}
	e.stripe.fail = false
	if payment, _, _ := e.store.LatestPayment(ctx, member.ID); payment.Status != storage.PaymentFailed {
		t.Fatalf("failed checkout should not hold credits, status %q", payment.Status)
	}
	e.svc.StartCheckout(ctx, member, 500, "x", "th")
	e.svc.StartCheckout(ctx, member, 500, "x", "th")
	if _, err := e.svc.StartCheckout(ctx, member, 100, "x", "th"); err != nil {
		t.Fatalf("pending payments must not block a sale past the pool, got %v", err)
	}
	if totals, _ := e.svc.Totals(ctx); totals.ForSale != -100 || totals.PendingCredits != 1100 {
		t.Fatalf("pending payments count against the pool: %+v", totals)
	}
	values, _ := e.settings.Get(ctx)
	values.AutoTopUp = false
	e.settings.Save(ctx, values)
	if _, err := e.svc.StartCheckout(ctx, member, 100, "x", "th"); !errors.Is(err, ErrAutoTopUpOff) {
		t.Fatalf("switched off top-up should fail, got %v", err)
	}
}

func TestWebhookNeedsAValidRecentSignature(t *testing.T) {
	e := newEnv(t)
	payload := []byte(`{"type":"checkout.session.completed"}`)
	cases := map[string]string{
		"wrong secret": SignStripePayload(payload, "whsec_other", e.now),
		"too old":      SignStripePayload(payload, "whsec_test", e.now.Add(-10*time.Minute)),
		"missing":      "",
		"garbage":      "t=abc,v1=zz",
	}
	for name, header := range cases {
		if err := e.svc.HandleStripeWebhook(context.Background(), payload, header); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: want bad signature, got %v", name, err)
		}
	}
	if err := e.svc.HandleStripeWebhook(context.Background(), payload, SignStripePayload(payload, "whsec_test", e.now)); err != nil {
		t.Errorf("valid signature rejected: %v", err)
	}
}

func TestDeleteAccountSignsOutAndForgetsTheMember(t *testing.T) {
	e := newEnv(t)
	member, session := e.signIn(t)
	req := httptest.NewRequest(http.MethodGet, "/account", nil)
	req.AddCookie(session)
	if err := e.svc.DeleteAccount(context.Background(), "NOBODY23"); !errors.Is(err, ErrUnknownMember) {
		t.Fatalf("unknown code: %v", err)
	}
	if _, ok := e.svc.Current(req); !ok {
		t.Fatal("a wrong code must not touch other members")
	}
	if err := e.svc.DeleteAccount(context.Background(), member.Code); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := e.svc.Current(req); ok {
		t.Fatal("deleted member must be signed out")
	}
	again, _ := e.signIn(t)
	if again.ID == member.ID || again.Code == member.Code {
		t.Fatal("signing in again after deletion creates a fresh member")
	}
}
