package sitesettings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type Package struct {
	Credits   int
	PriceBaht int
}

const (
	DaysMonSat   = "mon-sat"
	DaysMonFri   = "mon-fri"
	DaysEveryday = "everyday"
)

var SupportDays = []string{DaysMonSat, DaysMonFri, DaysEveryday}

type Values struct {
	AutoTopUp          bool
	PromptPayAccount   string
	PromptPayName      string
	Packages           []Package
	CreditPool         int
	CustomMinCredits   int
	CreditExpiryMonths int
	SupportPhone       string
	SupportHours       string
	SupportDays        string
	ChatEnabled        bool
	ReceiptName        string
	ReceiptAddress     string
	ReceiptTaxID       string
	NumberCost         int
	FreeNumbers        int
	OtherCostsBaht     int
	ShowMembers        bool
	MembersMin         int
	MembersAdjust      int
}

const (
	DefaultSupportPhone = "090-9966818"
	DefaultSupportHours = "09.00–17.00"
	DefaultCustomMin    = 50
	MaxCustomCredits    = 1000000
	MaxReceiptAddress   = 300
	DefaultFreeNumbers  = 200
	DefaultMembersMin   = 1
	MaxMembersMin       = 1000000
	MaxMembersAdjust    = 1000000
	CostPerBaht         = 10000
	maxNumberCost       = 1000 * CostPerBaht
	maxAmount           = 1000000000
)

func Defaults() Values {
	return Values{
		CreditExpiryMonths: 12,
		CustomMinCredits:   DefaultCustomMin,
		SupportPhone:       DefaultSupportPhone,
		SupportHours:       DefaultSupportHours,
		SupportDays:        DaysMonSat,
		ChatEnabled:        true,
		FreeNumbers:        DefaultFreeNumbers,
		ShowMembers:        true,
		MembersMin:         DefaultMembersMin,
	}
}

func (v Values) MemberCount(members int) (count int, shown bool) {
	count = max(members+v.MembersAdjust, 0)
	return count, v.ShowMembers && count >= max(v.MembersMin, 1)
}

func (v Values) Package(credits int) (Package, bool) {
	i := slices.IndexFunc(v.Packages, func(p Package) bool { return p.Credits == credits })
	if i < 0 {
		return Package{}, false
	}
	return v.Packages[i], true
}

func (v Values) CustomOn() bool {
	return v.CustomMinCredits > 0 && len(v.Packages) > 0
}

func (v Values) Price(credits int) (Package, bool) {
	if p, ok := v.Package(credits); ok {
		return p, true
	}
	if !v.CustomOn() || credits < v.CustomMinCredits || credits > MaxCustomCredits {
		return Package{}, false
	}
	tier := v.Packages[0]
	for _, p := range v.Packages {
		if p.Credits <= credits {
			tier = p
		}
	}
	n := int64(credits)
	price := (n*int64(tier.PriceBaht) + int64(tier.Credits) - 1) / int64(tier.Credits)
	for _, p := range v.Packages {
		if p.Credits >= credits {
			price = min(price, int64(p.PriceBaht))
		}
	}
	return Package{Credits: credits, PriceBaht: int(price)}, true
}

func (v Values) Cheapest() (Package, bool) {
	if len(v.Packages) == 0 {
		return Package{}, false
	}
	cheapest := v.Packages[0]
	for _, p := range v.Packages {
		if p.PriceBaht < cheapest.PriceBaht {
			cheapest = p
		}
	}
	if custom, ok := v.Price(v.CustomMinCredits); ok && v.CustomOn() && custom.PriceBaht < cheapest.PriceBaht {
		cheapest = custom
	}
	return cheapest, true
}

func (v Values) Validate() error {
	var errs []error
	if v.CreditPool < 0 {
		errs = append(errs, errors.New("credit pool must not be negative"))
	}
	if v.NumberCost < 0 || v.NumberCost > maxNumberCost || v.FreeNumbers < 0 || v.FreeNumbers > maxAmount || v.OtherCostsBaht < 0 || v.OtherCostsBaht > maxAmount {
		errs = append(errs, errors.New("costs must not be negative or too large"))
	}
	if v.CustomMinCredits < 0 || v.CustomMinCredits > MaxCustomCredits {
		errs = append(errs, errors.New("custom pack minimum must be 0 to 1000000 credits"))
	}
	if v.MembersMin < 1 || v.MembersMin > MaxMembersMin {
		errs = append(errs, errors.New("member count minimum must be 1 to 1000000"))
	}
	if v.MembersAdjust < -MaxMembersAdjust || v.MembersAdjust > MaxMembersAdjust {
		errs = append(errs, errors.New("member count adjustment must be -1000000 to 1000000"))
	}
	if v.CreditExpiryMonths < 1 || v.CreditExpiryMonths > 60 {
		errs = append(errs, errors.New("credit expiry must be 1 to 60 months"))
	}
	if !slices.Contains(SupportDays, v.SupportDays) {
		errs = append(errs, errors.New("unknown support days"))
	}
	for _, text := range []string{v.PromptPayAccount, v.PromptPayName, v.SupportPhone, v.SupportHours, v.ReceiptName, v.ReceiptTaxID} {
		if utf8.RuneCountInString(text) > 80 || strings.ContainsAny(text, "\r\n") {
			errs = append(errs, errors.New("text settings must be one line of at most 80 characters"))
			break
		}
	}
	if utf8.RuneCountInString(v.ReceiptAddress) > MaxReceiptAddress {
		errs = append(errs, errors.New("receipt address must be at most 300 characters"))
	}
	return errors.Join(errs...)
}

func ParsePackages(text string) ([]Package, error) {
	var out []Package
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		credits, price, ok := strings.Cut(part, ":")
		c, errC := strconv.Atoi(strings.TrimSpace(credits))
		p, errP := strconv.Atoi(strings.TrimSpace(price))
		if !ok || errC != nil || errP != nil || c < 1 || p < 1 || c > 1000000 || p > 10000000 {
			return nil, fmt.Errorf("%q must look like 100:99 (credits:baht)", part)
		}
		if slices.ContainsFunc(out, func(pkg Package) bool { return pkg.Credits == c }) {
			return nil, fmt.Errorf("%d credits appears twice", c)
		}
		out = append(out, Package{Credits: c, PriceBaht: p})
	}
	slices.SortFunc(out, func(a, b Package) int { return a.Credits - b.Credits })
	return out, nil
}

func FormatPackages(packages []Package) string {
	parts := make([]string, len(packages))
	for i, p := range packages {
		parts[i] = strconv.Itoa(p.Credits) + ":" + strconv.Itoa(p.PriceBaht)
	}
	return strings.Join(parts, ", ")
}

func ParseNumberCost(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, nil
	}
	whole, fraction, _ := strings.Cut(text, ".")
	digits := whole + fraction
	if whole == "" || len(whole) > 4 || len(fraction) > 4 || strings.Trim(digits, "0123456789") != "" {
		return 0, fmt.Errorf("%q must be baht with at most 4 decimals", text)
	}
	return strconv.Atoi(digits + strings.Repeat("0", 4-len(fraction)))
}

func FormatNumberCost(cost int) string {
	whole, fraction := cost/CostPerBaht, strings.TrimRight(fmt.Sprintf("%04d", cost%CostPerBaht), "0")
	if fraction == "" {
		return strconv.Itoa(whole)
	}
	if len(fraction) == 1 {
		fraction += "0"
	}
	return strconv.Itoa(whole) + "." + fraction
}

type Store interface {
	Settings(ctx context.Context, prefix string) (map[string]string, error)
	SaveSettings(ctx context.Context, values map[string]string) error
}

type Service struct {
	store  Store
	mu     sync.Mutex
	cached *Values
}

const prefix = "site."

func New(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Get(ctx context.Context) (Values, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil {
		return clone(*s.cached), nil
	}
	raw, err := s.store.Settings(ctx, prefix)
	if err != nil {
		return Defaults(), err
	}
	v := Defaults()
	v.AutoTopUp = raw[prefix+"auto_top_up"] == "1"
	v.ChatEnabled = raw[prefix+"chat_enabled"] != "0"
	v.ShowMembers = raw[prefix+"show_members"] != "0"
	v.PromptPayAccount = raw[prefix+"promptpay_account"]
	v.PromptPayName = raw[prefix+"promptpay_name"]
	v.ReceiptName = raw[prefix+"receipt_name"]
	v.ReceiptAddress = raw[prefix+"receipt_address"]
	v.ReceiptTaxID = raw[prefix+"receipt_tax_id"]
	if phone, ok := raw[prefix+"support_phone"]; ok {
		v.SupportPhone = phone
	}
	if hours, ok := raw[prefix+"support_hours"]; ok {
		v.SupportHours = hours
	}
	if days := raw[prefix+"support_days"]; slices.Contains(SupportDays, days) {
		v.SupportDays = days
	}
	if packages, err := ParsePackages(raw[prefix+"packages"]); err == nil {
		v.Packages = packages
	}
	if n, err := strconv.Atoi(raw[prefix+"credit_pool"]); err == nil && n >= 0 {
		v.CreditPool = n
	}
	if n, err := strconv.Atoi(raw[prefix+"custom_min"]); err == nil && n >= 0 && n <= MaxCustomCredits {
		v.CustomMinCredits = n
	}
	if n, err := strconv.Atoi(raw[prefix+"credit_expiry_months"]); err == nil && n >= 1 && n <= 60 {
		v.CreditExpiryMonths = n
	}
	if n, err := strconv.Atoi(raw[prefix+"members_min"]); err == nil && n >= 1 && n <= MaxMembersMin {
		v.MembersMin = n
	}
	if n, err := strconv.Atoi(raw[prefix+"members_adjust"]); err == nil && n >= -MaxMembersAdjust && n <= MaxMembersAdjust {
		v.MembersAdjust = n
	}
	for key, target := range map[string]*int{"number_cost": &v.NumberCost, "free_numbers": &v.FreeNumbers, "other_costs": &v.OtherCostsBaht} {
		if n, err := strconv.Atoi(raw[prefix+key]); err == nil && n >= 0 {
			*target = n
		}
	}
	s.cached = &v
	return clone(v), nil
}

func (s *Service) Save(ctx context.Context, v Values) error {
	if err := v.Validate(); err != nil {
		return err
	}
	values := map[string]string{
		prefix + "auto_top_up":          flag(v.AutoTopUp),
		prefix + "chat_enabled":         flag(v.ChatEnabled),
		prefix + "promptpay_account":    strings.TrimSpace(v.PromptPayAccount),
		prefix + "promptpay_name":       strings.TrimSpace(v.PromptPayName),
		prefix + "support_phone":        strings.TrimSpace(v.SupportPhone),
		prefix + "support_hours":        strings.TrimSpace(v.SupportHours),
		prefix + "support_days":         v.SupportDays,
		prefix + "packages":             FormatPackages(v.Packages),
		prefix + "credit_pool":          strconv.Itoa(v.CreditPool),
		prefix + "custom_min":           strconv.Itoa(v.CustomMinCredits),
		prefix + "credit_expiry_months": strconv.Itoa(v.CreditExpiryMonths),
		prefix + "receipt_name":         strings.TrimSpace(v.ReceiptName),
		prefix + "receipt_address":      cleanLines(v.ReceiptAddress),
		prefix + "receipt_tax_id":       strings.TrimSpace(v.ReceiptTaxID),
		prefix + "number_cost":          strconv.Itoa(v.NumberCost),
		prefix + "free_numbers":         strconv.Itoa(v.FreeNumbers),
		prefix + "other_costs":          strconv.Itoa(v.OtherCostsBaht),
		prefix + "show_members":         flag(v.ShowMembers),
		prefix + "members_min":          strconv.Itoa(v.MembersMin),
		prefix + "members_adjust":       strconv.Itoa(v.MembersAdjust),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.SaveSettings(ctx, values); err != nil {
		return err
	}
	s.cached = nil
	return nil
}

func cleanLines(text string) string {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func flag(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

func clone(v Values) Values {
	v.Packages = slices.Clone(v.Packages)
	return v
}
