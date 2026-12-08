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

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/config"
	"github.com/naskung/api-trackbatch/internal/httpapi"
	"github.com/naskung/api-trackbatch/internal/provider"
	"github.com/naskung/api-trackbatch/internal/provider/seventeentrack"
	"github.com/naskung/api-trackbatch/internal/provider/thailandpost"
	"github.com/naskung/api-trackbatch/internal/ratelimit"
	"github.com/naskung/api-trackbatch/internal/storage"
	"github.com/naskung/api-trackbatch/internal/tracking"
	"github.com/naskung/api-trackbatch/internal/visitors"
	"github.com/naskung/api-trackbatch/internal/web"
)

var bangkok = time.FixedZone("Asia/Bangkok", 7*3600)

const (
	clientQuotaRetentionDays = 7
	quotaRetentionDays       = 40
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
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

	salt, err := store.ClientHashSalt(ctx)
	if err != nil {
		return err
	}

	counter, err := visitors.New(ctx, store, visitors.Options{Location: bangkok, Logger: logger})
	if err != nil {
		return err
	}

	router := buildRouter(cfg, logger)
	service := tracking.NewService(store, router, tracking.Settings{
		CacheTTL:                cfg.CacheTTL,
		CacheTTLDelivered:       cfg.CacheTTLDelivered,
		CacheTTLNotFound:        cfg.CacheTTLNotFound,
		DailyLookupLimit:        cfg.DailyLookupLimit,
		ClientDailyLookupLimit:  cfg.ClientDailyLookupLimit,
		MeteredMonthlyLimit:     cfg.MeteredMonthlyLimit,
		MeteredClientDailyLimit: cfg.MeteredClientDailyLimit,
		ProviderTimeout:         cfg.ProviderTimeout,
		QuotaLocation:           bangkok,
	}, logger)

	site, err := web.NewSite(web.Options{
		Ads:           cfg.Ads,
		FlutterWebDir: cfg.FlutterWebDir,
		ContactEmail:  os.Getenv("SITE_CONTACT_EMAIL"),
		CacheTTL:      cfg.CacheTTL,
		TTLDelivered:  cfg.CacheTTLDelivered,
		TTLNotFound:   cfg.CacheTTLNotFound,
		Presence:      counter,
		Logger:        logger,
	})
	if err != nil {
		return err
	}

	api := httpapi.NewServer(service, ratelimit.NewPerMinute(cfg.RateLimitPerMinute, cfg.RateLimitBurst), httpapi.Options{
		MaxRequestBytes:    cfg.MaxRequestBytes,
		MaxItemsPerRequest: cfg.MaxItemsPerRequest,
		TrustProxyHeaders:  cfg.TrustProxyHeaders,
		ClientHashSalt:     salt,
		Presence:           counter,
	}, logger)

	go purgeLoop(ctx, store, logger)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Routes(site),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      cfg.ProviderTimeout + 30*time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errs := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.Addr, "flutter_web_dir", cfg.FlutterWebDir, "database", cfg.DatabasePath)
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
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

func buildRouter(cfg config.Config, logger *slog.Logger) *provider.Router {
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
	return router
}

func purgeLoop(ctx context.Context, store *storage.Store, logger *slog.Logger) {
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
