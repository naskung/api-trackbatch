package carrier

import (
	"net/url"
	"strings"
	"testing"
)

func TestNormalizeNumberStripsSeparatorsAndUppercases(t *testing.T) {
	cases := map[string]string{
		" th 0123-4567 89ab ": "TH0123456789AB",
		"ef123456789th":       "EF123456789TH",
		"ＴＨ０１２３４５６７８９Ａ":       "TH0123456789A",
	}
	for raw, want := range cases {
		if got := NormalizeNumber(raw); got != want {
			t.Errorf("NormalizeNumber(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestValidNumberPerCarrier(t *testing.T) {
	flash, _ := Lookup(Flash)
	post, _ := Lookup(ThailandPost)

	if !flash.ValidNumber("TH0123456789AB") {
		t.Error("flash number should be valid")
	}
	if flash.ValidNumber("EF123456789TH") {
		t.Error("thailand post number should not be a flash number")
	}
	if !post.ValidNumber("EF123456789TH") {
		t.Error("thailand post S10 number should be valid")
	}
	if post.ValidNumber("EF12345678TH") {
		t.Error("short S10 number should be invalid")
	}
}

func TestDirectTrackingURLUsesOfficialDomain(t *testing.T) {
	for _, c := range All() {
		link := c.DirectTrackingURL("TH0123456789AB")
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatalf("%s: invalid url %q: %v", c.Code, link, err)
		}
		if parsed.Scheme != "https" || parsed.Host != c.OfficialDomain {
			t.Errorf("%s: link %q is not on official domain %s", c.Code, link, c.OfficialDomain)
		}
		search, _ := url.Parse(c.OfficialSearchURL)
		if search.Host != c.OfficialDomain {
			t.Errorf("%s: search url %q is not on official domain", c.Code, c.OfficialSearchURL)
		}
		if !strings.Contains(link, "TH0123456789AB") {
			t.Errorf("%s: link %q does not contain the number", c.Code, link)
		}
	}
}

func TestLookupUnknownCarrier(t *testing.T) {
	if _, ok := Lookup("kerry"); ok {
		t.Error("unknown carrier should not be found")
	}
}
