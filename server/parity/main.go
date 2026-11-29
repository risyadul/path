// Command parity compares daily event counts from Mixpanel with Path's own
// counts for the same event names and writes them to path.parity_daily, where
// the API evaluates the M5 cutover gate (docs/cutover.md).
//
// By default it runs once at start and then daily at PATH_PARITY_RUN_AT in the
// Mixpanel project's timezone. With -once it runs once and exits, for cron or
// manual runs.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	// Embed the IANA database: the Alpine image has no /usr/share/zoneinfo.
	_ "time/tzdata"

	"github.com/risyadul/path/server/internal/clickhouse"
)

// A run uses at most a few dozen Mixpanel queries in the default mode, but
// segmentation mode can wait hours on the hourly query budget.
const (
	runTimeout = 6 * time.Hour
	retryAfter = time.Hour
)

func main() {
	once := flag.Bool("once", false, "run one comparison and exit")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "parity")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := start(ctx, logger, *once); err != nil {
		logger.Error("parity stopped", "error", err)
		os.Exit(1)
	}
}

func start(ctx context.Context, logger *slog.Logger, once bool) error {
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	client := clickhouse.NewClient(cfg.clickHouseURL, cfg.clickHouseUser, cfg.clickHousePassword)
	defer client.Close()
	j := &job{
		cfg:    cfg,
		source: newMixpanelClient(cfg, logger),
		store:  clickHouseStore{reader: client, inserter: client},
		logger: logger,
	}
	logger.Info("parity configured", "config", cfg.String())
	if once {
		return j.runLogged(ctx, time.Now())
	}
	return j.loop(ctx, time.Now, sleepContext)
}

// loop runs now and then at the next scheduled time; a failed run is retried
// after an hour unless the schedule comes first.
func (j *job) loop(ctx context.Context, now func() time.Time, sleep func(context.Context, time.Duration) error) error {
	for {
		started := now()
		next := nextRun(started, j.cfg.location, j.cfg.runAtHour, j.cfg.runAtMinute)
		if err := j.runLogged(ctx, started); err != nil && ctx.Err() == nil {
			next = minTime(next, started.Add(retryAfter))
		}
		if err := sleep(ctx, next.Sub(now())); err != nil {
			return nil // shutting down
		}
	}
}

func (j *job) runLogged(ctx context.Context, now time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	result, err := j.run(ctx, now)
	if err != nil {
		j.logger.Error("parity run failed", "project_id", j.cfg.projectID, "error", err)
		return fmt.Errorf("parity run: %w", err)
	}
	j.logger.Info("parity run finished", "project_id", j.cfg.projectID, "result", result.String())
	return nil
}

// nextRun is the first hh:mm in loc strictly after now.
func nextRun(now time.Time, loc *time.Location, hour, minute int) time.Time {
	local := now.In(loc)
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	for !next.After(now) {
		next = time.Date(next.Year(), next.Month(), next.Day()+1, hour, minute, 0, 0, loc)
	}
	return next
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
