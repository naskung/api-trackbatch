package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/visitors"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

type Options struct {
	Ads           config.AdsConfig
	FlutterWebDir string
	ContactEmail  string
	CacheTTL      time.Duration
	TTLDelivered  time.Duration
	TTLNotFound   time.Duration
	Presence      PresenceStats
	Logger        *slog.Logger
	AccountLogger *slog.Logger
	Members       *members.Service
	Settings      *sitesettings.Service
	Store         *storage.Store
	Chat          *chat.Service
	ClientKey     func(*http.Request) string
	CheckoutURL   string
	Location      *time.Location
	CreditsOnly   bool
	PaidOnly      bool
	RecheckDays   int
	Version       string
	MapsEmbedKey  string
	BaseURL       string
	SecureCookies bool
	Now           func() time.Time
}

type PresenceStats interface {
	Stats() visitors.Stats
}

type Site struct {
	adsTxt     []byte
	assets     string
	articles   []article
	carriers   []guideCarrier
	catalog    Catalog
	pages      map[string]*template.Template
	options    Options
	logger     *slog.Logger
	accountLog *slog.Logger
	mux        *http.ServeMux
}

var pageNames = []string{"home", "guide", "privacy", "terms", "notfound", "appmissing", "account", "nearby", "articles", "article"}

const xlsxMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func NewSite(options Options) (*Site, error) {
	if err := mime.AddExtensionType(".xlsx", xlsxMIME); err != nil {
		return nil, err
	}
	catalog, err := LoadCatalog()
	if err != nil {
		return nil, err
	}
	pages := make(map[string]*template.Template, len(pageNames))
	for _, name := range pageNames {
		tmpl, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", name, err)
		}
		pages[name] = tmpl
	}
	articles, err := loadArticles()
	if err != nil {
		return nil, err
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if options.Location == nil {
		options.Location = time.UTC
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.ClientKey == nil {
		options.ClientKey = func(r *http.Request) string { return r.RemoteAddr }
	}
	accountLog := options.AccountLogger
	if accountLog == nil {
		accountLog = logger
	}
	site := &Site{catalog: catalog, pages: pages, options: options, logger: logger, accountLog: accountLog, articles: articles, carriers: guideCarriers()}
	if options.Ads.TxtPath != "" {
		content, err := os.ReadFile(options.Ads.TxtPath)
		if err != nil {
			return nil, fmt.Errorf("read ADS_TXT_PATH: %w", err)
		}
		site.adsTxt = content
	}

	staticRoot, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	if site.assets, err = assetVersion(staticRoot); err != nil {
		return nil, err
	}
	appTags, err := site.appShareTags()
	if err != nil {
		return nil, err
	}
	app := &FlutterApp{Dir: options.FlutterWebDir, NotReady: http.HandlerFunc(site.serveAppMissing), Head: appTags}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", site.page("home", http.StatusOK))
	mux.HandleFunc("GET /guide", site.page("guide", http.StatusOK))
	mux.HandleFunc("GET /nearby", site.serveNearby)
	mux.HandleFunc("GET /articles", site.serveArticles)
	mux.HandleFunc("GET /articles/{slug}", site.serveArticle)
	mux.HandleFunc("GET /privacy", site.page("privacy", http.StatusOK))
	mux.HandleFunc("GET /terms", site.page("terms", http.StatusOK))
	mux.HandleFunc("GET /ads.txt", site.serveAdsTxt)
	mux.HandleFunc("GET /robots.txt", site.serveRobots)
	mux.HandleFunc("GET /sitemap.xml", site.serveSitemap)
	mux.Handle("POST /consent", http.NewCrossOriginProtection().Handler(http.HandlerFunc(site.saveConsent)))
	mux.Handle("GET /static/", cacheFor(time.Hour, http.StripPrefix("/static/", http.FileServerFS(staticRoot))))
	mux.Handle("GET /track", http.RedirectHandler("/track/", http.StatusMovedPermanently))
	mux.Handle("GET /track/", app)
	site.accountRoutes(mux)
	site.chatRoutes(mux)
	if options.Store != nil {
		mux.HandleFunc("GET /media/sponsor/{id}", site.serveSponsorImage)
	}
	mux.HandleFunc("/", site.page("notfound", http.StatusNotFound))
	site.mux = mux
	return site, nil
}

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Site) Catalog() Catalog {
	return s.catalog
}

type languageOption struct {
	Code    string
	Label   string
	Current bool
}

type privacyFacts struct {
	CacheTTL     string
	TTLDelivered string
	TTLNotFound  string
	Contact      string
}

type presenceView struct {
	Online   string
	Visitors string
}

type supportView struct {
	Phone   string
	TelHref template.URL
	Hours   string
	Days    string
}

type pageData struct {
	Lang           string
	HTMLLang       string
	Page           string
	Path           string
	ReturnPath     string
	Assets         string
	Version        string
	Consent        string
	AdsEnabled     bool
	Languages      []languageOption
	Carriers       []guideCarrier
	PhotoExamples  []guidePhoto
	Presence       *presenceView
	MemberCount    string
	Share          *shareView
	Start          *startView
	GoogleAds      bool
	Zones          map[string]*zoneView
	Privacy        privacyFacts
	MembersEnabled bool
	CreditsOnly    bool
	PaidOnly       bool
	RecheckDays    int
	ExpiryMonths   int
	SignedIn       bool
	Member         *headerMember
	Support        *supportView
	ChatEnabled    bool
	ChatActive     bool
	Account        *accountView
	Nearby         *nearbyView
	Articles       []articleView
	Article        *articleView
	formAction     string
	catalog        Catalog
}

func (d pageData) T(key string, args ...any) string {
	return d.catalog.Translate(d.Lang, key, args...)
}

func (d pageData) Priced(key string, args ...any) string {
	return d.catalog.Translate(d.Lang, d.catalog.Priced(key, d.PaidOnly, d.CreditsOnly), append(args, "days", d.RecheckDays)...)
}

func (s *Site) page(name string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status == http.StatusOK && s.redirectLanguage(w, r) {
			return
		}
		s.render(w, r, name, status)
	}
}

func (s *Site) redirectLanguage(w http.ResponseWriter, r *http.Request) bool {
	return RedirectLanguage(w, r)
}

func RedirectLanguage(w http.ResponseWriter, r *http.Request) bool {
	raw := r.URL.Query().Get("lang")
	if raw == "" {
		return false
	}
	if lang, ok := NormalizeLanguage(raw); ok {
		setLanguageCookie(w, lang, ConsentFromRequest(r) == ConsentAccepted)
	}
	http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
	return true
}

func (s *Site) serveAdsTxt(w http.ResponseWriter, r *http.Request) {
	if s.adsTxt == nil {
		s.render(w, r, "notfound", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	w.Write(s.adsTxt)
}

func (s *Site) serveAppMissing(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "appmissing", http.StatusServiceUnavailable)
}

func (s *Site) render(w http.ResponseWriter, r *http.Request, name string, status int) {
	s.renderWith(w, r, name, status, nil)
}

func (s *Site) renderWith(w http.ResponseWriter, r *http.Request, name string, status int, fill func(*pageData)) {
	lang := LanguageFromRequest(r)
	data := pageData{
		Lang:       lang,
		HTMLLang:   HTMLLang(lang),
		Page:       name,
		Path:       r.URL.Path,
		ReturnPath: consentReturnPath(r.URL.Path),
		Assets:     s.assets,
		Version:    s.options.Version,
		Consent:    ConsentFromRequest(r),
		AdsEnabled: s.options.Ads.Enabled,
		Share:      s.share(lang, sharePages[name]),
		catalog:    s.catalog,
		Privacy: privacyFacts{
			CacheTTL:     s.humanDuration(lang, s.options.CacheTTL),
			TTLDelivered: s.humanDuration(lang, s.options.TTLDelivered),
			TTLNotFound:  s.humanDuration(lang, s.options.TTLNotFound),
			Contact:      s.options.ContactEmail,
		},
	}
	for _, code := range SupportedLanguages {
		data.Languages = append(data.Languages, languageOption{
			Code: code, Label: s.catalog.Translate(code, "lang."+code), Current: code == lang,
		})
	}
	if name == "home" || name == "guide" {
		data.Carriers = s.carriers
	}
	if name == "home" {
		data.Articles = s.articleViews(lang, homeArticleCount, "")
	}
	if name == "guide" {
		data.PhotoExamples = guidePhotos
	}
	if s.options.Presence != nil {
		stats := s.options.Presence.Stats()
		data.Presence = &presenceView{Online: groupDigits(int64(stats.Online)), Visitors: groupDigits(stats.Visitors)}
	}
	if name == "privacy" {
		data.ReturnPath = "/privacy#cookies"
	}
	s.decorate(r, name, &data)
	if fill != nil {
		fill(&data)
	}
	if zonePages[name] {
		data.Zones, data.GoogleAds = s.pageZones(r, name, data.Consent == ConsentAccepted)
	}

	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		s.logger.Error("render page failed", "page", name, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	if data.Account != nil || data.Member != nil {
		h.Set("Cache-Control", "no-store")
	}
	h.Set("Content-Language", data.HTMLLang)
	h.Set("Vary", "Cookie")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if !data.GoogleAds {
		frameSource, imageSource := "", ""
		if data.Nearby != nil && data.Nearby.MapKey != "" {
			frameSource = "; frame-src " + mapsEmbedOrigin
			imageSource = " " + pinTilesOrigin
			h.Set("Permissions-Policy", nearbyPermission)
		}
		formAction := "'self'"
		if data.formAction != "" {
			formAction += " " + data.formAction
		}
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:"+imageSource+"; object-src 'none'; base-uri 'self'; form-action "+formAction+"; frame-ancestors 'none'"+frameSource)
	}
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *Site) decorate(r *http.Request, name string, data *pageData) {
	ctx := r.Context()
	data.MembersEnabled = s.options.Members.Enabled()
	data.CreditsOnly = s.options.CreditsOnly
	data.PaidOnly = s.options.PaidOnly
	data.RecheckDays = s.options.RecheckDays
	if data.MembersEnabled {
		var member storage.Member
		if member, data.SignedIn = s.options.Members.Current(r); data.SignedIn && name != "appmissing" {
			data.Member = s.headerMember(ctx, data.Lang, member)
		}
	}
	settings := s.siteSettings(ctx)
	data.ExpiryMonths = settings.CreditExpiryMonths
	if name == "home" && data.MembersEnabled {
		if settings.ShowMembers {
			data.MemberCount = s.memberCount(ctx, settings)
		}
		data.Start = startOffer(settings, settings.PromptPayAccount != "" || settings.AutoTopUp && s.options.Members.StripeConfigured())
	}
	if settings.SupportPhone != "" || settings.SupportHours != "" {
		data.Support = &supportView{
			Phone:   settings.SupportPhone,
			TelHref: telHref(settings.SupportPhone),
			Hours:   settings.SupportHours,
			Days:    data.T("support.days." + settings.SupportDays),
		}
	}
	if s.options.Chat != nil && settings.ChatEnabled && name != "appmissing" {
		data.ChatEnabled = true
		_, data.ChatActive = s.options.Chat.Thread(r)
	}
}

func (s *Site) memberCount(ctx context.Context, settings sitesettings.Values) string {
	total, _, err := s.options.Store.MemberCounts(ctx, time.Now())
	if err != nil {
		s.logger.Error("count members failed", "error", err)
		return ""
	}
	count, shown := settings.MemberCount(total)
	if !shown {
		return ""
	}
	return groupDigits(int64(count))
}

func telHref(phone string) template.URL {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' || r == '+' && b.Len() == 0 {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return template.URL("tel:" + b.String())
}

func (s *Site) serveSponsorImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.render(w, r, "notfound", http.StatusNotFound)
		return
	}
	ad, ok, err := s.options.Store.SponsorAdImage(r.Context(), id)
	if err != nil || !ok || !ad.Active {
		s.render(w, r, "notfound", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ad.ImageType)
	h.Set("Cache-Control", "public, max-age=3600")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Write(ad.Image)
}

func (s *Site) humanDuration(lang string, d time.Duration) string {
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return s.catalog.Translate(lang, "duration.days", "n", int(d/(24*time.Hour)))
	case d >= time.Hour && d%time.Hour == 0:
		return s.catalog.Translate(lang, "duration.hours", "n", int(d/time.Hour))
	default:
		return s.catalog.Translate(lang, "duration.minutes", "n", max(int(d.Round(time.Minute)/time.Minute), 1))
	}
}

func groupDigits(n int64) string {
	digits := strconv.FormatInt(n, 10)
	var b strings.Builder
	if n < 0 {
		b.WriteByte('-')
		digits = digits[1:]
	}
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func cacheFor(d time.Duration, next http.Handler) http.Handler {
	value := "public, max-age=" + strconv.Itoa(int(d.Seconds()))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", value)
		next.ServeHTTP(w, r)
	})
}

func assetVersion(root fs.FS) (string, error) {
	hash := sha256.New()
	err := fs.WalkDir(root, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".css") && !strings.HasSuffix(path, ".js") && !strings.HasPrefix(path, "carriers/") && !strings.HasPrefix(path, "places/") && path != shareImagePath {
			return nil
		}
		content, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		hash.Write([]byte(path))
		hash.Write(content)
		return nil
	})
	return hex.EncodeToString(hash.Sum(nil))[:12], err
}
