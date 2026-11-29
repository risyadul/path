package main

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/risyadul/path/server/internal/s3"
)

const (
	retentionInterval  = time.Hour
	retentionFirstRun  = 2 * time.Minute
	retentionRunBudget = 30 * time.Minute
	replayPrefix       = "replay/"
	// One day of one project holds far fewer than 1,000 pages of chunks.
	maxDeletePasses = 1000
)

// objectSweeper is the part of *s3.Client the retention job uses.
type objectSweeper interface {
	List(ctx context.Context, prefix, delimiter, continuation string, maxKeys int) (s3.ListPage, error)
	DeleteObjects(ctx context.Context, keys []string) error
}

// replayRetention deletes replay objects past each project's retention.
// Objects live under replay/{project}/{yyyy}/{mm}/{dd}/, keyed by the day
// the chunk started, so whole days are removed once the day is older than
// the retention. Index rows expire by TTL, and the API hides rows past the
// current retention until then.
type replayRetention struct {
	logger   *slog.Logger
	projects func(context.Context) (map[string]int, error)
	objects  objectSweeper
	now      func() time.Time
}

// run sweeps once soon after start and then every retentionInterval.
func (j *replayRetention) run(ctx context.Context) {
	timer := time.NewTimer(retentionFirstRun)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		sweepCtx, cancel := context.WithTimeout(ctx, retentionRunBudget)
		deleted, err := j.sweep(sweepCtx)
		cancel()
		if err != nil {
			j.logger.Warn("replay retention sweep failed", "deleted", deleted, "error", err)
		} else if deleted > 0 {
			j.logger.Info("replay retention sweep", "deleted", deleted)
		}
		timer.Reset(retentionInterval)
	}
}

// sweep deletes expired objects of every known project and returns how
// many keys it removed. Prefixes of unknown projects are left alone.
func (j *replayRetention) sweep(ctx context.Context) (int, error) {
	retentions, err := j.projects(ctx)
	if err != nil {
		return 0, err
	}
	today := j.now().UTC().Truncate(24 * time.Hour)
	deleted := 0
	for projectID, days := range retentions {
		// A chunk that started on the cutoff day may still be within
		// retention, so only days strictly before it are removed.
		cutoff := today.AddDate(0, 0, -days)
		n, err := j.sweepProject(ctx, projectID, cutoff)
		deleted += n
		if err != nil {
			return deleted, fmt.Errorf("project %s: %w", projectID, err)
		}
	}
	return deleted, nil
}

func (j *replayRetention) sweepProject(ctx context.Context, projectID string, cutoff time.Time) (int, error) {
	root := replayPrefix + projectID + "/"
	deleted := 0
	years, err := j.prefixes(ctx, root)
	if err != nil {
		return 0, err
	}
	for _, year := range years {
		months, err := j.prefixes(ctx, year)
		if err != nil {
			return deleted, err
		}
		for _, month := range months {
			days, err := j.prefixes(ctx, month)
			if err != nil {
				return deleted, err
			}
			for _, day := range days {
				date, ok := prefixDate(strings.TrimPrefix(day, root))
				if !ok || !date.Before(cutoff) {
					continue
				}
				n, err := j.deletePrefix(ctx, day)
				deleted += n
				if err != nil {
					return deleted, err
				}
			}
		}
	}
	return deleted, nil
}

// prefixDate parses "yyyy/mm/dd/".
func prefixDate(value string) (time.Time, bool) {
	date, err := time.Parse("2006/01/02/", value)
	return date, err == nil
}

func (j *replayRetention) prefixes(ctx context.Context, prefix string) ([]string, error) {
	var found []string
	continuation := ""
	for {
		page, err := j.objects.List(ctx, prefix, "/", continuation, 1000)
		if err != nil {
			return nil, err
		}
		found = append(found, page.CommonPrefixes...)
		if !page.IsTruncated || page.NextContinuation == "" {
			return found, nil
		}
		continuation = page.NextContinuation
	}
}

func (j *replayRetention) deletePrefix(ctx context.Context, prefix string) (int, error) {
	deleted := 0
	for range maxDeletePasses {
		// Listing again from the start after each delete avoids holding a
		// continuation token across deletions.
		page, err := j.objects.List(ctx, prefix, "", "", 1000)
		if err != nil {
			return deleted, err
		}
		if len(page.Keys) == 0 {
			return deleted, nil
		}
		if err := j.objects.DeleteObjects(ctx, page.Keys); err != nil {
			return deleted, err
		}
		deleted += len(page.Keys)
	}
	return deleted, fmt.Errorf("objects under %s remain after %d delete passes", prefix, maxDeletePasses)
}
