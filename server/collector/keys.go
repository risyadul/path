package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	keyRefreshInterval = 30 * time.Second
	keyRetryInterval   = 2 * time.Second
	keyLoadTimeout     = 5 * time.Second
	// Bounds the snapshot so a runaway table cannot exhaust collector memory.
	maxWriteKeys = 100_000
	// A snapshot older than this no longer authorizes requests, so a key
	// revoked during a long Postgres outage does not stay valid indefinitely.
	maxKeySnapshotAge = 10 * time.Minute
)

type keySnapshot struct {
	projects map[keyDigest]string
	loadedAt time.Time
}

type keyDigest = [sha256.Size]byte

// writeKeyCache maps SHA-256 digests of write keys to project IDs. Lookups
// hash the presented token, so map access never compares secret bytes.
type writeKeyCache struct {
	snapshot atomic.Pointer[keySnapshot]
	now      func() time.Time
}

func newWriteKeyCache() *writeKeyCache {
	return &writeKeyCache{now: time.Now}
}

// staticWriteKeys returns a loaded cache, for tests and local tools.
func staticWriteKeys(keys map[string]string) *writeKeyCache {
	cache := newWriteKeyCache()
	projects := make(map[keyDigest]string, len(keys))
	for key, project := range keys {
		projects[sha256.Sum256([]byte(key))] = project
	}
	cache.store(projects)
	return cache
}

func (c *writeKeyCache) store(projects map[keyDigest]string) {
	c.snapshot.Store(&keySnapshot{projects: projects, loadedAt: c.now()})
}

// current returns the snapshot while it is fresh enough to authorize requests.
func (c *writeKeyCache) current() *keySnapshot {
	snapshot := c.snapshot.Load()
	if snapshot == nil || c.now().Sub(snapshot.loadedAt) > maxKeySnapshotAge {
		return nil
	}
	return snapshot
}

func (c *writeKeyCache) loaded() bool {
	return c.current() != nil
}

// project returns the project for a token. loaded is false until the first
// successful refresh and after refreshes have failed for maxKeySnapshotAge,
// so callers fail closed with 503 instead of rejecting or trusting every key.
func (c *writeKeyCache) project(token string) (projectID string, ok, loaded bool) {
	snapshot := c.current()
	if snapshot == nil {
		return "", false, false
	}
	projectID, ok = snapshot.projects[sha256.Sum256([]byte(token))]
	return projectID, ok, true
}

type keyLoader func(context.Context) (map[keyDigest]string, error)

// refresh loads keys until ctx ends. It retries quickly until the first load
// succeeds and then every keyRefreshInterval, keeping the last good snapshot
// when a refresh fails.
func (c *writeKeyCache) refresh(ctx context.Context, logger *slog.Logger, load keyLoader) {
	for {
		wait := c.refreshOnce(ctx, logger, load)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// refreshOnce loads one snapshot and returns the delay before the next load.
func (c *writeKeyCache) refreshOnce(ctx context.Context, logger *slog.Logger, load keyLoader) time.Duration {
	loadCtx, cancel := context.WithTimeout(ctx, keyLoadTimeout)
	defer cancel()
	projects, err := load(loadCtx)
	switch {
	case err == nil:
		c.store(projects)
		return keyRefreshInterval
	case c.loaded():
		logger.Warn("write key refresh failed; keeping the last snapshot", "error", err)
		// Retry before the snapshot goes stale, not a full interval later.
		untilStale := maxKeySnapshotAge - c.now().Sub(c.snapshot.Load().loadedAt)
		return min(keyRefreshInterval, max(untilStale, keyRetryInterval))
	case c.snapshot.Load() != nil:
		logger.Error("write keys are stale; batch and config requests get 503", "max_age", maxKeySnapshotAge, "error", err)
		return keyRetryInterval
	default:
		logger.Warn("write keys are not loaded yet", "error", err)
		return keyRetryInterval
	}
}

// postgresKeyLoader reads active keys with the least-privilege collector role.
func postgresKeyLoader(cfg *pgx.ConnConfig) keyLoader {
	return func(ctx context.Context) (map[keyDigest]string, error) {
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			return nil, fmt.Errorf("connect to Postgres: %w", err)
		}
		defer conn.Close(context.Background())
		rows, err := conn.Query(ctx, "SELECT key_hash, project_id::text FROM write_keys WHERE revoked_at IS NULL LIMIT $1", maxWriteKeys+1)
		if err != nil {
			return nil, fmt.Errorf("query write keys: %w", err)
		}
		defer rows.Close()
		return scanWriteKeys(rows)
	}
}

func scanWriteKeys(rows pgx.Rows) (map[keyDigest]string, error) {
	projects := make(map[keyDigest]string)
	for rows.Next() {
		var hash []byte
		var projectID string
		if err := rows.Scan(&hash, &projectID); err != nil {
			return nil, fmt.Errorf("scan write key: %w", err)
		}
		if len(hash) != sha256.Size {
			return nil, fmt.Errorf("write key hash has %d bytes, want %d", len(hash), sha256.Size)
		}
		if len(projects) == maxWriteKeys {
			return nil, fmt.Errorf("more than %d active write keys", maxWriteKeys)
		}
		projects[keyDigest(hash)] = strings.ToLower(projectID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read write keys: %w", err)
	}
	return projects, nil
}
