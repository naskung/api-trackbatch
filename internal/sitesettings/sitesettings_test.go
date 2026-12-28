package sitesettings

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naskung/api-trackbatch/internal/storage"
)

func TestSettingsStartWithDefaultsAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := New(store)

	v, err := svc.Get(ctx)
	if err != nil || v.CreditExpiryMonths != 12 || v.SupportDays != DaysMonSat || v.AutoTopUp || !v.ChatEnabled || len(v.Packages) != 0 ||
		v.SupportPhone != "090-9966818" || v.SupportHours != "09.00–17.00" || v.CustomMinCredits != 50 || v.CustomOn() ||
		v.NumberCost != 0 || v.FreeNumbers != DefaultFreeNumbers || v.OtherCostsBaht != 0 || !v.ShowMembers || v.MembersMin != 1 {
		t.Fatalf("defaults = %+v, %v", v, err)
	}
	v.AutoTopUp = true
	v.PromptPayAccount = "0812345678"
	v.Packages, _ = ParsePackages("500:399, 100:99")
	v.CreditPool = 1000
	v.CustomMinCredits = 0
	v.SupportHours = "09.00–17.00"
	v.ChatEnabled = false
	v.NumberCost = 7825
	v.FreeNumbers = 0
	v.OtherCostsBaht = 350
	v.ShowMembers = false
	v.MembersMin = 50
	v.MembersAdjust = -2
	if err := svc.Save(ctx, v); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, _ := New(store).Get(ctx)
	if !got.AutoTopUp || got.ChatEnabled || got.PromptPayAccount != "0812345678" || got.CreditPool != 1000 || FormatPackages(got.Packages) != "100:99, 500:399" {
		t.Fatalf("reloaded = %+v", got)
	}
	if got.NumberCost != 7825 || got.FreeNumbers != 0 || got.OtherCostsBaht != 350 {
		t.Fatalf("reloaded costs = %d %d %d", got.NumberCost, got.FreeNumbers, got.OtherCostsBaht)
	}
	if got.ShowMembers || got.MembersMin != 50 {
		t.Fatalf("reloaded member count = %v %d", got.ShowMembers, got.MembersMin)
	}
	if p, ok := got.Package(500); !ok || p.PriceBaht != 399 {
		t.Fatalf("package 500 = %+v %v", p, ok)
	}
	if got.CustomMinCredits != 0 || got.CustomOn() {
		t.Fatalf("a custom pack turned off must stay off, got %d", got.CustomMinCredits)
	}
	if _, ok := got.Price(300); ok {
		t.Fatal("no custom amounts while the custom pack is off")
	}
	got.SupportPhone = ""
	if err := svc.Save(ctx, got); err != nil {
		t.Fatalf("save: %v", err)
	}
	if cleared, _ := New(store).Get(ctx); cleared.SupportPhone != "" {
		t.Fatalf("a cleared phone must stay cleared, got %q", cleared.SupportPhone)
	}
	got.Packages[0].PriceBaht = 1
	if again, _ := svc.Get(ctx); again.Packages[0].PriceBaht != 99 {
		t.Fatal("callers must not be able to change the cached packages")
	}
}

func TestSettingsRejectBadValues(t *testing.T) {
	for _, text := range []string{"100", "100:0", "x:5", "100:99,100:50"} {
		if _, err := ParsePackages(text); err == nil {
			t.Errorf("ParsePackages(%q) should fail", text)
		}
	}
	bad := Defaults()
	bad.CustomMinCredits = -1
	bad.OtherCostsBaht = -1
	bad.MembersMin = 0
	bad.CreditExpiryMonths = 0
	bad.SupportPhone = strings.Repeat("9", 81)
	bad.SupportDays = "sundays"
	bad.ReceiptAddress = strings.Repeat("ก", MaxReceiptAddress+1)
	err := bad.Validate()
	for _, want := range []string{"expiry", "80 characters", "support days", "custom pack", "receipt address", "costs", "member count"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error about %q, got %v", want, err)
		}
	}
}

func TestMemberCountFollowsTheMinimumAndAdjustment(t *testing.T) {
	for _, c := range []struct {
		show                   bool
		minimum, adjust, total int
		count                  int
		shown                  bool
	}{
		{true, 1, 0, 0, 0, false},
		{true, 1, 0, 1, 1, true},
		{true, 50, 0, 49, 49, false},
		{true, 50, 0, 50, 50, true},
		{true, 50, 30, 20, 50, true},
		{true, 1, -2, 2, 0, false},
		{true, 1, -5, 2, 0, false},
		{true, 1, -2, 5, 3, true},
		{false, 1, 0, 1000, 1000, false},
	} {
		v := Defaults()
		v.ShowMembers, v.MembersMin, v.MembersAdjust = c.show, c.minimum, c.adjust
		if count, shown := v.MemberCount(c.total); count != c.count || shown != c.shown {
			t.Errorf("%+v gave %d %v", c, count, shown)
		}
	}
}

func TestCustomAmountsFollowThePackTiers(t *testing.T) {
	v := Defaults()
	v.Packages, _ = ParsePackages("100:199, 500:890, 1000:1590")
	for credits, want := range map[int]int{
		50:   100,
		100:  199,
		300:  597,
		447:  890,
		500:  890,
		700:  1246,
		999:  1590,
		1000: 1590,
		2000: 3180,
	} {
		p, ok := v.Price(credits)
		if !ok || p.Credits != credits || p.PriceBaht != want {
			t.Errorf("price of %d = %+v %v, want %d baht", credits, p, ok, want)
		}
	}
	for _, credits := range []int{0, 49, MaxCustomCredits + 1} {
		if _, ok := v.Price(credits); ok {
			t.Errorf("%d credits must not be sold", credits)
		}
	}
	last := 0
	for credits := 50; credits <= 3000; credits++ {
		p, _ := v.Price(credits)
		if p.PriceBaht < last {
			t.Fatalf("%d credits cost %d, less than one credit fewer (%d)", credits, p.PriceBaht, last)
		}
		last = p.PriceBaht
	}
	none := Defaults()
	if _, ok := none.Price(100); ok || none.CustomOn() {
		t.Fatal("no custom amounts without packages to price them")
	}
}

func TestCheapestOfferIsThePriceCustomersCanStartAt(t *testing.T) {
	v := Defaults()
	if _, ok := v.Cheapest(); ok {
		t.Fatal("nothing is on sale without packages")
	}
	v.Packages, _ = ParsePackages("100:199, 500:890, 1000:1590")
	for minimum, want := range map[int]Package{
		50:  {Credits: 50, PriceBaht: 100},
		10:  {Credits: 10, PriceBaht: 20},
		0:   {Credits: 100, PriceBaht: 199},
		100: {Credits: 100, PriceBaht: 199},
		300: {Credits: 100, PriceBaht: 199},
	} {
		v.CustomMinCredits = minimum
		if got, ok := v.Cheapest(); !ok || got != want {
			t.Errorf("cheapest with a minimum of %d = %+v %v, want %+v", minimum, got, ok, want)
		}
	}
}

func TestNumberCostKeepsFourDecimals(t *testing.T) {
	for text, want := range map[string]struct {
		cost int
		show string
	}{
		"": {0, "0"}, "0": {0, "0"}, "0.8": {8000, "0.80"}, " 0.80 ": {8000, "0.80"}, "0.7825": {7825, "0.7825"}, "1.": {10000, "1"}, "12.05": {120500, "12.05"},
	} {
		got, err := ParseNumberCost(text)
		if err != nil || got != want.cost || FormatNumberCost(got) != want.show {
			t.Errorf("ParseNumberCost(%q) = %d %v, shown as %q", text, got, err, FormatNumberCost(got))
		}
	}
	for _, text := range []string{"-1", "+1", "0.80001", ".5", "1,5", "0.8.1", "abc", "1e3", "12345"} {
		if got, err := ParseNumberCost(text); err == nil {
			t.Errorf("ParseNumberCost(%q) = %d, want an error", text, got)
		}
	}
}
