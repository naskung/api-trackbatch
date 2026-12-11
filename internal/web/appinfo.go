package web

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"

	"github.com/naskung/api-trackbatch/internal/sitesettings"
)

const (
	AdsClosedCookie = "tb_ads_closed"
	ClosedSponsor   = "sponsor"
	ClosedCornerAd  = "ad"
)

type AppSite struct {
	AdsEnabled     bool         `json:"adsEnabled"`
	MembersEnabled bool         `json:"membersEnabled"`
	SignedIn       bool         `json:"signedIn"`
	Support        *AppSupport  `json:"support,omitempty"`
	Chat           *AppChat     `json:"chat,omitempty"`
	Sponsor        *AppSponsor  `json:"sponsor,omitempty"`
	GoogleAd       *AppGoogleAd `json:"googleAd,omitempty"`
}

type AppSupport struct {
	Phone string `json:"phone,omitempty"`
	Tel   string `json:"tel,omitempty"`
	Hours string `json:"hours,omitempty"`
	Days  string `json:"days,omitempty"`
}

type AppChat struct {
	Active bool `json:"active"`
}

type AppSponsor struct {
	Title    string `json:"title,omitempty"`
	Link     string `json:"link,omitempty"`
	ImageURL string `json:"imageUrl,omitempty"`
}

func closedAds(r *http.Request) map[string]bool {
	closed := map[string]bool{}
	cookie, err := r.Cookie(AdsClosedCookie)
	if err != nil {
		return closed
	}
	for _, part := range strings.Split(cookie.Value, ".") {
		if part == ClosedSponsor || part == ClosedCornerAd {
			closed[part] = true
		}
	}
	return closed
}

func (s *Site) siteSettings(ctx context.Context) sitesettings.Values {
	settings := sitesettings.Defaults()
	if s.options.Settings == nil {
		return settings
	}
	stored, err := s.options.Settings.Get(ctx)
	if err != nil {
		s.logger.Error("read site settings failed", "error", err)
		return settings
	}
	return stored
}

func (s *Site) sponsorSlot(ctx context.Context, r *http.Request) *sponsorSlot {
	if s.options.Store == nil || closedAds(r)[ClosedSponsor] {
		return nil
	}
	slot := &sponsorSlot{}
	ads, err := s.options.Store.SponsorAds(ctx, true)
	if err != nil {
		s.logger.Error("read sponsor ads failed", "error", err)
	}
	if len(ads) > 0 {
		ad := ads[rand.IntN(len(ads))]
		slot.Ad = &sponsorView{
			Title:    ad.Title,
			Link:     ad.LinkURL,
			ImageURL: "/media/sponsor/" + strconv.FormatInt(ad.ID, 10) + "?v=" + strconv.FormatInt(ad.UpdatedAt.Unix(), 10),
		}
	}
	return slot
}

func (s *Site) AppInfo(r *http.Request) AppSite {
	ctx := r.Context()
	info := AppSite{AdsEnabled: s.options.Ads.Enabled, MembersEnabled: s.options.Members.Enabled()}
	if info.MembersEnabled {
		_, info.SignedIn = s.options.Members.Current(r)
	}
	settings := s.siteSettings(ctx)
	if settings.SupportPhone != "" || settings.SupportHours != "" {
		info.Support = &AppSupport{
			Phone: settings.SupportPhone,
			Tel:   string(telHref(settings.SupportPhone)),
			Hours: settings.SupportHours,
			Days:  settings.SupportDays,
		}
	}
	if s.options.Chat != nil && settings.ChatEnabled {
		info.Chat = &AppChat{}
		_, info.Chat.Active = s.options.Chat.Thread(r)
	}
	if slot := s.sponsorSlot(ctx, r); slot != nil {
		info.Sponsor = &AppSponsor{}
		if ad := slot.Ad; ad != nil {
			info.Sponsor = &AppSponsor{Title: ad.Title, Link: ad.Link, ImageURL: ad.ImageURL}
		}
	}
	info.GoogleAd = s.appGoogleAd(r)
	return info
}
