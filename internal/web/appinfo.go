package web

import (
	"context"
	"net/http"
	"time"

	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
)

const AdsClosedCookie = "tb_ads_closed"

type AppSite struct {
	AdsEnabled     bool                `json:"adsEnabled"`
	MembersEnabled bool                `json:"membersEnabled"`
	PaidOnly       bool                `json:"paidOnly"`
	RecheckDays    int                 `json:"freeRecheckDays,omitempty"`
	SignedIn       bool                `json:"signedIn"`
	Member         *AppMember          `json:"member,omitempty"`
	Support        *AppSupport         `json:"support,omitempty"`
	Chat           *AppChat            `json:"chat,omitempty"`
	Zones          map[string]*AppZone `json:"zones,omitempty"`
}

type AppMember struct {
	Name             string `json:"name,omitempty"`
	Picture          string `json:"picture,omitempty"`
	Credits          int    `json:"credits"`
	LowCredits       int    `json:"lowCredits"`
	ExpiringCredits  int    `json:"expiringCredits"`
	ExpiresOn        string `json:"expiresOn,omitempty"`
	ExpiringSoon     bool   `json:"expiringSoon"`
	PendingTransfers int    `json:"pendingTransfers"`
	TransferOpen     bool   `json:"transferOpen"`
	CreditsOnly      bool   `json:"creditsOnly"`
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

func (s *Site) AppInfo(r *http.Request) AppSite {
	ctx := r.Context()
	info := AppSite{AdsEnabled: s.options.Ads.Enabled, MembersEnabled: s.options.Members.Enabled(), PaidOnly: s.options.PaidOnly}
	if info.PaidOnly {
		info.RecheckDays = s.options.RecheckDays
	}
	if info.MembersEnabled {
		var member storage.Member
		if member, info.SignedIn = s.options.Members.Current(r); info.SignedIn {
			info.Member = s.appMember(ctx, member)
		}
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
	info.Zones = s.appZones(r)
	return info
}

func (s *Site) appMember(ctx context.Context, member storage.Member) *AppMember {
	m := s.options.Members
	summary, err := m.Summary(ctx, member.ID)
	if err != nil {
		s.logger.Error("read member summary failed", "error", err)
		return nil
	}
	b := summary.Balance
	out := &AppMember{
		Name: member.Name, Picture: pictureURL(member),
		Credits: b.Credits, LowCredits: members.LowCredits, ExpiringCredits: b.ExpiringCredits,
		PendingTransfers: summary.PendingTransfers, TransferOpen: summary.TransferOpen,
		CreditsOnly: s.options.CreditsOnly,
	}
	if !b.NextExpiry.IsZero() {
		out.ExpiresOn = b.NextExpiry.In(s.options.Location).Format(time.DateOnly)
		out.ExpiringSoon = b.ExpiringCredits > 0 && b.NextExpiry.Sub(m.Now()) <= members.ExpiringSoon
	}
	return out
}
