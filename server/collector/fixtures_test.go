package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixtureDir = "../../spec/fixtures/"

// receivedNear processes an event as if it arrived when it was captured, so
// fixture dates never trip the stale or future checks.
func receivedNear(t *testing.T, raw []byte) batchContext {
	t.Helper()
	var fields struct {
		Timestamp string `json:"timestamp"`
	}
	json.Unmarshal(raw, &fields)
	received, err := time.Parse(time.RFC3339Nano, fields.Timestamp)
	if err != nil {
		received = testNow
	}
	return batchContext{projectID: testProject, receivedAt: received}
}

func TestSpecFixturesThroughIngest(t *testing.T) {
	for _, group := range []struct {
		dir          string
		wantStripped bool
	}{{"valid", false}, {"forward-compatible", true}} {
		paths, err := filepath.Glob(fixtureDir + group.dir + "/event--*.json")
		if err != nil || len(paths) == 0 {
			t.Fatalf("no %s event fixtures: %v", group.dir, err)
		}
		for _, path := range paths {
			t.Run(group.dir+"/"+filepath.Base(path), func(t *testing.T) {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				results, rows, stripped := processEvents(receivedNear(t, raw), []json.RawMessage{raw})
				if results[0].Status != "accepted" || len(rows.events) != 1 {
					t.Fatalf("got %+v", results[0])
				}
				if (stripped > 0) != group.wantStripped {
					t.Fatalf("stripped %d unknown fields", stripped)
				}
			})
		}
	}
}

func TestSpecPerEventDropFixtures(t *testing.T) {
	var expectations map[string]struct {
		Index int `json:"index"`
	}
	raw, err := os.ReadFile(fixtureDir + "per-event-drop/expectations.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &expectations); err != nil {
		t.Fatal(err)
	}
	for name, expectation := range expectations {
		t.Run(name, func(t *testing.T) {
			body, err := os.ReadFile(fixtureDir + "per-event-drop/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			batch, err := parseEnvelope(body)
			if err != nil {
				t.Fatalf("envelope rejected: %v", err)
			}
			ctx := receivedNear(t, batch.events[0])
			ctx.skew = clockSkew(ctx.receivedAt, batch.sentAt)
			results, _, _ := processEvents(ctx, batch.events)
			for index, result := range results {
				wantDrop := index == expectation.Index
				if (result.Status == "drop") != wantDrop {
					t.Fatalf("result %d = %+v", index, result)
				}
				if wantDrop && !strings.HasPrefix(result.Reason, "invalid_event") {
					t.Fatalf("drop reason %q", result.Reason)
				}
			}
		})
	}
}
