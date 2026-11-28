package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A defined event is a saved rule over stored events, resolved at query time
// so it also covers data captured before the rule existed (PLAN §3.4).
//
//	{"version":1,"match":"all","conditions":[
//	  {"field":"screen_name","op":"eq","value":"Home"},
//	  {"field":"element_selector","op":"matches_selector","value":"CardView#cvPickup"}]}
//
// The rule JSON is validated strictly (unknown fields are rejected) and
// versioned so the format can change without breaking stored rules.

const (
	ruleVersion       = 1
	ruleMatchAny      = "any"
	ruleMatchAll      = "all"
	maxRuleConditions = 20
	// Selectors and element values are at most 255 characters (spec/schema/v1/element.json).
	maxRuleValueLength = 255

	ruleOpEq              = "eq"
	ruleOpContains        = "contains"
	ruleOpStartsWith      = "starts_with"
	ruleOpEndsWith        = "ends_with"
	ruleOpMatchesSelector = "matches_selector"
)

// ruleFields maps rule fields to fixed path.events expressions. Nullable
// columns compare as the empty string when NULL.
var ruleFields = map[string]string{
	"screen_name":           "screen_name",
	"element_selector":      "element_selector",
	"element_path_id":       "ifNull(element_path_id, '')",
	"element_target_text":   "ifNull(element_target_text, '')",
	"element_target_class":  "element_target_class",
	"element_target_res_id": "ifNull(element_target_res_id, '')",
	"event":                 "event",
	"type":                  "type",
}

var ruleFieldNames = []string{"screen_name", "element_selector", "element_path_id", "element_target_text",
	"element_target_class", "element_target_res_id", "event", "type"}

type ruleCondition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

type definedRule struct {
	Version    int             `json:"version"`
	Match      string          `json:"match"`
	Conditions []ruleCondition `json:"conditions"`

	// selectors holds the compiled pattern of each matches_selector condition, by index.
	selectors map[int]string
}

// parseRule decodes and validates rule JSON. Unknown fields, a missing
// version and trailing data are errors; every message names the field.
func parseRule(raw json.RawMessage) (definedRule, error) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return definedRule{}, invalid("rule is required.")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var rule definedRule
	if err := decoder.Decode(&rule); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return definedRule{}, invalid("rule.%s has the wrong type.", typeErr.Field)
		}
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			return definedRule{}, invalid("rule has an unknown field %s.", strings.TrimPrefix(err.Error(), "json: unknown field "))
		}
		return definedRule{}, invalid("rule must be a JSON object with version, match and conditions.")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return definedRule{}, invalid("rule must be a single JSON object.")
	}
	return rule, rule.validate()
}

func (r *definedRule) validate() error {
	if r.Version != ruleVersion {
		return invalid("rule.version must be %d.", ruleVersion)
	}
	if r.Match != ruleMatchAny && r.Match != ruleMatchAll {
		return invalid("rule.match must be any or all.")
	}
	if len(r.Conditions) < 1 || len(r.Conditions) > maxRuleConditions {
		return invalid("rule.conditions must hold 1 to %d items.", maxRuleConditions)
	}
	r.selectors = map[int]string{}
	for i, c := range r.Conditions {
		name := fmt.Sprintf("rule.conditions[%d]", i)
		if _, ok := ruleFields[c.Field]; !ok {
			return invalid("%s.field must be one of %s.", name, strings.Join(ruleFieldNames, ", "))
		}
		if c.Value == "" || utf8.RuneCountInString(c.Value) > maxRuleValueLength {
			return invalid("%s.value must be 1 to %d characters.", name, maxRuleValueLength)
		}
		if !utf8.ValidString(c.Value) || strings.ContainsFunc(c.Value, unicode.IsControl) {
			return invalid("%s.value must not contain control characters.", name)
		}
		switch c.Op {
		case ruleOpEq, ruleOpContains, ruleOpStartsWith, ruleOpEndsWith:
		case ruleOpMatchesSelector:
			if c.Field != "element_selector" {
				return invalid("%s.op matches_selector is only allowed for element_selector.", name)
			}
			pattern, err := compileSelector(c.Value)
			if err != nil {
				return invalid("%s.value is not a valid selector: %s", name, err.Error())
			}
			r.selectors[i] = pattern
		default:
			return invalid("%s.op must be one of eq, contains, starts_with, ends_with, matches_selector.", name)
		}
	}
	return nil
}

// sql returns the rule as a ClickHouse condition on path.events rows. Values
// and compiled selector patterns travel as bound parameters.
func (r definedRule) sql(p *sqlParams) string {
	parts := make([]string, len(r.Conditions))
	for i, c := range r.Conditions {
		column := ruleFields[c.Field]
		switch c.Op {
		case ruleOpEq:
			parts[i] = column + " = " + p.bind("String", c.Value)
		case ruleOpContains:
			parts[i] = "positionCaseInsensitiveUTF8(" + column + ", " + p.bind("String", c.Value) + ") > 0"
		case ruleOpStartsWith:
			parts[i] = "startsWith(" + column + ", " + p.bind("String", c.Value) + ")"
		case ruleOpEndsWith:
			parts[i] = "endsWith(" + column + ", " + p.bind("String", c.Value) + ")"
		default: // ruleOpMatchesSelector; validate compiled it.
			parts[i] = "match(" + column + ", " + p.bind("String", r.selectors[i]) + ")"
		}
	}
	joiner := " AND "
	if r.Match == ruleMatchAny {
		joiner = " OR "
	}
	if len(parts) == 1 {
		return "(" + parts[0] + ")"
	}
	return "((" + strings.Join(parts, ")"+joiner+"(") + "))"
}

// Selector matching (Heap-style).
//
// A captured selector lists the path from the window root to the tapped
// element: "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup", where each
// segment is Class:eq(index) plus #entry when the view has a resource entry
// name. Selectors longer than 255 characters are cut from the root side and
// start with "…" instead of "[root]".
//
// A rule selector is a pattern over those segments, separated by ">":
//
//   - A segment is [Class][:eq(n)][#entry] with at least one part. Omitted
//     parts match anything, so "#cvPickup" matches any class with that entry
//     name and "CardView" any CardView at any index, with or without an entry.
//   - "…" (or "...") matches zero or more whole segments.
//   - The last segment must match the tapped element (the end of the captured
//     selector). Segments before it must match its direct ancestors in order.
//   - A pattern that starts with "[root]" must match from the window root; any
//     other pattern may start at any ancestor (a suffix match). A rooted
//     pattern never matches a cut selector, whose root is unknown.
//
// Examples: "CardView#cvPickup", "LinearLayout>CardView:eq(2)",
// "[root]>…>Button:eq(2)", "RecyclerView>…>#addToCart".
//
// The pattern compiles to an RE2 regular expression built only from fixed
// fragments and validated names written as character classes, so the
// expression holds no backslashes and user text is never parsed as regex.

const (
	maxSelectorSegments = 30
	maxSelectorIndex    = 10000
	selectorRoot        = "[root]"
)

type selectorSegment struct {
	wildcard bool
	class    string
	index    int // -1 when omitted
	entry    string
}

// selectorName reports whether s is a valid class or entry name: letters,
// digits, _ $ . : - only. Compose classes look like "Compose:Button".
func selectorName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_$.:-", r) {
			return false
		}
	}
	return true
}

func parseSelector(value string) (rooted bool, segments []selectorSegment, err error) {
	if utf8.RuneCountInString(value) > maxRuleValueLength {
		return false, nil, fmt.Errorf("it may be at most %d characters", maxRuleValueLength)
	}
	parts := strings.Split(value, ">")
	if len(parts) > maxSelectorSegments+1 {
		return false, nil, fmt.Errorf("it may hold at most %d segments", maxSelectorSegments)
	}
	for i, raw := range parts {
		part := strings.TrimSpace(raw)
		switch {
		case part == selectorRoot:
			if i != 0 {
				return false, nil, fmt.Errorf("[root] may only be the first segment")
			}
			rooted = true
			continue
		case part == "…" || part == "...":
			if len(segments) == 0 || !segments[len(segments)-1].wildcard {
				segments = append(segments, selectorSegment{wildcard: true})
			}
			continue
		case part == "":
			return false, nil, fmt.Errorf("segment %d is empty", i+1)
		}
		segment, err := parseSegment(part)
		if err != nil {
			return false, nil, fmt.Errorf("segment %d (%q) %w", i+1, part, err)
		}
		segments = append(segments, segment)
	}
	if len(segments) > maxSelectorSegments {
		return false, nil, fmt.Errorf("it may hold at most %d segments", maxSelectorSegments)
	}
	hasElement := false
	for _, s := range segments {
		hasElement = hasElement || !s.wildcard
	}
	if !hasElement {
		return false, nil, fmt.Errorf("it needs at least one element segment")
	}
	return rooted, segments, nil
}

func parseSegment(part string) (selectorSegment, error) {
	segment := selectorSegment{index: -1}
	if at := strings.IndexByte(part, '#'); at >= 0 {
		segment.entry = part[at+1:]
		part = part[:at]
		if !selectorName(segment.entry) {
			return segment, fmt.Errorf("needs an entry name of letters, digits, _ $ . : - after #")
		}
	}
	if at := strings.LastIndex(part, ":eq("); at >= 0 && strings.HasSuffix(part, ")") {
		digits := part[at+4 : len(part)-1]
		index, err := strconv.Atoi(digits)
		if err != nil || index < 0 || index > maxSelectorIndex || digits != strconv.Itoa(index) {
			return segment, fmt.Errorf("needs :eq(n) with n from 0 to %d", maxSelectorIndex)
		}
		segment.index = index
		part = part[:at]
	}
	if part != "" {
		if !selectorName(part) {
			return segment, fmt.Errorf("needs a class name of letters, digits, _ $ . : -")
		}
		segment.class = part
	}
	if segment.class == "" && segment.index < 0 && segment.entry == "" {
		return segment, fmt.Errorf("is empty")
	}
	return segment, nil
}

// compileSelector turns a rule selector into an RE2 pattern over captured selectors.
func compileSelector(value string) (string, error) {
	rooted, segments, err := parseSelector(value)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if rooted {
		out.WriteString("^[[]root[]]")
	}
	// Without [root] the pattern is unanchored at the start: every captured
	// segment follows a ">", so the literal ">" that opens the first segment
	// lines the match up with a segment boundary.
	for _, s := range segments {
		if s.wildcard {
			out.WriteString("(?:>[^>]*)*")
			continue
		}
		out.WriteString(">")
		if s.class == "" {
			out.WriteString("[^>#]*")
		} else {
			out.WriteString(literal(s.class))
		}
		if s.index >= 0 {
			out.WriteString(":eq[(]" + strconv.Itoa(s.index) + "[)]")
		} else {
			// Any index or none, but never a longer class name with the same prefix.
			out.WriteString("(?::eq[(][0-9]+[)])?")
		}
		if s.entry != "" {
			out.WriteString("#" + literal(s.entry))
		} else {
			out.WriteString("(?:#[^>]*)?")
		}
	}
	out.WriteString("$")
	return out.String(), nil
}

// literal writes a validated name so RE2 reads every character literally.
// Names hold only letters, digits and _ $ . : -, of which only . and $ are
// RE2 metacharacters; they become one-character classes.
func literal(name string) string {
	var out strings.Builder
	for _, r := range name {
		switch r {
		case '.':
			out.WriteString("[.]")
		case '$':
			out.WriteString("[$]")
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}
