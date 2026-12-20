package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type zoneSite struct {
	site  *Site
	store *storage.Store
	t     *testing.T
}

func newZoneSite(t *testing.T, ads config.AdsConfig) *zoneSite {
	t.Helper()
	store, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "zones.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)
	site, err := NewSite(Options{
		Ads: ads, FlutterWebDir: dir, Store: store,
		CacheTTL: 30 * time.Minute, TTLDelivered: 12 * time.Hour, TTLNotFound: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("new site: %v", err)
	}
	return &zoneSite{site: site, store: store, t: t}
}

func (z *zoneSite) sponsor(title string, active bool) int64 {
	z.t.Helper()
	id, err := z.store.CreateSponsorAd(context.Background(), storage.SponsorAd{
		Title: title, LinkURL: "https://shop.example/" + title, Image: []byte("\x89PNG\r\n\x1a\n0000"), ImageType: "image/png", Active: active, CreatedAt: time.Now(),
	})
	if err != nil {
		z.t.Fatal(err)
	}
	return id
}

func (z *zoneSite) google(slot string) int64 {
	z.t.Helper()
	id, err := z.store.CreateGoogleAd(context.Background(), storage.GoogleAd{Title: "unit " + slot, Slot: slot, Active: true, CreatedAt: time.Now()})
	if err != nil {
		z.t.Fatal(err)
	}
	return id
}

func (z *zoneSite) place(kind string, id int64, page, zone string) {
	z.t.Helper()
	if err := z.store.AddAdPlacement(context.Background(), storage.AdPlacement{Kind: kind, AdID: id, Page: page, Zone: zone, CreatedAt: time.Now()}); err != nil {
		z.t.Fatal(err)
	}
}

var acceptedCookie = &http.Cookie{Name: ConsentCookie, Value: ConsentAccepted}

func TestSponsorZonesRotateStayLabelledAndClose(t *testing.T) {
	z := newZoneSite(t, config.AdsConfig{})
	first, second, middle, hidden := z.sponsor("first", true), z.sponsor("second", true), z.sponsor("middle", true), z.sponsor("hidden", false)
	z.place("sponsor", first, "*", "top")
	z.place("sponsor", second, "*", "top")
	z.place("sponsor", middle, "home", "middle")
	z.place("sponsor", hidden, "*", "bottom")

	rec := get(z.site, "/")
	body := rec.Body.String()
	for _, want := range []string{`data-ad-zone="top"`, `data-dismissible="top"`, `data-ad-zone="middle"`, `data-ad-zone="right"`, "sponsor-empty", `rel="sponsored noopener noreferrer"`, "โฆษณา", `aria-label="ดูโฆษณาที่ 2"`} {
		if !strings.Contains(body, want) {
			t.Errorf("home should contain %s", want)
		}
	}
	if n := strings.Count(body, `class="ad-slide"`); n != 3 {
		t.Errorf("slides = %d, want two in the top zone and one in the middle", n)
	}
	if strings.Count(body, "data-ad-dot") != 2 || strings.Count(body, `aria-current="true"`) < 1 {
		t.Error("a zone with two banners should offer two dots and mark the shown one")
	}
	if strings.Count(body, "data-ad-slide hidden") != 1 {
		t.Error("only one banner of a rotating zone is visible at first")
	}
	if strings.Contains(body, "/media/sponsor/"+itoa(hidden)) || strings.Contains(body, `data-ad-zone="bottom"`) {
		t.Error("a hidden banner must not show, and its zone stays empty")
	}
	if strings.Contains(body, "ads.js") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self';") {
		t.Error("banners alone keep the strict CSP and load no ad script")
	}
	if guide := get(z.site, "/guide").Body.String(); strings.Contains(guide, `data-ad-zone="middle"`) || !strings.Contains(guide, `data-ad-zone="top"`) {
		t.Error("a home-only banner stays on the home page; all-page banners show everywhere")
	}
	closed := get(z.site, "/", &http.Cookie{Name: AdsClosedCookie, Value: "top.sponsor"}).Body.String()
	if strings.Contains(closed, `data-ad-zone="top"`) || strings.Contains(closed, `data-ad-zone="right"`) || !strings.Contains(closed, `data-ad-zone="middle"`) {
		t.Error("closing a zone hides only that zone")
	}
	if strings.Contains(get(z.site, "/missing-page").Body.String(), "data-ad-zone") {
		t.Error("error pages carry no ads")
	}
}

func TestGoogleZonesNeedConsentAndNeverReachTheTrackPage(t *testing.T) {
	ads := config.AdsConfig{Enabled: true, Provider: config.AdsProviderAdSense, Client: "ca-pub-1234567890123456", NonPersonalized: true, ScriptURL: "https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js"}
	z := newZoneSite(t, ads)
	corner, top := z.google("1111111111"), z.google("2222222222")
	z.place("google", corner, "*", "corner")
	z.place("google", top, "home", "top")
	banner := z.sponsor("banner", true)
	z.place("sponsor", banner, "track", "top")

	rec := get(z.site, "/", acceptedCookie)
	body := rec.Body.String()
	for _, want := range []string{
		`class="adsbygoogle"`, `data-ad-client="ca-pub-1234567890123456"`, `data-ad-slot="1111111111"></ins>`,
		`data-ad-slot="2222222222" data-ad-format="horizontal" data-full-width-responsive="true"`,
		`data-adsense-src="https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=ca-pub-1234567890123456"`, `data-npa="1"`, "/static/ads.js", `class="page-home has-corner"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("home after consent should contain %s", want)
		}
	}
	if rec.Header().Get("Content-Security-Policy") != "" {
		t.Error("pages that load Google ads drop the strict CSP that would block them")
	}
	if guide := get(z.site, "/guide", acceptedCookie).Body.String(); strings.Contains(guide, "2222222222") || !strings.Contains(guide, "1111111111") {
		t.Error("page-only Google units stay on their page")
	}
	declined := &http.Cookie{Name: ConsentCookie, Value: ConsentDeclined}
	for _, cookies := range [][]*http.Cookie{nil, {declined}, {acceptedCookie, {Name: AdsClosedCookie, Value: "ad.top"}}} {
		rec := get(z.site, "/", cookies...)
		if strings.Contains(rec.Body.String(), "adsbygoogle") || strings.Contains(rec.Body.String(), "ads.js") {
			t.Errorf("no Google ads without consent or once closed (cookies %v)", cookies)
		}
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self';") {
			t.Errorf("the strict CSP stays without Google ads (cookies %v)", cookies)
		}
	}
	off := newZoneSite(t, config.AdsConfig{})
	off.place("google", off.google("3333333333"), "*", "top")
	if strings.Contains(get(off.site, "/", acceptedCookie).Body.String(), "adsbygoogle") {
		t.Error("Google ads stay off until ADS_ENABLED and the client are set")
	}

	track := get(z.site, "/track/", acceptedCookie)
	if strings.Contains(track.Body.String(), "ads.js") || strings.Contains(track.Body.String(), "adsbygoogle") {
		t.Error("the track document never loads ad scripts")
	}
	if csp := track.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-src 'none'") {
		t.Errorf("the app embeds no frames: %q", csp)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	req.AddCookie(acceptedCookie)
	raw, _ := json.Marshal(z.site.AppInfo(req))
	if strings.Contains(string(raw), "1111111111") || strings.Contains(string(raw), "ca-pub") || strings.Contains(string(raw), "google") {
		t.Errorf("the app never hears about Google units: %s", raw)
	}
	if !strings.Contains(string(raw), `"top":{"close":"top","items":[{"title":"banner","link":"https://shop.example/banner","imageUrl":"/media/sponsor/`) {
		t.Errorf("the app gets its own banners by zone: %s", raw)
	}
}

func TestAppZonesFollowPageScopeAndClosing(t *testing.T) {
	z := newZoneSite(t, config.AdsConfig{})
	everywhere, trackOnly, homeOnly := z.sponsor("everywhere", true), z.sponsor("track", true), z.sponsor("home", true)
	z.place("sponsor", everywhere, "*", "corner")
	z.place("sponsor", trackOnly, "track", "corner")
	z.place("sponsor", homeOnly, "home", "left")

	info := z.site.AppInfo(httptest.NewRequest(http.MethodGet, "/api/meta", nil))
	if c := info.Zones["corner"]; c == nil || c.Close != "ad" || len(c.Items) != 2 || c.Items[0].Title != "everywhere" || c.Items[1].Title != "track" {
		t.Fatalf("corner = %+v", info.Zones["corner"])
	}
	if info.Zones["left"] != nil {
		t.Error("home-only banners stay off the tracking page")
	}
	if r := info.Zones["right"]; r == nil || len(r.Items) != 0 {
		t.Error("an empty right side invites advertisers")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	req.AddCookie(&http.Cookie{Name: AdsClosedCookie, Value: "ad.sponsor.bogus"})
	if closed := z.site.AppInfo(req); len(closed.Zones) != 0 {
		t.Errorf("closed zones stay closed in the app: %+v", closed.Zones)
	}
}
