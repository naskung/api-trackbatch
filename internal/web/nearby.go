package web

import (
	"net/http"
	"net/url"

	"github.com/naskung/api-trackbatch/internal/carrier"
)

const (
	nearbyAll        = "all"
	mapsSearchURL    = "https://www.google.com/maps/search/"
	mapsEmbedOrigin  = "https://www.google.com"
	pinTilesOrigin   = "https://tile.openstreetmap.org"
	pinTilesURL      = pinTilesOrigin + "/{z}/{x}/{y}.png"
	nearbyPermission = "camera=(), microphone=(), geolocation=(self), payment=()"
)

type nearbyCourier struct {
	Code  string
	Query string
	Link  string
}

type nearbyView struct {
	MapKey   string
	PinTiles string
	Couriers []nearbyCourier
}

var nearbyQueries = []struct {
	code  string
	query string
}{
	{nearbyAll, "จุดส่งพัสดุ"},
	{string(carrier.ThailandPost), "ไปรษณีย์ไทย"},
	{string(carrier.Flash), "Flash Express"},
	{string(carrier.JT), "J&T Express"},
	{string(carrier.KEX), "KEX Express"},
	{string(carrier.SPX), "SPX Express"},
	{string(carrier.LEX), "LEX Lazada"},
	{string(carrier.NinjaVan), "Ninja Van"},
	{string(carrier.Best), "BEST Express"},
	{string(carrier.Nim), "Nim Express"},
}

var nearbyShortNames = map[string]bool{
	nearbyAll: true, string(carrier.KEX): true, string(carrier.SPX): true, string(carrier.LEX): true,
}

func nearbyCouriers() []nearbyCourier {
	out := make([]nearbyCourier, 0, len(nearbyQueries))
	for _, c := range nearbyQueries {
		values := url.Values{"api": {"1"}, "query": {c.query}}
		out = append(out, nearbyCourier{Code: c.code, Query: c.query, Link: mapsSearchURL + "?" + values.Encode()})
	}
	return out
}

func (s *Site) serveNearby(w http.ResponseWriter, r *http.Request) {
	if s.redirectLanguage(w, r) {
		return
	}
	view := &nearbyView{MapKey: s.options.MapsEmbedKey, PinTiles: pinTilesURL, Couriers: nearbyCouriers()}
	s.renderWith(w, r, "nearby", http.StatusOK, func(data *pageData) { data.Nearby = view })
}

type nearbyLabel struct {
	nearbyCourier
	Label  string
	Assets string
}

func (d pageData) NearbyLabels() []nearbyLabel {
	out := make([]nearbyLabel, 0, len(d.Nearby.Couriers))
	for _, c := range d.Nearby.Couriers {
		key := "carrier." + c.Code
		if nearbyShortNames[c.Code] {
			key = "nearby.courier." + c.Code
		}
		out = append(out, nearbyLabel{nearbyCourier: c, Label: d.T(key), Assets: d.Assets})
	}
	return out
}
