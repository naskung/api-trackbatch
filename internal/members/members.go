package members

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
)

var (
	ErrUnknownMember  = errors.New("unknown member code")
	ErrUnknownPackage = errors.New("unknown credit package")
	ErrAutoTopUpOff   = errors.New("automatic top-up is switched off")
	ErrBadAmount      = errors.New("credits must be between 1 and 1,000,000")
	ErrBadReason      = errors.New("unknown compensation reason")
	ErrNoteRequired   = errors.New("a note is required for this reason")
	ErrNoteTooLong    = errors.New("note is too long")
	ErrNoteNumbers    = errors.New("note looks like it holds a tracking or phone number")
	ErrCheckSettled   = storage.ErrCheckSettled
)

const (
	SourceCompensation = "compensation"
	ReasonOther        = "other"
	MaxNoteLength      = 200
	maxCompensation    = 100000
)

var CompensationReasons = []string{"system_error", "double_charge", "goodwill", ReasonOther}

type GoogleConfig struct {
	ClientID      string
	ClientSecret  string
	AuthURL       string
	TokenURL      string
	PictureOrigin string
}

type StripeConfig struct {
	SecretKey     string
	WebhookSecret string
	BaseURL       string
}

type Options struct {
	Store         *storage.Store
	Settings      *sitesettings.Service
	BaseURL       string
	Google        GoogleConfig
	Stripe        StripeConfig
	HTTPClient    *http.Client
	SecureCookies bool
	Location      *time.Location
	Logger        *slog.Logger
}

type Service struct {
	store    *storage.Store
	settings *sitesettings.Service
	options  Options
	http     *http.Client
	logger   *slog.Logger
	now      func() time.Time
}

const (
	SessionCookie   = "tb_session"
	sessionTTL      = 30 * 24 * time.Hour
	usageRetention  = 400
	codeAlphabet    = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
	codeLength      = 8
	maxGrantCredits = 1000000
)

func New(options Options) *Service {
	if options.Location == nil {
		options.Location = time.UTC
	}
	if options.HTTPClient == nil {
		options.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	options.BaseURL = strings.TrimRight(options.BaseURL, "/")
	return &Service{
		store:    options.Store,
		settings: options.Settings,
		options:  options,
		http:     options.HTTPClient,
		logger:   options.Logger,
		now:      time.Now,
	}
}

func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

func (s *Service) Enabled() bool {
	return s != nil && s.options.Google.ClientID != "" && s.options.Google.ClientSecret != "" && s.options.BaseURL != ""
}

func (s *Service) StripeConfigured() bool {
	return s.Enabled() && s.options.Stripe.SecretKey != "" && s.options.Stripe.WebhookSecret != ""
}

func (s *Service) Settings(ctx context.Context) (sitesettings.Values, error) {
	return s.settings.Get(ctx)
}

func (s *Service) Current(r *http.Request) (storage.Member, bool) {
	if !s.Enabled() {
		return storage.Member{}, false
	}
	cookie, err := r.Cookie(SessionCookie)
	if err != nil || cookie.Value == "" {
		return storage.Member{}, false
	}
	member, ok, err := s.store.SessionMember(r.Context(), hashToken(cookie.Value), s.now())
	if err != nil {
		s.logger.Error("read member session failed", "error", err)
		return storage.Member{}, false
	}
	return member, ok
}

func (s *Service) MemberID(r *http.Request) (int64, bool) {
	member, ok := s.Current(r)
	return member.ID, ok
}

func (s *Service) SignOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookie); err == nil && cookie.Value != "" {
		if err := s.store.DeleteSession(r.Context(), hashToken(cookie.Value)); err != nil {
			s.logger.Error("delete member session failed", "error", err)
		}
	}
	s.clearCookie(w, SessionCookie, "/")
}

func (s *Service) DeleteAccount(ctx context.Context, code string) error {
	member, ok, err := s.store.MemberByCode(ctx, code)
	if err != nil {
		return err
	}
	if !ok {
		return ErrUnknownMember
	}
	return s.store.DeleteMember(ctx, member.ID, s.now())
}

func (s *Service) Purge(ctx context.Context) error {
	now := s.now()
	from := now.In(s.options.Location).AddDate(0, 0, -usageRetention)
	if err := s.store.PurgeMembers(ctx, now, from.Format(time.DateOnly), from); err != nil {
		return err
	}
	return s.store.PurgeTransfers(ctx, now.Add(-transferRetention))
}

func (s *Service) Available(ctx context.Context, memberID int64) (int, error) {
	balance, err := s.store.CreditBalance(ctx, memberID, s.now())
	return balance.Credits, err
}

func (s *Service) Reserve(ctx context.Context, memberID int64, want, free int) (int, func(context.Context, int, map[string]int, bool) error, error) {
	now := s.now()
	day := now.In(s.options.Location).Format(time.DateOnly)
	res, err := s.store.ReserveCredits(ctx, memberID, want, free, now, day)
	if err != nil {
		return 0, nil, err
	}
	release := func(ctx context.Context, amount int, reasons map[string]int, quiet bool) error {
		return s.store.ReleaseCredits(ctx, memberID, res, amount, storage.EncodeReasons(reasons), quiet, s.now(), day)
	}
	return res.Granted(), release, nil
}

type CustomOffer struct {
	Min int
	Max int
}

type Overview struct {
	Balance       storage.CreditBalance
	Lots          []storage.CreditLot
	Usage         []storage.DayUsage
	LatestPayment *storage.Payment
	Transfers     []storage.Transfer
	Offers        []sitesettings.Package
	Custom        *CustomOffer
	AutoTopUp     bool
	TransferOpen  bool
	Settings      sitesettings.Values
}

func (s *Service) Overview(ctx context.Context, member *storage.Member) (Overview, error) {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return Overview{}, err
	}
	now := s.now()
	out := Overview{
		Settings: settings, Offers: settings.Packages,
		AutoTopUp: s.StripeConfigured() && settings.AutoTopUp, TransferOpen: settings.PromptPayAccount != "",
	}
	if settings.CustomOn() {
		out.Custom = &CustomOffer{Min: settings.CustomMinCredits, Max: sitesettings.MaxCustomCredits}
	}
	if member == nil {
		return out, nil
	}
	if out.Balance, err = s.store.CreditBalance(ctx, member.ID, now); err != nil {
		return out, err
	}
	if out.Lots, err = s.store.MemberLots(ctx, member.ID, 50); err != nil {
		return out, err
	}
	from := now.In(s.options.Location).AddDate(0, 0, -29).Format(time.DateOnly)
	if out.Usage, err = s.store.MemberUsage(ctx, member.ID, from); err != nil {
		return out, err
	}
	if out.Transfers, err = s.store.MemberTransfers(ctx, member.ID, 10); err != nil {
		return out, err
	}
	payment, ok, err := s.store.LatestPayment(ctx, member.ID)
	if err != nil {
		return out, err
	}
	if ok {
		out.LatestPayment = &payment
	}
	return out, nil
}

type MemberDetail struct {
	Member  storage.Member
	Balance storage.CreditBalance
	Lots    []storage.CreditLot
}

func (s *Service) Lookup(ctx context.Context, code string) (MemberDetail, error) {
	member, ok, err := s.store.MemberByCode(ctx, config.NormalizeMemberCode(code))
	if err != nil {
		return MemberDetail{}, err
	}
	if !ok {
		return MemberDetail{}, ErrUnknownMember
	}
	detail := MemberDetail{Member: member}
	if detail.Balance, err = s.store.CreditBalance(ctx, member.ID, s.now()); err != nil {
		return detail, err
	}
	detail.Lots, err = s.store.MemberLots(ctx, member.ID, 20)
	return detail, err
}

func (s *Service) Grant(ctx context.Context, code string, credits int, amountSatang int64, adminID int64) (storage.CreditLot, error) {
	if credits < 1 || credits > maxGrantCredits || amountSatang < 0 {
		return storage.CreditLot{}, ErrBadAmount
	}
	member, ok, err := s.store.MemberByCode(ctx, config.NormalizeMemberCode(code))
	if err != nil {
		return storage.CreditLot{}, err
	}
	if !ok {
		return storage.CreditLot{}, ErrUnknownMember
	}
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return storage.CreditLot{}, err
	}
	now := s.now()
	return s.store.GrantCredits(ctx, storage.NewLot{
		MemberID: member.ID, Credits: credits, Source: "manual", AmountSatang: amountSatang, AdminID: adminID,
		CreatedAt: now, ExpiresAt: s.expiry(now, settings),
	})
}

func (s *Service) Compensate(ctx context.Context, code string, credits int, reason, note string, adminID, checkID int64) (storage.CreditLot, error) {
	if credits < 1 || credits > maxCompensation {
		return storage.CreditLot{}, ErrBadAmount
	}
	if !slices.Contains(CompensationReasons, reason) {
		return storage.CreditLot{}, ErrBadReason
	}
	note = strings.Join(strings.Fields(note), " ")
	switch {
	case utf8.RuneCountInString(note) > MaxNoteLength:
		return storage.CreditLot{}, ErrNoteTooLong
	case reason == ReasonOther && note == "":
		return storage.CreditLot{}, ErrNoteRequired
	case longDigits.MatchString(note):
		return storage.CreditLot{}, ErrNoteNumbers
	}
	member, ok, err := s.store.MemberByCode(ctx, config.NormalizeMemberCode(code))
	if err != nil {
		return storage.CreditLot{}, err
	}
	if !ok {
		return storage.CreditLot{}, ErrUnknownMember
	}
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return storage.CreditLot{}, err
	}
	now := s.now()
	return s.store.GrantCredits(ctx, storage.NewLot{
		MemberID: member.ID, Credits: credits, Source: SourceCompensation, AdminID: adminID,
		Reason: reason, Note: note, Settles: max(checkID, 0), CreatedAt: now, ExpiresAt: s.expiry(now, settings),
	})
}

var longDigits = regexp.MustCompile(`\d{8,}`)

func (s *Service) Revoke(ctx context.Context, lotID, adminID int64) (storage.CreditLot, error) {
	return s.store.RevokeLot(ctx, lotID, adminID, s.now())
}

type MemberPage struct {
	Credits storage.MemberCredits
	Balance storage.CreditBalance
	Lots    []storage.CreditLot
	Usage   []storage.DayUsage
}

func (s *Service) MemberPage(ctx context.Context, code string) (MemberPage, error) {
	member, ok, err := s.store.MemberByCode(ctx, config.NormalizeMemberCode(code))
	if err != nil {
		return MemberPage{}, err
	}
	if !ok {
		return MemberPage{}, ErrUnknownMember
	}
	now := s.now()
	var page MemberPage
	if page.Credits, err = s.store.MemberCreditsByID(ctx, member.ID, now); err != nil {
		return page, err
	}
	if page.Balance, err = s.store.CreditBalance(ctx, member.ID, now); err != nil {
		return page, err
	}
	if page.Lots, err = s.store.MemberLots(ctx, member.ID, 100); err != nil {
		return page, err
	}
	from := now.In(s.options.Location).AddDate(0, 0, -29).Format(time.DateOnly)
	page.Usage, err = s.store.MemberUsage(ctx, member.ID, from)
	return page, err
}

func (s *Service) MemberCredits(ctx context.Context, q storage.MemberQuery) ([]storage.MemberCredits, int, error) {
	q.Code = config.NormalizeMemberCode(q.Code)
	q.Now = s.now()
	return s.store.MemberCredits(ctx, q)
}

func (s *Service) CreditEvents(ctx context.Context, q storage.EventQuery) ([]storage.CreditEvent, error) {
	q.Now = s.now()
	return s.store.CreditEvents(ctx, q)
}

func (s *Service) CountStuckChecks(ctx context.Context) (int, error) {
	return s.store.CountStuckChecks(ctx, s.now())
}

type Totals struct {
	storage.CreditTotals
	Pool    int
	ForSale int
}

func (t Totals) Shortfall() int {
	return max(-t.ForSale, 0)
}

func (s *Service) Totals(ctx context.Context) (Totals, error) {
	settings, err := s.settings.Get(ctx)
	if err != nil {
		return Totals{}, err
	}
	now := s.now()
	local := now.In(s.options.Location)
	first := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, s.options.Location)
	totals, err := s.store.CreditTotals(ctx, now, first.Format(time.DateOnly), first.AddDate(0, 1, 0).Format(time.DateOnly))
	if err != nil {
		return Totals{}, err
	}
	forSale, err := s.store.CreditsForSale(ctx, settings.CreditPool, now)
	return Totals{CreditTotals: totals, Pool: settings.CreditPool, ForSale: forSale}, err
}

func (s *Service) RecentLots(ctx context.Context, limit int) ([]storage.CreditLot, error) {
	return s.store.RecentLots(ctx, limit)
}

func (s *Service) expiry(now time.Time, settings sitesettings.Values) time.Time {
	return now.In(s.options.Location).AddDate(0, settings.CreditExpiryMonths, 0).UTC()
}

func (s *Service) signIn(ctx context.Context, w http.ResponseWriter, who identity) error {
	sum := sha256.Sum256([]byte("google|" + who.Subject))
	key := hex.EncodeToString(sum[:])
	member, found, err := s.store.MemberByGoogleKey(ctx, key)
	if err != nil {
		return err
	}
	for attempt := 0; !found && attempt < 5; attempt++ {
		member, err = s.store.CreateMember(ctx, key, newMemberCode(), s.now())
		if errors.Is(err, storage.ErrDuplicateCode) {
			continue
		}
		if err != nil {
			return err
		}
		found = true
	}
	if !found {
		return errors.New("could not allocate a member code")
	}
	token := randomToken()
	if err := s.store.CreateSession(ctx, hashToken(token), member.ID, s.profileOf(ctx, who), s.now().Add(sessionTTL)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: SessionCookie, Value: token, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, Secure: s.options.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Service) clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: path, MaxAge: -1,
		HttpOnly: true, Secure: s.options.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
}

func FormatCode(code string) string {
	if len(code) != codeLength {
		return code
	}
	return code[:4] + "-" + code[4:]
}

func newMemberCode() string {
	buf := make([]byte, codeLength)
	rand.Read(buf)
	for i, b := range buf {
		buf[i] = codeAlphabet[int(b)%len(codeAlphabet)]
	}
	return string(buf)
}

func randomToken() string {
	buf := make([]byte, 32)
	rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
