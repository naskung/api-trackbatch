package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr                    string
	DatabasePath            string
	FlutterWebDir           string
	BackupDir               string
	TrustProxyHeaders       bool
	MaxRequestBytes         int64
	MaxItemsPerRequest      int
	RateLimitPerMinute      int
	RateLimitBurst          int
	DailyLookupLimit        int
	ClientDailyLookupLimit  int
	MeteredMonthlyLimit     int
	MeteredClientDailyLimit int
	ChargeAllCarriers       bool
	FreeRecheckDays         int
	RecheckHashKey          string
	CacheTTL                time.Duration
	CacheTTLDelivered       time.Duration
	CacheTTLNotFound        time.Duration
	ProviderTimeout         time.Duration
	Providers               ProvidersConfig
	Ads                     AdsConfig
	Members                 MembersConfig
	AdminPath               string
	MapsEmbedKey            string
}

type MembersConfig struct {
	PublicBaseURL        string
	GoogleClientID       string
	GoogleClientSecret   string
	GoogleAuthURL        string
	GoogleTokenURL       string
	GooglePictureOrigin  string
	StripeSecretKey      string
	StripeWebhookSecret  string
	StripeBaseURL        string
	StripeCheckoutOrigin string
}

type ProvidersConfig struct {
	ThailandPostProvider string
	OthersProvider       string
	ThailandPostAPIToken string
	ThailandPostLanguage string
	ThailandPostBaseURL  string
	SeventeenTrackAPIKey string
	SeventeenTrackURL    string
}

type AdsConfig struct {
	Enabled         bool
	Provider        string
	Client          string
	NonPersonalized bool
	ScriptURL       string
	TxtPath         string
}

const (
	ProviderThailandPost   = "thailandpost"
	ProviderSeventeenTrack = "17track"
	ProviderNone           = "none"
	AdsProviderAdSense     = "adsense"
)

type Lookup func(key string) (string, bool)

func Load(lookup Lookup) (Config, error) {
	r := reader{lookup: lookup}
	cfg := Config{
		Addr:                    r.str("ADDR", ":8080"),
		DatabasePath:            r.str("DATABASE_PATH", "data/trackbatch.db"),
		FlutterWebDir:           r.str("FLUTTER_WEB_DIR", "../trackbatch/build/web"),
		BackupDir:               r.str("BACKUP_DIR", ""),
		TrustProxyHeaders:       r.boolean("TRUST_PROXY_HEADERS", false),
		MaxRequestBytes:         int64(r.integer("MAX_REQUEST_BYTES", 64*1024)),
		MaxItemsPerRequest:      r.integer("MAX_ITEMS_PER_REQUEST", 50),
		RateLimitPerMinute:      r.integer("RATE_LIMIT_PER_MINUTE", 30),
		RateLimitBurst:          r.integer("RATE_LIMIT_BURST", 10),
		DailyLookupLimit:        r.integer("DAILY_LOOKUP_LIMIT", 1000),
		ClientDailyLookupLimit:  r.integer("CLIENT_DAILY_LOOKUP_LIMIT", 300),
		MeteredMonthlyLimit:     r.integer("METERED_MONTHLY_LOOKUP_LIMIT", 200),
		MeteredClientDailyLimit: r.integer("METERED_CLIENT_DAILY_LOOKUP_LIMIT", 20),
		ChargeAllCarriers:       r.boolean("CHARGE_ALL_CARRIERS", false),
		FreeRecheckDays:         r.integer("FREE_RECHECK_DAYS", 30),
		RecheckHashKey:          r.str("RECHECK_HASH_KEY", ""),
		CacheTTL:                r.duration("CACHE_TTL", 30*time.Minute),
		CacheTTLDelivered:       r.duration("CACHE_TTL_DELIVERED", 12*time.Hour),
		CacheTTLNotFound:        r.duration("CACHE_TTL_NOT_FOUND", 10*time.Minute),
		ProviderTimeout:         r.duration("PROVIDER_TIMEOUT", 20*time.Second),
		Providers: ProvidersConfig{
			ThailandPostProvider: strings.ToLower(r.str("TRACKING_PROVIDER_THAILANDPOST", ProviderThailandPost)),
			OthersProvider:       strings.ToLower(r.str("TRACKING_PROVIDER_OTHERS", ProviderSeventeenTrack)),
			ThailandPostAPIToken: r.str("THAILANDPOST_API_TOKEN", ""),
			ThailandPostLanguage: r.str("THAILANDPOST_LANGUAGE", "TH"),
			ThailandPostBaseURL:  r.str("THAILANDPOST_BASE_URL", ""),
			SeventeenTrackAPIKey: r.str("SEVENTEENTRACK_API_KEY", ""),
			SeventeenTrackURL:    r.str("SEVENTEENTRACK_BASE_URL", ""),
		},
		Ads: AdsConfig{
			Enabled:         r.boolean("ADS_ENABLED", false),
			Provider:        strings.ToLower(r.str("ADS_PROVIDER", AdsProviderAdSense)),
			Client:          r.str("ADS_ADSENSE_CLIENT", ""),
			NonPersonalized: r.boolean("ADS_NON_PERSONALIZED", true),
			ScriptURL:       r.str("ADS_ADSENSE_SCRIPT_URL", "https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js"),
			TxtPath:         r.str("ADS_TXT_PATH", ""),
		},
		Members: MembersConfig{
			PublicBaseURL:        strings.TrimRight(r.str("PUBLIC_BASE_URL", ""), "/"),
			GoogleClientID:       r.str("GOOGLE_CLIENT_ID", ""),
			GoogleClientSecret:   r.str("GOOGLE_CLIENT_SECRET", ""),
			GoogleAuthURL:        r.str("GOOGLE_AUTH_URL", "https://accounts.google.com/o/oauth2/v2/auth"),
			GoogleTokenURL:       r.str("GOOGLE_TOKEN_URL", "https://oauth2.googleapis.com/token"),
			GooglePictureOrigin:  strings.TrimRight(r.str("GOOGLE_PICTURE_ORIGIN", ""), "/"),
			StripeSecretKey:      r.str("STRIPE_SECRET_KEY", ""),
			StripeWebhookSecret:  r.str("STRIPE_WEBHOOK_SECRET", ""),
			StripeBaseURL:        strings.TrimRight(r.str("STRIPE_BASE_URL", "https://api.stripe.com"), "/"),
			StripeCheckoutOrigin: strings.TrimRight(r.str("STRIPE_CHECKOUT_ORIGIN", "https://checkout.stripe.com"), "/"),
		},
		AdminPath:    "/" + strings.Trim(r.str("ADMIN_PATH", "/trackbatch-admin"), "/"),
		MapsEmbedKey: r.str("GOOGLE_MAPS_EMBED_KEY", ""),
	}
	if len(r.errs) > 0 {
		return Config{}, errors.Join(r.errs...)
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	var errs []error
	if c.MaxItemsPerRequest < 1 || c.MaxItemsPerRequest > 1000 {
		errs = append(errs, errors.New("MAX_ITEMS_PER_REQUEST must be between 1 and 1000"))
	}
	if c.MaxRequestBytes < 1024 {
		errs = append(errs, errors.New("MAX_REQUEST_BYTES must be at least 1024"))
	}
	if c.DailyLookupLimit < 1 {
		errs = append(errs, errors.New("DAILY_LOOKUP_LIMIT must be at least 1"))
	}
	if c.ClientDailyLookupLimit < 0 {
		errs = append(errs, errors.New("CLIENT_DAILY_LOOKUP_LIMIT must not be negative"))
	}
	if c.MeteredMonthlyLimit < 0 {
		errs = append(errs, errors.New("METERED_MONTHLY_LOOKUP_LIMIT must not be negative"))
	}
	if c.MeteredClientDailyLimit < 0 {
		errs = append(errs, errors.New("METERED_CLIENT_DAILY_LOOKUP_LIMIT must not be negative"))
	}
	if c.ChargeAllCarriers && c.MeteredMonthlyLimit > 0 {
		errs = append(errs, errors.New("CHARGE_ALL_CARRIERS needs METERED_MONTHLY_LOOKUP_LIMIT=0"))
	}
	if c.FreeRecheckDays < 1 || c.FreeRecheckDays > 365 {
		errs = append(errs, errors.New("FREE_RECHECK_DAYS must be between 1 and 365"))
	}
	if c.ChargeAllCarriers && len(c.RecheckHashKey) < 32 {
		errs = append(errs, errors.New("CHARGE_ALL_CARRIERS needs RECHECK_HASH_KEY of at least 32 characters"))
	}
	if c.RateLimitPerMinute < 1 {
		errs = append(errs, errors.New("RATE_LIMIT_PER_MINUTE must be at least 1"))
	}
	for _, setting := range []struct{ name, value string }{
		{"TRACKING_PROVIDER_THAILANDPOST", c.Providers.ThailandPostProvider},
		{"TRACKING_PROVIDER_OTHERS", c.Providers.OthersProvider},
	} {
		switch setting.value {
		case ProviderThailandPost, ProviderSeventeenTrack, ProviderNone:
		default:
			errs = append(errs, fmt.Errorf("%s has unknown provider %q", setting.name, setting.value))
		}
	}
	if c.Providers.OthersProvider == ProviderThailandPost {
		errs = append(errs, errors.New("TRACKING_PROVIDER_OTHERS cannot be thailandpost"))
	}
	if c.Ads.Enabled && c.Ads.Provider != AdsProviderAdSense {
		errs = append(errs, fmt.Errorf("ADS_PROVIDER %q is not supported", c.Ads.Provider))
	}
	if c.Ads.Enabled && !adSenseClient.MatchString(c.Ads.Client) {
		errs = append(errs, errors.New("ADS_ADSENSE_CLIENT must look like ca-pub-1234567890123456 when ADS_ENABLED is true"))
	}
	errs = append(errs, c.Members.validate()...)
	if !validAdminPath(c.AdminPath) {
		errs = append(errs, errors.New("ADMIN_PATH must be one path segment of letters, digits and dashes, such as /trackbatch-admin"))
	}
	if c.MapsEmbedKey != "" && !mapsEmbedKey.MatchString(c.MapsEmbedKey) {
		errs = append(errs, errors.New("GOOGLE_MAPS_EMBED_KEY must be a Google Maps API key without spaces or quotes"))
	}
	return errors.Join(errs...)
}

func (m MembersConfig) validate() []error {
	var errs []error
	if m.PublicBaseURL != "" {
		u, err := url.Parse(m.PublicBaseURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			errs = append(errs, errors.New("PUBLIC_BASE_URL must look like https://example.com"))
		}
	}
	if (m.GoogleClientID == "") != (m.GoogleClientSecret == "") {
		errs = append(errs, errors.New("set both GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET, or neither"))
	}
	if m.GoogleClientID != "" && m.PublicBaseURL == "" {
		errs = append(errs, errors.New("PUBLIC_BASE_URL is required for Google sign-in"))
	}
	if (m.StripeSecretKey == "") != (m.StripeWebhookSecret == "") {
		errs = append(errs, errors.New("set both STRIPE_SECRET_KEY and STRIPE_WEBHOOK_SECRET, or neither"))
	}
	if m.StripeSecretKey != "" && !m.Enabled() {
		errs = append(errs, errors.New("Stripe payments need Google sign-in (GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, PUBLIC_BASE_URL)"))
	}
	return errs
}

var mapsEmbedKey = regexp.MustCompile(`^[0-9A-Za-z_.-]{20,120}$`)

var adSenseClient = regexp.MustCompile(`^ca-pub-[0-9]{10,20}$`)

var reservedPaths = []string{"/api", "/track", "/static", "/account", "/guide", "/nearby", "/articles", "/privacy", "/consent", "/chat", "/media", "/webhooks", "/healthz", "/ads.txt"}

func validAdminPath(path string) bool {
	name := strings.TrimPrefix(path, "/")
	if len(name) < 4 || len(name) > 64 || slices.Contains(reservedPaths, path) {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func (m MembersConfig) Enabled() bool {
	return m.GoogleClientID != "" && m.GoogleClientSecret != "" && m.PublicBaseURL != ""
}

func (m MembersConfig) StripeEnabled() bool {
	return m.Enabled() && m.StripeSecretKey != "" && m.StripeWebhookSecret != ""
}

func (m MembersConfig) SecureCookies() bool {
	return strings.HasPrefix(m.PublicBaseURL, "https://")
}

func NormalizeMemberCode(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(raw) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (a AdsConfig) GoogleReady() bool {
	return a.Enabled && a.Provider == AdsProviderAdSense && adSenseClient.MatchString(a.Client)
}

func LoadDotEnv(path string) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		key, value, ok := parseDotEnvLine(scanner.Text())
		if !ok {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func parseDotEnvLine(line string) (string, string, bool) {
	line = strings.TrimSpace(strings.TrimPrefix(line, "\xef\xbb\xbf"))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimPrefix(line, "export ")
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	quoted := len(value) >= 2 && (value[0] == '"' && value[len(value)-1] == '"' || value[0] == '\'' && value[len(value)-1] == '\'')
	if quoted {
		value = value[1 : len(value)-1]
	} else if i := strings.Index(value, " #"); i >= 0 {
		value = strings.TrimSpace(value[:i])
	}
	return key, value, key != ""
}

type reader struct {
	lookup Lookup
	errs   []error
}

func (r *reader) str(key, fallback string) string {
	if v, ok := r.lookup(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func (r *reader) integer(key string, fallback int) int {
	raw := r.str(key, "")
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %q is not an integer", key, raw))
		return fallback
	}
	return v
}

func (r *reader) boolean(key string, fallback bool) bool {
	raw := r.str(key, "")
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %q is not a boolean", key, raw))
		return fallback
	}
	return v
}

func (r *reader) duration(key string, fallback time.Duration) time.Duration {
	raw := r.str(key, "")
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil || v < 0 {
		r.errs = append(r.errs, fmt.Errorf("%s: %q is not a valid duration", key, raw))
		return fallback
	}
	return v
}
