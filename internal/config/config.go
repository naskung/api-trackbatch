package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr                    string
	DatabasePath            string
	FlutterWebDir           string
	TrustProxyHeaders       bool
	MaxRequestBytes         int64
	MaxItemsPerRequest      int
	RateLimitPerMinute      int
	RateLimitBurst          int
	DailyLookupLimit        int
	ClientDailyLookupLimit  int
	MeteredMonthlyLimit     int
	MeteredClientDailyLimit int
	CacheTTL                time.Duration
	CacheTTLDelivered       time.Duration
	CacheTTLNotFound        time.Duration
	ProviderTimeout         time.Duration
	Providers               ProvidersConfig
	Ads                     AdsConfig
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
	HomeAdUnit      string
	GuideAdUnit     string
	DesktopSize     AdSize
	MobileSize      AdSize
	NonPersonalized bool
	GPTScriptURL    string
	TxtPath         string
}

type AdSize struct {
	Width  int
	Height int
}

const (
	ProviderThailandPost   = "thailandpost"
	ProviderSeventeenTrack = "17track"
	ProviderNone           = "none"
	AdsProviderGAM         = "gam"
)

type Lookup func(key string) (string, bool)

func Load(lookup Lookup) (Config, error) {
	r := reader{lookup: lookup}
	cfg := Config{
		Addr:                    r.str("ADDR", ":8080"),
		DatabasePath:            r.str("DATABASE_PATH", "data/trackbatch.db"),
		FlutterWebDir:           r.str("FLUTTER_WEB_DIR", "../trackbatch/build/web"),
		TrustProxyHeaders:       r.boolean("TRUST_PROXY_HEADERS", false),
		MaxRequestBytes:         int64(r.integer("MAX_REQUEST_BYTES", 64*1024)),
		MaxItemsPerRequest:      r.integer("MAX_ITEMS_PER_REQUEST", 50),
		RateLimitPerMinute:      r.integer("RATE_LIMIT_PER_MINUTE", 30),
		RateLimitBurst:          r.integer("RATE_LIMIT_BURST", 10),
		DailyLookupLimit:        r.integer("DAILY_LOOKUP_LIMIT", 1000),
		ClientDailyLookupLimit:  r.integer("CLIENT_DAILY_LOOKUP_LIMIT", 300),
		MeteredMonthlyLimit:     r.integer("METERED_MONTHLY_LOOKUP_LIMIT", 200),
		MeteredClientDailyLimit: r.integer("METERED_CLIENT_DAILY_LOOKUP_LIMIT", 20),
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
			Provider:        strings.ToLower(r.str("ADS_PROVIDER", AdsProviderGAM)),
			HomeAdUnit:      r.str("ADS_GAM_HOME_AD_UNIT", ""),
			GuideAdUnit:     r.str("ADS_GAM_GUIDE_AD_UNIT", ""),
			DesktopSize:     r.size("ADS_DESKTOP_SIZE", AdSize{Width: 640, Height: 360}),
			MobileSize:      r.size("ADS_MOBILE_SIZE", AdSize{Width: 300, Height: 300}),
			NonPersonalized: r.boolean("ADS_NON_PERSONALIZED", true),
			GPTScriptURL:    r.str("ADS_GPT_SCRIPT_URL", "https://securepubads.g.doubleclick.net/tag/js/gpt.js"),
			TxtPath:         r.str("ADS_TXT_PATH", ""),
		},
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
	if c.Ads.Enabled && c.Ads.Provider != AdsProviderGAM {
		errs = append(errs, fmt.Errorf("ADS_PROVIDER %q is not supported", c.Ads.Provider))
	}
	return errors.Join(errs...)
}

func (a AdsConfig) UnitFor(page string) (string, bool) {
	if !a.Enabled || a.Provider != AdsProviderGAM {
		return "", false
	}
	var unit string
	switch page {
	case "home":
		unit = a.HomeAdUnit
	case "guide":
		unit = a.GuideAdUnit
	}
	return unit, unit != ""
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

func (r *reader) size(key string, fallback AdSize) AdSize {
	raw := strings.ToLower(r.str(key, ""))
	if raw == "" {
		return fallback
	}
	w, h, ok := strings.Cut(raw, "x")
	width, errW := strconv.Atoi(strings.TrimSpace(w))
	height, errH := strconv.Atoi(strings.TrimSpace(h))
	if !ok || errW != nil || errH != nil || width < 1 || height < 1 {
		r.errs = append(r.errs, fmt.Errorf("%s: %q must look like 640x360", key, raw))
		return fallback
	}
	return AdSize{Width: width, Height: height}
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
