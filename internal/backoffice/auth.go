package backoffice

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/naskung/api-trackbatch/internal/storage"
)

const (
	SessionCookie  = "tb_admin"
	sessionTTL     = 12 * time.Hour
	maxFailures    = 5
	lockoutPeriod  = 15 * time.Minute
	loginBodyLimit = 4096
)

type lockouts struct {
	mu       sync.Mutex
	failures map[string][]time.Time
}

func (l *lockouts) locked(name string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.recent(name, now)
	return len(recent) >= maxFailures
}

func (l *lockouts) fail(name string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures[name] = append(l.recent(name, now), now)
}

func (l *lockouts) clear(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, name)
}

func (l *lockouts) recent(name string, now time.Time) []time.Time {
	var keep []time.Time
	for _, at := range l.failures[name] {
		if now.Sub(at) < lockoutPeriod {
			keep = append(keep, at)
		}
	}
	if len(keep) == 0 {
		delete(l.failures, name)
	}
	return keep
}

type userKey struct{}

func userFrom(ctx context.Context) *storage.AdminUser {
	user, _ := ctx.Value(userKey{}).(*storage.AdminUser)
	return user
}

func (o *Office) currentUser(r *http.Request) (*storage.AdminUser, string) {
	cookie, err := r.Cookie(SessionCookie)
	if err != nil || cookie.Value == "" {
		return nil, ""
	}
	hash := hashToken(cookie.Value)
	user, ok, err := o.store.AdminSession(r.Context(), hash, o.now())
	if err != nil {
		o.logger.Error("read admin session failed", "error", err)
		return nil, ""
	}
	if !ok {
		return nil, ""
	}
	return &user, hash
}

func (o *Office) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, loginBodyLimit)
	if err := r.ParseForm(); err != nil {
		o.renderLogin(w, r, "bad_request", http.StatusBadRequest)
		return
	}
	username := strings.TrimSpace(r.PostForm.Get("username"))
	password := r.PostForm.Get("password")
	key := strings.ToLower(username)
	now := o.now()
	if allowed, _ := o.loginLimiter.Allow(o.options.ClientKey(r)); !allowed || o.lockouts.locked(key, now) {
		o.renderLogin(w, r, "locked", http.StatusTooManyRequests)
		return
	}
	user, found, err := o.store.AdminByUsername(r.Context(), username)
	if err != nil {
		o.logger.Error("read admin failed", "error", err)
		o.renderLogin(w, r, "unavailable", http.StatusInternalServerError)
		return
	}
	hash := decoyHash()
	if found {
		hash = user.PasswordHash
	}
	if !CheckPassword(hash, password) || !found || user.Disabled {
		o.lockouts.fail(key, now)
		o.logger.Warn("admin sign-in failed")
		o.renderLogin(w, r, "wrong", http.StatusUnauthorized)
		return
	}
	o.lockouts.clear(key)
	token := randomToken()
	if err := o.store.CreateAdminSession(r.Context(), hashToken(token), user.ID, now.Add(sessionTTL)); err != nil {
		o.logger.Error("create admin session failed", "error", err)
		o.renderLogin(w, r, "unavailable", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: token, Path: o.base, MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, Secure: o.options.SecureCookies, SameSite: http.SameSiteStrictMode,
	})
	o.logger.Info("admin signed in", "admin", user.ID)
	http.Redirect(w, r, o.base+"/", http.StatusSeeOther)
}

func (o *Office) logout(w http.ResponseWriter, r *http.Request) {
	if _, hash := o.currentUser(r); hash != "" {
		if err := o.store.DeleteAdminSession(r.Context(), hash); err != nil {
			o.logger.Error("delete admin session failed", "error", err)
		}
	}
	o.clearSession(w)
	http.Redirect(w, r, o.base+"/login", http.StatusSeeOther)
}

func (o *Office) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: "", Path: o.base, MaxAge: -1,
		HttpOnly: true, Secure: o.options.SecureCookies, SameSite: http.SameSiteStrictMode,
	})
}

func randomToken() string {
	buf := make([]byte, 32)
	rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
