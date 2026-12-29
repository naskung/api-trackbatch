package web

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"time"
)

//go:embed articles/*.html
var articleFiles embed.FS

const (
	articlesPath      = "/articles"
	homeArticleCount  = 3
	articleDateLayout = "2006-01-02"
)

type articleInfo struct {
	Slug      string
	Published string
	Updated   string
}

var articleInfos = []articleInfo{
	{Slug: "delivery-failed", Published: "2026-12-29", Updated: "2026-12-29"},
	{Slug: "cod-follow-up", Published: "2026-12-29", Updated: "2026-12-29"},
	{Slug: "tracking-number-formats", Published: "2026-12-29", Updated: "2026-12-29"},
}

type articleSection struct {
	ID    string
	Title string
}

type articleBody struct {
	HTML     template.HTML
	Sections []articleSection
}

type article struct {
	slug      string
	published time.Time
	updated   time.Time
	bodies    map[string]articleBody
}

type articleView struct {
	Slug         string
	Path         string
	Title        string
	Summary      string
	Updated      string
	PublishedISO string
	UpdatedISO   string
	Body         template.HTML
	Sections     []articleSection
}

var articleHeading = regexp.MustCompile(`<h2 id="([a-z0-9-]+)">([^<]+)</h2>`)

func (i articleInfo) path() string {
	return articlesPath + "/" + i.Slug
}

func isArticlePath(path string) bool {
	if path == articlesPath {
		return true
	}
	for _, info := range articleInfos {
		if path == info.path() {
			return true
		}
	}
	return false
}

func loadArticles() ([]article, error) {
	out := make([]article, 0, len(articleInfos))
	for _, info := range articleInfos {
		published, err := time.Parse(articleDateLayout, info.Published)
		if err != nil {
			return nil, fmt.Errorf("article %s: %w", info.Slug, err)
		}
		updated, err := time.Parse(articleDateLayout, info.Updated)
		if err != nil {
			return nil, fmt.Errorf("article %s: %w", info.Slug, err)
		}
		bodies := make(map[string]articleBody, len(SupportedLanguages))
		for _, lang := range SupportedLanguages {
			text, err := articleFiles.ReadFile("articles/" + info.Slug + "." + lang + ".html")
			if err != nil {
				return nil, fmt.Errorf("read article: %w", err)
			}
			body := articleBody{HTML: template.HTML(text)}
			for _, heading := range articleHeading.FindAllStringSubmatch(string(text), -1) {
				body.Sections = append(body.Sections, articleSection{ID: heading[1], Title: strings.TrimSpace(heading[2])})
			}
			bodies[lang] = body
		}
		out = append(out, article{slug: info.Slug, published: published, updated: updated, bodies: bodies})
	}
	return out, nil
}

func (s *Site) articleView(lang string, a article) articleView {
	body := a.bodies[lang]
	return articleView{
		Slug:         a.slug,
		Path:         articlesPath + "/" + a.slug,
		Title:        s.catalog.Translate(lang, "article."+a.slug+".title"),
		Summary:      s.catalog.Translate(lang, "article."+a.slug+".summary"),
		Updated:      FormatDate(lang, a.updated),
		PublishedISO: a.published.Format(articleDateLayout),
		UpdatedISO:   a.updated.Format(articleDateLayout),
		Body:         body.HTML,
		Sections:     body.Sections,
	}
}

func (s *Site) articleViews(lang string, limit int, except string) []articleView {
	views := make([]articleView, 0, len(s.articles))
	for _, a := range s.articles {
		if a.slug != except && len(views) < limit {
			views = append(views, s.articleView(lang, a))
		}
	}
	return views
}

func (s *Site) serveArticles(w http.ResponseWriter, r *http.Request) {
	if s.redirectLanguage(w, r) {
		return
	}
	s.renderWith(w, r, "articles", http.StatusOK, func(d *pageData) {
		d.Articles = s.articleViews(d.Lang, len(s.articles), "")
	})
}

func (s *Site) serveArticle(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	for _, a := range s.articles {
		if a.slug != slug {
			continue
		}
		if s.redirectLanguage(w, r) {
			return
		}
		s.renderWith(w, r, "article", http.StatusOK, func(d *pageData) {
			view := s.articleView(d.Lang, a)
			d.Article = &view
			d.Articles = s.articleViews(d.Lang, len(s.articles), a.slug)
			d.Share = s.share(d.Lang, view.Path)
		})
		return
	}
	s.render(w, r, "notfound", http.StatusNotFound)
}
