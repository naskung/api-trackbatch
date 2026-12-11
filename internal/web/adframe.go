package web

import (
	"bytes"
	"html/template"
	"net/http"

	"github.com/naskung/api-trackbatch/internal/config"
)

const AdFramePath = "/ads/frame"

const adFrameStrictPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'"

type AppGoogleAd struct {
	Frame   string `json:"frame"`
	Desktop string `json:"desktop"`
	Mobile  string `json:"mobile"`
}

type adFrameData struct {
	HTMLLang  string
	Title     string
	Assets    string
	Unit      string
	Size      string
	NPA       bool
	ScriptURL string
}

func (s *Site) trackAdUnit(r *http.Request) (string, bool) {
	unit, ok := s.options.Ads.UnitFor("track")
	if !ok || closedAds(r)[ClosedCornerAd] {
		return "", false
	}
	return unit, true
}

func (s *Site) appGoogleAd(r *http.Request) *AppGoogleAd {
	if _, ok := s.trackAdUnit(r); !ok {
		return nil
	}
	return &AppGoogleAd{
		Frame:   AdFramePath,
		Desktop: sizeText(s.options.Ads.DesktopSize),
		Mobile:  sizeText(s.options.Ads.MobileSize),
	}
}

func (s *Site) adFrameSize(text string) (config.AdSize, bool) {
	for _, size := range []config.AdSize{s.options.Ads.DesktopSize, s.options.Ads.MobileSize} {
		if text != "" && text == sizeText(size) {
			return size, true
		}
	}
	return config.AdSize{}, false
}

func (s *Site) serveAdFrame(w http.ResponseWriter, r *http.Request) {
	lang := LanguageFromRequest(r)
	data := adFrameData{
		HTMLLang: HTMLLang(lang),
		Title:    s.catalog.Translate(lang, "ad.label"),
		Assets:   s.assets,
	}
	status := http.StatusNotFound
	size, sizeOK := s.adFrameSize(r.URL.Query().Get("size"))
	if unit, ok := s.trackAdUnit(r); ok && sizeOK && ConsentFromRequest(r) == ConsentAccepted {
		data.Unit = unit
		data.Size = sizeText(size)
		data.NPA = s.options.Ads.NonPersonalized
		data.ScriptURL = s.options.Ads.GPTScriptURL
		status = http.StatusOK
	}
	var buf bytes.Buffer
	if err := s.adFrame.ExecuteTemplate(&buf, "adframe", data); err != nil {
		s.logger.Error("render ad frame failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "Cookie")
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if status == http.StatusOK {
		h.Set("Content-Security-Policy", "frame-ancestors 'self'")
	} else {
		h.Set("Content-Security-Policy", adFrameStrictPolicy)
	}
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func parseAdFrame() (*template.Template, error) {
	return template.ParseFS(templateFiles, "templates/adframe.html")
}
