package web

import (
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/visitors"
)

func newTestSite(t *testing.T, ads config.AdsConfig, flutterDir string) *Site {
	t.Helper()
	site, err := NewSite(Options{
		Ads: ads, FlutterWebDir: flutterDir,
		CacheTTL: 30 * time.Minute, TTLDelivered: 12 * time.Hour, TTLNotFound: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("new site: %v", err)
	}
	return site
}

func get(h http.Handler, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEveryLocaleHasEveryKey(t *testing.T) {
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	for key := range catalog[DefaultLanguage] {
		for _, lang := range SupportedLanguages {
			if strings.TrimSpace(catalog[lang][key]) == "" {
				t.Errorf("locale %s is missing %q", lang, key)
			}
		}
	}
	for _, lang := range SupportedLanguages {
		for key := range catalog[lang] {
			if _, ok := catalog[DefaultLanguage][key]; !ok {
				t.Errorf("locale %s has extra key %q", lang, key)
			}
		}
	}
}

func TestPagesRenderInEachLanguage(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	wants := map[string]string{"th": "เริ่มเช็กพัสดุ", "en": "Start tracking", "zh-Hans": "开始查件"}
	for _, path := range []string{"/", "/guide", "/privacy"} {
		for lang, want := range wants {
			rec := get(site, path, &http.Cookie{Name: LanguageCookie, Value: lang})
			body := rec.Body.String()
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s: status %d", lang, path, rec.Code)
			}
			if !strings.Contains(body, want) || !strings.Contains(body, `lang="`+lang+`"`) {
				t.Errorf("%s %s: missing %q or lang attribute", lang, path, want)
			}
			if strings.Contains(body, "{ttl}") || strings.Contains(body, "privacy.") {
				t.Errorf("%s %s: unresolved placeholder or key", lang, path)
			}
		}
	}
}

func TestDefaultLanguageIsThai(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "en-US")
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `lang="th"`) {
		t.Fatal("default page language should be Thai")
	}
}

func TestLangQuerySetsCookieAndRedirects(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	rec := get(site, "/guide?lang=en")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/guide" {
		t.Fatalf("status %d location %q", rec.Code, rec.Header().Get("Location"))
	}
	if !strings.Contains(rec.Header().Get("Set-Cookie"), "tb_lang=en") {
		t.Fatalf("cookie not set: %q", rec.Header().Get("Set-Cookie"))
	}
}

func TestPrivacyPageShowsConfiguredCacheDurations(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	body := get(site, "/privacy").Body.String()
	for _, want := range []string{"30 นาที", "12 ชั่วโมง", "10 นาที"} {
		if !strings.Contains(body, want) {
			t.Errorf("privacy page should mention %q", want)
		}
	}
}

func TestAdSlotOnlyWhenEnabledAndNeverInTheTrackDocument(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)

	off := newTestSite(t, config.AdsConfig{}, dir)
	if strings.Contains(get(off, "/").Body.String(), "data-ad-slot") {
		t.Fatal("ad slot must be hidden when ads are disabled")
	}

	ads := config.AdsConfig{
		Enabled: true, Provider: config.AdsProviderGAM, HomeAdUnit: "/123/home", GuideAdUnit: "/123/guide",
		DesktopSize: config.AdSize{Width: 640, Height: 360}, MobileSize: config.AdSize{Width: 300, Height: 300},
		NonPersonalized: true, GPTScriptURL: "https://securepubads.g.doubleclick.net/tag/js/gpt.js",
	}
	on := newTestSite(t, ads, dir)
	accepted := &http.Cookie{Name: ConsentCookie, Value: ConsentAccepted}
	declined := &http.Cookie{Name: ConsentCookie, Value: ConsentDeclined}
	closed := &http.Cookie{Name: AdsClosedCookie, Value: "sponsor.ad"}
	for _, path := range []string{"/", "/guide", "/privacy"} {
		body := get(on, path, accepted).Body.String()
		if !strings.Contains(body, "data-ad-slot") || !strings.Contains(body, "/static/ads.js") || !strings.Contains(body, "โฆษณา") {
			t.Errorf("%s should carry a labelled ad slot after consent", path)
		}
		for _, cookies := range [][]*http.Cookie{nil, {declined}} {
			rec := get(on, path, cookies...)
			if strings.Contains(rec.Body.String(), "data-ad-slot") || strings.Contains(rec.Body.String(), "ads.js") {
				t.Errorf("%s must not load ads without consent (cookies %v)", path, cookies)
			}
			if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self';") {
				t.Errorf("%s should keep the strict CSP without consent", path)
			}
		}
		rec := get(on, path, accepted, closed)
		if strings.Contains(rec.Body.String(), "data-ad-slot") || strings.Contains(rec.Body.String(), "ads.js") {
			t.Errorf("%s must not load an ad the visitor closed", path)
		}
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self';") {
			t.Errorf("%s should keep the strict CSP once the ad is closed", path)
		}
	}
	if strings.Contains(get(on, "/notfound-page", accepted).Body.String(), "data-ad-slot") {
		t.Error("error pages must not show ads")
	}
	for _, cookies := range [][]*http.Cookie{nil, {accepted}} {
		track := get(on, "/track/", cookies...)
		if strings.Contains(track.Body.String(), "ads.js") || strings.Contains(track.Body.String(), "gpt.js") {
			t.Error("the track document must not load ad scripts itself")
		}
		if csp := track.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'wasm-unsafe-eval';") || !strings.Contains(csp, "frame-src 'self';") {
			t.Errorf("the track document keeps its strict CSP: %q", csp)
		}
	}
}

func TestTrackAdFrameNeedsConsentAKnownSizeAndAnOpenAd(t *testing.T) {
	ads := config.AdsConfig{
		Enabled: true, Provider: config.AdsProviderGAM, HomeAdUnit: "/123/home",
		DesktopSize: config.AdSize{Width: 300, Height: 250}, MobileSize: config.AdSize{Width: 320, Height: 50},
		NonPersonalized: true, GPTScriptURL: "https://securepubads.g.doubleclick.net/tag/js/gpt.js",
	}
	site := newTestSite(t, ads, t.TempDir())
	accepted := &http.Cookie{Name: ConsentCookie, Value: ConsentAccepted}
	declined := &http.Cookie{Name: ConsentCookie, Value: ConsentDeclined}

	for _, size := range []string{"300x250", "320x50"} {
		rec := get(site, AdFramePath+"?size="+size, accepted)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s frame status = %d", size, rec.Code)
		}
		for _, want := range []string{`data-ad-unit="/123/home"`, `data-size="` + size + `"`, `data-npa="1"`, `data-gpt-src="https://securepubads.g.doubleclick.net/tag/js/gpt.js"`, "/static/adframe.js?v=", "<title>โฆษณา</title>"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s frame should contain %s", size, want)
			}
		}
		h := rec.Header()
		if h.Get("X-Frame-Options") != "SAMEORIGIN" || h.Get("Content-Security-Policy") != "frame-ancestors 'self'" {
			t.Errorf("%s frame may be framed only by our own pages: %v", size, h)
		}
		if h.Get("Cache-Control") != "no-store" || h.Get("Vary") != "Cookie" || !strings.Contains(h.Get("X-Robots-Tag"), "noindex") {
			t.Errorf("%s frame headers = %v", size, h)
		}
	}

	refused := map[string][]*http.Cookie{
		"?size=300x250 no consent":   nil,
		"?size=300x250 declined":     {declined},
		"?size=300x250 closed":       {accepted, {Name: AdsClosedCookie, Value: ClosedCornerAd}},
		"?size=301x250 unknown size": {accepted},
		"?size=300x250x1 bad size":   {accepted},
		" no size":                   {accepted},
	}
	for name, cookies := range refused {
		query := strings.SplitN(name, " ", 2)[0]
		rec := get(site, AdFramePath+query, cookies...)
		body := rec.Body.String()
		if rec.Code != http.StatusNotFound || strings.Contains(body, "/123/home") || strings.Contains(body, "gpt.js") {
			t.Errorf("%s: status %d, frame must not carry an ad", name, rec.Code)
		}
		if !strings.Contains(body, "/static/adframe.js") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self';") {
			t.Errorf("%s: the empty frame should still tell the app and keep a strict CSP", name)
		}
	}

	for _, guide := range []config.AdsConfig{{}, {Enabled: true, Provider: config.AdsProviderGAM, GuideAdUnit: "/123/guide"}} {
		off := newTestSite(t, guide, t.TempDir())
		if rec := get(off, AdFramePath+"?size=300x250", accepted); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "gpt.js") {
			t.Errorf("without a home ad unit the frame must stay empty, got %d", rec.Code)
		}
		if info := off.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil)); info.GoogleAd != nil {
			t.Errorf("without a home ad unit the app must not get a Google ad: %+v", info.GoogleAd)
		}
	}
}

func TestAppInfoOffersTheGoogleAdUntilItIsClosed(t *testing.T) {
	ads := config.AdsConfig{
		Enabled: true, Provider: config.AdsProviderGAM, HomeAdUnit: "/123/home",
		DesktopSize: config.AdSize{Width: 300, Height: 250}, MobileSize: config.AdSize{Width: 320, Height: 50},
	}
	site := newTestSite(t, ads, t.TempDir())
	info := site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	if ad := info.GoogleAd; ad == nil || ad.Frame != AdFramePath || ad.Desktop != "300x250" || ad.Mobile != "320x50" {
		t.Fatalf("google ad = %+v", info.GoogleAd)
	}
	raw, _ := json.Marshal(info)
	if !strings.Contains(string(raw), `"googleAd":{"frame":"/ads/frame","desktop":"300x250","mobile":"320x50"}`) {
		t.Errorf("site info JSON = %s", raw)
	}
	if strings.Contains(string(raw), "/123/home") {
		t.Error("the ad unit stays inside the frame page")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	req.AddCookie(&http.Cookie{Name: AdsClosedCookie, Value: "sponsor.ad"})
	if info := site.AppInfo(req); info.GoogleAd != nil {
		t.Error("a closed Google ad must stay closed in the app")
	}
}

func TestFlutterAppServesFilesAndFallsBackToIndex(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>flutter index</html>"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.dart.js"), []byte("console.log('app')"), 0o644)
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(dir), "secret.txt"), []byte("TOP-SECRET-CONTENT"), 0o644)
	site := newTestSite(t, config.AdsConfig{}, dir)

	if rec := get(site, "/track"); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/track/" {
		t.Fatalf("/track should redirect, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, path := range []string{"/track/", "/track/results", "/track/some/deep/route"} {
		rec := get(site, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "flutter index") {
			t.Errorf("%s: status %d body %q", path, rec.Code, rec.Body)
		}
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "'wasm-unsafe-eval'") {
			t.Errorf("%s: missing app CSP", path)
		}
		if rec.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: referrer policy %q", path, rec.Header().Get("Referrer-Policy"))
		}
	}
	if rec := get(site, "/track/main.dart.js"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "console.log") {
		t.Errorf("main.dart.js: %d", rec.Code)
	}
	if rec := get(site, "/track/missing.js"); rec.Code != http.StatusNotFound {
		t.Errorf("missing asset should be 404, got %d", rec.Code)
	}
	for _, path := range []string{"/track/../secret.txt", "/track/%2e%2e/secret.txt", "/track/..%5csecret.txt"} {
		if rec := get(site, path); strings.Contains(rec.Body.String(), "TOP-SECRET-CONTENT") {
			t.Errorf("%s leaked a file outside the app dir", path)
		}
	}
}

func TestMissingFlutterBuildShowsHelpfulPage(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, filepath.Join(t.TempDir(), "nope"))
	rec := get(site, "/track/")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "FLUTTER_WEB_DIR") {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestStaticAssetsAndNotFound(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	for _, path := range []string{"/static/site.css", "/static/site.js", "/static/favicon.svg", "/static/fonts/IBMPlexSansThai-Regular.ttf"} {
		if rec := get(site, path); rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", path, rec.Code)
		}
	}
	rec := get(site, "/does-not-exist")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "404") {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestGuideSampleFilesAreServed(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	samples := map[string]string{
		"/static/samples/sample-bill.pdf":    "application/pdf",
		"/static/samples/sample-orders.xlsx": xlsxMIME,
	}
	guide := get(site, "/guide").Body.String()
	for path, contentType := range samples {
		if !strings.Contains(guide, `href="`+path+`"`) {
			t.Errorf("guide should link %s", path)
		}
		rec := get(site, path)
		if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
			t.Errorf("%s: status %d size %d", path, rec.Code, rec.Body.Len())
		}
		if got := rec.Header().Get("Content-Type"); got != contentType {
			t.Errorf("%s: content type %q", path, got)
		}
	}
}

func TestAdsTxtIsServedOnlyWhenConfigured(t *testing.T) {
	if rec := get(newTestSite(t, config.AdsConfig{}, t.TempDir()), "/ads.txt"); rec.Code != http.StatusNotFound {
		t.Fatalf("ads.txt without config: status %d", rec.Code)
	}
	file := filepath.Join(t.TempDir(), "ads.txt")
	os.WriteFile(file, []byte("google.com, pub-0000000000000000, DIRECT, f08c47fec0942fa0\n"), 0o644)
	rec := get(newTestSite(t, config.AdsConfig{TxtPath: file}, t.TempDir()), "/ads.txt")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "google.com, pub-0000000000000000") {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("content type %q", got)
	}
	if _, err := NewSite(Options{Ads: config.AdsConfig{TxtPath: filepath.Join(t.TempDir(), "missing.txt")}}); err == nil {
		t.Fatal("a missing ADS_TXT_PATH should stop the server")
	}
}

func TestGuideListsEveryCarrier(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	body := get(site, "/guide").Body.String()
	for _, c := range carrier.All() {
		if !strings.Contains(body, `data-carrier="`+string(c.Code)+`"`) {
			t.Errorf("guide is missing carrier %s", c.Code)
		}
		if len(guideKeywords[c.Code]) == 0 {
			t.Errorf("guide has no keywords for %s", c.Code)
		}
	}
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	for _, c := range guideCarriers() {
		if c.Code == string(carrier.Other) {
			continue
		}
		text, ok := catalog[DefaultLanguage][c.Shape]
		if c.Shape == "" || !ok {
			t.Errorf("guide has no number shape for %s", c.Code)
			continue
		}
		if !strings.Contains(body, template.HTMLEscapeString(text)) {
			t.Errorf("guide does not show the number shape for %s", c.Code)
		}
	}
	for code, number := range guideExamples {
		c, ok := carrier.Lookup(code)
		if !ok || !c.ValidNumber(number) {
			t.Errorf("guide example %q is not a valid %s number", number, code)
		}
		if guideShapes[code] == "" || guideShapes[code] == guideShapeVaries {
			t.Errorf("guide example for %s needs a confirmed number shape", code)
		}
	}
	for _, want := range []string{"KEX Express (Kerry)", "Shopee Express (SPX)", "ให้ระบบหาขนส่ง", `href="#carriers"`} {
		if !strings.Contains(body, want) {
			t.Errorf("guide should mention %q", want)
		}
	}
}

func TestHomeListsEveryCarrier(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	for _, lang := range SupportedLanguages {
		body := get(site, "/", &http.Cookie{Name: LanguageCookie, Value: lang}).Body.String()
		for _, c := range carrier.All() {
			chip := `data-carrier="` + string(c.Code) + `"`
			if c.Code == carrier.Other {
				if strings.Contains(body, chip) {
					t.Errorf("%s home should not list the other carrier as a chip", lang)
				}
				continue
			}
			name := catalog[lang]["carrier."+string(c.Code)]
			if !strings.Contains(body, chip+`>`+template.HTMLEscapeString(name)+`<`) {
				t.Errorf("%s home is missing carrier %s (%q)", lang, c.Code, name)
			}
		}
		if !strings.Contains(body, `href="/guide#carriers"`) {
			t.Errorf("%s home should link to the guide carrier list", lang)
		}
	}
}

func TestGuideShowsPhotoTipsWithExampleImages(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	for _, lang := range SupportedLanguages {
		body := get(site, "/guide", &http.Cookie{Name: LanguageCookie, Value: lang}).Body.String()
		for _, key := range []string{"guide.photo.title", "guide.photo.tip1", "guide.photo.tip6", "guide.photo.check", "guide.trouble.q12"} {
			if !strings.Contains(body, template.HTMLEscapeString(catalog[lang][key])) {
				t.Errorf("%s guide is missing %s", lang, key)
			}
		}
		if !strings.Contains(body, `href="#photo"`) || !strings.Contains(body, `id="photo"`) {
			t.Errorf("%s guide should link the photo section", lang)
		}
	}
	body := get(site, "/guide").Body.String()
	good := 0
	for _, photo := range guidePhotos {
		path := "/static/guide/photo-" + photo.Name + ".jpg"
		if !strings.Contains(body, `src="`+path+`"`) {
			t.Errorf("guide should show %s", path)
		}
		rec := get(site, path)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() == 0 {
			t.Errorf("%s: status %d type %q size %d", path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
		}
		if photo.Good {
			good++
		}
	}
	if good != 1 || len(guidePhotos) < 3 {
		t.Errorf("guide should show one good photo and several bad ones, got %d of %d", good, len(guidePhotos))
	}
}

func TestConsentBannerShowsUntilChosen(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	for _, path := range []string{"/", "/guide", "/privacy"} {
		if !strings.Contains(get(site, path).Body.String(), "data-consent-bar") {
			t.Errorf("%s should ask for consent", path)
		}
		for _, choice := range []string{ConsentAccepted, ConsentDeclined} {
			body := get(site, path, &http.Cookie{Name: ConsentCookie, Value: choice}).Body.String()
			if strings.Contains(body, "data-consent-bar") {
				t.Errorf("%s should not ask again after %s", path, choice)
			}
			if !strings.Contains(body, `href="/privacy#cookies"`) {
				t.Errorf("%s should link to the cookie settings", path)
			}
		}
	}
	if !strings.Contains(get(site, "/", &http.Cookie{Name: ConsentCookie, Value: "maybe"}).Body.String(), "data-consent-bar") {
		t.Error("an unknown consent value should ask again")
	}
	privacy := get(site, "/privacy", &http.Cookie{Name: ConsentCookie, Value: ConsentDeclined}).Body.String()
	if !strings.Contains(privacy, "ไม่ยอมรับคุกกี้") || !strings.Contains(privacy, `value="/privacy#cookies"`) {
		t.Error("privacy page should show the current choice and a form to change it")
	}
}

func postConsent(h http.Handler, values url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/consent", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func setCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestConsentChoiceIsSavedAndRedirectsLocally(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	cases := []struct {
		choice, back, location string
	}{
		{ConsentAccepted, "/guide", "/guide"},
		{ConsentDeclined, "/privacy#cookies", "/privacy#cookies"},
		{ConsentAccepted, "https://evil.example/", "/"},
		{ConsentDeclined, "//evil.example", "/"},
		{ConsentAccepted, "/track/", "/"},
	}
	for _, tc := range cases {
		rec := postConsent(site, url.Values{"choice": {tc.choice}, "return": {tc.back}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != tc.location {
			t.Errorf("%s %q: status %d location %q", tc.choice, tc.back, rec.Code, rec.Header().Get("Location"))
		}
		cookie := setCookie(rec, ConsentCookie)
		if cookie == nil || cookie.Value != tc.choice || cookie.MaxAge != consentMaxAge {
			t.Errorf("%s: consent cookie %+v", tc.choice, cookie)
		}
	}
	if rec := postConsent(site, url.Values{"choice": {"yes"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown choice: status %d", rec.Code)
	}
}

func TestConsentRejectsCrossSitePosts(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	req := httptest.NewRequest(http.MethodPost, "/consent", strings.NewReader("choice=accepted"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || setCookie(rec, ConsentCookie) != nil {
		t.Fatalf("cross-site consent: status %d", rec.Code)
	}
}

func TestLanguageCookieLastsOnlyWithConsent(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	session := setCookie(get(site, "/guide?lang=en"), LanguageCookie)
	if session == nil || session.Value != "en" || session.MaxAge != 0 || !session.Expires.IsZero() {
		t.Errorf("without consent the language cookie must be a session cookie: %+v", session)
	}
	kept := setCookie(get(site, "/guide?lang=en", &http.Cookie{Name: ConsentCookie, Value: ConsentAccepted}), LanguageCookie)
	if kept == nil || kept.MaxAge != languageMaxAge {
		t.Errorf("with consent the language cookie should last a year: %+v", kept)
	}
	lang := &http.Cookie{Name: LanguageCookie, Value: "zh-Hans"}
	declined := setCookie(postConsent(site, url.Values{"choice": {ConsentDeclined}}, lang), LanguageCookie)
	if declined == nil || declined.Value != "zh-Hans" || declined.MaxAge != 0 {
		t.Errorf("declining should turn the language cookie into a session cookie: %+v", declined)
	}
	accepted := setCookie(postConsent(site, url.Values{"choice": {ConsentAccepted}}, lang), LanguageCookie)
	if accepted == nil || accepted.MaxAge != languageMaxAge {
		t.Errorf("accepting should keep the language for a year: %+v", accepted)
	}
}

func TestStaticAssetsCarryContentVersion(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	body := get(site, "/").Body.String()
	for _, asset := range []string{"/static/site.css?v=" + site.assets, "/static/site.js?v=" + site.assets} {
		if !strings.Contains(body, asset) {
			t.Errorf("page should reference %s", asset)
		}
	}
	if rec := get(site, "/static/site.css?v="+site.assets); rec.Code != http.StatusOK {
		t.Errorf("versioned stylesheet: status %d", rec.Code)
	}
	before, err := assetVersion(fstest.MapFS{"site.css": {Data: []byte("a{}")}, "logo.svg": {Data: []byte("<svg/>")}})
	if err != nil {
		t.Fatal(err)
	}
	changedImage, _ := assetVersion(fstest.MapFS{"site.css": {Data: []byte("a{}")}, "logo.svg": {Data: []byte("<svg></svg>")}})
	changedStyle, _ := assetVersion(fstest.MapFS{"site.css": {Data: []byte("b{}")}, "logo.svg": {Data: []byte("<svg/>")}})
	if before != changedImage || before == changedStyle {
		t.Errorf("version should follow css and js only: %s %s %s", before, changedImage, changedStyle)
	}
}

type fixedPresence visitors.Stats

func (p fixedPresence) Stats() visitors.Stats { return visitors.Stats(p) }

func TestFooterShowsVisitorStats(t *testing.T) {
	site, err := NewSite(Options{Presence: fixedPresence{Online: 3, Visitors: 1234567}})
	if err != nil {
		t.Fatalf("new site: %v", err)
	}
	for _, path := range []string{"/", "/guide", "/privacy"} {
		body := get(site, path).Body.String()
		for _, want := range []string{"data-presence", "ออนไลน์ตอนนี้ 3 คน", "ผู้เข้าชมทั้งหมด 1,234,567 คน", `data-template="ออนไลน์ตอนนี้ {n} คน"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", path, want)
			}
		}
	}
	english := get(site, "/", &http.Cookie{Name: LanguageCookie, Value: "en"}).Body.String()
	if !strings.Contains(english, "Online now: 3") || !strings.Contains(english, "Total visitors: 1,234,567") {
		t.Error("English footer should show the stats")
	}
	if !strings.Contains(get(site, "/privacy").Body.String(), `id="visitors"`) {
		t.Error("privacy page should explain the visitor counter")
	}
	if strings.Contains(get(newTestSite(t, config.AdsConfig{}, t.TempDir()), "/").Body.String(), "data-presence") {
		t.Error("footer should hide stats without a counter")
	}
}

func TestGroupDigits(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567"} {
		if got := groupDigits(n); got != want {
			t.Errorf("groupDigits(%d) = %q, want %q", n, got, want)
		}
	}
}
