package web

import (
	"net/http"
	"time"

	"github.com/naskung/api-trackbatch/internal/visitors"
)

const (
	SeenCookie = "tb_seen"

	seenMaxAge = 365 * 24 * 3600
)

func (s *Site) VisitorKind(w http.ResponseWriter, r *http.Request) visitors.Kind {
	switch ConsentFromRequest(r) {
	case ConsentAccepted:
	case ConsentDeclined:
		s.forgetSeen(w, r)
		return visitors.KindUnknown
	default:
		return visitors.KindUnknown
	}
	today := s.options.Now().In(s.options.Location).Format(time.DateOnly)
	if cookie, err := r.Cookie(SeenCookie); err == nil {
		if _, err := time.Parse(time.DateOnly, cookie.Value); err == nil && cookie.Value <= today {
			if cookie.Value == today {
				return visitors.KindNew
			}
			return visitors.KindReturning
		}
	}
	s.setSeenCookie(w, today, seenMaxAge)
	return visitors.KindNew
}

func (s *Site) forgetSeen(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(SeenCookie); err == nil {
		s.setSeenCookie(w, "", -1)
	}
}

func (s *Site) setSeenCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: SeenCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.options.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
}
