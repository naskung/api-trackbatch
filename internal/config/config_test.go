package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func lookupFrom(values map[string]string) Lookup {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(lookupFrom(nil))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Addr != ":8080" || cfg.MaxItemsPerRequest != 50 || cfg.CacheTTL != 30*time.Minute {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.Providers.OthersProvider != ProviderSeventeenTrack || cfg.Providers.ThailandPostProvider != ProviderThailandPost {
		t.Fatalf("unexpected provider defaults: %+v", cfg.Providers)
	}
	if _, ok := cfg.Ads.UnitFor("home"); ok {
		t.Fatal("ads must be off by default")
	}
	if cfg.MeteredMonthlyLimit != 200 || cfg.MeteredClientDailyLimit != 20 {
		t.Fatalf("metered limits = %d/month, %d/client/day", cfg.MeteredMonthlyLimit, cfg.MeteredClientDailyLimit)
	}
}

func TestMeteredLimits(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{
		"METERED_MONTHLY_LOOKUP_LIMIT":      "0",
		"METERED_CLIENT_DAILY_LOOKUP_LIMIT": "5",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.MeteredMonthlyLimit != 0 || cfg.MeteredClientDailyLimit != 5 {
		t.Fatalf("metered limits = %d/month, %d/client/day", cfg.MeteredMonthlyLimit, cfg.MeteredClientDailyLimit)
	}

	_, err = Load(lookupFrom(map[string]string{
		"METERED_MONTHLY_LOOKUP_LIMIT":      "-1",
		"METERED_CLIENT_DAILY_LOOKUP_LIMIT": "-2",
	}))
	for _, want := range []string{"METERED_MONTHLY_LOOKUP_LIMIT", "METERED_CLIENT_DAILY_LOOKUP_LIMIT"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("negative %s should be rejected, got %v", want, err)
		}
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	_, err := Load(lookupFrom(map[string]string{
		"MAX_ITEMS_PER_REQUEST":    "abc",
		"CACHE_TTL":                "forever",
		"TRACKING_PROVIDER_OTHERS": "carrier-pigeon",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"MAX_ITEMS_PER_REQUEST", "CACHE_TTL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %s", err, want)
		}
	}

	_, err = Load(lookupFrom(map[string]string{"TRACKING_PROVIDER_OTHERS": "carrier-pigeon"}))
	if err == nil || !strings.Contains(err.Error(), "TRACKING_PROVIDER_OTHERS") {
		t.Fatalf("unknown provider should be rejected, got %v", err)
	}

	_, err = Load(lookupFrom(map[string]string{"TRACKING_PROVIDER_OTHERS": "thailandpost"}))
	if err == nil || !strings.Contains(err.Error(), "TRACKING_PROVIDER_OTHERS cannot be thailandpost") {
		t.Fatalf("thailandpost cannot track other carriers, got %v", err)
	}
}

func TestAdsNeedEnabledFlagAndUnit(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{
		"ADS_ENABLED":          "true",
		"ADS_GAM_HOME_AD_UNIT": "/123/home",
		"ADS_DESKTOP_SIZE":     "728x410",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if unit, ok := cfg.Ads.UnitFor("home"); !ok || unit != "/123/home" {
		t.Fatalf("home unit = %q %v", unit, ok)
	}
	if _, ok := cfg.Ads.UnitFor("guide"); ok {
		t.Fatal("guide has no unit configured")
	}
	if _, ok := cfg.Ads.UnitFor("track"); ok {
		t.Fatal("track page must never get an ad unit")
	}
	if cfg.Ads.DesktopSize != (AdSize{Width: 728, Height: 410}) {
		t.Fatalf("desktop size = %+v", cfg.Ads.DesktopSize)
	}
}

func TestLoadDotEnvDoesNotOverrideEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "\xef\xbb\xbf# comment\nTB_TEST_A=from-file\nTB_TEST_B=\"quoted value\"\nexport TB_TEST_C=plain # trailing\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TB_TEST_A", "from-env")
	os.Unsetenv("TB_TEST_B")
	os.Unsetenv("TB_TEST_C")
	t.Cleanup(func() {
		os.Unsetenv("TB_TEST_B")
		os.Unsetenv("TB_TEST_C")
	})

	if err := LoadDotEnv(path); err != nil {
		t.Fatalf("load .env: %v", err)
	}
	if got := os.Getenv("TB_TEST_A"); got != "from-env" {
		t.Errorf("TB_TEST_A = %q, environment should win", got)
	}
	if got := os.Getenv("TB_TEST_B"); got != "quoted value" {
		t.Errorf("TB_TEST_B = %q", got)
	}
	if got := os.Getenv("TB_TEST_C"); got != "plain" {
		t.Errorf("TB_TEST_C = %q", got)
	}
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "missing.env")); err != nil {
		t.Errorf("missing file should be ignored: %v", err)
	}
}
