package web

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/config"
)

const testMapsKey = "test-maps-embed-key-000"

func newNearbySite(t *testing.T, key string) *Site {
	t.Helper()
	site, err := NewSite(Options{MapsEmbedKey: key})
	if err != nil {
		t.Fatalf("new site: %v", err)
	}
	return site
}

func TestNearbyPageShowsTheMapToolsWithAKey(t *testing.T) {
	site := newNearbySite(t, testMapsKey)
	for _, lang := range SupportedLanguages {
		rec := get(site, "/nearby", &http.Cookie{Name: LanguageCookie, Value: lang})
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", lang, rec.Code)
		}
		text := func(key string) string { return template.HTMLEscapeString(site.catalog.Translate(lang, key)) }
		for _, want := range []string{
			"<title>" + text("meta.nearby.title") + "</title>", text("nearby.lead"), text("nearby.place.locate"), text("nearby.privacy_note"),
			`data-key="` + testMapsKey + `"`, `data-language="` + HTMLLang(lang) + `"`, `src="/static/nearby.js?v=` + site.assets + `"`,
			`<a href="/nearby" aria-current="page">` + text("nav.nearby") + `</a>`, `href="/privacy#nearby"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", lang, want)
			}
		}
		if strings.Contains(body, "<iframe") || strings.Contains(body, "maps/embed") {
			t.Errorf("%s: the map must wait for the visitor", lang)
		}
		if strings.Contains(strings.ReplaceAll(body, "nearby.js", ""), "nearby.") {
			t.Errorf("%s: unresolved text key", lang)
		}
		if strings.Contains(body, "data-ad-zone") {
			t.Errorf("%s: the page that knows the visitor's place must stay free of ads", lang)
		}
	}
}

func TestNearbyPageLinksToGoogleMapsWithoutAKey(t *testing.T) {
	rec := get(newNearbySite(t, ""), "/nearby")
	body := rec.Body.String()
	for _, c := range nearbyCouriers() {
		if !strings.Contains(body, `data-nearby-link="`+c.Code+`"`) {
			t.Errorf("missing a link for %s", c.Code)
		}
	}
	if got := strings.Count(body, `href="https://www.google.com/maps/search/?api=1`); got != len(nearbyCouriers()) {
		t.Errorf("links to Google Maps = %d, want %d", got, len(nearbyCouriers()))
	}
	for _, unwanted := range []string{"nearby.js", "data-nearby-locate", "data-key"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("without a key the page should not have %q", unwanted)
		}
	}
	if rec.Header().Get("Permissions-Policy") != "" || strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-src") {
		t.Error("without a key the page needs neither the location nor Google frames")
	}
}

func TestOnlyTheNearbyPageMayUseTheLocationAndGoogleFrames(t *testing.T) {
	site := newNearbySite(t, testMapsKey)
	rec := get(site, "/nearby")
	if got := rec.Header().Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=(self), payment=()" {
		t.Errorf("Permissions-Policy = %q", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.HasSuffix(got, "; frame-src https://www.google.com") || !strings.Contains(got, "script-src 'self';") {
		t.Errorf("Content-Security-Policy = %q", got)
	}
	for _, path := range []string{"/", "/guide", "/privacy", "/terms", "/missing"} {
		other := get(site, path)
		if other.Header().Get("Permissions-Policy") != "" || strings.Contains(other.Header().Get("Content-Security-Policy"), "google.com") {
			t.Errorf("%s must not get the nearby permissions", path)
		}
		if strings.Contains(other.Body.String(), testMapsKey) || strings.Contains(other.Body.String(), "nearby.js") {
			t.Errorf("%s must not carry the map key or script", path)
		}
		if strings.Count(other.Body.String(), `<a href="/nearby">`) != 2 {
			t.Errorf("%s should link to the nearby page from the header and the footer", path)
		}
	}
}

func TestNearbyCoversEveryNamedCarrier(t *testing.T) {
	queries := map[string]string{}
	for _, c := range nearbyCouriers() {
		if queries[c.Code] != "" {
			t.Errorf("%s is listed twice", c.Code)
		}
		queries[c.Code] = c.Query
		link, err := url.Parse(c.Link)
		if err != nil || link.Host != "www.google.com" || link.Query().Get("query") != c.Query || link.Query().Get("api") != "1" {
			t.Errorf("%s link = %q (%v)", c.Code, c.Link, err)
		}
	}
	if queries[nearbyAll] == "" || nearbyCouriers()[0].Code != nearbyAll {
		t.Error("the list should start with every courier")
	}
	for _, c := range carrier.All() {
		if c.Code != carrier.Other && queries[string(c.Code)] == "" {
			t.Errorf("no search for %s", c.Code)
		}
	}
}

func TestNearbyLanguageAndConsentReturnToThePage(t *testing.T) {
	site := newNearbySite(t, testMapsKey)
	rec := get(site, "/nearby?lang=en")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/nearby" {
		t.Errorf("status %d location %q", rec.Code, rec.Header().Get("Location"))
	}
	if consentReturnPath("/nearby") != "/nearby" {
		t.Error("the cookie choice should come back to the page")
	}
}

func TestPrivacyExplainsTheNearbyMap(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	for _, lang := range SupportedLanguages {
		body := get(site, "/privacy", &http.Cookie{Name: LanguageCookie, Value: lang}).Body.String()
		if !strings.Contains(body, `<h2 id="nearby">`) || !strings.Contains(body, template.HTMLEscapeString(site.catalog.Translate(lang, "privacy.nearby.body"))) {
			t.Errorf("%s privacy page should explain the map", lang)
		}
	}
}
