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
		v.SupportPhone != "090-9966818" || v.SupportHours != "09.00–17.00" {
		t.Fatalf("defaults = %+v, %v", v, err)
	}
	v.AutoTopUp = true
	v.PromptPayAccount = "0812345678"
	v.Packages, _ = ParsePackages("500:399, 100:99")
	v.CreditPool = 1000
	v.SupportHours = "09.00–17.00"
	v.ChatEnabled = false
	if err := svc.Save(ctx, v); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, _ := New(store).Get(ctx)
	if !got.AutoTopUp || got.ChatEnabled || got.PromptPayAccount != "0812345678" || got.CreditPool != 1000 || FormatPackages(got.Packages) != "100:99, 500:399" {
		t.Fatalf("reloaded = %+v", got)
	}
	if p, ok := got.Package(500); !ok || p.PriceBaht != 399 {
		t.Fatalf("package 500 = %+v %v", p, ok)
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
	bad.CreditExpiryMonths = 0
	bad.SupportPhone = strings.Repeat("9", 81)
	bad.SupportDays = "sundays"
	err := bad.Validate()
	for _, want := range []string{"expiry", "80 characters", "support days"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error about %q, got %v", want, err)
		}
	}
}
