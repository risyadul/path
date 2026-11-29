package main

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/s3"
	"github.com/risyadul/path/server/internal/s3/s3test"
)

var (
	goldenRange  = dateRange{from: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), end: time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)}
	goldenCutoff = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
)

func TestReplaySQLGolden(t *testing.T) {
	sql, params := buildReplaysSQL(testProjectID, replaysQuery{rng: goldenRange, limit: 50, cutoff: goldenCutoff})
	checkGolden(t, "replays", sql, params)
	sql, params = buildReplaysSQL(testProjectID, replaysQuery{rng: goldenRange, limit: 20, cutoff: goldenCutoff,
		personID: testPersonID, screen: hostile, cursor: &keysetCursor{millis: 1764374400000, id: testSessionID}})
	checkGolden(t, "replays_filtered", sql, params)
	sql, params = buildReplaySessionSQL(testProjectID, testSessionID, goldenCutoff)
	checkGolden(t, "replay_session", sql, params)
	sql, params = buildReplayChunksSQL(testProjectID, testSessionID, goldenCutoff)
	checkGolden(t, "replay_chunks", sql, params)
	sql, params = buildSessionEventsSQL(testProjectID, testSessionID, goldenCutoff, goldenCutoff.Add(time.Hour))
	checkGolden(t, "replay_events", sql, params)
	sql, params = buildChunkKeySQL(testProjectID, testSessionID, 7, goldenCutoff)
	checkGolden(t, "replay_chunk_key", sql, params)
}

func TestHeatmapSQLGolden(t *testing.T) {
	q := heatmapQuery{rng: goldenRange, screen: hostile, kind: heatmapAll, cutoff: goldenCutoff}
	sql, params := buildHeatmapScreensSQL(testProjectID, goldenRange)
	checkGolden(t, "heatmap_screens", sql, params)
	sql, params = buildHeatmapSummarySQL(testProjectID, q)
	checkGolden(t, "heatmap_summary", sql, params)
	sql, params = buildHeatmapElementsSQL(testProjectID, q)
	checkGolden(t, "heatmap_elements", sql, params)
	sql, params = buildHeatmapPointsSQL(testProjectID, q)
	checkGolden(t, "heatmap_points", sql, params)
	q.kind = heatmapRage
	sql, params = buildHeatmapPointsSQL(testProjectID, q)
	checkGolden(t, "heatmap_points_rage", sql, params)
	sql, params = buildHeatmapFrameSQL(testProjectID, q)
	checkGolden(t, "heatmap_frame", sql, params)
}

// Request values travel only as bound parameters.
func TestReplayAndHeatmapSQLBindValues(t *testing.T) {
	q := heatmapQuery{rng: goldenRange, screen: hostile, kind: heatmapDead, cutoff: goldenCutoff}
	builders := []func() (string, map[string]string){
		func() (string, map[string]string) {
			return buildReplaysSQL(testProjectID, replaysQuery{rng: goldenRange, limit: 1, screen: hostile, cutoff: goldenCutoff})
		},
		func() (string, map[string]string) { return buildHeatmapSummarySQL(testProjectID, q) },
		func() (string, map[string]string) { return buildHeatmapElementsSQL(testProjectID, q) },
		func() (string, map[string]string) { return buildHeatmapPointsSQL(testProjectID, q) },
		func() (string, map[string]string) { return buildHeatmapFrameSQL(testProjectID, q) },
	}
	for i, build := range builders {
		sql, params := build()
		if strings.Contains(sql, hostile) || strings.Contains(sql, testProjectID) {
			t.Errorf("builder %d interpolated a value:\n%s", i, sql)
		}
		found := false
		for _, value := range params {
			found = found || value == hostile
		}
		if !found {
			t.Errorf("builder %d does not bind the screen", i)
		}
	}
}

func TestReplayRetentionSweep(t *testing.T) {
	store := s3test.New(t)
	keep, drop := []string{}, []string{}
	add := func(project, day string, expired bool) {
		key := "replay/" + project + "/" + day + "/" + testSessionID + "/00000000.pb.gz"
		store.PutObject(key, s3test.Object{Body: []byte("x")})
		if expired {
			drop = append(drop, key)
		} else {
			keep = append(keep, key)
		}
	}
	// Now is 2026-11-29 12:00; testProjectID keeps 30 days, otherProject 1.
	add(testProjectID, "2026/10/29", true)
	add(testProjectID, "2025/12/31", true)
	add(testProjectID, "2026/10/30", false)
	add(testProjectID, "2026/11/29", false)
	add(otherProject, "2026/11/27", true)
	add(otherProject, "2026/11/28", false)
	// Objects of a project Postgres no longer knows are left alone.
	add(viewerProject, "2020/01/01", false)
	store.PutObject("replay/"+testProjectID+"/notes.txt", s3test.Object{Body: []byte("x")})
	keep = append(keep, "replay/"+testProjectID+"/notes.txt")

	job := &replayRetention{
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		projects: func(context.Context) (map[string]int, error) {
			return map[string]int{testProjectID: 30, otherProject: 1}, nil
		},
		objects: s3.New(store.Config(), 2),
		now:     func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
	}
	deleted, err := job.sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if deleted != len(drop) {
		t.Fatalf("deleted %d keys, want %d", deleted, len(drop))
	}
	slices.Sort(keep)
	if got := store.Keys(); !slices.Equal(got, keep) {
		t.Fatalf("kept %v\nwant %v", got, keep)
	}
}
