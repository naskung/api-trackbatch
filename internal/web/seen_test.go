package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/visitors"
)

func TestVisitorKindFollowsConsentAndTheFirstVisitDate(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	site.options.SecureCookies = true
	site.options.Location = time.FixedZone("ICT", 7*3600)
	now := time.Date(2026, 12, 7, 23, 30, 0, 0, time.UTC)
	site.options.Now = func() time.Time { return now }

	seen := func(value string) *http.Cookie { return &http.Cookie{Name: SeenCookie, Value: value} }
	accepted := &http.Cookie{Name: ConsentCookie, Value: ConsentAccepted}
	declined := &http.Cookie{Name: ConsentCookie, Value: ConsentDeclined}
	const keep, write, remove = "keep", "write", "remove"
	cases := []struct {
		name    string
		cookies []*http.Cookie
		kind    visitors.Kind
		cookie  string
	}{
		{"no choice yet", nil, visitors.KindUnknown, keep},
		{"no choice yet with an old cookie", []*http.Cookie{seen("2026-12-01")}, visitors.KindUnknown, keep},
		{"declined", []*http.Cookie{declined}, visitors.KindUnknown, keep},
		{"declined after accepting", []*http.Cookie{declined, seen("2026-12-01")}, visitors.KindUnknown, remove},
		{"first visit", []*http.Cookie{accepted}, visitors.KindNew, write},
		{"later on the first day", []*http.Cookie{accepted, seen("2026-12-08")}, visitors.KindNew, keep},
		{"the next day", []*http.Cookie{accepted, seen("2026-12-07")}, visitors.KindReturning, keep},
		{"a date that has not come", []*http.Cookie{accepted, seen("2027-01-01")}, visitors.KindNew, write},
		{"a broken cookie", []*http.Cookie{accepted, seen("0000")}, visitors.KindNew, write},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/presence", nil)
		for _, c := range tc.cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		if kind := site.VisitorKind(rec, req); kind != tc.kind {
			t.Errorf("%s: kind %d, want %d", tc.name, kind, tc.kind)
		}
		got := setCookie(rec, SeenCookie)
		switch tc.cookie {
		case keep:
			if got != nil {
				t.Errorf("%s: the cookie should not change, got %+v", tc.name, got)
			}
		case write:
			if got == nil || got.Value != "2026-12-08" || got.MaxAge != seenMaxAge || !got.HttpOnly || !got.Secure || got.SameSite != http.SameSiteLaxMode || got.Path != "/" {
				t.Errorf("%s: cookie %+v", tc.name, got)
			}
		case remove:
			if got == nil || got.Value != "" || got.MaxAge >= 0 || got.Path != "/" {
				t.Errorf("%s: the cookie should be removed, got %+v", tc.name, got)
			}
		}
	}
}

func TestDecliningCookiesForgetsTheFirstVisit(t *testing.T) {
	site := newTestSite(t, config.AdsConfig{}, t.TempDir())
	first := &http.Cookie{Name: SeenCookie, Value: "2026-12-01"}
	if got := setCookie(postConsent(site, url.Values{"choice": {ConsentDeclined}}, first), SeenCookie); got == nil || got.MaxAge >= 0 {
		t.Errorf("declining should remove the cookie, got %+v", got)
	}
	if got := setCookie(postConsent(site, url.Values{"choice": {ConsentAccepted}}, first), SeenCookie); got != nil {
		t.Errorf("accepting again should keep the first date, got %+v", got)
	}
	if got := setCookie(postConsent(site, url.Values{"choice": {ConsentDeclined}}), SeenCookie); got != nil {
		t.Errorf("nothing to remove, got %+v", got)
	}
}
