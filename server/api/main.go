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

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/password"
	"github.com/risyadul/path/server/internal/s3"
)

const (
	// Two concurrent argon2id checks at 19 MiB each fit the 256 MiB container.
	passwordConcurrency = 2
	// Open connections to object storage for chunk reads and retention.
	objectStoreConns = 16
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "api")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, logger); err != nil {
		logger.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}

	client := clickhouse.NewClient(cfg.clickHouseURL, cfg.clickHouseUser, cfg.clickHousePassword)
	defer client.Close()

	db := stdlib.OpenDB(*cfg.postgres)
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	defer db.Close()

	passwords, err := newPasswordChecker(passwordConcurrency, password.DefaultParams)
	if err != nil {
		return err
	}
	store := postgresStore{db: db}
	objects := s3.New(cfg.s3, objectStoreConns)
	defer objects.Close()
	retention := &replayRetention{logger: logger, projects: store.ReplayRetentions, objects: objects, orphans: store, now: time.Now}
	go retention.run(ctx)
	if cfg.insecureCookies {
		logger.Warn("session cookies are sent without the Secure attribute; use only for localhost development")
	}
	handler := newHandler(&api{
		logger:        logger,
		auth:          store,
		projects:      store,
		events:        clickHouseEvents{client: client},
		analytics:     clickHouseAnalytics{client: client},
		reports:       store,
		definedEvents: store,
		settings:      store,
		replays:       clickHouseReplays{client: client},
		heatmaps:      clickHouseHeatmaps{client: client},
		objects:       objects,
		parity:        clickHouseParity{client: client},
		passwords:     passwords,
		limiter:       newLoginLimiter(time.Now),
		cookie:        cookieConfig{insecure: cfg.insecureCookies},
		trustedProxy:  cfg.trustedProxy,
		now:           time.Now,
		clickHouse:    client.Ping,
		postgres:      db.PingContext,
	})

	server := &http.Server{
		Addr:              cfg.address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		MaxHeaderBytes:    16 << 10,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting HTTP server", "address", server.Addr)
		errCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down HTTP server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return errors.Join(fmt.Errorf("graceful shutdown: %w", err), server.Close())
		}
		if err := <-errCh; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	}
}
