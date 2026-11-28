package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
)

// eventRef is what an insights series, funnel step or retention event
// counts: events with a stored name, or the events a defined event's rule
// matches. Defined events are loaded from Postgres after validation
// (api.resolveEventRefs) and compiled into the query as a predicate.
type eventRef struct {
	event     string
	definedID string
	defined   *definedEvent
}

// newEventRef checks that exactly one of event and definedID is set. field
// names the series, step or retention event in messages; eventField the
// name's own field.
func newEventRef(event, definedID, field, eventField string) (eventRef, error) {
	switch {
	case event != "" && definedID != "":
		return eventRef{}, invalid("%s must name an event or a defined_event_id, not both.", field)
	case definedID != "":
		id, ok := canonicalUUID(definedID)
		if !ok {
			return eventRef{}, invalid("%s.defined_event_id must be a UUID.", field)
		}
		return eventRef{definedID: id}, nil
	default:
		if err := validateEvent(event, eventField); err != nil {
			return eventRef{}, invalid("%s must be 1 to %d characters, or set %s.defined_event_id instead.", eventField, maxNameLength, field)
		}
		return eventRef{event: event}, nil
	}
}

// name is the event name, or the defined event's name once resolved.
func (r eventRef) name() string {
	if r.defined != nil {
		return r.defined.Name
	}
	return r.event
}

// definedEventID is the defined event's ID for responses, or nil.
func (r eventRef) definedEventID() *string {
	if r.definedID == "" {
		return nil
	}
	id := r.definedID
	return &id
}

// sql returns the condition that selects the referenced events.
func (r eventRef) sql(p *sqlParams) string {
	if r.defined != nil {
		return r.defined.rule.sql(p)
	}
	return "event = " + p.bind("String", r.event)
}

// eventField is a retention event: a name string, or an object with
// event or defined_event_id.
type eventField struct {
	ref eventRef
	raw struct {
		Event          string `json:"event"`
		DefinedEventID string `json:"defined_event_id"`
	}
	set bool
}

func namedEvent(name string) eventField {
	f := eventField{set: true}
	f.raw.Event = name
	return f
}

func (f *eventField) UnmarshalJSON(data []byte) error {
	f.set = true
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		return json.Unmarshal(trimmed, &f.raw.Event)
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	return decoder.Decode(&f.raw)
}

func (f eventField) validate(field string) (eventRef, error) {
	if !f.set {
		return eventRef{}, invalid("%s is required.", field)
	}
	return newEventRef(f.raw.Event, f.raw.DefinedEventID, field, field)
}

// eventRefQuery is a validated query whose event references can be resolved.
type eventRefQuery interface {
	eventRefs() []*eventRef
}

// resolveEventRefs loads every defined event a query references. An unknown
// ID (or one from another project) is a 400 naming the ID.
func (a *api) resolveEventRefs(ctx context.Context, projectID string, refs []*eventRef) error {
	var ids []string
	for _, ref := range refs {
		if ref.definedID != "" && !slices.Contains(ids, ref.definedID) {
			ids = append(ids, ref.definedID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := a.definedEvents.DefinedEventsByID(ctx, projectID, ids)
	if err != nil {
		return err
	}
	byID := make(map[string]*definedEvent, len(found))
	for i := range found {
		byID[found[i].ID] = &found[i]
	}
	for _, ref := range refs {
		if ref.definedID == "" {
			continue
		}
		defined, ok := byID[ref.definedID]
		if !ok {
			return invalid("defined event %s does not exist in this project.", ref.definedID)
		}
		ref.defined = defined
	}
	return nil
}
