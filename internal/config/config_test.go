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
	if cfg.Addr != ":8080" || cfg.MaxItemsPerRequest != 50 || cfg.CacheTTL != 30*time.Minute || cfg.BackupDir != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.Providers.OthersProvider != ProviderSeventeenTrack || cfg.Providers.ThailandPostProvider != ProviderThailandPost {
		t.Fatalf("unexpected provider defaults: %+v", cfg.Providers)
	}
	if cfg.Ads.GoogleReady() || cfg.Ads.Provider != AdsProviderAdSense {
		t.Fatalf("ads must be off by default: %+v", cfg.Ads)
	}
	if cfg.MeteredMonthlyLimit != 200 || cfg.MeteredClientDailyLimit != 20 {
		t.Fatalf("metered limits = %d/month, %d/client/day", cfg.MeteredMonthlyLimit, cfg.MeteredClientDailyLimit)
	}
}

func TestBackupDirIsReadForTheBackOffice(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{"BACKUP_DIR": " /var/backups/trackbatch "}))
	if err != nil || cfg.BackupDir != "/var/backups/trackbatch" {
		t.Fatalf("backup dir = %q, %v", cfg.BackupDir, err)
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

func TestChargeAllCarriersNeedsNoFreeMeteredQuota(t *testing.T) {
	cfg, err := Load(lookupFrom(nil))
	if err != nil || cfg.ChargeAllCarriers {
		t.Fatalf("charging every carrier must be off by default: %v, %v", cfg.ChargeAllCarriers, err)
	}

	key := strings.Repeat("k", 32)
	cfg, err = Load(lookupFrom(map[string]string{
		"CHARGE_ALL_CARRIERS":          "true",
		"METERED_MONTHLY_LOOKUP_LIMIT": "0",
		"RECHECK_HASH_KEY":             key,
	}))
	if err != nil || !cfg.ChargeAllCarriers || cfg.FreeRecheckDays != 30 || cfg.RecheckHashKey != key {
		t.Fatalf("charge all = %v, recheck days %d, %v", cfg.ChargeAllCarriers, cfg.FreeRecheckDays, err)
	}

	_, err = Load(lookupFrom(map[string]string{
		"CHARGE_ALL_CARRIERS":          "true",
		"METERED_MONTHLY_LOOKUP_LIMIT": "0",
		"RECHECK_HASH_KEY":             "short",
	}))
	if err == nil || !strings.Contains(err.Error(), "RECHECK_HASH_KEY") {
		t.Fatalf("free re-checks need a long hash key, got %v", err)
	}

	for _, days := range []string{"0", "400"} {
		_, err = Load(lookupFrom(map[string]string{"FREE_RECHECK_DAYS": days}))
		if err == nil || !strings.Contains(err.Error(), "FREE_RECHECK_DAYS") {
			t.Fatalf("FREE_RECHECK_DAYS=%s must be refused, got %v", days, err)
		}
	}

	_, err = Load(lookupFrom(map[string]string{"CHARGE_ALL_CARRIERS": "true", "RECHECK_HASH_KEY": key}))
	if err == nil || !strings.Contains(err.Error(), "METERED_MONTHLY_LOOKUP_LIMIT") {
		t.Fatalf("a free metered quota must be refused when every carrier is charged, got %v", err)
	}
}

func TestMembersAreOffUntilGoogleIsConfigured(t *testing.T) {
	cfg, err := Load(lookupFrom(nil))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Members.Enabled() || cfg.Members.StripeEnabled() || cfg.AdminPath != "/trackbatch-admin" {
		t.Fatalf("unexpected member defaults: %+v, admin path %q", cfg.Members, cfg.AdminPath)
	}

	cfg, err = Load(lookupFrom(map[string]string{
		"PUBLIC_BASE_URL":       "https://example.com/",
		"GOOGLE_CLIENT_ID":      "id",
		"GOOGLE_CLIENT_SECRET":  "secret",
		"ADMIN_PATH":            "back-office/",
		"STRIPE_SECRET_KEY":     "sk_test",
		"STRIPE_WEBHOOK_SECRET": "whsec_test",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	m := cfg.Members
	if !m.Enabled() || !m.StripeEnabled() || !m.SecureCookies() || m.PublicBaseURL != "https://example.com" {
		t.Fatalf("members should be on with secure cookies: %+v", m)
	}
	if cfg.AdminPath != "/back-office" {
		t.Errorf("admin path = %q", cfg.AdminPath)
	}
}

func TestMembersRejectHalfConfiguredSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"GOOGLE_CLIENT_SECRET":        {"GOOGLE_CLIENT_ID": "id", "PUBLIC_BASE_URL": "https://example.com"},
		"PUBLIC_BASE_URL is required": {"GOOGLE_CLIENT_ID": "id", "GOOGLE_CLIENT_SECRET": "s"},
		"PUBLIC_BASE_URL must":        {"PUBLIC_BASE_URL": "example.com/path"},
		"STRIPE_WEBHOOK_SECRET":       {"STRIPE_SECRET_KEY": "sk"},
		"need Google sign-in":         {"STRIPE_SECRET_KEY": "sk", "STRIPE_WEBHOOK_SECRET": "wh"},
		"ADMIN_PATH":                  {"ADMIN_PATH": "/api"},
		"ADMIN_PATH must":             {"ADMIN_PATH": "/a b"},
	}
	for want, values := range cases {
		if _, err := Load(lookupFrom(values)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: want error containing %q, got %v", values, want, err)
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

func TestAdsNeedEnabledFlagAndAdSenseClient(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{
		"ADS_ENABLED":        "true",
		"ADS_ADSENSE_CLIENT": "ca-pub-1234567890123456",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Ads.GoogleReady() || !cfg.Ads.NonPersonalized || cfg.Ads.ScriptURL == "" {
		t.Fatalf("ads = %+v", cfg.Ads)
	}
	if _, err := Load(lookupFrom(map[string]string{"ADS_ENABLED": "true"})); err == nil || !strings.Contains(err.Error(), "ADS_ADSENSE_CLIENT") {
		t.Fatalf("enabled ads without a client should fail, got %v", err)
	}
	if _, err := Load(lookupFrom(map[string]string{"ADS_ENABLED": "true", "ADS_ADSENSE_CLIENT": "pub-1"})); err == nil {
		t.Fatal("a malformed client should fail")
	}
	if _, err := Load(lookupFrom(map[string]string{"ADS_ENABLED": "true", "ADS_PROVIDER": "gam", "ADS_ADSENSE_CLIENT": "ca-pub-1234567890123456"})); err == nil || !strings.Contains(err.Error(), "ADS_PROVIDER") {
		t.Fatalf("gam is no longer supported, got %v", err)
	}
	off, err := Load(lookupFrom(map[string]string{"ADS_PROVIDER": "gam"}))
	if err != nil || off.Ads.GoogleReady() {
		t.Fatalf("an old provider with ads off must still load: %v", err)
	}
}

func TestMapsEmbedKeyIsOptionalAndChecked(t *testing.T) {
	for value, want := range map[string]bool{"": true, "test-maps-embed-key-000": true, "AIza_short": false, `"test-maps-embed-key-000"`: false, "test maps embed key 000": false} {
		cfg, err := Load(func(key string) (string, bool) { return value, key == "GOOGLE_MAPS_EMBED_KEY" && value != "" })
		if (err == nil) != want {
			t.Errorf("%q: err = %v", value, err)
		}
		if want && cfg.MapsEmbedKey != value {
			t.Errorf("%q: key = %q", value, cfg.MapsEmbedKey)
		}
		if err != nil && strings.Contains(err.Error(), value) {
			t.Errorf("the error must not repeat the key: %v", err)
		}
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
