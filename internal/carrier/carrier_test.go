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
	cases := []struct {
		code   Code
		number string
		valid  bool
	}{
		{Flash, "TH0123456789AB", true},
		{Flash, "EF123456789TH", false},
		{ThailandPost, "EF123456789TH", true},
		{ThailandPost, "EF12345678TH", false},
		{KEX, "KEXSYN000000001", true},
		{JT, "800000000001", true},
		{SPX, "THSYN0000000001A", true},
		{Other, "SYN00000001", true},
		{Other, "1234567", false},
		{Other, "ABCDEFGHIJ", false},
		{Other, "AB12CDEF", false},
		{Other, strings.Repeat("1", 31), false},
	}
	for _, tc := range cases {
		c, ok := Lookup(tc.code)
		if !ok {
			t.Fatalf("carrier %s is missing", tc.code)
		}
		if got := c.ValidNumber(tc.number); got != tc.valid {
			t.Errorf("%s.ValidNumber(%q) = %v, want %v", tc.code, tc.number, got, tc.valid)
		}
	}
}

func TestOfficialLinksStayOnOfficialDomains(t *testing.T) {
	for _, c := range All() {
		if c.Code == Other {
			if c.OfficialSearchURL != "" || c.DirectTrackingURL("SYN00000001") != "" {
				t.Errorf("other carrier must not link anywhere")
			}
			continue
		}
		search, err := url.Parse(c.OfficialSearchURL)
		if err != nil || search.Scheme != "https" || search.Host != c.OfficialDomain {
			t.Errorf("%s: search url %q is not https on %s", c.Code, c.OfficialSearchURL, c.OfficialDomain)
		}
		link := c.DirectTrackingURL("TH0123456789AB")
		if link == "" {
			continue
		}
		parsed, err := url.Parse(link)
		if err != nil || parsed.Scheme != "https" || parsed.Host != c.OfficialDomain {
			t.Errorf("%s: link %q is not on official domain %s", c.Code, link, c.OfficialDomain)
		}
		if !strings.Contains(link, "TH0123456789AB") {
			t.Errorf("%s: link %q does not contain the number", c.Code, link)
		}
	}
}

func TestDirectLinksUseTheVerifiedFormats(t *testing.T) {
	want := map[Code]string{
		ThailandPost: "https://track.thailandpost.co.th/?trackNumber=SYN00000001",
		Flash:        "https://www.flashexpress.co.th/fle/tracking?se=SYN00000001",
		KEX:          "https://th.kex-express.com/th/track/?track=SYN00000001",
		JT:           "https://www.jtexpress.co.th/service/track?waybillNo=SYN00000001",
		SPX:          "https://spx.co.th/track?SYN00000001",
		LEX:          "https://lex.th/tracking?references=SYN00000001",
		NinjaVan:     "https://www.ninjavan.co/th-th/tracking?id=SYN00000001",
		Best:         "https://www.best-inc.co.th/track?bills=SYN00000001",
		Nim:          "https://www.nimexpress.com/web/p/tracking?h_i=SYN00000001",
	}
	for _, c := range All() {
		if got := c.DirectTrackingURL("SYN00000001"); got != want[c.Code] {
			t.Errorf("%s: direct link %q, want %q", c.Code, got, want[c.Code])
		}
	}
}

func TestLookupUnknownCarrier(t *testing.T) {
	if _, ok := Lookup("kerry"); ok {
		t.Error("unknown carrier should not be found")
	}
}
