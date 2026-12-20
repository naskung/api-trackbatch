package backoffice

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/naskung/api-trackbatch/internal/adzones"
	"github.com/naskung/api-trackbatch/internal/storage"
)

var adSlot = regexp.MustCompile(`^[0-9]{6,20}$`)

const allPagesParam = "all"

type adsData struct {
	Ads           []storage.SponsorAd
	Google        []storage.GoogleAd
	GoogleEnabled bool
	Client        string
	Page          string
	Pages         []string
	Zones         map[string][]placedChip
	Palette       []paletteItem
	Track         bool
}

type placedChip struct {
	ID       int64
	Kind     string
	AdID     int64
	Title    string
	AllPages bool
	Active   bool
	NotHere  bool
}

type paletteItem struct {
	Value    string
	Kind     string
	AdID     int64
	Title    string
	Active   bool
	Disabled bool
}

type boardZone struct {
	V     view
	Key   string
	Chips []placedChip
}

func (v view) Zone(key string) boardZone {
	data, _ := v.Data.(adsData)
	return boardZone{V: v, Key: key, Chips: data.Zones[key]}
}

func (v view) AdZones() []string {
	return adzones.Zones
}

func scopeFromParam(value string) (scope, param string) {
	if value != allPagesParam && adzones.ValidScope(value) && value != adzones.AllPages {
		return value, value
	}
	return adzones.AllPages, allPagesParam
}

func adsPath(param string) string {
	return "/ads?page=" + param + "#board"
}

func (o *Office) ads(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope, param := scopeFromParam(r.URL.Query().Get("page"))
	sponsors, err := o.store.SponsorAds(ctx, false)
	if err != nil {
		o.logger.Error("read sponsor ads failed", "error", err)
	}
	google, err := o.store.GoogleAds(ctx)
	if err != nil {
		o.logger.Error("read google ads failed", "error", err)
	}
	placements, err := o.store.AdPlacements(ctx)
	if err != nil {
		o.logger.Error("read ad placements failed", "error", err)
	}
	data := adsData{
		Ads: sponsors, Google: google, GoogleEnabled: o.options.GoogleAdsEnabled, Client: o.options.AdSenseClient,
		Page: param, Pages: append([]string{allPagesParam}, adzones.Pages...), Zones: map[string][]placedChip{},
		Track: scope == adzones.Track,
	}
	titles := map[string]paletteItem{}
	for _, ad := range sponsors {
		item := paletteItem{Value: adzones.KindSponsor + ":" + strconv.FormatInt(ad.ID, 10), Kind: adzones.KindSponsor, AdID: ad.ID, Title: ad.Title, Active: ad.Active}
		titles[item.Value] = item
		data.Palette = append(data.Palette, item)
	}
	for _, ad := range google {
		item := paletteItem{
			Value: adzones.KindGoogle + ":" + strconv.FormatInt(ad.ID, 10), Kind: adzones.KindGoogle, AdID: ad.ID, Title: ad.Title, Active: ad.Active,
			Disabled: !adzones.GoogleAllowed(scope),
		}
		titles[item.Value] = item
		data.Palette = append(data.Palette, item)
	}
	for _, p := range placements {
		if scope == adzones.AllPages && p.Page != adzones.AllPages || !adzones.Applies(p.Page, scope) {
			continue
		}
		item, ok := titles[p.Kind+":"+strconv.FormatInt(p.AdID, 10)]
		if !ok {
			continue
		}
		data.Zones[p.Zone] = append(data.Zones[p.Zone], placedChip{
			ID: p.ID, Kind: p.Kind, AdID: p.AdID, Title: item.Title, Active: item.Active,
			AllPages: p.Page == adzones.AllPages && scope != adzones.AllPages,
			NotHere:  p.Kind == adzones.KindGoogle && !adzones.GoogleAllowed(scope),
		})
	}
	o.render(w, r, "ads", http.StatusOK, data)
}

func (o *Office) place(r *http.Request, kind string, id int64, scope, zone string) string {
	if kind == adzones.KindGoogle && !adzones.GoogleAllowed(scope) {
		return "google_track"
	}
	existing, err := o.placements(r)
	if err != nil {
		return "unavailable"
	}
	if adzones.Conflict(existing, kind, scope, zone, 0) {
		return "zone_google"
	}
	if err := o.store.AddAdPlacement(r.Context(), storage.AdPlacement{Kind: kind, AdID: id, Page: scope, Zone: zone, CreatedAt: o.now()}); err != nil {
		o.logger.Error("add ad placement failed", "error", err)
		return "unavailable"
	}
	return ""
}

func (o *Office) placements(r *http.Request) ([]adzones.Placement, error) {
	stored, err := o.store.AdPlacements(r.Context())
	if err != nil {
		o.logger.Error("read ad placements failed", "error", err)
		return nil, err
	}
	out := make([]adzones.Placement, 0, len(stored))
	for _, p := range stored {
		out = append(out, adzones.Placement{ID: p.ID, Kind: p.Kind, Page: p.Page, Zone: p.Zone})
	}
	return out, nil
}

func (o *Office) adExists(r *http.Request, kind string, id int64) bool {
	switch kind {
	case adzones.KindSponsor:
		ads, err := o.store.SponsorAds(r.Context(), false)
		for _, ad := range ads {
			if err == nil && ad.ID == id {
				return true
			}
		}
	case adzones.KindGoogle:
		ads, err := o.store.GoogleAds(r.Context())
		for _, ad := range ads {
			if err == nil && ad.ID == id {
				return true
			}
		}
	}
	return false
}

func (o *Office) placeAd(w http.ResponseWriter, r *http.Request) {
	if parseForm(w, r) != nil {
		o.redirect(w, r, adsPath(allPagesParam), "err", "bad_place")
		return
	}
	scope, param := scopeFromParam(r.PostForm.Get("page"))
	back := adsPath(param)
	kind, rawID, _ := strings.Cut(r.PostForm.Get("ad"), ":")
	id, err := strconv.ParseInt(rawID, 10, 64)
	zone := r.PostForm.Get("zone")
	if err != nil || !adzones.ValidKind(kind) || !adzones.ValidZone(zone) || !o.adExists(r, kind, id) {
		o.redirect(w, r, back, "err", "bad_place")
		return
	}
	if failure := o.place(r, kind, id, scope, zone); failure != "" {
		o.redirect(w, r, back, "err", failure)
		return
	}
	o.redirect(w, r, back, "ok", "placed")
}

func (o *Office) moveAd(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if parseForm(w, r) != nil {
		o.redirect(w, r, adsPath(allPagesParam), "err", "bad_place")
		return
	}
	_, param := scopeFromParam(r.PostForm.Get("page"))
	back := adsPath(param)
	zone := r.PostForm.Get("zone")
	existing, err := o.placements(r)
	if err != nil {
		o.redirect(w, r, back, "err", "unavailable")
		return
	}
	var current *adzones.Placement
	for i := range existing {
		if existing[i].ID == id {
			current = &existing[i]
		}
	}
	if current == nil || !adzones.ValidZone(zone) {
		o.redirect(w, r, back, "err", "bad_place")
		return
	}
	if adzones.Conflict(existing, current.Kind, current.Page, zone, id) {
		o.redirect(w, r, back, "err", "zone_google")
		return
	}
	if err := o.store.MoveAdPlacement(r.Context(), id, zone); err != nil {
		o.logger.Error("move ad placement failed", "error", err)
		o.redirect(w, r, back, "err", "unavailable")
		return
	}
	o.redirect(w, r, back, "ok", "moved")
}

func (o *Office) unplaceAd(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_, param := scopeFromParam(r.FormValue("page"))
	back := adsPath(param)
	if err := o.store.DeleteAdPlacement(r.Context(), id); err != nil {
		o.logger.Error("delete ad placement failed", "error", err)
		o.redirect(w, r, back, "err", "unavailable")
		return
	}
	o.redirect(w, r, back, "ok", "unplaced")
}

func (o *Office) createGoogleAd(w http.ResponseWriter, r *http.Request) {
	if parseForm(w, r) != nil {
		o.redirect(w, r, "/ads", "err", "bad_google")
		return
	}
	title := strings.TrimSpace(r.PostForm.Get("title"))
	slot := strings.TrimSpace(r.PostForm.Get("slot"))
	if title == "" || utf8.RuneCountInString(title) > 80 || !adSlot.MatchString(slot) {
		o.redirect(w, r, "/ads", "err", "bad_google")
		return
	}
	if _, err := o.store.CreateGoogleAd(r.Context(), storage.GoogleAd{Title: title, Slot: slot, Active: true, CreatedAt: o.now()}); err != nil {
		o.logger.Error("create google ad failed", "error", err)
		o.redirect(w, r, "/ads", "err", "unavailable")
		return
	}
	o.redirect(w, r, "/ads", "ok", "google_created")
}

func (o *Office) toggleGoogleAd(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if parseForm(w, r) != nil || o.store.SetGoogleAdActive(r.Context(), id, r.PostForm.Get("active") == "1", o.now()) != nil {
		o.redirect(w, r, "/ads", "err", "unavailable")
		return
	}
	o.redirect(w, r, "/ads", "ok", "google_updated")
}

func (o *Office) deleteGoogleAd(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if o.store.DeleteGoogleAd(r.Context(), id) != nil {
		o.redirect(w, r, "/ads", "err", "unavailable")
		return
	}
	o.redirect(w, r, "/ads", "ok", "google_deleted")
}
