package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/s3"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "collector")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, logger); err != nil {
		logger.Error("collector stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}

	if err := validateBatchMemory(cfg.batchBudget, debug.SetMemoryLimit(-1)); err != nil {
		return err
	}

	client := clickhouse.NewClient(cfg.clickHouseURL, cfg.clickHouseUser, cfg.clickHousePassword,
		clickhouse.WithMaxConns(cfg.maxInserts+clickHouseConnHeadroom))
	defer client.Close()

	// Requests fail closed with 503 until the first key snapshot loads.
	keys := newWriteKeyCache()
	go keys.refresh(ctx, logger, postgresKeyLoader(cfg.postgres))
	settings := newSettingsCache()
	go settings.refresh(ctx, logger, postgresSettingsLoader(cfg.postgres))

	objects := s3.New(cfg.s3, defaultMaxReplayPuts)
	defer objects.Close()
	store := clickHouseStore{client: client, reader: client}

	server := &http.Server{
		Addr: cfg.address,
		Handler: newHandler(handlerDeps{
			logger:       logger,
			clickHouse:   client.Ping,
			keys:         keys,
			store:        store,
			settings:     settings,
			objects:      objects,
			replayIndex:  store,
			batchBudget:  cfg.batchBudget,
			trustedProxy: cfg.trustedProxy,
			perIPLimit:   cfg.perIPLimit,
			maxInserts:   cfg.maxInserts,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      responseTimeout,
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
