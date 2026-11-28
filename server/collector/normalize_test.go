package main

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestKnownFieldsMatchSchema keeps the strip lists in sync with the live schemas.
func TestKnownFieldsMatchSchema(t *testing.T) {
	event := readSchema(t, "event.json")
	element := readSchema(t, "element.json")
	context := child(t, event, "properties", "context")
	checks := []struct {
		name   string
		schema map[string]any
		known  map[string]int
	}{
		{"event", event, eventFields},
		{"screen", child(t, event, "properties", "screen"), screenFields},
		{"context", context, contextFields},
		{"network", child(t, event, "properties", "network"), networkFields},
		{"element", element, elementFields},
		{"bounds", child(t, element, "properties", "bounds"), boundsFields},
		{"node", child(t, element, "$defs", "node"), nodeFields},
	}
	for name, fields := range contextObjectFields {
		checks = append(checks, struct {
			name   string
			schema map[string]any
			known  map[string]int
		}{"context." + name, child(t, context, "properties", name), fields})
	}
	for _, check := range checks {
		want := slices.Sorted(maps.Keys(schemaFields(t, check.schema)))
		got := slices.Sorted(maps.Keys(check.known))
		if !slices.Equal(got, want) {
			t.Errorf("%s fields %v, schema has %v", check.name, got, want)
		}
	}
}

// schemaFields lists declared properties, including those that only appear in
// allOf conditions (element is declared under the autocapture branch).
func schemaFields(t *testing.T, schema map[string]any) map[string]any {
	t.Helper()
	fields := maps.Clone(child(t, schema, "properties"))
	conditions, _ := schema["allOf"].([]any)
	for _, condition := range conditions {
		then, _ := condition.(map[string]any)["then"].(map[string]any)
		properties, _ := then["properties"].(map[string]any)
		maps.Copy(fields, properties)
	}
	return fields
}

func readSchema(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../spec/schema/v1/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

func child(t *testing.T, parent map[string]any, path ...string) map[string]any {
	t.Helper()
	for _, key := range path {
		next, ok := parent[key].(map[string]any)
		if !ok {
			t.Fatalf("schema has no object at %v", path)
		}
		parent = next
	}
	return parent
}

func TestTruncateCountsCodePoints(t *testing.T) {
	if got := truncateChars(strings.Repeat("é", 300), 255); len([]rune(got)) != 255 {
		t.Fatalf("kept %d code points", len([]rune(got)))
	}
	if got := truncateChars("short", 255); got != "short" {
		t.Fatalf("changed a short string to %q", got)
	}
}

func TestNormalizeTruncatesAndStrips(t *testing.T) {
	long := strings.Repeat("a", 300)
	collision := strings.Repeat("a", 255)
	event := map[string]any{
		"event":      long,
		"unknown":    true,
		"properties": map[string]any{long: "from long key", collision: "exact key wins", "v": long},
		"context":    map[string]any{"app": map[string]any{"id": long, "new": 1}, "locale": long},
		"element": map[string]any{"nodes": []any{
			map[string]any{"text": long, "a11y_label": long},
			map[string]any{}, map[string]any{}, map[string]any{},
			map[string]any{"text": long},
		}},
	}
	if stripped := normalizeEvent(event); stripped != 2 {
		t.Fatalf("stripped %d fields, want 2", stripped)
	}
	properties := event["properties"].(map[string]any)
	if len(properties) != 2 || properties[collision] != "exact key wins" || len(properties["v"].(string)) != 255 {
		t.Fatalf("unexpected properties %v", properties)
	}
	nodes := event["element"].(map[string]any)["nodes"].([]any)
	if len(nodes[0].(map[string]any)["text"].(string)) != maxNodeTextChars || len(nodes[0].(map[string]any)["a11y_label"].(string)) != maxNodeTextChars {
		t.Fatal("target node text was not truncated to 64 code points")
	}
	if len(nodes[4].(map[string]any)["text"].(string)) != 300 {
		t.Fatal("text after the fourth node must be left for the validator to reject")
	}
	app := event["context"].(map[string]any)["app"].(map[string]any)
	if len(app["id"].(string)) != 255 || app["new"] != nil {
		t.Fatalf("unexpected context.app %v", app)
	}
}
