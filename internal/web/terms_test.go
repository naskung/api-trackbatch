package web

import (
	"html/template"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
)

func TestTermsExplainCreditsAndRefunds(t *testing.T) {
	env := newMemberSite(t)
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range SupportedLanguages {
		cookie := &http.Cookie{Name: LanguageCookie, Value: lang}
		rec := env.do(http.MethodGet, "/terms", "", cookie)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s terms: status %d", lang, rec.Code)
		}
		text := func(key string, args ...any) string {
			return template.HTMLEscapeString(catalog.Translate(lang, key, args...))
		}
		for _, want := range []string{
			text("terms.title"), text("terms.refund.title"), text("terms.refund.missing"), text("terms.refund.double"),
			text("terms.refund.error"), text("terms.refund.how"), text("terms.dispute.body"), text("terms.cancel.body"),
			text("terms.service.body"), text("terms.credits.body", "months", 12),
			text("terms.contact.chat", "button", catalog.Translate(lang, "chat.open")),
			`href="tel:0900000000"`, `<a href="/terms" aria-current="page">`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s terms should show %q", lang, want)
			}
		}
		if strings.Contains(body, "data-zone") {
			t.Errorf("%s terms should carry no ad zone", lang)
		}
		for _, path := range []string{"/", "/nearby", "/guide", "/articles", "/privacy", "/account"} {
			page := env.do(http.MethodGet, path, "", cookie).Body.String()
			if !strings.Contains(page, `<a href="/terms">`+text("nav.terms")+`</a>`) {
				t.Errorf("%s %s footer should link to the terms", lang, path)
			}
		}
		account := env.do(http.MethodGet, "/account", "", cookie).Body.String()
		if !strings.Contains(account, text("account.terms_note")+` <a href="/terms#refund">`+text("account.terms_link")+`</a>`) {
			t.Errorf("%s account should point to the refund policy next to the packs", lang)
		}
	}
}

func TestTermsFollowTheChargingModeAndContacts(t *testing.T) {
	site, err := NewSite(Options{PaidOnly: true, RecheckDays: 30, ContactEmail: "help@example.com",
		CacheTTL: time.Minute, TTLDelivered: time.Minute, TTLNotFound: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	catalog, _ := LoadCatalog()
	body := get(site, "/terms").Body.String()
	for _, want := range []string{
		template.HTMLEscapeString(catalog.Translate(DefaultLanguage, "terms.service.body_paid", "days", 30)),
		template.HTMLEscapeString(catalog.Translate(DefaultLanguage, "terms.contact.email", "contact", "help@example.com")),
	} {
		if !strings.Contains(body, want) {
			t.Errorf("paid terms should show %q", want)
		}
	}
	plain := get(newTestSite(t, config.AdsConfig{}, t.TempDir()), "/terms").Body.String()
	phone := sitesettings.Defaults().SupportPhone
	if phone == "" || !strings.Contains(plain, ">"+phone+"</a>") || strings.Contains(plain, catalog.Translate(DefaultLanguage, "privacy.contact.missing")) {
		t.Error("terms should always offer a contact, at least the support phone from the default settings")
	}
}
