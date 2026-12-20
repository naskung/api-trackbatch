package web

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

//go:embed locales/*.json
var localeFiles embed.FS

const (
	DefaultLanguage = "th"
	LanguageCookie  = "tb_lang"
)

var SupportedLanguages = []string{"th", "en", "zh-Hans"}

type Catalog map[string]map[string]string

func LoadCatalog() (Catalog, error) {
	catalog := make(Catalog, len(SupportedLanguages))
	for _, lang := range SupportedLanguages {
		data, err := localeFiles.ReadFile("locales/" + lang + ".json")
		if err != nil {
			return nil, fmt.Errorf("read locale %s: %w", lang, err)
		}
		var messages map[string]string
		if err := json.Unmarshal(data, &messages); err != nil {
			return nil, fmt.Errorf("parse locale %s: %w", lang, err)
		}
		catalog[lang] = messages
	}
	return catalog, nil
}

func (c Catalog) Translate(lang, key string, args ...any) string {
	message, ok := c[lang][key]
	if !ok {
		message, ok = c[DefaultLanguage][key]
	}
	if !ok {
		return key
	}
	for i := 0; i+1 < len(args); i += 2 {
		message = strings.ReplaceAll(message, "{"+fmt.Sprint(args[i])+"}", fmt.Sprint(args[i+1]))
	}
	return message
}

func (c Catalog) Priced(key string, paidOnly, creditsOnly bool) string {
	if _, ok := c[DefaultLanguage][key+"_paid"]; ok && paidOnly {
		return key + "_paid"
	}
	if _, ok := c[DefaultLanguage][key+"_credits"]; ok && (paidOnly || creditsOnly) {
		return key + "_credits"
	}
	return key
}

func NormalizeLanguage(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "th", "th-th":
		return "th", true
	case "en", "en-us", "en-gb":
		return "en", true
	case "zh-hans", "zh", "zh-cn", "zh-sg", "zh_hans":
		return "zh-Hans", true
	}
	return "", false
}

func LanguageFromRequest(r *http.Request) string {
	if cookie, err := r.Cookie(LanguageCookie); err == nil {
		if lang, ok := NormalizeLanguage(cookie.Value); ok {
			return lang
		}
	}
	return DefaultLanguage
}

func HTMLLang(lang string) string {
	if lang == "zh-Hans" {
		return "zh-Hans"
	}
	return lang
}
