package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

const clickHouseTime = "2006-01-02 15:04:05.000"

// eventRow is one path.events row in JSONEachRow form. Columns follow
// deploy/clickhouse/migrations; nil pointers become NULL.
type eventRow struct {
	EventID         string  `json:"event_id"`
	ProjectID       string  `json:"project_id"`
	Event           string  `json:"event"`
	Type            string  `json:"type"`
	Timestamp       string  `json:"timestamp"`
	ClientTimestamp string  `json:"client_timestamp"`
	ReceivedAt      string  `json:"received_at"`
	AnonymousID     string  `json:"anonymous_id"`
	UserID          *string `json:"user_id"`
	PreviousID      *string `json:"previous_id"`
	PersonID        string  `json:"person_id"`
	SessionID       string  `json:"session_id"`
	Properties      string  `json:"properties"`

	ScreenName     string  `json:"screen_name"`
	ScreenSeq      uint64  `json:"screen_seq"`
	PreviousScreen *string `json:"previous_screen"`
	ScreenWidth    float64 `json:"screen_width"`
	ScreenHeight   float64 `json:"screen_height"`
	ScreenDensity  float64 `json:"screen_density"`
	elementColumns         // Embedded so JSON flattens the element_* columns.

	NetworkType       string   `json:"network_type"`
	NetworkCarrier    string   `json:"network_carrier"`
	NetworkMethod     string   `json:"network_method"`
	NetworkPath       string   `json:"network_path"`
	NetworkStatus     *uint16  `json:"network_status"`
	NetworkDurationMS *float64 `json:"network_duration_ms"`

	AppID              string `json:"app_id"`
	AppVersion         string `json:"app_version"`
	AppBuild           string `json:"app_build"`
	OSName             string `json:"os_name"`
	OSVersion          string `json:"os_version"`
	DeviceID           string `json:"device_id"`
	DeviceModel        string `json:"device_model"`
	DeviceManufacturer string `json:"device_manufacturer"`
	Locale             string `json:"locale"`
	SDKName            string `json:"sdk_name"`
	SDKVersion         string `json:"sdk_version"`
}

type elementColumns struct {
	ElementSelector    string   `json:"element_selector"`
	ElementPathID      *string  `json:"element_path_id"`
	ElementInteraction string   `json:"element_interaction"`
	ElementNodes       string   `json:"element_nodes"`
	ElementXDP         *float64 `json:"element_x_dp"`
	ElementYDP         *float64 `json:"element_y_dp"`
	ElementBoundsX     *float64 `json:"element_bounds_x"`
	ElementBoundsY     *float64 `json:"element_bounds_y"`
	ElementBoundsW     *float64 `json:"element_bounds_w"`
	ElementBoundsH     *float64 `json:"element_bounds_h"`
	ElementTargetClass string   `json:"element_target_class"`
	ElementTargetResID *string  `json:"element_target_res_id"`
	ElementTargetText  *string  `json:"element_target_text"`
}

type rowTimes struct {
	corrected, client, received time.Time
}

func formatTime(value time.Time) string {
	return value.UTC().Format(clickHouseTime)
}

// buildEventRow maps an event that already passed spec validation, so field
// types are known and lookups cannot fail.
func buildEventRow(event map[string]any, projectID, personID string, times rowTimes) (eventRow, error) {
	properties, err := marshalJSON(event["properties"])
	if err != nil {
		return eventRow{}, err
	}
	screen := object(event, "screen")
	context := object(event, "context")
	app, device, osInfo := object(context, "app"), object(context, "device"), object(context, "os")
	display, network, sdk := object(context, "screen"), object(context, "network"), object(context, "sdk")
	row := eventRow{
		EventID:            strings.ToLower(text(event, "event_id")),
		ProjectID:          projectID,
		Event:              text(event, "event"),
		Type:               text(event, "type"),
		Timestamp:          formatTime(times.corrected),
		ClientTimestamp:    formatTime(times.client),
		ReceivedAt:         formatTime(times.received),
		AnonymousID:        strings.ToLower(text(event, "anonymous_id")),
		UserID:             optionalText(event, "user_id"),
		PreviousID:         optionalText(event, "previous_id"),
		PersonID:           personID,
		SessionID:          strings.ToLower(text(event, "session_id")),
		Properties:         properties,
		ScreenName:         text(screen, "name"),
		ScreenSeq:          uint64(number(screen, "seq")),
		PreviousScreen:     optionalText(screen, "previous"),
		ScreenWidth:        number(display, "width"),
		ScreenHeight:       number(display, "height"),
		ScreenDensity:      number(display, "density"),
		NetworkType:        text(network, "type"),
		NetworkCarrier:     text(network, "carrier"),
		AppID:              text(app, "id"),
		AppVersion:         text(app, "version"),
		AppBuild:           text(app, "build"),
		OSName:             text(osInfo, "name"),
		OSVersion:          text(osInfo, "version"),
		DeviceID:           strings.ToLower(text(device, "id")),
		DeviceModel:        text(device, "model"),
		DeviceManufacturer: text(device, "manufacturer"),
		Locale:             text(context, "locale"),
		SDKName:            text(sdk, "name"),
		SDKVersion:         text(sdk, "version"),
	}
	if request := object(event, "network"); request != nil {
		status := uint16(number(request, "status"))
		duration := number(request, "duration_ms")
		row.NetworkMethod, row.NetworkPath = text(request, "method"), text(request, "path")
		row.NetworkStatus, row.NetworkDurationMS = &status, &duration
	}
	if element := object(event, "element"); element != nil {
		if row.elementColumns, err = buildElementColumns(element); err != nil {
			return eventRow{}, err
		}
	}
	return row, nil
}

func buildElementColumns(element map[string]any) (elementColumns, error) {
	nodes, err := marshalJSON(element["nodes"])
	if err != nil {
		return elementColumns{}, err
	}
	bounds := object(element, "bounds")
	columns := elementColumns{
		ElementSelector:    text(element, "selector"),
		ElementPathID:      optionalText(element, "path_id"),
		ElementInteraction: text(element, "interaction"),
		ElementNodes:       nodes,
		ElementXDP:         optionalNumber(element, "x_dp"),
		ElementYDP:         optionalNumber(element, "y_dp"),
		ElementBoundsX:     optionalNumber(bounds, "x"),
		ElementBoundsY:     optionalNumber(bounds, "y"),
		ElementBoundsW:     optionalNumber(bounds, "w"),
		ElementBoundsH:     optionalNumber(bounds, "h"),
	}
	if list, _ := element["nodes"].([]any); len(list) > 0 {
		target, _ := list[0].(map[string]any)
		columns.ElementTargetClass = text(target, "class")
		columns.ElementTargetResID = optionalText(target, "res_id")
		columns.ElementTargetText = optionalText(target, "text")
	}
	return columns, nil
}

// marshalJSON encodes without HTML escaping so stored JSON keeps the SDK's text.
func marshalJSON(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}

func object(parent map[string]any, key string) map[string]any {
	value, _ := parent[key].(map[string]any)
	return value
}

func text(parent map[string]any, key string) string {
	value, _ := parent[key].(string)
	return value
}

func optionalText(parent map[string]any, key string) *string {
	value, ok := parent[key].(string)
	if !ok {
		return nil
	}
	return &value
}

func number(parent map[string]any, key string) float64 {
	value, _ := parent[key].(json.Number)
	parsed, _ := value.Float64()
	return parsed
}

func optionalNumber(parent map[string]any, key string) *float64 {
	if _, ok := parent[key].(json.Number); !ok {
		return nil
	}
	value := number(parent, key)
	return &value
}
