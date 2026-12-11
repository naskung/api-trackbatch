package web

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/storage"
)

type accountView struct {
	SignedIn        bool
	Code            string
	Credits         string
	NextExpiry      string
	ExpiringCredits string
	Lots            []lotRow
	Usage           []usageRow
	Offers          []offerRow
	AutoTopUp       bool
	PromptPay       *promptPayView
	ExpiryMonths    int
	Notice          string
	NoticeTone      string
}

type lotRow struct {
	Date      string
	Credits   string
	Remaining string
	Expires   string
	Source    string
	Amount    string
	Status    string
}

type usageRow struct {
	Date string
	Used string
}

type offerRow struct {
	Credits     int
	CreditsText string
	Price       string
	PerCredit   string
	Available   bool
}

type promptPayView struct {
	Account string
	Name    string
}

var accountNotices = map[string]string{
	"signin_failed":    "error",
	"signin_cancelled": "warn",
	"signed_out":       "ok",
	"deleted":          "ok",
	"soldout":          "warn",
	"payment_error":    "error",
	"topup_off":        "warn",
	"confirm_delete":   "warn",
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
	mux.Handle("POST /account/logout", protect.Handler(http.HandlerFunc(s.signOut)))
	mux.Handle("POST /account/buy", protect.Handler(http.HandlerFunc(s.buyCredits)))
	mux.Handle("POST /account/delete", protect.Handler(http.HandlerFunc(s.deleteAccount)))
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
		s.logger.Error("read account failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	lang := LanguageFromRequest(r)
	view := s.accountView(lang, member, signedIn, overview)
	notice := r.URL.Query().Get("notice")
	if tone, ok := accountNotices[notice]; ok {
		view.Notice, view.NoticeTone = s.catalog.Translate(lang, "account.notice."+notice), tone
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

func (s *Site) accountView(lang string, member storage.Member, signedIn bool, o members.Overview) *accountView {
	loc := s.options.Location
	view := &accountView{
		SignedIn:     signedIn,
		AutoTopUp:    o.AutoTopUp,
		ExpiryMonths: o.Settings.CreditExpiryMonths,
	}
	if o.Settings.PromptPayAccount != "" {
		view.PromptPay = &promptPayView{Account: o.Settings.PromptPayAccount, Name: o.Settings.PromptPayName}
	}
	for _, offer := range o.Offers {
		view.Offers = append(view.Offers, offerRow{
			Credits:     offer.Credits,
			CreditsText: groupDigits(int64(offer.Credits)),
			Price:       FormatBaht(int64(offer.PriceBaht) * 100),
			PerCredit:   strconv.FormatFloat(float64(offer.PriceBaht)/float64(offer.Credits), 'f', 2, 64),
			Available:   offer.Available,
		})
	}
	if !signedIn {
		return view
	}
	view.Code = members.FormatCode(member.Code)
	view.Credits = groupDigits(int64(o.Balance.Credits))
	if !o.Balance.NextExpiry.IsZero() {
		view.NextExpiry = FormatDate(lang, o.Balance.NextExpiry.In(loc))
		view.ExpiringCredits = groupDigits(int64(o.Balance.ExpiringCredits))
	}
	now := time.Now()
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
			Date:      FormatDate(lang, lot.CreatedAt.In(loc)),
			Credits:   groupDigits(int64(lot.Credits)),
			Remaining: groupDigits(int64(lot.Remaining)),
			Expires:   FormatDate(lang, lot.ExpiresAt.In(loc)),
			Source:    s.catalog.Translate(lang, "account.source."+lot.Source),
			Status:    s.catalog.Translate(lang, "account.status."+status),
		}
		if lot.AmountSatang > 0 {
			row.Amount = s.catalog.Translate(lang, "price.baht", "n", FormatBaht(lot.AmountSatang))
		}
		view.Lots = append(view.Lots, row)
	}
	for _, u := range o.Usage {
		day, err := time.ParseInLocation(time.DateOnly, u.Day, loc)
		if err != nil {
			continue
		}
		view.Usage = append(view.Usage, usageRow{Date: FormatDate(lang, day), Used: groupDigits(int64(u.Used))})
	}
	return view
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
		s.logger.Warn("member sign-in failed", "error", err)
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
	case errors.Is(err, members.ErrSoldOut):
		notice = "soldout"
	case errors.Is(err, members.ErrAutoTopUpOff), errors.Is(err, members.ErrUnknownPackage):
		notice = "topup_off"
	case err != nil:
		s.logger.Error("start checkout failed", "error", err)
		notice = "payment_error"
	}
	if notice != "" {
		http.Redirect(w, r, "/account?notice="+notice, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, checkoutURL, http.StatusSeeOther)
}

func (s *Site) deleteAccount(w http.ResponseWriter, r *http.Request) {
	m := s.options.Members
	member, ok := m.Current(r)
	if !ok || parseSmallForm(w, r) != nil {
		http.Redirect(w, r, "/account", http.StatusSeeOther)
		return
	}
	if r.PostForm.Get("confirm") != "yes" {
		http.Redirect(w, r, "/account?notice=confirm_delete", http.StatusSeeOther)
		return
	}
	if err := m.DeleteAccount(w, r, member); err != nil {
		s.logger.Error("delete account failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/account?notice=deleted", http.StatusSeeOther)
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
		s.logger.Error("stripe webhook failed", "error", err)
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
