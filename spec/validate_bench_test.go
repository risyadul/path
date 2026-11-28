package spec

import (
	"bytes"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const benchmarkEventCount = 2000

func benchmarkBatch2000(b *testing.B) []byte {
	b.Helper()
	fixture := readFile(b, "fixtures/valid/batch-request--mixed-events.json")
	var batch map[string]json.RawMessage
	if err := json.Unmarshal(fixture, &batch); err != nil {
		b.Fatal(err)
	}

	var mix []json.RawMessage
	for _, sample := range []struct {
		kind  string
		count int
		nodes int
	}{
		{kind: "autocapture", count: 8, nodes: 10},
		{kind: "autocapture", count: 2, nodes: 30},
		{kind: "track", count: 6},
		{kind: "screen", count: 3},
		{kind: "network-error", count: 1},
	} {
		path := "fixtures/valid/event--" + sample.kind + ".json"
		event := decodeFixture(b, readFile(b, path)).(map[string]any)
		if sample.nodes != 0 {
			element := event["element"].(map[string]any)
			nodes := element["nodes"].([]any)
			for len(nodes) < sample.nodes {
				nodes = append(nodes, nodes[1])
			}
			element["nodes"] = nodes
		}
		for i := range sample.count {
			// Include one event per mix whose name needs Unicode truncation.
			if sample.kind == "track" && i == sample.count-1 {
				event["event"] = strings.Repeat("界", 260)
			}
			raw, err := json.Marshal(event)
			if err != nil {
				b.Fatal(err)
			}
			mix = append(mix, raw)
		}
	}

	events := make([]json.RawMessage, benchmarkEventCount)
	for i := range events {
		events[i] = mix[i%len(mix)]
	}
	rawEvents, err := json.Marshal(events)
	if err != nil {
		b.Fatal(err)
	}
	batch["events"] = rawEvents
	raw, err := json.Marshal(batch)
	if err != nil {
		b.Fatal(err)
	}
	return raw
}

func BenchmarkValidateBatch2000(b *testing.B) {
	raw := benchmarkBatch2000(b)
	for _, path := range []struct {
		name     string
		validate func(any) error
	}{
		{"MarshalAndValidate", func(event any) error {
			doc, err := json.Marshal(event)
			if err != nil {
				return err
			}
			return ValidateEvent(doc)
		}},
		{"ValidateValue", func(event any) error {
			return ValidateValue(KindEvent, event)
		}},
	} {
		b.Run(path.name, func(b *testing.B) {
			validateBatch := func() error {
				// The decoder preserves numeric tokens with UseNumber.
				value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
				if err != nil {
					return err
				}
				if err := ValidateValue(KindBatchRequest, value); err != nil {
					return err
				}
				for _, entry := range value.(map[string]any)["events"].([]any) {
					event := entry.(map[string]any)
					truncateBenchmarkEventName(event)
					if err := path.validate(event); err != nil {
						return err
					}
				}
				return nil
			}

			if err := validateBatch(); err != nil {
				b.Fatal(err)
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			for b.Loop() {
				if err := validateBatch(); err != nil {
					b.Fatal(err)
				}
			}
			runtime.ReadMemStats(&after)
			events := float64(b.N * benchmarkEventCount)
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/events, "ns/event")
			b.ReportMetric(float64(after.TotalAlloc-before.TotalAlloc)/events, "B/event")
			b.ReportMetric(float64(after.Mallocs-before.Mallocs)/events, "allocs/event")
		})
	}
}

func truncateBenchmarkEventName(event map[string]any) {
	const limit = 255
	name := event["event"].(string)
	if len(name) <= limit {
		return
	}
	codePoints := 0
	for offset := range name {
		if codePoints == limit {
			event["event"] = name[:offset]
			return
		}
		codePoints++
	}
}
