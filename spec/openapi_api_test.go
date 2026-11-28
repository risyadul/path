package spec

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// TestAPIOpenAPIReferences checks that every internal $ref in the dashboard
// API resolves, and that each component schema compiles and accepts its examples.
func TestAPIOpenAPIReferences(t *testing.T) {
	doc := apiOpenAPIJSON(t)
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("OpenAPI version = %v, want 3.1.0", doc["openapi"])
	}

	var count int
	var walk func(any)
	walk = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, entry := range value {
				if key != "$ref" {
					walk(entry)
					continue
				}
				count++
				ref, ok := entry.(string)
				if !ok || !strings.HasPrefix(ref, "#/") {
					t.Fatalf("dashboard API $ref %v must point inside the document", entry)
				}
				if resolvePointer(doc, ref) == nil {
					t.Fatalf("dashboard API $ref %q does not resolve", ref)
				}
			}
		case []any:
			for _, entry := range value {
				walk(entry)
			}
		}
	}
	walk(doc)
	if count < 10 {
		t.Fatalf("found %d $refs, want the API to reuse its components", count)
	}

	const base = specBaseURL + apiOpenAPIFile
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	compiler.UseRegexpEngine(compilePattern)
	if err := compiler.AddResource(base, doc); err != nil {
		t.Fatal(err)
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	var examples int
	for name, raw := range schemas {
		schema, err := compiler.Compile(base + "#/components/schemas/" + name)
		if err != nil {
			t.Fatalf("compile %s: %v", name, err)
		}
		list, _ := raw.(map[string]any)["examples"].([]any)
		for i, example := range list {
			examples++
			if err := schema.Validate(example); err != nil {
				t.Errorf("%s example %d: %v", name, i, err)
			}
		}
	}
	if examples < 4 {
		t.Fatalf("validated %d examples, want at least four", examples)
	}
}

func TestAPIOpenAPIRejectsInvalidEvents(t *testing.T) {
	const base = specBaseURL + apiOpenAPIFile
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	if err := compiler.AddResource(base, apiOpenAPIJSON(t)); err != nil {
		t.Fatal(err)
	}
	live, err := compiler.Compile(base + "#/components/schemas/LiveEvents")
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"events":[]}`,
		`{"events":[{"event_id":"not-a-uuid"}],"next_cursor":null}`,
		`{"events":[],"next_cursor":5}`,
	} {
		value, err := jsonschema.UnmarshalJSON(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if live.Validate(value) == nil {
			t.Errorf("LiveEvents accepted %s", body)
		}
	}
}

func TestAPIOpenAPIRejectsInvalidQueries(t *testing.T) {
	const base = specBaseURL + apiOpenAPIFile
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.AssertFormat()
	if err := compiler.AddResource(base, apiOpenAPIJSON(t)); err != nil {
		t.Fatal(err)
	}
	const series = `"series":[{"event":"a","measure":"total"}]`
	tests := map[string][]string{
		"InsightsRequest": {
			`{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"month",` + series + `}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[]}`,
			`{"date_from":"11/01/2026","date_to":"2026-11-29","granularity":"day",` + series + `}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day",` + series +
				`,"filters":[{"kind":"context","key":"plan","op":"gt"}]}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"measure":"total"}]}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"event":"a","defined_event_id":` +
				`"77777777-7777-4777-8777-000000000001","measure":"total"}]}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"defined_event_id":"x","measure":"total"}]}`,
		},
		"FunnelRequest": {
			`{"date_from":"2026-11-01","date_to":"2026-11-29","steps":[{"event":"a"}],"window_seconds":60}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","steps":[{"event":"a"},{"event":"b"}],"window_seconds":0}`,
		},
		"RetentionRequest": {
			`{"date_from":"2026-11-01","date_to":"2026-11-29","start_event":"a","return_event":"b","period":"month","periods":4}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","start_event":{"name":"a"},"return_event":"b","period":"day","periods":4}`,
			`{"date_from":"2026-11-01","date_to":"2026-11-29","start_event":{"event":"a","defined_event_id":"77777777-7777-4777-8777-000000000001"},` +
				`"return_event":"b","period":"day","periods":4}`,
		},
		"FunnelStep": {
			`{"event":"a","count":-1,"conversion_from_first":0,"conversion_from_previous":0,"median_seconds_from_previous":null}`,
		},
		"DefinedEventInput": {
			`{"name":"x"}`,
			`{"name":"","rule":{"version":1,"match":"all","conditions":[{"field":"event","op":"eq","value":"a"}]}}`,
			`{"name":"x","rule":{"version":2,"match":"all","conditions":[{"field":"event","op":"eq","value":"a"}]}}`,
			`{"name":"x","rule":{"version":1,"match":"some","conditions":[{"field":"event","op":"eq","value":"a"}]}}`,
			`{"name":"x","rule":{"version":1,"match":"all","conditions":[]}}`,
			`{"name":"x","rule":{"version":1,"match":"all","conditions":[{"field":"properties","op":"eq","value":"a"}]}}`,
			`{"name":"x","rule":{"version":1,"match":"all","conditions":[{"field":"event","op":"regex","value":".*"}]}}`,
			`{"name":"x","rule":{"version":1,"match":"all","conditions":[{"field":"event","op":"eq","value":""}]}}`,
			`{"name":"x","rule":{"version":1,"match":"all","sql":"1","conditions":[{"field":"event","op":"eq","value":"a"}]}}`,
		},
		"SavedReportInput": {
			`{"name":"","kind":"insights","query":{}}`,
			`{"name":"x","kind":"heatmaps","query":{}}`,
			`{"name":"x","kind":"insights","query":"day"}`,
		},
	}
	for name, bodies := range tests {
		schema, err := compiler.Compile(base + "#/components/schemas/" + name)
		if err != nil {
			t.Fatal(err)
		}
		for _, body := range bodies {
			value, err := jsonschema.UnmarshalJSON(strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			if schema.Validate(value) == nil {
				t.Errorf("%s accepted %s", name, body)
			}
		}
	}
}

func apiOpenAPIJSON(t *testing.T) map[string]any {
	t.Helper()
	// Round-trip through JSON so YAML integers become the numbers the validator expects.
	raw, err := json.Marshal(readOpenAPIFile(t, apiOpenAPIFile))
	if err != nil {
		t.Fatal(err)
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return value.(map[string]any)
}

func resolvePointer(doc any, ref string) any {
	current := doc
	for _, token := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		token = strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[token]
	}
	return current
}
