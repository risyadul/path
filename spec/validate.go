// Package spec validates Path wire messages against the embedded v1 schemas.
package spec

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2"
	"github.com/santhosh-tekuri/jsonschema/v6"
	schemakind "github.com/santhosh-tekuri/jsonschema/v6/kind"
)

const (
	specBaseURL   = "https://github.com/risyadul/path/spec/"
	schemaDir     = "schema/v1"
	schemaBaseURL = specBaseURL + schemaDir + "/"

	KindBatchRequest   = "batch-request" // Live ingestion envelope only.
	KindEvent          = "event"
	KindElement        = "element"
	KindBatchResponse  = "batch-response"
	KindConfigResponse = "config-response"
	KindErrorResponse  = "error-response"

	KindConformanceBatchRequest = "conformance/batch-request"
	KindConformanceEvent        = "conformance/event"
	KindConformanceElement      = "conformance/element"
)

//go:embed schema/v1/*.json schema/v1/conformance/*.json
var schemaFiles embed.FS

var (
	loadSchemas = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
		return compileSchemas(schemaDir)
	})
	loadConformanceSchemas = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
		return compileSchemas(schemaDir + "/conformance")
	})
)

// Validate decodes one JSON document and checks it against a v1 schema.
// Use KindBatchRequest for the envelope and validate each event separately.
func Validate(kind string, doc []byte) error {
	schema, err := schemaForKind(kind)
	if err != nil {
		return err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return fmt.Errorf("decode %s JSON: %w", kind, err)
	}
	return validateValue(kind, schema, value)
}

// ValidateEvent decodes and validates one event against the live schema.
func ValidateEvent(raw json.RawMessage) error {
	return Validate(KindEvent, raw)
}

// ValidateValue checks a decoded JSON value without marshaling or decoding it.
// Objects and arrays use map[string]any and []any, as returned by encoding/json.
// Use Decoder.UseNumber to preserve integers that float64 cannot represent exactly.
func ValidateValue(kind string, value any) error {
	schema, err := schemaForKind(kind)
	if err != nil {
		return err
	}
	return validateValue(kind, schema, value)
}

func validateValue(kind string, schema *jsonschema.Schema, value any) error {
	if oversized := findOversizedCollection(kind, value); oversized != nil {
		return fmt.Errorf("validate %s: %w", kind, oversized)
	}
	skipEvents := kind == KindBatchRequest
	if findInvalidNumber(value, skipEvents, false) != nil {
		// Walk again in key order so the reported location is stable across runs.
		invalid := findInvalidNumber(value, skipEvents, true)
		slices.Reverse(invalid.tokens)
		return fmt.Errorf("validate %s: %w", kind, invalid)
	}
	if err := schema.Validate(value); err != nil {
		if violation, ok := err.(*jsonschema.ValidationError); ok {
			fixPropertyNameLocations(violation, nil)
		}
		return fmt.Errorf("validate %s: %w", kind, err)
	}
	return nil
}

type invalidNumber struct {
	tokens []string
	reason string
}

func (number *invalidNumber) Error() string {
	return fmt.Sprintf("number at JSON Pointer %q %s", jsonPointer(number.tokens), number.reason)
}

// Build the path only on failure. The live envelope's events array is checked
// entry by entry so an invalid number cannot reject the rest of the batch.
func findInvalidNumber(value any, skipEvents, sorted bool) *invalidNumber {
	switch value := value.(type) {
	case json.Number:
		if reason := invalidNumberReason(string(value)); reason != "" {
			return &invalidNumber{reason: reason}
		}
	case map[string]any:
		keys := maps.Keys(value)
		if sorted {
			keys = slices.Values(slices.Sorted(keys))
		}
		for key := range keys {
			child := value[key]
			if skipEvents && key == "events" {
				if _, ok := child.([]any); ok {
					continue
				}
			}
			if invalid := findInvalidNumber(child, false, sorted); invalid != nil {
				invalid.tokens = append(invalid.tokens, key)
				return invalid
			}
		}
	case []any:
		for index, child := range value {
			if invalid := findInvalidNumber(child, false, sorted); invalid != nil {
				invalid.tokens = append(invalid.tokens, strconv.Itoa(index))
				return invalid
			}
		}
	}
	return nil
}

// Limits mirrored from the schemas (element.nodes maxItems, event.properties
// maxProperties). The validator checks every item even after these fail, so an
// oversized collection is rejected here before it can amplify CPU cost.
const (
	maxElementNodes    = 30
	maxEventProperties = 254
)

type oversizedCollection struct {
	tokens []string
	limit  int
}

func (collection *oversizedCollection) Error() string {
	return fmt.Sprintf("collection at JSON Pointer %q has more than %d items", jsonPointer(collection.tokens), collection.limit)
}

func findOversizedCollection(kind string, value any) *oversizedCollection {
	switch kind {
	case KindEvent, KindConformanceEvent:
		return oversizedInEvent(value, nil)
	case KindElement, KindConformanceElement:
		return oversizedInElement(value, nil)
	case KindConformanceBatchRequest:
		batch, _ := value.(map[string]any)
		events, _ := batch["events"].([]any)
		for index, event := range events {
			if oversized := oversizedInEvent(event, []string{"events", strconv.Itoa(index)}); oversized != nil {
				return oversized
			}
		}
	}
	return nil
}

func oversizedInEvent(value any, prefix []string) *oversizedCollection {
	event, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	if properties, ok := event["properties"].(map[string]any); ok && len(properties) > maxEventProperties {
		return &oversizedCollection{tokens: append(slices.Clone(prefix), "properties"), limit: maxEventProperties}
	}
	return oversizedInElement(event["element"], append(slices.Clone(prefix), "element"))
}

func oversizedInElement(value any, prefix []string) *oversizedCollection {
	element, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	if nodes, ok := element["nodes"].([]any); ok && len(nodes) > maxElementNodes {
		return &oversizedCollection{tokens: append(slices.Clone(prefix), "nodes"), limit: maxElementNodes}
	}
	return nil
}

func invalidNumberReason(value string) string {
	if len(value) > 64 {
		return "has more than 64 characters"
	}
	if exponent := strings.IndexAny(value, "eE"); exponent >= 0 {
		digits := value[exponent+1:]
		if strings.HasPrefix(digits, "+") || strings.HasPrefix(digits, "-") {
			digits = digits[1:]
		}
		if len(digits) > 3 {
			return "has an exponent with more than 3 digits"
		}
	}
	// ValidateValue also accepts caller-constructed json.Number values.
	if value == "" || (value[0] != '-' && !isDigit(value[0])) ||
		!isDigit(value[len(value)-1]) || !json.Valid([]byte(value)) {
		return "is not a JSON number"
	}
	return ""
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}

func jsonPointer(tokens []string) string {
	var pointer strings.Builder
	for _, token := range tokens {
		pointer.WriteByte('/')
		pointer.WriteString(strings.ReplaceAll(strings.ReplaceAll(token, "~", "~0"), "/", "~1"))
	}
	return pointer.String()
}

// jsonschema can overwrite the location of a propertyNames error while visiting
// siblings. The enclosing event error retains its location.
// https://github.com/santhosh-tekuri/jsonschema/issues/276
func fixPropertyNameLocations(err *jsonschema.ValidationError, parent []string) {
	const eventPropertyNames = schemaBaseURL + "event.json#/properties/properties/propertyNames"
	if _, ok := err.ErrorKind.(*schemakind.PropertyNames); ok && err.SchemaURL == eventPropertyNames {
		location := append(slices.Clone(parent), "properties")
		err.InstanceLocation = location
		for _, cause := range err.Causes {
			cause.InstanceLocation = location
		}
		return
	}
	for _, cause := range err.Causes {
		fixPropertyNameLocations(cause, err.InstanceLocation)
	}
}

func schemaForKind(kind string) (*jsonschema.Schema, error) {
	load := loadSchemas
	if strings.HasPrefix(kind, "conformance/") {
		load = loadConformanceSchemas
	}
	schemas, err := load()
	if err != nil {
		return nil, err
	}
	schema, ok := schemas[kind]
	if !ok {
		return nil, fmt.Errorf("unknown schema kind %q", kind)
	}
	return schema, nil
}

func compileSchemas(dir string) (map[string]*jsonschema.Schema, error) {
	files, err := schemaFiles.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	compiler.UseRegexpEngine(compilePattern)
	compiler.UseLoader(schemaLoader{schemaFiles})

	schemas := make(map[string]*jsonschema.Schema, len(files))
	prefix := strings.TrimPrefix(dir+"/", schemaDir+"/")
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		name := prefix + file.Name()
		schema, err := compiler.Compile(schemaBaseURL + name)
		if err != nil {
			return nil, fmt.Errorf("compile schema %s: %w", name, err)
		}
		schemas[strings.TrimSuffix(name, ".json")] = schema
	}
	return schemas, nil
}

// Every patterned field is bounded well below this length, so longer input can
// never match; skipping the regex keeps a backtracking engine off huge strings.
const (
	maxPatternInputBytes = 4096
	patternMatchTimeout  = 50 * time.Millisecond
)

func compilePattern(pattern string) (jsonschema.Regexp, error) {
	re, err := regexp2.Compile(pattern, regexp2.ECMAScript)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = patternMatchTimeout
	return ecmaPattern{re}, nil
}

type ecmaPattern struct{ *regexp2.Regexp }

// MatchString fails closed: oversized input and match timeouts count as no match.
func (re ecmaPattern) MatchString(value string) bool {
	if len(value) > maxPatternInputBytes {
		return false
	}
	match, err := re.Regexp.MatchString(value)
	return err == nil && match
}

type schemaLoader struct{ files fs.FS }

func (loader schemaLoader) Load(location string) (any, error) {
	name, ok := strings.CutPrefix(location, schemaBaseURL)
	if !ok {
		return nil, fmt.Errorf("schema reference outside v1: %s", location)
	}
	raw, err := fs.ReadFile(loader.files, schemaDir+"/"+name)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(raw))
}
