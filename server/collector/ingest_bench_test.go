package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// numericPropertyBatch is an invalid batch near the 2.5 MB limit whose events
// each carry the maximum number of properties, all numbers.
func numericPropertyBatch(tb testing.TB) []json.RawMessage {
	tb.Helper()
	var properties strings.Builder
	for index := range maxEventProperties {
		if index > 0 {
			properties.WriteByte(',')
		}
		fmt.Fprintf(&properties, `"p%d":%d`, index, index)
	}
	fixture := event(eventID)
	invalid := strings.Replace(fixture, `"properties":{"plan":"pro"}`, `"properties":{`+properties.String()+`}`, 1)
	count := maxBatchBytes / len(invalid)
	events := make([]json.RawMessage, count)
	for index := range events {
		events[index] = json.RawMessage(invalid)
	}
	return events
}

func BenchmarkProcessNumericPropertyBatch(b *testing.B) {
	events := numericPropertyBatch(b)
	b.ReportAllocs()
	for b.Loop() {
		raws := make([]json.RawMessage, len(events))
		copy(raws, events)
		results, _, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, raws)
		if results[0].Status != "drop" {
			b.Fatal("numeric properties were accepted")
		}
	}
}
