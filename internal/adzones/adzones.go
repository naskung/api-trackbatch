package adzones

import "slices"

const (
	Top    = "top"
	Left   = "left"
	Right  = "right"
	Middle = "middle"
	Bottom = "bottom"
	Corner = "corner"

	AllPages = "*"
	Track    = "track"

	KindSponsor = "sponsor"
	KindGoogle  = "google"
)

var Zones = []string{Top, Left, Right, Middle, Bottom, Corner}

var Pages = []string{"home", "guide", "privacy", "account", Track}

func ValidZone(zone string) bool {
	return slices.Contains(Zones, zone)
}

func ValidScope(page string) bool {
	return page == AllPages || slices.Contains(Pages, page)
}

func ValidKind(kind string) bool {
	return kind == KindSponsor || kind == KindGoogle
}

func GoogleAllowed(page string) bool {
	return page != Track
}

func CloseKey(zone string) string {
	switch zone {
	case Right:
		return "sponsor"
	case Corner:
		return "ad"
	}
	return zone
}

func CloseKeys() []string {
	keys := make([]string, 0, len(Zones))
	for _, zone := range Zones {
		keys = append(keys, CloseKey(zone))
	}
	return keys
}

type Placement struct {
	ID   int64
	Kind string
	Page string
	Zone string
}

func Applies(placementPage, page string) bool {
	return placementPage == AllPages || placementPage == page
}

func Overlaps(a, b string) bool {
	return a == AllPages || b == AllPages || a == b
}

func Conflict(existing []Placement, kind, page, zone string, skip int64) bool {
	for _, p := range existing {
		if p.ID == skip || p.Zone != zone || !Overlaps(p.Page, page) {
			continue
		}
		if kind == KindGoogle || p.Kind == KindGoogle {
			return true
		}
	}
	return false
}
