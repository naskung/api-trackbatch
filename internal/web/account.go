package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type accountView struct {
	SignedIn        bool
	Name            string
	Picture         string
	Code            string
	Credits         string
	NextExpiry      string
	ExpiringCredits string
	Lots            []lotRow
	Usage           []usageRow
	Offers          []offerRow
	Custom          *customView
	Start           *startView
	Selected        *offerRow
	AutoTopUp       bool
	PromptPay       *promptPayView
	ExpiryMonths    int
	ConfirmExpires  string
	Notice          string
	NoticeTone      string
	Checkable       string
	HasCredits      bool
	Warnings        []accountWarning
	Chart           *usageChart
	Transfer        *transferForm
	Transfers       []transferRow
	MaxPending      string
	Used            string
	Pending         string
}

type accountWarning struct {
	Kind string
	Text string
}

type transferForm struct {
	Packages   []transferPackage
	Date       string
	Time       string
	MinDate    string
	MaxDate    string
	Full       bool
	Notice     string
	NoticeTone string
}

type transferPackage struct {
	Credits int
	Label   string
	Checked bool
}

type transferRow struct {
	Time    string
	Credits string
	Amount  string
	Status  string
	Label   string
}

type lotRow struct {
	Date       string
	Credits    string
	Remaining  string
	Expires    string
	Source     string
	SourceKind string
	Amount     string
	Status     string
	StatusKind string
	LeftShare  int
}

type usageRow struct {
	Date string
	Used string
}

type offerRow struct {
	Credits     int
	CreditsText string
	Price       string
	PriceDigits string
	PerCredit   string
	Best        bool
	Save        int
	Selected    bool
	Custom      bool
}

type customView struct {
	Min       int
	Max       int
	MinText   string
	MaxText   string
	Value     int
	Price     string
	PerCredit string
	Tiers     string
	Selected  bool
}

type promptPayView struct {
	Account string
	Name    string
}

var accountNotices = map[string]string{
	"signin_failed":    "error",
	"signin_cancelled": "warn",
	"signed_out":       "ok",
	"payment_error":    "error",
	"topup_off":        "warn",
}

var transferNotices = map[string]string{
	"transfer_sent":    "ok",
	"transfer_off":     "warn",
	"transfer_time":    "error",
	"transfer_many":    "warn",
	"transfer_package": "error",
	"transfer_error":   "error",
}

func (s *Site) accountRoutes(mux *http.ServeMux) {
	m := s.options.Members
	if !m.Enabled() {
		return
	}
	protect := http.NewCrossOriginProtection()
	mux.HandleFunc("GET /account", s.serveAccount)
	mux.HandleFunc("GET /account/login", s.startSignIn)
	mux.HandleFunc("GET /account/callback", s.finishSignIn)
	mux.HandleFunc("GET "+picturePath, s.servePicture)
	mux.Handle("POST /account/logout", protect.Handler(http.HandlerFunc(s.signOut)))
	mux.Handle("POST /account/buy", protect.Handler(http.HandlerFunc(s.buyCredits)))
	mux.Handle("POST /account/transfer", protect.Handler(http.HandlerFunc(s.reportTransfer)))
	if m.StripeConfigured() {
		mux.HandleFunc("POST /webhooks/stripe", s.stripeWebhook)
	}
}

func (s *Site) serveAccount(w http.ResponseWriter, r *http.Request) {
	if s.redirectLanguage(w, r) {
		return
	}
	m := s.options.Members
	member, signedIn := m.Current(r)
	var current *storage.Member
	if signedIn {
		current = &member
	}
	overview, err := m.Overview(r.Context(), current)
	if err != nil {
		s.accountLog.Error("read account failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	lang := LanguageFromRequest(r)
	selected, _ := strconv.Atoi(r.URL.Query().Get("package"))
	view := s.accountView(lang, member, signedIn, overview, selected)
	notice := r.URL.Query().Get("notice")
	if tone, ok := accountNotices[notice]; ok {
		view.Notice, view.NoticeTone = s.catalog.Translate(lang, "account.notice."+notice), tone
	}
	if tone, ok := transferNotices[notice]; ok {
		text := s.catalog.Translate(lang, "account.notice."+notice, "n", strconv.Itoa(members.MaxPendingTransfers), "days", strconv.Itoa(int(members.TransferWindow/(24*time.Hour))))
		if view.Transfer != nil {
			view.Transfer.Notice, view.Transfer.NoticeTone = text, tone
		} else {
			view.Notice, view.NoticeTone = text, tone
		}
	}
	if r.URL.Query().Get("payment") == "done" && overview.LatestPayment != nil {
		switch overview.LatestPayment.Status {
		case storage.PaymentPaid:
			view.Notice, view.NoticeTone = s.catalog.Translate(lang, "account.notice.paid", "n", groupDigits(int64(overview.LatestPayment.Credits))), "ok"
		case storage.PaymentPending:
			view.Notice, view.NoticeTone = s.catalog.Translate(lang, "account.notice.pending"), "info"
		}
	}
	s.renderWith(w, r, "account", http.StatusOK, func(d *pageData) {
		d.Account = view
		if overview.AutoTopUp {
			d.formAction = s.options.CheckoutURL
		}
	})
}

func (s *Site) accountView(lang string, member storage.Member, signedIn bool, o members.Overview, selected int) *accountView {
	loc := s.options.Location
	view := &accountView{
		SignedIn:     signedIn,
		AutoTopUp:    o.AutoTopUp,
		ExpiryMonths: o.Settings.CreditExpiryMonths,
		MaxPending:   strconv.Itoa(members.MaxPendingTransfers),
	}
	if o.Settings.PromptPayAccount != "" {
		view.PromptPay = &promptPayView{Account: o.Settings.PromptPayAccount, Name: o.Settings.PromptPayName}
	}
	view.Offers = offerRows(o.Offers)
	view.Start = startOffer(o.Settings, o.AutoTopUp || o.TransferOpen)
	if c := o.Custom; c != nil {
		view.Custom = &customView{
			Min: c.Min, Max: c.Max, MinText: groupDigits(int64(c.Min)), MaxText: groupDigits(int64(c.Max)),
			Tiers: sitesettings.FormatPackages(o.Settings.Packages),
		}
	}
	if !signedIn {
		return view
	}
	if view.PromptPay != nil {
		for i := range view.Offers {
			if offer := &view.Offers[i]; offer.Credits == selected {
				offer.Selected = true
				view.Selected = offer
			}
		}
		if c := view.Custom; c != nil && view.Selected == nil && selected > 0 {
			if pkg, ok := o.Settings.Price(selected); ok && selected >= c.Min && selected <= c.Max {
				row := offerRows([]sitesettings.Package{pkg})[0]
				row.Selected, row.Custom = true, true
				view.Selected = &row
				c.Selected, c.Value, c.Price, c.PerCredit = true, selected, row.Price, row.PerCredit
			} else {
				view.Notice, view.NoticeTone = s.catalog.Translate(lang, "account.notice.custom_range", "min", c.MinText, "max", c.MaxText), "warn"
			}
		}
	}
	now := s.options.Members.Now()
	if view.AutoTopUp {
		view.ConfirmExpires = FormatDate(lang, now.In(loc).AddDate(0, o.Settings.CreditExpiryMonths, 0))
	}
	view.Name, view.Picture = member.Name, pictureURL(member)
	view.Code = members.FormatCode(member.Code)
	view.Credits = groupDigits(int64(o.Balance.Credits))
	view.Checkable = groupDigits(int64(o.Balance.Credits))
	if !o.Balance.NextExpiry.IsZero() {
		view.NextExpiry = FormatDate(lang, o.Balance.NextExpiry.In(loc))
		view.ExpiringCredits = groupDigits(int64(o.Balance.ExpiringCredits))
	}
	view.HasCredits = o.Balance.Credits > 0
	view.Warnings = s.creditWarnings(lang, o.Balance, now)
	for _, w := range view.Warnings {
		if w.Kind == "expiring" {
			view.NextExpiry = ""
		}
	}
	for _, lot := range o.Lots {
		status := "active"
		switch {
		case lot.Revoked > 0:
			status = "revoked"
		case lot.Remaining == 0:
			status = "used"
		case !lot.ExpiresAt.After(now):
			status = "expired"
		}
		row := lotRow{
			Date:       FormatDate(lang, lot.CreatedAt.In(loc)),
			Credits:    groupDigits(int64(lot.Credits)),
			Remaining:  groupDigits(int64(lot.Remaining)),
			Expires:    FormatDate(lang, lot.ExpiresAt.In(loc)),
			Source:     s.catalog.Translate(lang, "account.source."+lot.Source),
			SourceKind: lot.Source,
			Status:     s.catalog.Translate(lang, "account.status."+status),
			StatusKind: status,
		}
		if lot.Credits > 0 && status == "active" {
			row.LeftShare = max(2, min(100, lot.Remaining*100/lot.Credits))
		}
		if lot.AmountSatang > 0 {
			row.Amount = s.catalog.Translate(lang, "price.baht", "n", FormatBaht(lot.AmountSatang))
		}
		view.Lots = append(view.Lots, row)
	}
	used := 0
	for _, u := range o.Usage {
		used += u.Used
		day, err := time.ParseInLocation(time.DateOnly, u.Day, loc)
		if err != nil {
			continue
		}
		view.Usage = append(view.Usage, usageRow{Date: FormatDate(lang, day), Used: groupDigits(int64(u.Used))})
	}
	view.Used = groupDigits(int64(used))
	view.Chart = s.usageChart(lang, o.Usage, now.In(loc))
	if o.TransferOpen {
		view.Transfer = s.transferForm(lang, o, now.In(loc), view.Selected)
	}
	pending := 0
	for _, t := range o.Transfers {
		if t.Status == storage.TransferPending {
			pending++
		}
		view.Transfers = append(view.Transfers, transferRow{
			Time:    FormatDateTime(lang, t.TransferredAt.In(loc)),
			Credits: groupDigits(int64(t.Credits)),
			Amount:  s.catalog.Translate(lang, "price.baht", "n", FormatBaht(t.AmountSatang)),
			Status:  t.Status,
			Label:   s.catalog.Translate(lang, "account.transfer_status."+t.Status),
		})
	}
	view.Pending = strconv.Itoa(pending)
	return view
}

func offerRows(offers []sitesettings.Package) []offerRow {
	rows := make([]offerRow, 0, len(offers))
	dearest := -1
	cheapest := -1
	for i, offer := range offers {
		rows = append(rows, offerRow{
			Credits:     offer.Credits,
			CreditsText: groupDigits(int64(offer.Credits)),
			Price:       FormatBaht(int64(offer.PriceBaht) * 100),
			PriceDigits: strconv.Itoa(offer.PriceBaht),
			PerCredit:   strconv.FormatFloat(float64(offer.PriceBaht)/float64(offer.Credits), 'f', 2, 64),
		})
		if dearest < 0 || cheaper(offers[dearest], offer) {
			dearest = i
		}
		if cheapest < 0 || !cheaper(offers[cheapest], offer) {
			cheapest = i
		}
	}
	if len(rows) < 2 || !cheaper(offers[cheapest], offers[dearest]) {
		return rows
	}
	rows[cheapest].Best = true
	top := offers[dearest]
	for i, offer := range offers {
		gap := int64(top.PriceBaht)*int64(offer.Credits) - int64(offer.PriceBaht)*int64(top.Credits)
		rows[i].Save = int(gap * 100 / (int64(top.PriceBaht) * int64(offer.Credits)))
	}
	return rows
}

func cheaper(a, b sitesettings.Package) bool {
	return int64(a.PriceBaht)*int64(b.Credits) < int64(b.PriceBaht)*int64(a.Credits)
}

func (s *Site) pricedKey(key string) string {
	return s.catalog.Priced(key, s.options.PaidOnly, s.options.CreditsOnly)
}

func (s *Site) creditWarnings(lang string, b storage.CreditBalance, now time.Time) []accountWarning {
	var out []accountWarning
	switch {
	case b.Credits <= 0:
		out = append(out, accountWarning{Kind: "empty", Text: s.catalog.Translate(lang, s.pricedKey("account.warn_empty"))})
	case b.Credits <= members.LowCredits:
		out = append(out, accountWarning{Kind: "low", Text: s.catalog.Translate(lang, "account.warn_low", "n", groupDigits(int64(b.Credits)))})
	}
	if b.ExpiringCredits > 0 && !b.NextExpiry.IsZero() && b.NextExpiry.Sub(now) <= members.ExpiringSoon {
		out = append(out, accountWarning{Kind: "expiring", Text: s.catalog.Translate(lang, "account.warn_expiring",
			"n", groupDigits(int64(b.ExpiringCredits)), "date", FormatDate(lang, b.NextExpiry.In(s.options.Location)))})
	}
	return out
}

func (s *Site) transferForm(lang string, o members.Overview, now time.Time, selected *offerRow) *transferForm {
	form := &transferForm{
		Date:    now.Format(time.DateOnly),
		Time:    now.Format("15:04"),
		MinDate: now.Add(-members.TransferWindow).Format(time.DateOnly),
		MaxDate: now.Format(time.DateOnly),
	}
	pending := 0
	for _, t := range o.Transfers {
		if t.Status == storage.TransferPending {
			pending++
		}
	}
	form.Full = pending >= members.MaxPendingTransfers
	for i, offer := range o.Offers {
		p := transferPackage{
			Credits: offer.Credits,
			Label:   s.catalog.Translate(lang, "account.transfer_option", "n", groupDigits(int64(offer.Credits)), "price", FormatBaht(int64(offer.PriceBaht)*100)),
		}
		if selected != nil {
			p.Checked = offer.Credits == selected.Credits
		} else {
			p.Checked = i == 0
		}
		form.Packages = append(form.Packages, p)
	}
	if selected != nil && selected.Custom {
		form.Packages = append(form.Packages, transferPackage{
			Credits: selected.Credits,
			Label:   s.catalog.Translate(lang, "account.transfer_option", "n", selected.CreditsText, "price", selected.Price),
			Checked: true,
		})
	}
	return form
}

func (s *Site) reportTransfer(w http.ResponseWriter, r *http.Request) {
	m := s.options.Members
	member, ok := m.Current(r)
	if !ok {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	back := func(notice string) {
		http.Redirect(w, r, "/account?notice="+notice+"#transfer", http.StatusSeeOther)
	}
	if parseSmallForm(w, r) != nil {
		back("transfer_error")
		return
	}
	credits, err := strconv.Atoi(r.PostForm.Get("package"))
	if err != nil || credits <= 0 {
		back("transfer_package")
		return
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(r.PostForm.Get("date"))+" "+strings.TrimSpace(r.PostForm.Get("time")), s.options.Location)
	if err != nil {
		back("transfer_time")
		return
	}
	_, err = m.ReportTransfer(r.Context(), member, credits, at)
	switch {
	case err == nil:
		s.accountLog.Info("member reported a transfer", "credits", credits)
		back("transfer_sent")
	case errors.Is(err, members.ErrTransferOff):
		back("transfer_off")
	case errors.Is(err, members.ErrUnknownPackage):
		back("transfer_package")
	case errors.Is(err, members.ErrTransferTime):
		back("transfer_time")
	case errors.Is(err, members.ErrTooManyTransfers):
		back("transfer_many")
	default:
		s.accountLog.Error("report transfer failed", "error", err)
		back("transfer_error")
	}
}

func (s *Site) startSignIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := s.options.Members.Current(r); ok {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, s.options.Members.SignInURL(w), http.StatusSeeOther)
}

func (s *Site) finishSignIn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	err := s.options.Members.CompleteSignIn(w, r)
	switch {
	case errors.Is(err, members.ErrSignInCancelled):
		http.Redirect(w, r, "/account?notice=signin_cancelled", http.StatusSeeOther)
	case err != nil:
		s.accountLog.Warn("member sign-in failed", "error", err)
		http.Redirect(w, r, "/account?notice=signin_failed", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/account", http.StatusSeeOther)
	}
}

func (s *Site) signOut(w http.ResponseWriter, r *http.Request) {
	s.options.Members.SignOut(w, r)
	http.Redirect(w, r, "/account?notice=signed_out", http.StatusSeeOther)
}

func (s *Site) buyCredits(w http.ResponseWriter, r *http.Request) {
	m := s.options.Members
	member, ok := m.Current(r)
	if !ok || parseSmallForm(w, r) != nil {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	credits, _ := strconv.Atoi(r.PostForm.Get("package"))
	lang := LanguageFromRequest(r)
	name := s.catalog.Translate(lang, "account.product_name", "n", groupDigits(int64(credits)))
	checkoutURL, err := m.StartCheckout(r.Context(), member, credits, name, lang)
	notice := ""
	switch {
	case errors.Is(err, members.ErrAutoTopUpOff), errors.Is(err, members.ErrUnknownPackage):
		notice = "topup_off"
	case err != nil:
		s.accountLog.Error("start checkout failed", "error", err)
		notice = "payment_error"
	}
	if notice != "" {
		http.Redirect(w, r, "/account?notice="+notice, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, checkoutURL, http.StatusSeeOther)
}

func (s *Site) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256*1024))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	err = s.options.Members.HandleStripeWebhook(r.Context(), payload, r.Header.Get("Stripe-Signature"))
	switch {
	case errors.Is(err, members.ErrBadSignature):
		http.Error(w, "bad signature", http.StatusBadRequest)
	case err != nil:
		s.accountLog.Error("stripe webhook failed", "error", err)
		http.Error(w, "retry later", http.StatusInternalServerError)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"received":true}`))
	}
}

func parseSmallForm(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	return r.ParseForm()
}

const picturePath = "/account/picture"

func pictureURL(member storage.Member) string {
	if member.PictureKey == "" {
		return ""
	}
	return picturePath + "?v=" + member.PictureKey
}

func (s *Site) servePicture(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	picture, ok := s.options.Members.Picture(r)
	if !ok {
		h.Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+picture.PictureKey+`"`)
	h.Set("Content-Type", picture.PictureType)
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(picture.Picture))
}

type headerMember struct {
	Name         string
	FirstName    string
	RestOfName   string
	Picture      string
	Credits      string
	HasCredits   bool
	Warning      *accountWarning
	Pending      string
	TransferOpen bool
}

func (s *Site) headerMember(ctx context.Context, lang string, member storage.Member) *headerMember {
	out := &headerMember{Name: member.Name, Picture: pictureURL(member)}
	out.FirstName, out.RestOfName, _ = strings.Cut(member.Name, " ")
	m := s.options.Members
	summary, err := m.Summary(ctx, member.ID)
	if err != nil {
		s.accountLog.Error("read member summary failed", "error", err)
		out.Credits = "–"
		return out
	}
	out.Credits, out.HasCredits, out.TransferOpen = groupDigits(int64(summary.Balance.Credits)), summary.Balance.Credits > 0, summary.TransferOpen
	if warnings := s.creditWarnings(lang, summary.Balance, m.Now()); len(warnings) > 0 {
		out.Warning = &warnings[0]
	}
	if summary.PendingTransfers > 0 {
		out.Pending = groupDigits(int64(summary.PendingTransfers))
	}
	return out
}
