package web

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"

	"github.com/naskung/api-trackbatch/internal/adzones"
	"github.com/naskung/api-trackbatch/internal/storage"
)

var zonePages = map[string]bool{"home": true, "guide": true, "privacy": true, "account": true}

type zoneSlide struct {
	Title    string
	Link     string
	ImageURL string
	Number   int
	Hidden   bool
}

type zoneGoogle struct {
	Client string
	Slot   string
	Format string
	Script string
	NPA    bool
}

type zoneView struct {
	Name     string
	CloseKey string
	Slides   []zoneSlide
	Google   *zoneGoogle
	Empty    bool
}

type zoneContext struct {
	pageData
	Zone *zoneView
}

func (d pageData) Zone(name string) zoneContext {
	return zoneContext{pageData: d, Zone: d.Zones[name]}
}

func (d pageData) HasZone(name string) bool {
	return d.Zones[name] != nil
}

type AppZone struct {
	Close string       `json:"close"`
	Items []AppSponsor `json:"items"`
}

type AppSponsor struct {
	Title    string `json:"title"`
	Link     string `json:"link"`
	ImageURL string `json:"imageUrl"`
}

func closedAds(r *http.Request) map[string]bool {
	closed := map[string]bool{}
	cookie, err := r.Cookie(AdsClosedCookie)
	if err != nil {
		return closed
	}
	known := map[string]bool{}
	for _, key := range adzones.CloseKeys() {
		known[key] = true
	}
	for _, part := range strings.Split(cookie.Value, ".") {
		if known[part] {
			closed[part] = true
		}
	}
	return closed
}

func sponsorImageURL(ad storage.PlacedAd) string {
	return "/media/sponsor/" + strconv.FormatInt(ad.AdID, 10) + "?v=" + strconv.FormatInt(ad.UpdatedAt.Unix(), 10)
}

func (s *Site) placedAds(ctx context.Context, page string) ([]storage.PlacedAd, bool) {
	if s.options.Store == nil {
		return nil, false
	}
	ads, err := s.options.Store.PlacedAds(ctx, page)
	if err != nil {
		s.logger.Error("read placed ads failed", "error", err)
		return nil, false
	}
	return ads, true
}

func (s *Site) adSenseScript() string {
	sep := "?"
	if strings.Contains(s.options.Ads.ScriptURL, "?") {
		sep = "&"
	}
	return s.options.Ads.ScriptURL + sep + "client=" + s.options.Ads.Client
}

func googleFormat(zone string) string {
	switch zone {
	case adzones.Top, adzones.Bottom:
		return "horizontal"
	case adzones.Corner:
		return ""
	}
	return "auto"
}

func (s *Site) pageZones(r *http.Request, page string, consent bool) (map[string]*zoneView, bool) {
	ads, ok := s.placedAds(r.Context(), page)
	if !ok {
		return nil, false
	}
	closed := closedAds(r)
	googleReady := consent && s.options.Ads.GoogleReady() && adzones.GoogleAllowed(page)
	zones := map[string]*zoneView{}
	placed := map[string]bool{}
	withGoogle := false
	for _, ad := range ads {
		placed[ad.Zone] = true
		key := adzones.CloseKey(ad.Zone)
		if closed[key] {
			continue
		}
		zone := zones[ad.Zone]
		if zone == nil {
			zone = &zoneView{Name: ad.Zone, CloseKey: key}
			zones[ad.Zone] = zone
		}
		if zone.Google != nil {
			continue
		}
		switch ad.Kind {
		case adzones.KindGoogle:
			if !googleReady {
				continue
			}
			zone.Slides = nil
			zone.Google = &zoneGoogle{
				Client: s.options.Ads.Client,
				Slot:   ad.Slot,
				Format: googleFormat(ad.Zone),
				Script: s.adSenseScript(),
				NPA:    s.options.Ads.NonPersonalized,
			}
			withGoogle = true
		case adzones.KindSponsor:
			zone.Slides = append(zone.Slides, zoneSlide{Title: ad.Title, Link: ad.LinkURL, ImageURL: sponsorImageURL(ad)})
		}
	}
	for name, zone := range zones {
		if zone.Google == nil && len(zone.Slides) == 0 {
			delete(zones, name)
			continue
		}
		start := 0
		if len(zone.Slides) > 1 {
			start = rand.IntN(len(zone.Slides))
		}
		for i := range zone.Slides {
			zone.Slides[i].Number = i + 1
			zone.Slides[i].Hidden = i != start
		}
	}
	if right := adzones.Right; !placed[right] && !closed[adzones.CloseKey(right)] {
		zones[right] = &zoneView{Name: right, CloseKey: adzones.CloseKey(right), Empty: true}
	}
	return zones, withGoogle
}

func (s *Site) appZones(r *http.Request) map[string]*AppZone {
	ads, ok := s.placedAds(r.Context(), adzones.Track)
	if !ok {
		return nil
	}
	closed := closedAds(r)
	zones := map[string]*AppZone{}
	placed := map[string]bool{}
	for _, ad := range ads {
		placed[ad.Zone] = true
		key := adzones.CloseKey(ad.Zone)
		if ad.Kind != adzones.KindSponsor || closed[key] {
			continue
		}
		zone := zones[ad.Zone]
		if zone == nil {
			zone = &AppZone{Close: key, Items: []AppSponsor{}}
			zones[ad.Zone] = zone
		}
		zone.Items = append(zone.Items, AppSponsor{Title: ad.Title, Link: ad.LinkURL, ImageURL: sponsorImageURL(ad)})
	}
	if right := adzones.Right; !placed[right] && !closed[adzones.CloseKey(right)] {
		zones[right] = &AppZone{Close: adzones.CloseKey(right), Items: []AppSponsor{}}
	}
	return zones
}
