package web

import (
	"bytes"
	"encoding/xml"
	"html/template"
	"net/http"
	"slices"

	"github.com/naskung/api-trackbatch/internal/sitesettings"
)

const (
	shareImagePath = "share.png"
	appPath        = "/track/"
)

var shareLocales = map[string]string{"th": "th_TH", "en": "en_US", "zh-Hans": "zh_CN"}

var sharePages = map[string]string{
	"home": "/", "guide": "/guide", "nearby": "/nearby", "articles": articlesPath, "account": "/account", "privacy": "/privacy", "terms": "/terms",
}

type shareView struct {
	URL    string
	Image  string
	Locale string
}

type startView struct {
	Price   string
	Credits string
	Custom  bool
}

var appHead = template.Must(template.New("apphead").Parse(`  <link rel="canonical" href="{{.Share.URL}}">
  <meta property="og:type" content="website">
  <meta property="og:site_name" content="{{.Name}}">
  <meta property="og:locale" content="{{.Share.Locale}}">
  <meta property="og:title" content="{{.Title}}">
  <meta property="og:description" content="{{.Description}}">
  <meta property="og:url" content="{{.Share.URL}}">
  <meta property="og:image" content="{{.Share.Image}}">
  <meta property="og:image:width" content="1200">
  <meta property="og:image:height" content="630">
  <meta property="og:image:alt" content="{{.Alt}}">
  <meta name="twitter:card" content="summary_large_image">
`))

func (s *Site) share(lang, path string) *shareView {
	if s.options.BaseURL == "" || path == "" {
		return nil
	}
	return &shareView{
		URL:    s.options.BaseURL + path,
		Image:  s.options.BaseURL + "/static/" + shareImagePath + "?v=" + s.assets,
		Locale: shareLocales[lang],
	}
}

func (s *Site) appShareTags() ([]byte, error) {
	share := s.share(DefaultLanguage, appPath)
	if share == nil {
		return nil, nil
	}
	text := pageData{
		Lang: DefaultLanguage, catalog: s.catalog,
		PaidOnly: s.options.PaidOnly, CreditsOnly: s.options.CreditsOnly, RecheckDays: s.options.RecheckDays,
	}
	var buf bytes.Buffer
	err := appHead.Execute(&buf, map[string]any{
		"Share": share, "Name": text.T("site.name"), "Title": text.T("meta.home.title"),
		"Description": text.Priced("meta.home.description"), "Alt": text.T("site.tagline"),
	})
	return buf.Bytes(), err
}

func (d pageData) Description() string {
	switch d.Page {
	case "guide", "privacy", "terms", "articles":
		return d.T(d.Page + ".lead")
	case "nearby":
		if d.Nearby != nil && d.Nearby.MapKey != "" {
			return d.T("nearby.lead")
		}
		return d.T("nearby.lead_links")
	case "account":
		return d.Priced("account.lead")
	case "article":
		if d.Article != nil {
			return d.Article.Summary
		}
		return d.T("articles.lead")
	default:
		return d.Priced("meta.home.description")
	}
}

func (s *Site) serveRobots(w http.ResponseWriter, r *http.Request) {
	body := "User-agent: *\nDisallow: /account/\nDisallow: /chat/\n"
	if s.options.BaseURL != "" {
		body += "\nSitemap: " + s.options.BaseURL + "/sitemap.xml\n"
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(body))
}

type sitemapURL struct {
	Location string `xml:"loc"`
	Modified string `xml:"lastmod,omitempty"`
}

func (s *Site) serveSitemap(w http.ResponseWriter, r *http.Request) {
	if s.options.BaseURL == "" {
		s.render(w, r, "notfound", http.StatusNotFound)
		return
	}
	paths := []string{appPath}
	for name, path := range sharePages {
		if name != "account" || s.options.Members.Enabled() {
			paths = append(paths, path)
		}
	}
	modified := map[string]string{}
	for _, info := range articleInfos {
		paths = append(paths, info.path())
		modified[info.path()] = info.Updated
	}
	slices.Sort(paths)
	set := struct {
		XMLName xml.Name     `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []sitemapURL `xml:"url"`
	}{}
	for _, path := range paths {
		set.URLs = append(set.URLs, sitemapURL{Location: s.options.BaseURL + path, Modified: modified[path]})
	}
	body, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		s.logger.Error("build sitemap failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/xml; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	w.Write([]byte(xml.Header))
	w.Write(append(body, '\n'))
}

func startOffer(settings sitesettings.Values, canBuy bool) *startView {
	offer, ok := settings.Cheapest()
	if !ok || !canBuy {
		return nil
	}
	_, listed := settings.Package(offer.Credits)
	return &startView{Price: FormatBaht(int64(offer.PriceBaht) * 100), Credits: groupDigits(int64(offer.Credits)), Custom: !listed}
}
