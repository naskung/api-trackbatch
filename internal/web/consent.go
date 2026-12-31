package web

import "net/http"

const (
	ConsentCookie   = "tb_consent"
	ConsentAccepted = "accepted"
	ConsentDeclined = "declined"

	consentMaxAge  = 180 * 24 * 3600
	languageMaxAge = 365 * 24 * 3600
	consentBodyMax = 1024
)

var consentReturnPaths = map[string]bool{
	"/":                true,
	"/guide":           true,
	"/privacy":         true,
	"/privacy#cookies": true,
	"/account":         true,
	"/nearby":          true,
}

func ConsentFromRequest(r *http.Request) string {
	cookie, err := r.Cookie(ConsentCookie)
	if err != nil {
		return ""
	}
	if cookie.Value == ConsentAccepted || cookie.Value == ConsentDeclined {
		return cookie.Value
	}
	return ""
}

func consentReturnPath(path string) string {
	if consentReturnPaths[path] || isArticlePath(path) {
		return path
	}
	return "/"
}

func (s *Site) saveConsent(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, consentBodyMax)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	choice := r.PostForm.Get("choice")
	if choice != ConsentAccepted && choice != ConsentDeclined {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     ConsentCookie,
		Value:    choice,
		Path:     "/",
		MaxAge:   consentMaxAge,
		SameSite: http.SameSiteLaxMode,
	})
	if choice == ConsentDeclined {
		s.forgetSeen(w, r)
	}
	if cookie, err := r.Cookie(LanguageCookie); err == nil {
		if lang, ok := NormalizeLanguage(cookie.Value); ok {
			setLanguageCookie(w, lang, choice == ConsentAccepted)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, consentReturnPath(r.PostForm.Get("return")), http.StatusSeeOther)
}

func setLanguageCookie(w http.ResponseWriter, lang string, persistent bool) {
	cookie := &http.Cookie{
		Name:     LanguageCookie,
		Value:    lang,
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
	}
	if persistent {
		cookie.MaxAge = languageMaxAge
	}
	http.SetCookie(w, cookie)
}
