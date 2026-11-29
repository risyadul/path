package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ReplayOrphans tracks replay prefixes of deleted projects in
// replay_orphan_projects, in one transaction.
func (s postgresStore) ReplayOrphans(ctx context.Context, ids []string, now time.Time) (map[string]time.Time, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("track replay orphans: %w", err)
	}
	defer tx.Rollback()
	array := "{" + strings.Join(ids, ",") + "}"
	if _, err := tx.ExecContext(ctx, "DELETE FROM replay_orphan_projects WHERE NOT (project_id = ANY($1::uuid[]))", array); err != nil {
		return nil, fmt.Errorf("forget returned replay orphans: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO replay_orphan_projects (project_id, first_seen_at)
		SELECT unnest($1::uuid[]), $2 ON CONFLICT (project_id) DO NOTHING`, array, now); err != nil {
		return nil, fmt.Errorf("record replay orphans: %w", err)
	}
	rows, err := tx.QueryContext(ctx, "SELECT project_id::text, first_seen_at FROM replay_orphan_projects")
	if err != nil {
		return nil, fmt.Errorf("list replay orphans: %w", err)
	}
	seen := map[string]time.Time{}
	for rows.Next() {
		var id string
		var first time.Time
		if err := rows.Scan(&id, &first); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan replay orphan: %w", err)
		}
		seen[id] = first
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("list replay orphans: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("track replay orphans: %w", err)
	}
	return seen, nil
}

// ForgetReplayOrphan stops tracking a project whose objects are gone.
func (s postgresStore) ForgetReplayOrphan(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM replay_orphan_projects WHERE project_id = $1", id); err != nil {
		return fmt.Errorf("forget replay orphan: %w", err)
	}
	return nil
}
