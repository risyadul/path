package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/risyadul/path/spec"
)

const (
	maxEventBytes   = 1_000_000
	maxReasonChars  = 255
	maxEventIDChars = 255
	// Mirrors event.json properties.maxProperties.
	maxEventProperties = 254
)

type eventResult struct {
	Index   int    `json:"index"`
	EventID string `json:"event_id,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

// batchRows collects the rows of every valid event in a batch.
type batchRows struct {
	projectID string
	batchID   string
	events    []eventRow
	identityRows
}

type batchContext struct {
	projectID  string
	receivedAt time.Time
	skew       time.Duration
}

// processEvents validates every entry independently and returns one result
// per index; valid events get "accepted" until the store says otherwise. It
// clears each entry of raws once processed so the raw JSON can be collected
// while the rows are stored.
func processEvents(ctx batchContext, raws []json.RawMessage) ([]eventResult, batchRows, int) {
	results := make([]eventResult, len(raws))
	rows := batchRows{projectID: ctx.projectID}
	stripped := 0
	for index, raw := range raws {
		raws[index] = nil
		result, row, identity, unknown := processEvent(ctx, raw)
		result.Index = index
		results[index] = result
		stripped += unknown
		if result.Status != "accepted" {
			continue
		}
		rows.events = append(rows.events, row)
		rows.distinctIDs = append(rows.distinctIDs, identity.distinctIDs...)
		rows.overrides = append(rows.overrides, identity.overrides...)
	}
	return results, rows, stripped
}

func processEvent(ctx batchContext, raw json.RawMessage) (eventResult, eventRow, identityRows, int) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return drop("", "invalid_event: malformed JSON"), eventRow{}, identityRows{}, 0
	}
	event, isObject := value.(map[string]any)
	eventID := ""
	if isObject {
		eventID = resultEventID(event)
	}
	if len(raw) > maxEventBytes {
		return drop(eventID, "event_too_large"), eventRow{}, identityRows{}, 0
	}
	stripped := 0
	if isObject {
		stripped = normalizeEvent(event)
	}
	// After normalization, so names that merge when truncated count once.
	if reason := checkProperties(event); reason != "" {
		return drop(eventID, reason), eventRow{}, identityRows{}, stripped
	}
	if err := spec.ValidateValue(spec.KindEvent, value); err != nil {
		reason := "invalid_event: " + strings.TrimPrefix(err.Error(), "validate event: ")
		return drop(eventID, reason), eventRow{}, identityRows{}, stripped
	}
	row, identity, reason := mapEvent(ctx, event)
	if reason != "" {
		return drop(eventID, reason), eventRow{}, identityRows{}, stripped
	}
	return eventResult{EventID: eventID, Status: "accepted"}, row, identity, stripped
}

func mapEvent(ctx batchContext, event map[string]any) (eventRow, identityRows, string) {
	client, err := time.Parse(time.RFC3339Nano, text(event, "timestamp"))
	if err != nil {
		return eventRow{}, identityRows{}, "invalid_event: timestamp"
	}
	corrected, reason := correctTimestamp(client, ctx.skew, ctx.receivedAt)
	if reason != "" {
		return eventRow{}, identityRows{}, reason
	}
	userID := text(event, "user_id")
	personID, err := personIDFor(ctx.projectID, userID, text(event, "anonymous_id"))
	if err != nil {
		return eventRow{}, identityRows{}, "invalid_event: identity"
	}
	times := rowTimes{corrected: corrected, client: client, received: ctx.receivedAt}
	row, err := buildEventRow(event, ctx.projectID, personID, times)
	if err != nil {
		return eventRow{}, identityRows{}, "invalid_event: unencodable"
	}
	identity, err := identityFor(identityInput{
		projectID:   ctx.projectID,
		eventType:   row.Type,
		anonymousID: row.AnonymousID,
		userID:      userID,
		previousID:  text(event, "previous_id"),
		personID:    personID,
		updatedAt:   row.Timestamp,
	})
	if err != nil {
		return eventRow{}, identityRows{}, "invalid_event: identity"
	}
	return row, identity, ""
}

// checkProperties rejects property counts and value types the schema forbids
// before schema validation, which would allocate an error for every bad value.
// It stops at the first problem, in key order so the reason is stable.
func checkProperties(event map[string]any) string {
	properties, ok := event["properties"].(map[string]any)
	if !ok {
		return ""
	}
	if len(properties) > maxEventProperties {
		return fmt.Sprintf("invalid_event: properties has more than %d keys", maxEventProperties)
	}
	for _, key := range slices.Sorted(maps.Keys(properties)) {
		if _, ok := properties[key].(string); !ok {
			return "invalid_event: property value at JSON Pointer " + strconv.Quote(propertyPointer(key)) + " must be a string"
		}
	}
	return ""
}

var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func propertyPointer(key string) string {
	return "/properties/" + pointerEscaper.Replace(key)
}

func resultEventID(event map[string]any) string {
	id, _ := event["event_id"].(string)
	if len(id) > maxEventIDChars {
		return ""
	}
	return id
}

func drop(eventID, reason string) eventResult {
	return eventResult{EventID: eventID, Status: "drop", Reason: truncateChars(reason, maxReasonChars)}
}
