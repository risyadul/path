package spec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	schemakind "github.com/santhosh-tekuri/jsonschema/v6/kind"
)

func TestFixtures(t *testing.T) {
	for _, group := range []string{"valid", "invalid", "forward-compatible"} {
		t.Run(group, func(t *testing.T) {
			dir := filepath.Join("fixtures", group)
			files, err := filepath.Glob(filepath.Join(dir, "*--*.json"))
			if err != nil || len(files) == 0 {
				t.Fatalf("found %d fixtures (glob error: %v)", len(files), err)
			}
			expected := make(map[string]fixtureViolation)
			if group != "valid" {
				if err := json.Unmarshal(readFile(t, filepath.Join(dir, "expectations.json")), &expected); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range files {
				name := strings.TrimSuffix(filepath.Base(file), ".json")
				t.Run(name, func(t *testing.T) {
					kind, _, _ := strings.Cut(name, "--")
					raw := readFile(t, file)
					liveErr := Validate(kind, raw)
					if group == "invalid" {
						assertFixtureViolation(t, liveErr, expected[name])
					} else if liveErr != nil {
						t.Fatalf("live schema: %v", liveErr)
					}

					strictKind := conformanceKind(kind)
					if group == "forward-compatible" && strictKind == kind {
						t.Fatalf("no conformance schema for %q", kind)
					}
					if strictKind != kind {
						strictErr := Validate(strictKind, raw)
						if group == "valid" {
							if strictErr != nil {
								t.Fatalf("conformance schema: %v", strictErr)
							}
						} else {
							assertFixtureViolation(t, strictErr, expected[name])
						}
					}
					delete(expected, name)
				})
			}
			if len(expected) != 0 {
				t.Fatalf("expectations with no fixture: %v", expected)
			}
		})
	}
}

func conformanceKind(kind string) string {
	switch kind {
	case KindBatchRequest:
		return KindConformanceBatchRequest
	case KindEvent:
		return KindConformanceEvent
	case KindElement:
		return KindConformanceElement
	default:
		return kind
	}
}

func TestPerEventDropFixtures(t *testing.T) {
	const dir = "fixtures/per-event-drop"
	var expected map[string]struct {
		Index int
		fixtureViolation
	}
	if err := json.Unmarshal(readFile(t, filepath.Join(dir, "expectations.json")), &expected); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "batch-request--*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("found %d fixtures (glob error: %v)", len(files), err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			want := expected[name]
			raw := readFile(t, file)
			if err := Validate(KindBatchRequest, raw); err != nil {
				t.Fatalf("raw envelope: %v", err)
			}
			value := decodeFixture(t, raw)
			if err := ValidateValue(KindBatchRequest, value); err != nil {
				t.Fatalf("decoded envelope: %v", err)
			}
			events := value.(map[string]any)["events"].([]any)
			var batch struct{ Events []json.RawMessage }
			if err := json.Unmarshal(raw, &batch); err != nil {
				t.Fatal(err)
			}
			if want.Index < 0 || want.Index >= len(events) {
				t.Fatalf("expected drop index %d out of range", want.Index)
			}
			for index, event := range events {
				errValue := ValidateValue(KindEvent, event)
				errRaw := ValidateEvent(batch.Events[index])
				if index == want.Index {
					assertFixtureViolation(t, errValue, want.fixtureViolation)
					assertFixtureViolation(t, errRaw, want.fixtureViolation)
					continue
				}
				if errValue != nil || errRaw != nil {
					t.Errorf("event %d should pass: value=%v, raw=%v", index, errValue, errRaw)
				}
			}

			// SDK conformance validates all entries and uses envelope-relative pointers.
			want.Location = fmt.Sprintf("/events/%d%s", want.Index, want.Location)
			assertFixtureViolation(t, Validate(KindConformanceBatchRequest, raw), want.fixtureViolation)
		})
		delete(expected, name)
	}
	if len(expected) != 0 {
		t.Fatalf("expectations with no fixture: %v", expected)
	}
}

func TestNumberTokenRejectionTime(t *testing.T) {
	if _, err := schemaForKind(KindEvent); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []string{"positive-exponent", "negative-exponent", "65-character-number"} {
		t.Run(fixture, func(t *testing.T) {
			var batch struct{ Events []json.RawMessage }
			path := "fixtures/per-event-drop/batch-request--" + fixture + ".json"
			if err := json.Unmarshal(readFile(t, path), &batch); err != nil {
				t.Fatal(err)
			}
			var timings [5]time.Duration
			for i := range timings {
				start := time.Now()
				err := ValidateEvent(batch.Events[1])
				timings[i] = time.Since(start)
				assertFixtureViolation(t, err, fixtureViolation{Location: "/element/nodes/0/index", Keyword: "numberToken"})
			}
			// Use the median to keep scheduler pauses from failing the test.
			slices.Sort(timings[:])
			elapsed := timings[len(timings)/2]
			t.Logf("median validation time: %s", elapsed)
			if elapsed >= 5*time.Millisecond {
				t.Fatalf("validation took %s, want under 5 ms", elapsed)
			}
		})
	}
}

func TestOversizedCollectionsAreRejectedBeforeSchemaValidation(t *testing.T) {
	autocapture := readFile(t, "fixtures/valid/event--autocapture.json")
	for _, tc := range []struct {
		name, location string
		mutate         func(event map[string]any)
	}{
		{"13000 nodes with 1e999 indexes", "/element/nodes", func(event map[string]any) {
			element := event["element"].(map[string]any)
			node := element["nodes"].([]any)[0].(map[string]any)
			nodes := make([]any, 13000)
			for i := range nodes {
				copied := maps.Clone(node)
				copied["index"] = json.Number("1e999")
				nodes[i] = copied
			}
			element["nodes"] = nodes
		}},
		{"14000 properties", "/properties", func(event map[string]any) {
			properties := make(map[string]any, 14000)
			for i := range 14000 {
				properties["key_"+strconv.Itoa(i)] = "value"
			}
			event["properties"] = properties
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := decodeFixture(t, autocapture).(map[string]any)
			tc.mutate(event)
			var timings [5]time.Duration
			for i := range timings {
				start := time.Now()
				err := ValidateValue(KindEvent, event)
				timings[i] = time.Since(start)
				assertFixtureViolation(t, err, fixtureViolation{Location: tc.location, Keyword: "collectionSize"})
			}
			slices.Sort(timings[:])
			if elapsed := timings[len(timings)/2]; elapsed >= 5*time.Millisecond {
				t.Fatalf("validation took %s, want under 5 ms", elapsed)
			}
		})
	}
}

func TestOversizedCollectionInConformanceBatchNamesTheEvent(t *testing.T) {
	event := decodeFixture(t, readFile(t, "fixtures/valid/event--autocapture.json")).(map[string]any)
	element := event["element"].(map[string]any)
	node := element["nodes"].([]any)[0]
	element["nodes"] = slices.Repeat([]any{node}, 31)
	batch := map[string]any{"events": []any{map[string]any{}, event}}
	assertFixtureViolation(t, ValidateValue(KindConformanceBatchRequest, batch),
		fixtureViolation{Location: "/events/1/element/nodes", Keyword: "collectionSize"})
}

func TestInvalidNumberLocationIsStable(t *testing.T) {
	doc := []byte(`{"zeta":1e1000,"alpha":1e1000,"mid":[1e1000]}`)
	for range 50 {
		assertFixtureViolation(t, Validate(KindEvent, doc), fixtureViolation{Location: "/alpha", Keyword: "numberToken"})
	}
}

func TestPatternSkipsOversizedInput(t *testing.T) {
	pattern, err := compilePattern(`^/(?!/)[^?#\s]*(?![\s\S])`)
	if err != nil {
		t.Fatal(err)
	}
	if !pattern.MatchString("/orders/{id}") {
		t.Fatal("expected a short route template to match")
	}
	if pattern.MatchString("/" + strings.Repeat("a", maxPatternInputBytes)) {
		t.Fatal("expected input over the pattern cap to fail closed")
	}
}

// regexp2 v1.11.0 computed match deadlines from a clock that stopped ticking
// about a second after the last match. The first ticks after an idle period
// jumped it forward, so matches already in progress timed out and valid
// input was reported as no match. Under load that dropped valid events.
func TestPatternMatchAfterIdleClock(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the regexp2 timeout clock to stop")
	}
	pattern, err := compilePattern(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-7[0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}(?![\s\S])`)
	if err != nil {
		t.Fatal(err)
	}
	const input = "01a224ca-6051-714f-97af-566df8eef827"
	if !pattern.MatchString(input) {
		t.Fatal("expected a UUIDv7 to match")
	}
	// The clock runs until the last deadline (timeout plus one tick) plus one
	// second, and notices on its next 100 ms tick.
	time.Sleep(patternMatchTimeout + 1500*time.Millisecond)

	var matches, misses atomic.Int64
	var workers sync.WaitGroup
	stop := time.Now().Add(300 * time.Millisecond)
	for range 256 {
		workers.Go(func() {
			for time.Now().Before(stop) {
				matches.Add(1)
				if !pattern.MatchString(input) {
					misses.Add(1)
				}
			}
		})
	}
	workers.Wait()
	if misses.Load() != 0 {
		t.Fatalf("%d of %d matches of a valid UUIDv7 failed after the clock restarted", misses.Load(), matches.Load())
	}
}

func TestNumberTokenLocations(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		doc        []byte
		location   string
	}{
		{"envelope field", KindBatchRequest, []byte(`{"schema_version":1e1000000}`), "/schema_version"},
		{"non-array events field", KindBatchRequest, []byte(`{"events":1e-1000000}`), "/events"},
		{"root value", KindEvent, []byte(`1E+0000`), ""},
		{"extension with escaped path", KindEvent, []byte(`{"future~/field":[1e-0000]}`), "/future~0~1field/0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertFixtureViolation(t, Validate(tc.kind, tc.doc), fixtureViolation{Location: tc.location, Keyword: "numberToken"})
		})
	}
}

func TestCallerConstructedNumber(t *testing.T) {
	const location = "/network/duration_ms"
	event := decodeFixture(t, readFile(t, "fixtures/valid/event--network-error.json")).(map[string]any)
	network := event["network"].(map[string]any)
	for _, number := range []json.Number{"1e", "1 ", "1/2", "0x1", ""} {
		network["duration_ms"] = number
		assertFixtureViolation(t, ValidateValue(KindEvent, event), fixtureViolation{Location: location, Keyword: "numberToken"})
	}
	for _, number := range []json.Number{"1e-999", "0E+999", json.Number("0." + strings.Repeat("9", 62))} {
		network["duration_ms"] = number
		if err := ValidateValue(KindEvent, event); err != nil {
			t.Errorf("number %q should pass: %v", number, err)
		}
	}
}

func TestPerEventResponseCorrelation(t *testing.T) {
	raw := readFile(t, "fixtures/per-event-drop/batch-request--nested-event-name-empty.json")
	wantDrop := fixtureViolation{Location: "/event", Keyword: "minLength"}

	value := decodeFixture(t, raw)
	if err := ValidateValue(KindBatchRequest, value); err != nil {
		t.Fatal(err)
	}
	events := value.(map[string]any)["events"].([]any)
	var rawBatch struct {
		Events []json.RawMessage
	}
	if err := json.Unmarshal(raw, &rawBatch); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Results []struct {
			Index   int
			EventID string `json:"event_id"`
			Status  string
		}
	}
	result := readFile(t, "fixtures/valid/batch-response--mixed-results.json")
	if err := Validate(KindBatchResponse, result); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(result, &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != len(events) {
		t.Fatalf("got %d results for %d events", len(response.Results), len(events))
	}
	seen := make(map[int]bool)
	for _, entry := range response.Results {
		i := entry.Index
		if i < 0 || i >= len(events) || seen[i] {
			t.Fatalf("invalid or repeated result index %d", i)
		}
		seen[i] = true
		errValue := ValidateValue(KindEvent, events[i])
		errRaw := ValidateEvent(rawBatch.Events[i])
		if i == 1 {
			assertFixtureViolation(t, errValue, wantDrop)
			assertFixtureViolation(t, errRaw, wantDrop)
			if entry.Status != "drop" || entry.EventID != "" {
				t.Fatalf("result %d = %+v, want drop without event_id", i, entry)
			}
			continue
		}
		if errValue != nil || errRaw != nil {
			t.Fatalf("event %d should validate independently: value=%v, raw=%v", i, errValue, errRaw)
		}
		if entry.Status != "accepted" || entry.EventID != events[i].(map[string]any)["event_id"] {
			t.Fatalf("result %d = %+v, want accepted with the input event_id", i, entry)
		}
	}
}

func TestValidateInputErrors(t *testing.T) {
	for _, tc := range []struct {
		name, kind, input, message string
	}{
		{"unknown kind", "replay", `{}`, "unknown schema kind"},
		{"malformed JSON", KindEvent, `{"event":`, "decode event JSON"},
		{"trailing JSON", KindEvent, `{} {}`, "decode event JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.kind, []byte(tc.input))
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Validate() = %v, want error containing %q", err, tc.message)
			}
		})
	}
}

func TestValidateConcurrent(t *testing.T) {
	raw := readFile(t, "fixtures/valid/event--network-error.json")
	value := decodeFixture(t, raw)
	for i := range 8 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			if err := ValidateEvent(raw); err != nil {
				t.Fatal(err)
			}
			if err := ValidateValue(KindConformanceEvent, value); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPortableFormats(t *testing.T) {
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(schemaLoader{schemaFiles})
	compiler.UseRegexpEngine(compilePattern)
	for _, tc := range []struct {
		group, fixture, location string
	}{
		{"valid", "batch-request--mixed-events", ""},
		{"valid", "event--timestamp-nanoseconds", ""},
		{"invalid", "batch-request--batch-id-not-v7", "/batch_id"},
		{"invalid", "batch-request--sent-at-without-offset", "/sent_at"},
		{"invalid", "event--event-id-not-v7", "/event_id"},
		{"invalid", "event--session-id-invalid-variant", "/session_id"},
		{"invalid", "event--anonymous-id-malformed", "/anonymous_id"},
		{"invalid", "event--device-id-malformed", "/context/device/id"},
		{"invalid", "event--timestamp-lowercase-z", "/timestamp"},
		{"invalid", "event--timestamp-too-many-fractional-digits", "/timestamp"},
		// The lexical pattern passes here. The live format assertion rejects the date.
		{"invalid", "event--timestamp-invalid-day", ""},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			kind, _, _ := strings.Cut(tc.fixture, "--")
			schema, err := compiler.Compile(schemaBaseURL + kind + ".json")
			if err != nil {
				t.Fatal(err)
			}
			raw := readFile(t, filepath.Join("fixtures", tc.group, tc.fixture+".json"))
			err = schema.Validate(decodeFixture(t, raw))
			if tc.location != "" {
				assertFixtureViolation(t, err, fixtureViolation{Location: tc.location, Keyword: "pattern"})
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCountBoundaries(t *testing.T) {
	track := readFile(t, "fixtures/valid/event--track.json")
	for _, tc := range []struct {
		name, kind, fixture, key, keyword string
		limit                             int
		makeValues                        func(int) any
	}{
		{"batch events", KindBatchRequest, "batch-request--mixed-events", "events", "maxItems", 2000, func(n int) any {
			events := make([]json.RawMessage, n)
			for i := range events {
				events[i] = track
			}
			return events
		}},
		{"batch results", KindBatchResponse, "batch-response--mixed-results", "results", "maxItems", 2000, func(n int) any {
			results := make([]map[string]any, n)
			for i := range results {
				results[i] = map[string]any{"index": min(i, 1999), "status": "accepted"}
			}
			return results
		}},
		{"blocked app versions", KindConfigResponse, "config-response--replay-policy", "blocked_app_versions", "maxItems", 500, func(n int) any {
			versions := make([]string, n)
			for i := range versions {
				versions[i] = fmt.Sprintf("1.0.%d", i)
			}
			return versions
		}},
		{"event properties", KindEvent, "event--track", "properties", "collectionSize", 254, func(n int) any {
			properties := make(map[string]string, n)
			for i := range n {
				properties[fmt.Sprintf("demo_key_%d", i)] = "demo value"
			}
			return properties
		}},
		{"ancestor nodes", KindElement, "element--tap", "nodes", "collectionSize", 30, func(n int) any {
			node := json.RawMessage(`{"class":"DemoView","res_id":null,"a11y_label":null,"text":null,"index":0}`)
			nodes := make([]json.RawMessage, n)
			for i := range nodes {
				nodes[i] = node
			}
			return nodes
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]any
			if err := json.Unmarshal(readFile(t, "fixtures/valid/"+tc.fixture+".json"), &doc); err != nil {
				t.Fatal(err)
			}
			for _, count := range []int{tc.limit, tc.limit + 1} {
				doc[tc.key] = tc.makeValues(count)
				raw, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				err = Validate(tc.kind, raw)
				if count > tc.limit {
					assertFixtureViolation(t, err, fixtureViolation{Location: "/" + tc.key, Keyword: tc.keyword})
				} else if err != nil {
					t.Fatalf("%d items should be valid: %v", count, err)
				}
			}
		})
	}
}

func TestNumericFieldBoundaries(t *testing.T) {
	for _, tc := range []struct {
		fixture, kind, path string
		lower, upper        int
		exclusiveLower      bool
	}{
		{"event--track", KindEvent, "/screen/seq", 0, 1000000000, false},
		{"event--track", KindEvent, "/context/screen/width", 0, 100000, false},
		{"event--track", KindEvent, "/context/screen/height", 0, 100000, false},
		{"event--track", KindEvent, "/context/screen/density", 0, 100, true},
		{"event--network-error", KindEvent, "/network/duration_ms", 0, 3600000, false},
		{"element--tap", KindElement, "/nodes/0/index", 0, 10000, false},
		{"element--tap", KindElement, "/x_dp", -100000, 100000, false},
		{"element--tap", KindElement, "/y_dp", -100000, 100000, false},
		{"element--tap", KindElement, "/bounds/x", -100000, 100000, false},
		{"element--tap", KindElement, "/bounds/y", -100000, 100000, false},
		{"element--tap", KindElement, "/bounds/w", 0, 100000, false},
		{"element--tap", KindElement, "/bounds/h", 0, 100000, false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			doc := decodeFixture(t, readFile(t, "fixtures/valid/"+tc.fixture+".json"))
			parts := strings.Split(strings.TrimPrefix(tc.path, "/"), "/")
			object := doc
			for _, part := range parts[:len(parts)-1] {
				if part == "0" {
					object = object.([]any)[0]
				} else {
					object = object.(map[string]any)[part]
				}
			}
			validLower, invalidLower, keyword := tc.lower, tc.lower-1, "minimum"
			if tc.exclusiveLower {
				validLower, invalidLower, keyword = tc.lower+1, tc.lower, "exclusiveMinimum"
			}
			for _, boundary := range []struct {
				value   int
				keyword string
			}{
				{validLower, ""},
				{tc.upper, ""},
				{invalidLower, keyword},
				{tc.upper + 1, "maximum"},
			} {
				object.(map[string]any)[parts[len(parts)-1]] = boundary.value
				err := ValidateValue(tc.kind, doc)
				if boundary.keyword != "" {
					assertFixtureViolation(t, err, fixtureViolation{Location: tc.path, Keyword: boundary.keyword})
				} else if err != nil {
					t.Errorf("%d should pass: %v", boundary.value, err)
				}
			}
		})
	}
}

type fixtureViolation struct {
	Location string
	Keyword  string
	Property *string
}

func assertFixtureViolation(t *testing.T, err error, want fixtureViolation) {
	t.Helper()
	if want.Keyword == "" {
		t.Fatal("missing fixture expectation")
	}
	if want.Keyword == "collectionSize" {
		var oversized *oversizedCollection
		if !errors.As(err, &oversized) {
			t.Fatalf("expected oversized collection at %q, got %v", want.Location, err)
		}
		if location := jsonPointer(oversized.tokens); location != want.Location {
			t.Errorf("instance location %q, want %q (%v)", location, want.Location, err)
		}
		return
	}
	if want.Keyword == "numberToken" {
		var number *invalidNumber
		if !errors.As(err, &number) {
			t.Fatalf("expected invalid number at %q, got %v", want.Location, err)
		}
		if location := jsonPointer(number.tokens); location != want.Location {
			t.Errorf("instance location %q, want %q (%v)", location, want.Location, err)
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("JSON Pointer %q", want.Location)) {
			t.Errorf("missing JSON Pointer in error: %v", err)
		}
		return
	}
	var violation *jsonschema.ValidationError
	if !errors.As(err, &violation) {
		t.Fatalf("expected schema validation error at %q, got %v", want.Location, err)
	}

	for len(violation.Causes) == 1 {
		if _, ok := violation.ErrorKind.(*schemakind.PropertyNames); ok {
			break
		}
		violation = violation.Causes[0]
	}
	path := violation.ErrorKind.KeywordPath()
	var properties []string
	switch detail := violation.ErrorKind.(type) {
	case *schemakind.AdditionalProperties:
		properties = detail.Properties
	case *schemakind.PropertyNames:
		properties = []string{detail.Property}
		if len(violation.Causes) != 1 {
			t.Fatalf("expected one property name constraint violation: %v", err)
		}
		path = append(path, violation.Causes[0].ErrorKind.KeywordPath()...)
	case *schemakind.Required:
		properties = detail.Missing
	case *schemakind.FalseSchema:
		path = []string{"false"}
		if strings.HasSuffix(violation.SchemaURL, "/unevaluatedProperties") {
			path[0] = "unevaluatedProperties"
		}
	}
	if len(violation.Causes) > 1 {
		t.Fatalf("expected one rule violation, got %v", err)
	}
	if location := jsonPointer(violation.InstanceLocation); location != want.Location {
		t.Errorf("instance location %q, want %q (%v)", location, want.Location, err)
	}
	if keyword := strings.Join(path, "/"); keyword != want.Keyword {
		t.Errorf("keyword %q, want %q (%v)", keyword, want.Keyword, err)
	}
	if want.Property != nil && !slices.Equal(properties, []string{*want.Property}) {
		t.Errorf("properties %q, want %q (%v)", properties, *want.Property, err)
	}
}

func decodeFixture(t testing.TB, raw []byte) any {
	t.Helper()
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func readFile(t testing.TB, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
