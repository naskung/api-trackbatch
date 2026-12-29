package web

import (
	"html"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
)

func TestArticlesReadInEveryLanguage(t *testing.T) {
	site := newShareSite(t, shareBase)
	for _, lang := range SupportedLanguages {
		cookie := &http.Cookie{Name: LanguageCookie, Value: lang}
		text := func(key string, args ...any) string {
			return template.HTMLEscapeString(site.catalog.Translate(lang, key, args...))
		}
		list := get(site, "/articles", cookie).Body.String()
		home := get(site, "/", cookie).Body.String()
		if !strings.Contains(list, `<a href="/articles" aria-current="page">`+text("nav.articles")+`</a>`) {
			t.Errorf("%s: the list should mark its own menu entry", lang)
		}
		for i, info := range articleInfos {
			title, summary := text("article."+info.Slug+".title"), text("article."+info.Slug+".summary")
			card := `<a class="article-card" href="` + info.path() + `">`
			if !strings.Contains(list, card) || !strings.Contains(list, title) || !strings.Contains(list, summary) {
				t.Errorf("%s: the list should show %s", lang, info.Slug)
			}
			if strings.Contains(home, card) != (i < homeArticleCount) {
				t.Errorf("%s: the home page should show the first %d articles", lang, homeArticleCount)
			}
			rec := get(site, info.path(), cookie)
			body := rec.Body.String()
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") == "" {
				t.Fatalf("%s %s: status %d", lang, info.Slug, rec.Code)
			}
			updated, _ := time.Parse(articleDateLayout, info.Updated)
			for _, want := range []string{
				"<h1>" + title + "</h1>", summary, text("articles.updated", "date", FormatDate(lang, updated)), text("articles.by"),
				`<a href="/articles" aria-current="true">`, `<meta property="og:type" content="article">`,
				`<meta property="article:modified_time" content="` + info.Updated + `">`,
				`<link rel="canonical" href="` + shareBase + info.path() + `">`, text("articles.cta.title"),
			} {
				if !strings.Contains(body, want) {
					t.Errorf("%s %s: missing %q", lang, info.Slug, want)
				}
			}
			if strings.Contains(body, card) || strings.Count(body, `<a class="article-card"`) != len(articleInfos)-1 {
				t.Errorf("%s %s: the end should link to the other articles only", lang, info.Slug)
			}
			if strings.Contains(body, "data-ad-zone") {
				t.Errorf("%s %s: articles carry no ad zone", lang, info.Slug)
			}
		}
	}
}

func TestArticleTranslationsKeepTheSameStructure(t *testing.T) {
	articles, err := loadArticles()
	if err != nil {
		t.Fatal(err)
	}
	tags := regexp.MustCompile(`<(h2 id="[^"]*"|h3|table|tr|li|blockquote|code|a href="[^"]*")`)
	for _, a := range articles {
		shape := func(lang string) string {
			return strings.Join(tags.FindAllString(string(a.bodies[lang].HTML), -1), "\n")
		}
		want := shape(DefaultLanguage)
		if len(a.bodies[DefaultLanguage].Sections) < 4 {
			t.Errorf("%s has too few sections for a table of contents", a.slug)
		}
		if a.updated.Before(a.published) {
			t.Errorf("%s was updated before it was published", a.slug)
		}
		for _, lang := range SupportedLanguages {
			if got := shape(lang); got != want {
				t.Errorf("%s in %s has different headings, tables, lists or links from Thai", a.slug, lang)
			}
			if strings.Count(string(a.bodies[lang].HTML), "<h2") != len(a.bodies[lang].Sections) {
				t.Errorf("%s in %s has a heading that the table of contents cannot link to", a.slug, lang)
			}
		}
	}
	files, err := articleFiles.ReadDir("articles")
	if err != nil || len(files) != len(articleInfos)*len(SupportedLanguages) {
		t.Errorf("%d article files for %d articles, %v", len(files), len(articleInfos), err)
	}
}

func TestArticleTextIsSafeAndItsLinksWork(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	anchor := regexp.MustCompile(`<a href="([^"]*)"([^>]*)>`)
	for _, a := range site.articles {
		for lang, body := range a.bodies {
			text := string(body.HTML)
			for _, banned := range []string{"<script", "<style", "<iframe", "<img", " style=", " onclick", "{{", "http://"} {
				if strings.Contains(text, banned) {
					t.Errorf("%s in %s contains %q", a.slug, lang, banned)
				}
			}
			for _, link := range anchor.FindAllStringSubmatch(text, -1) {
				target, attributes := html.UnescapeString(link[1]), link[2]
				if strings.HasPrefix(target, "https://") {
					if attributes != ` target="_blank" rel="noopener noreferrer"` {
						t.Errorf("%s in %s: %s should open safely in a new tab", a.slug, lang, target)
					}
					continue
				}
				if target == "/track/" {
					continue
				}
				path, fragment, _ := strings.Cut(target, "#")
				rec := get(site, path, &http.Cookie{Name: LanguageCookie, Value: lang})
				if rec.Code != http.StatusOK || fragment != "" && !strings.Contains(rec.Body.String(), `id="`+fragment+`"`) {
					t.Errorf("%s in %s: %s does not work (%d)", a.slug, lang, target, rec.Code)
				}
			}
		}
	}
}

func TestArticleAddresses(t *testing.T) {
	site := newShareSite(t, shareBase)
	path := articleInfos[0].path()
	for _, missing := range []string{"/articles/", "/articles/no-such-article", "/articles/no-such-article?lang=en", path + "/more"} {
		rec := get(site, missing)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "canonical") {
			t.Errorf("%s: status %d", missing, rec.Code)
		}
	}
	for _, page := range []string{"/articles", path} {
		rec := get(site, page+"?lang=en")
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != page || !strings.Contains(rec.Header().Get("Set-Cookie"), "tb_lang=en") {
			t.Errorf("%s?lang=en: %d %q", page, rec.Code, rec.Header().Get("Location"))
		}
		if got := consentReturnPath(page); got != page {
			t.Errorf("the cookie bar on %s returns to %s", page, got)
		}
	}
	if consentReturnPath("/articles/no-such-article") != "/" {
		t.Error("the cookie bar returns only to pages that exist")
	}
	sitemap := get(site, "/sitemap.xml").Body.String()
	if !strings.Contains(sitemap, "<loc>"+shareBase+path+"</loc>\n    <lastmod>"+articleInfos[0].Updated+"</lastmod>") || strings.Count(sitemap, "<lastmod>") != len(articleInfos) {
		t.Errorf("sitemap = %s", sitemap)
	}
}
