// Package app wires process configuration, observability, and the HTTP lifecycle.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"time"

	contractapi "gitlab.com/fueltracker/fueltracker/api"
	"gitlab.com/fueltracker/fueltracker/internal/account"
	v1 "gitlab.com/fueltracker/fueltracker/internal/api/v1"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/buildinfo"
	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/config"
	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/httpserver"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/telemetry"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
	webui "gitlab.com/fueltracker/fueltracker/internal/web"
)

const (
	keyAddress   = "address"
	keyError     = "error"
	keyVersion   = "version"
	keyCommit    = "commit"
	keyBuildDate = "build_date"
)

// Run starts the configured application and blocks until it exits.
func Run(ctx context.Context) error {
	configuration, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: configuration.LogLevel}))
	databaseContext, cancelDatabase := context.WithTimeout(ctx, 10*time.Second)
	defer cancelDatabase()
	pool, err := store.NewPool(databaseContext, configuration.DatabaseURL.String())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer pool.Close()
	applicationStore := store.New(pool)
	idempotencyService := security.NewIdempotencyService(applicationStore, clock.System{})
	server, err := newServer(configuration, logger, applicationStore, &idempotencyService)
	if err != nil {
		return err
	}
	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	defer stopCleanup()
	go cleanupIdempotency(cleanupCtx, idempotencyService, logger)

	logger.InfoContext(ctx, "application.started",
		slog.String(keyAddress, configuration.Server.Address), slog.String(keyVersion, buildinfo.Version),
		slog.String(keyCommit, buildinfo.Commit), slog.String(keyBuildDate, buildinfo.Date))
	if serverError := server.Run(ctx); serverError != nil {
		return fmt.Errorf("run HTTP server: %w", serverError)
	}
	logger.InfoContext(ctx, "application.stopped")
	return nil
}

func newServer(
	configuration config.Config, logger *slog.Logger,
	applicationStore *store.Store, idempotencyService *security.IdempotencyService,
) (*httpserver.Server, error) {
	pool := applicationStore.Pool()
	metrics := telemetry.New(pool)
	drain := &httpserver.DrainState{}
	productionClock := clock.System{}
	mailer, err := smtpMailer(configuration)
	if err != nil {
		return nil, err
	}
	repositories := applicationStore.AccountRepositories()
	accountService := account.NewService(account.Config{
		Users: repositories.Users, Sessions: repositories.Sessions, Tokens: repositories.Tokens,
		Throttle: repositories.Throttle, Audit: repositories.Audit, Lifecycle: repositories.Lifecycle,
		Verification: repositories.Verification,
		Mailer:       mailer,
		Clock:        productionClock, Password: auth.NewPasswordHasher(auth.DefaultPasswordParameters()),
		VerificationLifetime: 24 * time.Hour, ResetLifetime: time.Hour, SessionLifetime: 30 * 24 * time.Hour,
		VerificationURL: accountLink(configuration.AppBaseURL, "/verify"),
		ResetURL:        accountLink(configuration.AppBaseURL, "/reset"),
	})
	vehicleService := vehicle.NewService(applicationStore, productionClock.Now)
	patService := security.NewPATService(applicationStore, productionClock)
	rateLimiter := security.NewRateLimiter(applicationStore, productionClock,
		security.RateLimit{Limit: 100, Window: time.Minute})
	fuelEntryService := fuelentry.NewService(applicationStore, productionClock.Now)
	statisticsService := statistics.NewService(applicationStore)
	exporterService := exporter.New(applicationStore)
	importerService, err := importer.New(applicationStore, importer.Options{
		TTL: 30 * time.Minute, CSV: csvio.DefaultOptions(), Clock: productionClock,
	})
	if err != nil {
		return nil, fmt.Errorf("build CSV importer: %w", err)
	}
	csvRoutes := webui.NewCSVRoutes(webui.CSVConfig{
		Importer: importerService, Exporter: exporterService, Vehicles: applicationStore, CSRF: httpserver.CookieCSRF{},
	})
	fuelRoutes := webui.NewFuelEntryRoutes(webui.FuelEntryConfig{Service: fuelEntryService, CSRF: httpserver.CookieCSRF{}})
	statisticsRoutes := webui.NewStatisticsRoutes(webui.StatisticsConfig{
		Service: statisticsService, CSRF: httpserver.CookieCSRF{},
	})
	contract, err := contractapi.Contract()
	if err != nil {
		return nil, fmt.Errorf("load API contract: %w", err)
	}
	apiHandler, err := v1.Handler(v1.NewServer(v1.Dependencies{
		Account: &accountService, Vehicles: vehicleService, Entries: fuelEntryService,
		Statistics: statisticsService, Exporter: exporterService, PAT: &patService,
		Now: productionClock.Now,
	}), v1.Options{
		PAT: &patService, Idempotency: idempotencyService, Document: contract, RateLimiter: &rateLimiter,
		RequestTimeout: 10 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("build API handler: %w", err)
	}
	production := configuration.AppBaseURL.Scheme == "https"
	webHandler := httpserver.NewWebHandler(httpserver.WebDependencies{
		Account: accountService, Vehicles: vehicleService, Dashboard: statisticsService,
		CSV: csvRoutes, FuelEntries: fuelRoutes, Statistics: statisticsRoutes,
		PATs: applicationStore, PAT: &patService, Production: production,
	})
	routes := httpserver.RoutesWithTelemetry(apiHandler, webHandler, metrics, func(readinessContext context.Context) error {
		if err := drain.Ready(); err != nil {
			return err
		}
		return store.Ready(readinessContext, pool)
	})
	return httpserver.New(httpserver.Config{
		Address:           configuration.Server.Address,
		TrustedHost:       configuration.AppBaseURL.Host,
		TrustedOrigin:     configuration.AppBaseURL.Scheme + "://" + configuration.AppBaseURL.Host,
		MaxBodyBytes:      1 << 20,
		Production:        production,
		ReadHeaderTimeout: configuration.Server.ReadHeaderTimeout,
		ReadTimeout:       configuration.Server.ReadTimeout,
		WriteTimeout:      configuration.Server.WriteTimeout,
		IdleTimeout:       configuration.Server.IdleTimeout,
		ShutdownTimeout:   configuration.Server.ShutdownTimeout,
	}, httpserver.Dependencies{
		Clock:   productionClock,
		IDs:     httpserver.RandomIDs{},
		Logger:  logger,
		Metrics: metrics,
		Drain:   drain,
	}, routes), nil
}

func accountLink(base url.URL, path string) func(string) string {
	return func(secret string) string {
		link := base
		link.Path = path
		query := link.Query()
		query.Set("token", secret)
		link.RawQuery = query.Encode()
		return link.String()
	}
}

func smtpMailer(configuration config.Config) (mail.SMTP, error) {
	smtpPort := 25
	if configuredPort := configuration.SMTPURL.Port(); configuredPort != "" {
		port, err := strconv.Atoi(configuredPort)
		if err != nil || port < 1 || port > 65535 {
			return mail.SMTP{}, errors.New("invalid SMTP port")
		}
		smtpPort = port
	}
	smtpPassword, _ := configuration.SMTPURL.User.Password()
	return mail.NewSMTP(mail.SMTPConfig{
		Host: configuration.SMTPURL.Hostname(), Port: smtpPort, From: configuration.SMTPFrom,
		Username: configuration.SMTPURL.User.Username(), Password: smtpPassword,
	}), nil
}

func cleanupIdempotency(ctx context.Context, service security.IdempotencyService, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := service.Cleanup(ctx); err != nil && ctx.Err() == nil {
			logger.ErrorContext(ctx, "idempotency.cleanup", slog.Any(keyError, err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
