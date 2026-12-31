package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/naskung/api-trackbatch/internal/backoffice"
	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/chat"
	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/httpapi"
	"github.com/naskung/api-trackbatch/internal/members"
	"github.com/naskung/api-trackbatch/internal/oplog"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/provider/seventeentrack"
	"github.com/naskung/api-trackbatch/internal/provider/thailandpost"
	"github.com/naskung/api-trackbatch/internal/ratelimit"
	"github.com/naskung/api-trackbatch/internal/sitesettings"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/tracking"
	"github.com/naskung/api-trackbatch/internal/visitors"
	"github.com/naskung/api-trackbatch/internal/web"
)

var version = "dev"

var bangkok = time.FixedZone("Asia/Bangkok", 7*3600)

const (
	clientQuotaRetentionDays = 7
	quotaRetentionDays       = 40
)

func main() {
	base := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	logger := slog.New(base)
	if err := run(base); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(base slog.Handler) error {
	started := time.Now()
	if err := config.LoadDotEnv(".env"); err != nil {
		return fmt.Errorf("load .env: %w", err)
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := storage.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()

	recorder := oplog.NewRecorder(store, base)
	recorder.Start()
	defer recorder.Close()
	logger := slog.New(recorder.Handler(base))
	area := func(name string) *slog.Logger { return logger.With(oplog.AreaKey, name) }
	serverLog := area(oplog.AreaServer)

	salt, err := store.ClientHashSalt(ctx)
	if err != nil {
		return err
	}

	counter, err := visitors.New(ctx, store, visitors.Options{Location: bangkok, Logger: area(oplog.AreaSite)})
	if err != nil {
		return err
	}

	router, seventeen := buildRouter(cfg, area(oplog.AreaTracking))
	service := tracking.NewService(store, router, tracking.Settings{
		CacheTTL:                cfg.CacheTTL,
		CacheTTLDelivered:       cfg.CacheTTLDelivered,
		CacheTTLNotFound:        cfg.CacheTTLNotFound,
		DailyLookupLimit:        cfg.DailyLookupLimit,
		ClientDailyLookupLimit:  cfg.ClientDailyLookupLimit,
		MeteredMonthlyLimit:     cfg.MeteredMonthlyLimit,
		MeteredClientDailyLimit: cfg.MeteredClientDailyLimit,
		ChargeEveryLookup:       cfg.ChargeAllCarriers,
		FreeRecheck:             time.Duration(cfg.FreeRecheckDays) * 24 * time.Hour,
		RecheckKey:              []byte(cfg.RecheckHashKey),
		ProviderTimeout:         cfg.ProviderTimeout,
		QuotaLocation:           bangkok,
	}, area(oplog.AreaTracking))

	settings := sitesettings.New(store)
	m := cfg.Members
	accounts := members.New(members.Options{
		Store:    store,
		Settings: settings,
		BaseURL:  m.PublicBaseURL,
		Google: members.GoogleConfig{
			ClientID: m.GoogleClientID, ClientSecret: m.GoogleClientSecret, AuthURL: m.GoogleAuthURL, TokenURL: m.GoogleTokenURL,
			PictureOrigin: m.GooglePictureOrigin,
		},
		Stripe:        members.StripeConfig{SecretKey: m.StripeSecretKey, WebhookSecret: m.StripeWebhookSecret, BaseURL: m.StripeBaseURL},
		HTTPClient:    &http.Client{Timeout: 20 * time.Second},
		SecureCookies: m.SecureCookies(),
		Location:      bangkok,
		Logger:        area(oplog.AreaMembers),
	})
	support := chat.New(store, m.SecureCookies())

	apiOptions := httpapi.Options{
		MaxRequestBytes:    cfg.MaxRequestBytes,
		MaxItemsPerRequest: cfg.MaxItemsPerRequest,
		TrustProxyHeaders:  cfg.TrustProxyHeaders,
		ClientHashSalt:     salt,
		Presence:           counter,
	}
	if accounts.Enabled() {
		service.UseCredits(accounts)
		apiOptions.Accounts = accounts
		serverLog.Info("members enabled", "payments", accounts.StripeConfigured())
	}
	var site *web.Site
	apiOptions.Site = func(r *http.Request) any { return site.AppInfo(r) }
	apiOptions.VisitorKind = func(w http.ResponseWriter, r *http.Request) visitors.Kind { return site.VisitorKind(w, r) }
	api := httpapi.NewServer(service, ratelimit.NewPerMinute(cfg.RateLimitPerMinute, cfg.RateLimitBurst), apiOptions, area(oplog.AreaTracking))

	site, err = web.NewSite(web.Options{
		Ads:           cfg.Ads,
		FlutterWebDir: cfg.FlutterWebDir,
		ContactEmail:  os.Getenv("SITE_CONTACT_EMAIL"),
		CacheTTL:      cfg.CacheTTL,
		TTLDelivered:  cfg.CacheTTLDelivered,
		TTLNotFound:   cfg.CacheTTLNotFound,
		Presence:      counter,
		Logger:        area(oplog.AreaSite),
		AccountLogger: area(oplog.AreaMembers),
		Members:       accounts,
		Settings:      settings,
		Store:         store,
		Chat:          support,
		ClientKey:     api.ClientID,
		CheckoutURL:   m.StripeCheckoutOrigin,
		Location:      bangkok,
		CreditsOnly:   cfg.MeteredMonthlyLimit == 0 && accounts.Enabled(),
		PaidOnly:      cfg.ChargeAllCarriers && accounts.Enabled(),
		RecheckDays:   cfg.FreeRecheckDays,
		Version:       version,
		MapsEmbedKey:  cfg.MapsEmbedKey,
		BaseURL:       m.PublicBaseURL,
		SecureCookies: m.SecureCookies(),
	})
	if err != nil {
		return err
	}

	var providerQuota func(context.Context) (backoffice.ProviderQuota, error)
	if seventeen != nil {
		providerQuota = func(ctx context.Context) (backoffice.ProviderQuota, error) {
			quota, err := seventeen.Quota(ctx)
			return backoffice.ProviderQuota(quota), err
		}
	}
	office, err := backoffice.New(backoffice.Options{
		Base:             cfg.AdminPath,
		Store:            store,
		Members:          accounts,
		Settings:         settings,
		Chat:             support,
		Catalog:          site.Catalog(),
		ClientKey:        api.ClientID,
		SecureCookies:    m.SecureCookies(),
		GoogleConfigured: accounts.Enabled(),
		StripeConfigured: accounts.StripeConfigured(),
		GoogleAdsEnabled: cfg.Ads.GoogleReady(),
		AdSenseClient:    cfg.Ads.Client,
		DatabasePath:     cfg.DatabasePath,
		WebDir:           cfg.FlutterWebDir,
		BackupDir:        cfg.BackupDir,
		StartedAt:        started,
		ProviderQuota:    providerQuota,
		Location:         bangkok,
		Logger:           area(oplog.AreaOffice),
	})
	if err != nil {
		return err
	}
	front := http.NewServeMux()
	front.Handle(office.Base(), office)
	front.Handle(office.Base()+"/", office)
	front.Handle("/", site)

	go purgeLoop(ctx, store, serverLog, accounts, support)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Routes(front),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      cfg.ProviderTimeout + 30*time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errs := make(chan error, 1)
	go func() {
		serverLog.Info("listening", "addr", cfg.Addr, "flutter_web_dir", cfg.FlutterWebDir, "database", cfg.DatabasePath, "back_office", cfg.AdminPath)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
		close(errs)
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	serverLog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

func buildRouter(cfg config.Config, logger *slog.Logger) (*provider.Router, *seventeentrack.Client) {
	httpClient := &http.Client{Timeout: cfg.ProviderTimeout}
	router := provider.NewRouter()

	var seventeen *seventeentrack.Client
	if cfg.Providers.SeventeenTrackAPIKey != "" {
		seventeen = seventeentrack.New(seventeentrack.Config{
			BaseURL:    cfg.Providers.SeventeenTrackURL,
			APIKey:     cfg.Providers.SeventeenTrackAPIKey,
			HTTPClient: httpClient,
		})
	}
	var post *thailandpost.Client
	if cfg.Providers.ThailandPostAPIToken != "" {
		post = thailandpost.New(thailandpost.Config{
			BaseURL:    cfg.Providers.ThailandPostBaseURL,
			APIToken:   cfg.Providers.ThailandPostAPIToken,
			Language:   cfg.Providers.ThailandPostLanguage,
			HTTPClient: httpClient,
		})
	}

	assign := func(code carrier.Code, choice string) {
		var chosen provider.Provider
		switch {
		case choice == config.ProviderSeventeenTrack && seventeen != nil:
			chosen = seventeen
		case choice == config.ProviderThailandPost && post != nil:
			chosen = post
		}
		if chosen == nil {
			logger.Warn("tracking provider not configured", "carrier", code, "provider", choice)
			return
		}
		if cfg.ChargeAllCarriers {
			chosen = provider.Charged(chosen)
		}
		router.Assign(code, chosen)
		logger.Info("tracking provider ready", "carrier", code, "provider", chosen.Name())
	}
	for _, c := range carrier.All() {
		choice := cfg.Providers.OthersProvider
		if c.Code == carrier.ThailandPost {
			choice = cfg.Providers.ThailandPostProvider
		}
		assign(c.Code, choice)
	}
	return router, seventeen
}

func purgeLoop(ctx context.Context, store *storage.Store, logger *slog.Logger, accounts *members.Service, support *chat.Service) {
	purge := func() {
		today := time.Now().In(bangkok)
		keepClientFrom := today.AddDate(0, 0, -clientQuotaRetentionDays).Format(time.DateOnly)
		keepFrom := today.AddDate(0, 0, -quotaRetentionDays).Format(time.DateOnly)
		removed, err := store.PurgeExpired(ctx, keepClientFrom, keepFrom)
		if err != nil {
			logger.Error("purge failed", "error", err)
			return
		}
		if removed > 0 {
			logger.Info("purged expired cache entries", "count", removed)
		}
		if err := accounts.Purge(ctx); err != nil {
			logger.Error("purge member sessions failed", "error", err)
		}
		if err := support.Purge(ctx); err != nil {
			logger.Error("purge old chats failed", "error", err)
		}
		if _, err := store.PurgeSystemLog(ctx, time.Now().Add(-oplog.Retention)); err != nil {
			logger.Error("purge system log failed", "error", err)
		}
	}
	purge()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			purge()
		}
	}
}
