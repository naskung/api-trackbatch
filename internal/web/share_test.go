package web

import (
	"bytes"
	"context"
	"encoding/xml"
	"html"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const shareBase = "https://example.com"

func newShareSite(t *testing.T, base string) *Site {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><head><title>app</title></head><body></body></html>"), 0o644)
	os.WriteFile(filepath.Join(dir, "other.html"), []byte("<html><head></head></html>"), 0o644)
	site, err := NewSite(Options{FlutterWebDir: dir, CacheTTL: time.Hour, TTLDelivered: time.Hour, TTLNotFound: time.Hour, BaseURL: base})
	if err != nil {
		t.Fatal(err)
	}
	return site
}

func tagValue(t *testing.T, page, pattern string) string {
	t.Helper()
	found := regexp.MustCompile(pattern).FindAllStringSubmatch(page, -1)
	if len(found) != 1 {
		t.Fatalf("%s appears %d times", pattern, len(found))
	}
	return html.UnescapeString(found[0][1])
}

func TestEveryPageCanBeSharedWithItsOwnTitleAndPicture(t *testing.T) {
	site := newShareSite(t, shareBase)
	descriptions := map[string]string{}
	for _, path := range []string{"/", "/guide", "/nearby", "/articles", "/articles/delivery-failed", "/articles/cod-follow-up", "/articles/tracking-number-formats", "/privacy", "/terms", "/track/"} {
		page := get(site, path).Body.String()
		if got := tagValue(t, page, `<link rel="canonical" href="([^"]*)">`); got != shareBase+path {
			t.Errorf("%s canonical = %q", path, got)
		}
		if got := tagValue(t, page, `<meta property="og:url" content="([^"]*)">`); got != shareBase+path {
			t.Errorf("%s og:url = %q", path, got)
		}
		title := tagValue(t, page, `<meta property="og:title" content="([^"]*)">`)
		if path != "/track/" && title != tagValue(t, page, `<title>([^<]*)</title>`) || !strings.Contains(title, "เช็กยกบิล") {
			t.Errorf("%s og:title = %q", path, title)
		}
		description := tagValue(t, page, `<meta property="og:description" content="([^"]*)">`)
		if description == "" || strings.Contains(description, "{") {
			t.Errorf("%s og:description = %q", path, description)
		}
		if path != "/track/" {
			if other, seen := descriptions[description]; seen {
				t.Errorf("%s and %s share a description", path, other)
			}
			descriptions[description] = path
		}
		image := tagValue(t, page, `<meta property="og:image" content="([^"]*)">`)
		if !strings.HasPrefix(image, shareBase+"/static/share.png?v=") {
			t.Fatalf("%s og:image = %q", path, image)
		}
		rec := get(site, strings.TrimPrefix(image, shareBase))
		picture, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		if rec.Code != http.StatusOK || err != nil || picture.Width != 1200 || picture.Height != 630 {
			t.Fatalf("share picture = %d %+v %v", rec.Code, picture, err)
		}
	}
	if page := get(site, "/does-not-exist").Body.String(); strings.Contains(page, "og:url") || strings.Contains(page, "canonical") {
		t.Error("a missing page has no address to share")
	}
	for _, path := range []string{"/", "/track/"} {
		if page := get(newShareSite(t, ""), path).Body.String(); strings.Contains(page, "og:") || strings.Contains(page, "canonical") {
			t.Errorf("%s needs PUBLIC_BASE_URL for share tags", path)
		}
	}
}

func TestShareTagsChangeOnlyTheAppDocument(t *testing.T) {
	site := newShareSite(t, shareBase)
	rec := get(site, "/track/some/route")
	page := rec.Body.String()
	if !strings.HasSuffix(page, "</head><body></body></html>") || strings.Count(page, "</head>") != 1 || strings.Contains(page, "<script") {
		t.Fatalf("app document = %s", page)
	}
	if rec.Header().Get("Content-Security-Policy") != appContentSecurityPolicy {
		t.Error("the app keeps its own CSP")
	}
	if other := get(site, "/track/other.html").Body.String(); other != "<html><head></head></html>" {
		t.Errorf("other app files must stay as built, got %q", other)
	}
}

func TestSearchEnginesGetRobotsAndSitemap(t *testing.T) {
	site := newShareSite(t, shareBase)
	robots := get(site, "/robots.txt")
	if robots.Code != http.StatusOK || !strings.HasPrefix(robots.Header().Get("Content-Type"), "text/plain") ||
		!strings.Contains(robots.Body.String(), "Sitemap: "+shareBase+"/sitemap.xml\n") || strings.Contains(robots.Body.String(), "admin") {
		t.Fatalf("robots.txt = %d %q", robots.Code, robots.Body)
	}
	addresses := func(site *Site) string {
		rec := get(site, "/sitemap.xml")
		var set struct {
			URLs []struct {
				Location string `xml:"loc"`
			} `xml:"url"`
		}
		if err := xml.Unmarshal(rec.Body.Bytes(), &set); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("sitemap = %d %v", rec.Code, err)
		}
		var paths []string
		for _, u := range set.URLs {
			path := strings.TrimPrefix(u.Location, shareBase)
			if page := get(site, path); page.Code != http.StatusOK {
				t.Errorf("sitemap lists %s, which answers %d", u.Location, page.Code)
			}
			paths = append(paths, path)
		}
		return strings.Join(paths, " ")
	}
	if got := addresses(site); got != "/ /articles /articles/cod-follow-up /articles/delivery-failed /articles/tracking-number-formats /guide /nearby /privacy /terms /track/" {
		t.Errorf("sitemap = %s", got)
	}
	members := newMemberSite(t)
	members.site.options.BaseURL = shareBase
	if got := addresses(members.site); got != "/ /account /articles /articles/cod-follow-up /articles/delivery-failed /articles/tracking-number-formats /guide /nearby /privacy /terms /track/" {
		t.Errorf("sitemap with members = %s", got)
	}

	local := newShareSite(t, "")
	if rec := get(local, "/sitemap.xml"); rec.Code != http.StatusNotFound {
		t.Errorf("a sitemap needs PUBLIC_BASE_URL, got %d", rec.Code)
	}
	if rec := get(local, "/robots.txt"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Sitemap") {
		t.Errorf("robots.txt without PUBLIC_BASE_URL = %d %q", rec.Code, rec.Body)
	}
}

func TestStartingPriceFollowsTheBackOffice(t *testing.T) {
	e := newMemberSite(t)
	pages := func() (string, string) { return get(e.site, "/").Body.String(), get(e.site, "/account").Body.String() }
	values, _ := e.settings.Get(context.Background())
	save := func() {
		if err := e.settings.Save(context.Background(), values); err != nil {
			t.Fatal(err)
		}
	}

	home, account := pages()
	if !strings.Contains(home, "เติมเครดิตเริ่มต้นแค่ 50 บาท เช็กได้ 50 เลข") {
		t.Error("home should show the custom minimum as the starting price")
	}
	if !strings.Contains(account, "เริ่มต้นแค่ 50 บาท ได้ 50 เครดิต") || !strings.Contains(account, "เริ่ม 50 บาท") {
		t.Error("the top-up page should show the custom minimum as the starting price")
	}

	values.CustomMinCredits = 10
	save()
	if home, _ = pages(); !strings.Contains(home, "เติมเครดิตเริ่มต้นแค่ 10 บาท เช็กได้ 10 เลข") {
		t.Error("the starting price should follow the settings")
	}

	values.CustomMinCredits = 0
	save()
	home, account = pages()
	if !strings.Contains(home, "เติมเครดิตเริ่มต้นแค่ 99 บาท เช็กได้ 100 เลข") || strings.Contains(account, "data-start-price") {
		t.Error("without a custom pack the smallest pack is the starting price and needs no extra line")
	}

	values.AutoTopUp, values.PromptPayAccount = false, ""
	save()
	if home, _ = pages(); strings.Contains(home, "data-start-price") {
		t.Error("no price while customers cannot pay")
	}

	values.PromptPayAccount, values.Packages = "0812345678", nil
	save()
	if home, _ = pages(); strings.Contains(home, "data-start-price") {
		t.Error("no price while nothing is on sale")
	}
}
