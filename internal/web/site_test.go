package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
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

func TestAdSlotOnlyWhenEnabledAndNeverOnTrack(t *testing.T) {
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
	for _, path := range []string{"/", "/guide"} {
		body := get(on, path).Body.String()
		if !strings.Contains(body, "data-ad-slot") || !strings.Contains(body, "/static/ads.js") || !strings.Contains(body, "โฆษณา") {
			t.Errorf("%s should carry a labelled ad slot", path)
		}
	}
	if strings.Contains(get(on, "/privacy").Body.String(), "data-ad-slot") {
		t.Error("privacy page should not show ads")
	}
	track := get(on, "/track/")
	if strings.Contains(track.Body.String(), "ads.js") || strings.Contains(track.Body.String(), "gpt.js") {
		t.Error("track app must not load ad scripts")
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
