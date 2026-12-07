package carrier

import (
	"net/url"
	"regexp"
	"strings"
)

type Code string

const (
	Flash        Code = "flash"
	ThailandPost Code = "thailandpost"
)

type Carrier struct {
	Code              Code
	Name              string
	OfficialDomain    string
	OfficialSearchURL string
	numberPattern     *regexp.Regexp
	directURLTemplate string
}

const numberPlaceholder = "{number}"

var registry = []Carrier{
	{
		Code:              Flash,
		Name:              "Flash Express",
		OfficialDomain:    "www.flashexpress.co.th",
		OfficialSearchURL: "https://www.flashexpress.co.th/fle/tracking",
		numberPattern:     regexp.MustCompile(`^TH[0-9A-Z]{8,16}$`),
		directURLTemplate: "https://www.flashexpress.co.th/fle/tracking?se=" + numberPlaceholder,
	},
	{
		Code:              ThailandPost,
		Name:              "Thailand Post",
		OfficialDomain:    "track.thailandpost.co.th",
		OfficialSearchURL: "https://track.thailandpost.co.th/",
		numberPattern:     regexp.MustCompile(`^[A-Z]{2}[0-9]{9}[A-Z]{2}$`),
		directURLTemplate: "https://track.thailandpost.co.th/?trackNumber=" + numberPlaceholder,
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
	return c.numberPattern.MatchString(number)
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
