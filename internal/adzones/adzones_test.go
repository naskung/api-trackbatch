package adzones

import "testing"

func TestValidation(t *testing.T) {
	for _, zone := range Zones {
		if !ValidZone(zone) {
			t.Fatalf("%s should be valid", zone)
		}
	}
	if ValidZone("popup") || ValidScope("admin") || !ValidScope(AllPages) || !ValidScope("track") || ValidKind("video") {
		t.Fatal("unexpected validation result")
	}
	if GoogleAllowed(Track) || !GoogleAllowed("home") || !GoogleAllowed(AllPages) {
		t.Fatal("Google ads never go into /track/")
	}
}

func TestCloseKeysKeepTheOldCookieNames(t *testing.T) {
	if CloseKey(Right) != "sponsor" || CloseKey(Corner) != "ad" || CloseKey(Top) != "top" {
		t.Fatal("right and corner keep the cookie names that browsers already hold")
	}
	if len(CloseKeys()) != len(Zones) {
		t.Fatal("one close key per zone")
	}
}

func TestGoogleAdsStandAloneInTheirZone(t *testing.T) {
	existing := []Placement{
		{ID: 1, Kind: KindSponsor, Page: AllPages, Zone: Top},
		{ID: 2, Kind: KindSponsor, Page: "home", Zone: Top},
		{ID: 3, Kind: KindGoogle, Page: "guide", Zone: Right},
	}
	cases := []struct {
		name             string
		kind, page, zone string
		skip             int64
		want             bool
	}{
		{"sponsors share a zone", KindSponsor, "home", Top, 0, false},
		{"Google joins sponsors", KindGoogle, "privacy", Top, 0, true},
		{"sponsor joins Google on the same page", KindSponsor, "guide", Right, 0, true},
		{"sponsor joins Google from all pages", KindSponsor, AllPages, Right, 0, true},
		{"other pages are free", KindSponsor, "home", Right, 0, false},
		{"Google in an empty zone", KindGoogle, "home", Bottom, 0, false},
		{"moving Google onto itself", KindGoogle, "guide", Right, 3, false},
	}
	for _, c := range cases {
		if got := Conflict(existing, c.kind, c.page, c.zone, c.skip); got != c.want {
			t.Fatalf("%s: conflict = %v, want %v", c.name, got, c.want)
		}
	}
}
