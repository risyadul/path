package main

import (
	"encoding/json"
	"time"
)

// event is the API representation of a stored event. Fields tagged omitempty
// are only filled by the detail endpoint.
type event struct {
	EventID             string          `json:"event_id"`
	Event               string          `json:"event"`
	Type                string          `json:"type"`
	Timestamp           string          `json:"timestamp"`
	ClientTimestamp     *string         `json:"client_timestamp,omitempty"`
	ReceivedAt          string          `json:"received_at"`
	AnonymousID         string          `json:"anonymous_id"`
	UserID              *string         `json:"user_id"`
	PersonID            string          `json:"person_id"`
	SessionID           string          `json:"session_id"`
	Screen              eventScreen     `json:"screen"`
	Properties          json.RawMessage `json:"properties"`
	PropertiesTruncated bool            `json:"properties_truncated,omitempty"`
	Context             eventContext    `json:"context"`
	Element             *element        `json:"element"`
	Network             *networkCall    `json:"network"`

	receivedAtMs int64
	timestampMs  int64
	// afterCursor is set on live rows newer than the request's cursor.
	afterCursor bool
}

type eventScreen struct {
	Name     *string `json:"name"`
	Seq      *uint64 `json:"seq"`
	Previous *string `json:"previous"`
}

type eventContext struct {
	App     contextApp     `json:"app"`
	OS      contextOS      `json:"os"`
	Device  contextDevice  `json:"device"`
	Network contextNetwork `json:"network"`
	Locale  *string        `json:"locale"`
	SDK     contextSDK     `json:"sdk"`
	Screen  *contextScreen `json:"screen,omitempty"`
}

type contextApp struct {
	ID      *string `json:"id,omitempty"`
	Version *string `json:"version"`
	Build   *string `json:"build"`
}

type contextOS struct {
	Name    *string `json:"name"`
	Version *string `json:"version"`
}

type contextDevice struct {
	ID           *string `json:"id,omitempty"`
	Model        *string `json:"model"`
	Manufacturer *string `json:"manufacturer"`
}

type contextNetwork struct {
	Type    *string `json:"type"`
	Carrier *string `json:"carrier"`
}

type contextSDK struct {
	Name    *string `json:"name"`
	Version *string `json:"version"`
}

type contextScreen struct {
	Width   *float64 `json:"width"`
	Height  *float64 `json:"height"`
	Density *float64 `json:"density"`
}

type networkCall struct {
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Status     *int     `json:"status"`
	DurationMs *float64 `json:"duration_ms"`
}

// eventRow is one JSONEachRow line from the event queries in events_query.go.
type eventRow struct {
	EventID             string   `json:"event_id"`
	Event               string   `json:"event"`
	Type                string   `json:"type"`
	TimestampMs         int64    `json:"timestamp_ms"`
	ClientTimestampMs   *int64   `json:"client_timestamp_ms"`
	ReceivedAtMs        int64    `json:"received_at_ms"`
	AnonymousID         string   `json:"anonymous_id"`
	UserID              *string  `json:"user_id"`
	PersonID            string   `json:"person_id"`
	SessionID           string   `json:"session_id"`
	ScreenName          string   `json:"screen_name"`
	ScreenSeq           *uint64  `json:"screen_seq"`
	PreviousScreen      *string  `json:"previous_screen"`
	Properties          string   `json:"properties_json"`
	PropertiesTruncated bool     `json:"properties_truncated"`
	AppID               *string  `json:"app_id"`
	AppVersion          string   `json:"app_version"`
	AppBuild            string   `json:"app_build"`
	OSName              string   `json:"os_name"`
	OSVersion           string   `json:"os_version"`
	DeviceID            *string  `json:"device_id"`
	DeviceModel         string   `json:"device_model"`
	DeviceManufacturer  string   `json:"device_manufacturer"`
	NetworkType         string   `json:"network_type"`
	NetworkCarrier      string   `json:"network_carrier"`
	Locale              string   `json:"locale"`
	SDKName             string   `json:"sdk_name"`
	SDKVersion          string   `json:"sdk_version"`
	ScreenWidth         *float64 `json:"screen_width"`
	ScreenHeight        *float64 `json:"screen_height"`
	ScreenDensity       *float64 `json:"screen_density"`
	NetworkMethod       string   `json:"network_method"`
	NetworkPath         string   `json:"network_path"`
	NetworkStatus       *int     `json:"network_status"`
	NetworkDurationMs   *float64 `json:"network_duration_ms"`
	AfterCursor         bool     `json:"after_cursor"`
	elementRow
}

func (row eventRow) toEvent(full bool) event {
	properties := json.RawMessage(row.Properties)
	if row.PropertiesTruncated || !json.Valid(properties) {
		properties = json.RawMessage("{}")
	}
	e := event{
		EventID:             row.EventID,
		Event:               row.Event,
		Type:                row.Type,
		Timestamp:           formatMillis(row.TimestampMs),
		ReceivedAt:          formatMillis(row.ReceivedAtMs),
		AnonymousID:         row.AnonymousID,
		UserID:              row.UserID,
		PersonID:            row.PersonID,
		SessionID:           row.SessionID,
		Screen:              eventScreen{Name: nonEmpty(row.ScreenName), Seq: row.ScreenSeq, Previous: row.PreviousScreen},
		Properties:          properties,
		PropertiesTruncated: row.PropertiesTruncated,
		Context: eventContext{
			App:     contextApp{Version: nonEmpty(row.AppVersion), Build: nonEmpty(row.AppBuild)},
			OS:      contextOS{Name: nonEmpty(row.OSName), Version: nonEmpty(row.OSVersion)},
			Device:  contextDevice{Model: nonEmpty(row.DeviceModel), Manufacturer: nonEmpty(row.DeviceManufacturer)},
			Network: contextNetwork{Type: nonEmpty(row.NetworkType), Carrier: nonEmpty(row.NetworkCarrier)},
			Locale:  nonEmpty(row.Locale),
			SDK:     contextSDK{Name: nonEmpty(row.SDKName), Version: nonEmpty(row.SDKVersion)},
		},
		Element:      row.elementRow.toElement(full),
		receivedAtMs: row.ReceivedAtMs,
		timestampMs:  row.TimestampMs,
		afterCursor:  row.AfterCursor,
	}
	if row.NetworkMethod != "" {
		e.Network = &networkCall{Method: row.NetworkMethod, Path: row.NetworkPath, Status: row.NetworkStatus, DurationMs: row.NetworkDurationMs}
	}
	if full {
		if row.ClientTimestampMs != nil {
			formatted := formatMillis(*row.ClientTimestampMs)
			e.ClientTimestamp = &formatted
		}
		e.Context.App.ID = nonEmptyPtr(row.AppID)
		e.Context.Device.ID = nonEmptyPtr(row.DeviceID)
		e.Context.Screen = &contextScreen{Width: row.ScreenWidth, Height: row.ScreenHeight, Density: row.ScreenDensity}
	}
	return e
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

func nonEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func nonEmptyPtr(value *string) *string {
	if value == nil {
		return nil
	}
	return nonEmpty(*value)
}
