package main

import (
	"maps"
	"slices"
	"unicode/utf8"
)

// Known structured fields of the live v1 event schema. Anything else is
// stripped and counted before storage; normalize_test checks these sets
// against spec/schema/v1 so they cannot drift.
var (
	eventFields   = fieldSet("event_id", "event", "type", "timestamp", "anonymous_id", "user_id", "previous_id", "session_id", "properties", "screen", "context", "network", "element")
	screenFields  = fieldSet("name", "seq", "previous")
	contextFields = fieldSet("app", "device", "os", "screen", "network", "locale", "sdk")
	networkFields = fieldSet("method", "path", "status", "duration_ms")
	elementFields = fieldSet("selector", "nodes", "path_id", "x_dp", "y_dp", "bounds", "interaction")
	boundsFields  = fieldSet("x", "y", "w", "h")
	nodeFields    = fieldSet("class", "res_id", "a11y_label", "text", "index")

	// Known fields of each context object mapped to their truncation limit in
	// code points; 0 marks fields that are not free-form text.
	contextObjectFields = map[string]map[string]int{
		"app":     {"id": 255, "version": 255, "build": 255},
		"device":  {"model": 255, "manufacturer": 255, "id": 0},
		"os":      {"name": 255, "version": 255},
		"screen":  {"width": 0, "height": 0, "density": 0},
		"network": {"type": 255, "carrier": 255},
		"sdk":     {"name": 255, "version": 255},
	}
)

const (
	maxStringChars   = 255
	maxNodeTextChars = 64
	maxMethodChars   = 16
	maxPathChars     = 1024
	nodesWithText    = 4
)

func fieldSet(names ...string) map[string]int {
	set := make(map[string]int, len(names))
	for _, name := range names {
		set[name] = 0
	}
	return set
}

// normalizeEvent truncates free-form strings and property names to their
// schema limits in place and strips unknown structured fields. It returns how
// many fields were stripped. Values of the wrong type are left for the
// validator to reject.
func normalizeEvent(event map[string]any) int {
	stripped := stripUnknown(event, eventFields)
	truncateField(event, "event", maxStringChars)
	truncateField(event, "user_id", maxStringChars)
	truncateField(event, "previous_id", maxStringChars)
	if properties, ok := event["properties"].(map[string]any); ok {
		event["properties"] = truncateProperties(properties)
	}
	if screen, ok := event["screen"].(map[string]any); ok {
		stripped += stripUnknown(screen, screenFields)
		truncateField(screen, "name", maxStringChars)
		truncateField(screen, "previous", maxStringChars)
	}
	if context, ok := event["context"].(map[string]any); ok {
		stripped += normalizeContext(context)
	}
	if network, ok := event["network"].(map[string]any); ok {
		stripped += stripUnknown(network, networkFields)
		truncateField(network, "method", maxMethodChars)
		truncateField(network, "path", maxPathChars)
	}
	if element, ok := event["element"].(map[string]any); ok {
		stripped += normalizeElement(element)
	}
	return stripped
}

func normalizeContext(context map[string]any) int {
	stripped := stripUnknown(context, contextFields)
	truncateField(context, "locale", maxStringChars)
	for name, fields := range contextObjectFields {
		object, ok := context[name].(map[string]any)
		if !ok {
			continue
		}
		stripped += stripUnknown(object, fields)
		for field, limit := range fields {
			if limit > 0 {
				truncateField(object, field, limit)
			}
		}
	}
	return stripped
}

func normalizeElement(element map[string]any) int {
	stripped := stripUnknown(element, elementFields)
	truncateField(element, "selector", maxStringChars)
	truncateField(element, "path_id", maxStringChars)
	if bounds, ok := element["bounds"].(map[string]any); ok {
		stripped += stripUnknown(bounds, boundsFields)
	}
	nodes, _ := element["nodes"].([]any)
	for index, value := range nodes {
		node, ok := value.(map[string]any)
		if !ok {
			continue
		}
		stripped += stripUnknown(node, nodeFields)
		truncateField(node, "class", maxStringChars)
		truncateField(node, "res_id", maxStringChars)
		truncateField(node, "a11y_label", maxNodeTextChars)
		if index < nodesWithText {
			truncateField(node, "text", maxNodeTextChars)
		}
	}
	return stripped
}

func stripUnknown(object map[string]any, known map[string]int) int {
	stripped := 0
	for key := range object {
		if _, ok := known[key]; !ok {
			delete(object, key)
			stripped++
		}
	}
	return stripped
}

func truncateField(object map[string]any, key string, limit int) {
	if value, ok := object[key].(string); ok {
		object[key] = truncateChars(value, limit)
	}
}

// truncateProperties truncates names and string values. When two names
// collide after truncation, the first in sorted order wins, so the result does
// not depend on map iteration order.
func truncateProperties(properties map[string]any) map[string]any {
	needsRename := false
	for key, value := range properties {
		if text, ok := value.(string); ok {
			properties[key] = truncateChars(text, maxStringChars)
		}
		if utf8.RuneCountInString(key) > maxStringChars {
			needsRename = true
		}
	}
	if !needsRename {
		return properties
	}
	renamed := make(map[string]any, len(properties))
	for _, key := range slices.Sorted(maps.Keys(properties)) {
		name := truncateChars(key, maxStringChars)
		if _, exists := renamed[name]; !exists {
			renamed[name] = properties[key]
		}
	}
	return renamed
}

// truncateChars keeps at most limit Unicode code points.
func truncateChars(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	count := 0
	for index := range value {
		if count == limit {
			return value[:index]
		}
		count++
	}
	return value
}
