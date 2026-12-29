package backoffice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/hoststats"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/ratelimit"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/web"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

type Options struct {
	Base             string
	Store            *storage.Store
	Members          *members.Service
	Settings         *sitesettings.Service
	Chat             *chat.Service
	Catalog          web.Catalog
	ClientKey        func(*http.Request) string
	SecureCookies    bool
	GoogleConfigured bool
	StripeConfigured bool
	GoogleAdsEnabled bool
	AdSenseClient    string
	DatabasePath     string
	WebDir           string
	BackupDir        string
	ProgramPath      string
	StartedAt        time.Time
	Host             func() hoststats.Host
	ProviderQuota    func(context.Context) (ProviderQuota, error)
	Location         *time.Location
	Logger           *slog.Logger
}

type Office struct {
	options      Options
	base         string
	store        *storage.Store
	pages        map[string]*template.Template
	assets       string
	mux          *http.ServeMux
	logger       *slog.Logger
	lockouts     *lockouts
	loginLimiter *ratelimit.Limiter
	now          func() time.Time
	quotaReading quotaReading
}

type section struct {
	key   string
	path  string
	roles []string
}

var sections = []section{
	{key: "dashboard", path: "/", roles: Roles},
	{key: "credits", path: "/credits", roles: staffRoles},
	{key: "members", path: "/members", roles: staffRoles},
	{key: "log", path: "/log", roles: staffRoles},
	{key: "sales", path: "/sales", roles: staffRoles},
	{key: "chat", path: "/chat", roles: Roles},
	{key: "ads", path: "/ads", roles: []string{RoleOwner, RoleAdmin}},
	{key: "server", path: "/server", roles: serverRoles},
	{key: "system", path: "/system", roles: serverRoles},
	{key: "settings", path: "/settings", roles: []string{RoleOwner}},
	{key: "users", path: "/users", roles: []string{RoleOwner}},
	{key: "password", path: "/password", roles: Roles},
}

var staffRoles = []string{RoleOwner, RoleAdmin}

var pageNames = []string{"login", "dashboard", "credits", "members", "member", "log", "sales", "receipt", "chat", "thread", "ads", "server", "system", "settings", "users", "password"}

func New(options Options) (*Office, error) {
	if options.Location == nil {
		options.Location = time.UTC
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.ClientKey == nil {
		options.ClientKey = func(r *http.Request) string { return r.RemoteAddr }
	}
	if options.StartedAt.IsZero() {
		options.StartedAt = time.Now()
	}
	if options.ProgramPath == "" {
		options.ProgramPath, _ = os.Executable()
	}
	if options.Host == nil {
		disk := filepath.Dir(options.DatabasePath)
		options.Host = func() hoststats.Host { return hoststats.Read(disk, "/proc") }
	}
	o := &Office{
		options:      options,
		base:         "/" + strings.Trim(options.Base, "/"),
		store:        options.Store,
		pages:        make(map[string]*template.Template),
		logger:       options.Logger,
		lockouts:     &lockouts{failures: make(map[string][]time.Time)},
		loginLimiter: ratelimit.NewPerMinute(10, 10),
		now:          time.Now,
	}
	for _, name := range pageNames {
		tmpl, err := template.ParseFS(templateFiles, "templates/layout.html", "templates/parts.html", "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		o.pages[name] = tmpl
	}
	staticRoot, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	fs.WalkDir(staticRoot, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			content, _ := fs.ReadFile(staticRoot, path)
			hash.Write(content)
		}
		return nil
	})
	o.assets = hex.EncodeToString(hash.Sum(nil))[:12]
	o.routes(staticRoot)
	return o, nil
}

func (o *Office) SetClock(now func() time.Time) {
	o.now = now
	o.loginLimiter.SetClock(now)
}

func (o *Office) Base() string {
	return o.base
}

func (o *Office) routes(staticRoot fs.FS) {
	b := o.base
	protect := http.NewCrossOriginProtection()
	post := func(pattern string, role []string, h http.HandlerFunc) {
		o.mux.Handle("POST "+b+pattern, protect.Handler(o.require(role, h)))
	}
	o.mux = http.NewServeMux()
	o.mux.Handle("GET "+b+"/static/", http.StripPrefix(b+"/static/", http.FileServerFS(staticRoot)))
	o.mux.HandleFunc("GET "+b, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, b+"/", http.StatusMovedPermanently)
	})
	o.mux.HandleFunc("GET "+b+"/login", o.showLogin)
	o.mux.Handle("POST "+b+"/login", protect.Handler(http.HandlerFunc(o.login)))
	o.mux.Handle("POST "+b+"/logout", protect.Handler(http.HandlerFunc(o.logout)))

	all := Roles
	staff := []string{RoleOwner, RoleAdmin}
	owner := []string{RoleOwner}
	o.mux.Handle("GET "+b+"/{$}", o.require(all, o.dashboard))
	o.mux.Handle("GET "+b+"/credits", o.require(staff, o.credits))
	post("/credits/grant", staff, o.grantCredits)
	post("/credits/revoke", staff, o.revokeCredits)
	post("/credits/transfers/approve", staff, o.resolveTransfer(true))
	post("/credits/transfers/reject", staff, o.resolveTransfer(false))
	o.mux.Handle("GET "+b+"/members", o.require(staff, o.membersList))
	o.mux.Handle("GET "+b+"/members/{code}", o.require(staff, o.member))
	post("/members/{code}/compensate", staff, o.compensate)
	post("/members/{code}/delete", owner, o.deleteMember)
	o.mux.Handle("GET "+b+"/log", o.require(staff, o.creditLog))
	o.mux.Handle("GET "+b+"/sales", o.require(staff, o.sales))
	o.mux.Handle("GET "+b+"/sales/{id}", o.require(staff, o.receipt))
	o.mux.Handle("GET "+b+"/chat", o.require(all, o.chatList))
	o.mux.Handle("GET "+b+"/chat/inbox", o.require(all, o.chatInbox))
	o.mux.Handle("GET "+b+"/chat/{id}", o.require(all, o.chatThread))
	o.mux.Handle("GET "+b+"/chat/{id}/messages", o.require(all, o.chatPoll))
	post("/chat/{id}/reply", all, o.chatReply)
	post("/chat/{id}/status", all, o.chatStatus)
	o.mux.Handle("GET "+b+"/ads", o.require(staff, o.ads))
	o.mux.Handle("GET "+b+"/ads/{id}/image", o.require(staff, o.adImage))
	o.mux.Handle("POST "+b+"/ads", protect.Handler(o.require(staff, o.createAd)))
	post("/ads/{id}/toggle", staff, o.toggleAd)
	post("/ads/{id}/delete", staff, o.deleteAd)
	post("/ads/placements", staff, o.placeAd)
	post("/ads/placements/{id}/move", staff, o.moveAd)
	post("/ads/placements/{id}/delete", staff, o.unplaceAd)
	post("/ads/google", staff, o.createGoogleAd)
	post("/ads/google/{id}/toggle", staff, o.toggleGoogleAd)
	post("/ads/google/{id}/delete", staff, o.deleteGoogleAd)
	o.mux.Handle("GET "+b+"/server", o.require(serverRoles, o.server))
	o.mux.Handle("GET "+b+"/system", o.require(serverRoles, o.systemLog))
	o.mux.Handle("GET "+b+"/settings", o.require(owner, o.settings))
	post("/settings", owner, o.saveSettings)
	o.mux.Handle("GET "+b+"/users", o.require(owner, o.users))
	post("/users", owner, o.createUser)
	post("/users/{id}", owner, o.updateUser)
	post("/users/{id}/password", owner, o.resetPassword)
	o.mux.Handle("GET "+b+"/password", o.require(all, o.passwordPage))
	post("/password", all, o.changePassword)
	o.mux.HandleFunc(b+"/", func(w http.ResponseWriter, r *http.Request) {
		o.notFound(w)
	})
}

func (o *Office) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
	o.mux.ServeHTTP(w, r)
}

func (o *Office) require(roles []string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := o.currentUser(r)
		if user == nil {
			if r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "/messages") && !strings.HasSuffix(r.URL.Path, "/chat/inbox") {
				http.Redirect(w, r, o.base+"/login", http.StatusSeeOther)
				return
			}
			http.Error(w, "sign in again", http.StatusUnauthorized)
			return
		}
		if !slices.Contains(roles, user.Role) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet && web.RedirectLanguage(w, r) {
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	})
}

func (o *Office) notFound(w http.ResponseWriter) {
	http.Error(w, "not found", http.StatusNotFound)
}

type navItem struct {
	Key    string
	Href   string
	Active bool
	Badge  int
}

type languageOption struct {
	Code    string
	Label   string
	Current bool
}

type view struct {
	Lang      string
	HTMLLang  string
	Base      string
	Assets    string
	Path      string
	Page      string
	Title     string
	User      *storage.AdminUser
	Nav       []navItem
	Languages []languageOption
	Flash     string
	FlashTone string
	Data      any
	catalog   web.Catalog
	location  *time.Location
	now       time.Time
}

func (v view) T(key string, args ...any) string {
	return v.catalog.Translate(v.Lang, key, args...)
}

func (v view) Date(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return web.FormatDate(v.Lang, t.In(v.location))
}

func (v view) DateTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return web.FormatDateTime(v.Lang, t.In(v.location))
}

func (v view) Num(n any) string {
	switch x := n.(type) {
	case int:
		return web.GroupDigits(int64(x))
	case int64:
		return web.GroupDigits(x)
	}
	return ""
}

func (v view) Initial(name string) string {
	for _, r := range name {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func (v view) Code(code string) string {
	return members.FormatCode(code)
}

func (v view) Baht(satang int64) string {
	return v.T("price.baht", "n", web.FormatBaht(satang))
}

func (v view) Money(satang int64) string {
	return web.GroupDigits(satang/100) + "." + strconv.FormatInt(100+satang%100, 10)[1:]
}

func (v view) Receipt(n int64) string {
	return receiptNumber(n)
}

func (o *Office) render(w http.ResponseWriter, r *http.Request, page string, status int, data any) {
	lang := web.LanguageFromRequest(r)
	v := view{
		Lang: lang, HTMLLang: web.HTMLLang(lang), Base: o.base, Assets: o.assets, Path: r.URL.Path, Page: page,
		User: userFrom(r.Context()), Data: data, catalog: o.options.Catalog, location: o.options.Location, now: o.now(),
	}
	if titled, ok := data.(interface{ PageTitle() string }); ok {
		v.Title = titled.PageTitle()
	}
	for _, code := range web.SupportedLanguages {
		v.Languages = append(v.Languages, languageOption{Code: code, Label: v.T("lang." + code), Current: code == lang})
	}
	if v.User != nil {
		unread, _ := o.options.Chat.Unread(r.Context())
		for _, s := range sections {
			if !slices.Contains(s.roles, v.User.Role) {
				continue
			}
			item := navItem{Key: s.key, Href: o.base + s.path, Active: s.key == page || (s.key == "chat" && page == "thread") || (s.key == "sales" && page == "receipt") || (s.key == "members" && page == "member")}
			if s.key == "chat" {
				item.Badge = unread
			}
			if s.key == "credits" {
				item.Badge, _ = o.options.Members.CountPendingTransfers(r.Context())
			}
			if s.key == "log" {
				item.Badge, _ = o.options.Members.CountStuckChecks(r.Context())
			}
			if s.key == "system" {
				item.Badge, _ = o.store.CountLogProblems(r.Context(), v.now.Add(-problemWindow))
			}
			v.Nav = append(v.Nav, item)
		}
	}
	q := r.URL.Query()
	if key := q.Get("ok"); flashKeys[key] {
		v.Flash, v.FlashTone = v.T("admin.ok."+key), "ok"
	} else if key := q.Get("err"); flashKeys[key] {
		v.Flash, v.FlashTone = v.T("admin.err."+key), "error"
	}
	var buf bytes.Buffer
	if err := o.pages[page].ExecuteTemplate(&buf, "layout", v); err != nil {
		o.logger.Error("render admin page failed", "page", page, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

var flashKeys = map[string]bool{
	"granted": true, "revoked": true, "saved": true, "user_created": true, "user_updated": true,
	"password_reset": true, "password_changed": true, "ad_created": true, "ad_updated": true, "ad_deleted": true,
	"replied": true, "status": true,
	"placed": true, "moved": true, "unplaced": true, "google_created": true, "google_updated": true, "google_deleted": true,
	"bad_place": true, "zone_google": true, "google_track": true, "bad_google": true,
	"unknown_member": true, "bad_amount": true, "bad_settings": true, "bad_packages": true,
	"bad_username": true, "bad_role": true, "weak_password": true, "duplicate": true, "last_owner": true, "self": true,
	"wrong_password": true, "mismatch": true, "bad_ad": true, "bad_image": true, "empty": true, "too_long": true,
	"unavailable": true, "transfer_approved": true, "transfer_rejected": true, "transfer_resolved": true, "unknown_transfer": true,
	"compensated": true, "bad_reason": true, "note_required": true, "note_too_long": true, "note_numbers": true, "check_settled": true,
	"member_deleted": true, "confirm_code": true,
}

func (o *Office) redirect(w http.ResponseWriter, r *http.Request, path, kind, key string) {
	target, fragment, _ := strings.Cut(o.base+path, "#")
	if key != "" {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + kind + "=" + key
	}
	if fragment != "" {
		target += "#" + fragment
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
