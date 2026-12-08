package carrier

import (
	"net/url"
	"regexp"
	"strings"
)

type Code string

const (
	ThailandPost Code = "thailandpost"
	Flash        Code = "flash"
	KEX          Code = "kex"
	JT           Code = "jt"
	SPX          Code = "spx"
	LEX          Code = "lex"
	NinjaVan     Code = "ninjavan"
	Best         Code = "best"
	Nim          Code = "nim"
	Other        Code = "other"
)

type Carrier struct {
	Code              Code
	Name              string
	OfficialDomain    string
	OfficialSearchURL string
	numberPattern     *regexp.Regexp
	directURLTemplate string
}

const (
	numberPlaceholder = "{number}"
	minDigits         = 4
)

var genericNumber = regexp.MustCompile(`^[A-Z0-9]{8,30}$`)

var registry = []Carrier{
	{
		Code:              ThailandPost,
		Name:              "Thailand Post",
		OfficialDomain:    "track.thailandpost.co.th",
		OfficialSearchURL: "https://track.thailandpost.co.th/",
		numberPattern:     regexp.MustCompile(`^[A-Z]{2}[0-9]{9}[A-Z]{2}$`),
		directURLTemplate: "https://track.thailandpost.co.th/?trackNumber=" + numberPlaceholder,
	},
	{
		Code:              Flash,
		Name:              "Flash Express",
		OfficialDomain:    "www.flashexpress.co.th",
		OfficialSearchURL: "https://www.flashexpress.co.th/fle/tracking",
		numberPattern:     regexp.MustCompile(`^TH[0-9A-Z]{8,16}$`),
		directURLTemplate: "https://www.flashexpress.co.th/fle/tracking?se=" + numberPlaceholder,
	},
	{
		Code:              KEX,
		Name:              "KEX Express (Kerry)",
		OfficialDomain:    "th.kex-express.com",
		OfficialSearchURL: "https://th.kex-express.com/th/track/",
		numberPattern:     genericNumber,
		directURLTemplate: "https://th.kex-express.com/th/track/?track=" + numberPlaceholder,
	},
	{
		Code:              JT,
		Name:              "J&T Express",
		OfficialDomain:    "www.jtexpress.co.th",
		OfficialSearchURL: "https://www.jtexpress.co.th/service/track",
		numberPattern:     genericNumber,
		directURLTemplate: "https://www.jtexpress.co.th/service/track?waybillNo=" + numberPlaceholder,
	},
	{
		Code:              SPX,
		Name:              "Shopee Express (SPX)",
		OfficialDomain:    "spx.co.th",
		OfficialSearchURL: "https://spx.co.th/track",
		numberPattern:     genericNumber,
		directURLTemplate: "https://spx.co.th/track?" + numberPlaceholder,
	},
	{
		Code:              LEX,
		Name:              "Lazada Express (LEX)",
		OfficialDomain:    "lex.th",
		OfficialSearchURL: "https://lex.th/tracking",
		numberPattern:     genericNumber,
		directURLTemplate: "https://lex.th/tracking?references=" + numberPlaceholder,
	},
	{
		Code:              NinjaVan,
		Name:              "Ninja Van",
		OfficialDomain:    "www.ninjavan.co",
		OfficialSearchURL: "https://www.ninjavan.co/th-th/tracking",
		numberPattern:     genericNumber,
		directURLTemplate: "https://www.ninjavan.co/th-th/tracking?id=" + numberPlaceholder,
	},
	{
		Code:              Best,
		Name:              "BEST Express",
		OfficialDomain:    "www.best-inc.co.th",
		OfficialSearchURL: "https://www.best-inc.co.th/track",
		numberPattern:     genericNumber,
		directURLTemplate: "https://www.best-inc.co.th/track?bills=" + numberPlaceholder,
	},
	{
		Code:              Nim,
		Name:              "Nim Express",
		OfficialDomain:    "www.nimexpress.com",
		OfficialSearchURL: "https://www.nimexpress.com/web/p/tracking",
		numberPattern:     genericNumber,
		directURLTemplate: "https://www.nimexpress.com/web/p/tracking?h_i=" + numberPlaceholder,
	},
	{
		Code:          Other,
		Name:          "Other carrier",
		numberPattern: genericNumber,
	},
}

func All() []Carrier {
	out := make([]Carrier, len(registry))
	copy(out, registry)
	return out
}

func Lookup(code Code) (Carrier, bool) {
	for _, c := range registry {
		if c.Code == code {
			return c, true
		}
	}
	return Carrier{}, false
}

func NormalizeNumber(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(raw) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'Ａ' && r <= 'Ｚ':
			b.WriteRune('A' + (r - 'Ａ'))
		case r >= '０' && r <= '９':
			b.WriteRune('0' + (r - '０'))
		}
	}
	return b.String()
}

func (c Carrier) ValidNumber(number string) bool {
	if !c.numberPattern.MatchString(number) {
		return false
	}
	digits := 0
	for _, r := range number {
		if r >= '0' && r <= '9' {
			digits++
		}
	}
	return digits >= minDigits
}

func (c Carrier) DirectTrackingURL(number string) string {
	if c.directURLTemplate == "" {
		return ""
	}
	return strings.Replace(c.directURLTemplate, numberPlaceholder, url.QueryEscape(number), 1)
}

func (c Carrier) DirectURLTemplate() string {
	return c.directURLTemplate
}
