package web

import (
	"encoding/json"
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
			text("nearby.place.pin"), text("nearby.pin.again"), text("nearby.pin.confirm"), text("nearby.pin.cancel"), text("nearby.pin.help"), text("nearby.pin.outside"),
			`data-tiles="https://tile.openstreetmap.org/{z}/{x}/{y}.png"`, `data-leaflet-js="/static/leaflet/leaflet.js?v=` + site.assets + `"`, `data-leaflet-css="/static/leaflet/leaflet.css?v=` + site.assets + `"`, "{km}",
			`data-key="` + testMapsKey + `"`, `data-language="` + HTMLLang(lang) + `"`, `src="/static/nearby.js?v=` + site.assets + `"`,
			`<a href="/nearby" aria-current="page">` + text("nav.nearby") + `</a>`, `href="/privacy#nearby"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", lang, want)
			}
		}
		if strings.Contains(body, "<iframe") || strings.Contains(body, "maps/embed") || strings.Contains(body, `src="/static/leaflet`) || strings.Contains(body, `href="/static/leaflet`) {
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
	for _, unwanted := range []string{"nearby.js", "data-nearby-locate", "data-nearby-pin", "data-key", "openstreetmap"} {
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
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "img-src 'self' data: https://tile.openstreetmap.org;") {
		t.Errorf("the pin map needs its tiles: %q", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("OpenStreetMap needs the site address as the referer, Referrer-Policy = %q", got)
	}
	for _, path := range []string{"/", "/guide", "/articles", "/articles/cod-follow-up", "/privacy", "/terms", "/missing"} {
		other := get(site, path)
		if other.Header().Get("Permissions-Policy") != "" || strings.Contains(other.Header().Get("Content-Security-Policy"), "google.com") || strings.Contains(other.Header().Get("Content-Security-Policy"), "openstreetmap") {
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

func TestNearbyPlacesCoverThailandInBothFiles(t *testing.T) {
	read := func(lang string) [][]any {
		rec := get(newNearbySite(t, testMapsKey), "/static/places/"+lang+".json")
		var districts [][]any
		if err := json.Unmarshal(rec.Body.Bytes(), &districts); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, %v", lang, rec.Code, err)
		}
		return districts
	}
	thai, english := read("th"), read("en")
	if len(thai) != 928 || len(english) != len(thai) {
		t.Fatalf("districts: th %d, en %d", len(thai), len(english))
	}
	points := 0
	for i, district := range thai {
		if len(district) < 4 || len(district)%3 != 1 || len(english[i]) != len(district) {
			t.Fatalf("district %d has %d and %d values", i, len(district), len(english[i]))
		}
		prefix := "ตำบล"
		if strings.HasPrefix(district[0].(string), "เขต") {
			prefix = "แขวง"
		}
		for at := 1; at < len(district); at += 3 {
			name, latitude, longitude := district[at].(string), district[at+1].(float64), district[at+2].(float64)
			if latitude < 5600 || latitude > 20500 || longitude < 97300 || longitude > 105700 {
				t.Errorf("%v %s is outside Thailand: %v %v", district[0], name, latitude, longitude)
			}
			if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, " ") || !strings.HasSuffix(english[i][at].(string), ", ") {
				t.Errorf("%v has the subdistrict %q", district[0], name)
			}
			if english[i][at+1] != latitude || english[i][at+2] != longitude {
				t.Errorf("%v: the two files disagree", district[0])
			}
			points++
		}
	}
	if points != 7436 {
		t.Errorf("subdistricts = %d", points)
	}
	for lang, file := range map[string]string{"th": "th", "en": "en", "zh-Hans": "en"} {
		site := newNearbySite(t, testMapsKey)
		body := get(site, "/nearby", &http.Cookie{Name: LanguageCookie, Value: lang}).Body.String()
		for _, want := range []string{`data-places="/static/places/` + file + `.json?v=` + site.assets + `"`, "{area}", `href="https://www.geonames.org"`} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q", lang, want)
			}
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

func TestThePinMapIsServedFromOurSiteWithItsLicence(t *testing.T) {
	site := newNearbySite(t, testMapsKey)
	for path, want := range map[string]string{
		"/static/leaflet/leaflet.js":  "Leaflet 1.9.4",
		"/static/leaflet/leaflet.css": ".leaflet-container",
		"/static/leaflet/LICENSE.txt": "BSD 2-Clause License",
	} {
		rec := get(site, path)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: status %d without %q", path, rec.Code, want)
		}
	}
}
