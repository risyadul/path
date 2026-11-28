package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

type scriptedReader struct {
	queries   []clickhouse.ReadQuery
	results   [][]string
	deadlines []time.Duration
}

func (r *scriptedReader) ReadRows(ctx context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error {
	r.queries = append(r.queries, q)
	if deadline, ok := ctx.Deadline(); ok {
		r.deadlines = append(r.deadlines, time.Until(deadline))
	}
	result := r.results[0]
	r.results = r.results[1:]
	for _, line := range result {
		if err := row(json.RawMessage(line)); err != nil {
			return err
		}
	}
	return nil
}

const autocaptureRow = `{"event_id":"019bc460-d00a-7000-8000-000000000000","event":"$autocapture","type":"autocapture",
"timestamp_ms":1795000000123,"received_at_ms":1795000000500,"anonymous_id":"019bc460-0000-7000-8000-00000000000a",
"user_id":null,"person_id":"019bc460-0000-7000-8000-0000000000aa","session_id":"019bc460-0000-7000-8000-0000000000bb",
"screen_name":"Checkout","screen_seq":4,"previous_screen":"Cart","properties_json":"{\"plan\":\"pro\"}","properties_truncated":false,
"app_version":"5.2.0","app_build":"520","os_name":"Android","os_version":"15","device_model":"22071212AG","device_manufacturer":"Xiaomi",
"network_type":"wifi","network_carrier":"","locale":"id-ID","sdk_name":"path-android","sdk_version":"0.1.0",
"network_method":"","network_path":"","network_status":null,"network_duration_ms":null,
"element_selector":"Button#pay","element_path_id":"a1b2","element_interaction":"tap","element_target_class":"android.widget.Button",
"element_target_res_id":"pay","element_target_text":"Pay","element_x_dp":120.5,"element_y_dp":640}`

const networkRow = `{"event_id":"019bc460-d00b-7000-8000-000000000000","event":"$network","type":"track",
"timestamp_ms":1795000000000,"received_at_ms":1795000000000,"anonymous_id":"019bc460-0000-7000-8000-00000000000a",
"user_id":"u-42","person_id":"019bc460-0000-7000-8000-0000000000cc","session_id":"019bc460-0000-7000-8000-0000000000bb",
"screen_name":"","screen_seq":null,"previous_screen":null,"properties_json":"","properties_truncated":true,
"app_version":"","app_build":"","os_name":"","os_version":"","device_model":"","device_manufacturer":"",
"network_type":"","network_carrier":"","locale":"","sdk_name":"","sdk_version":"",
"network_method":"POST","network_path":"/v1/orders/:id","network_status":201,"network_duration_ms":84.5,
"element_selector":"","element_path_id":"","element_interaction":"","element_target_class":"","element_target_res_id":"",
"element_target_text":null,"element_x_dp":null,"element_y_dp":null}`

func TestLiveEventsQuery(t *testing.T) {
	reader := &scriptedReader{results: [][]string{
		{autocaptureRow, networkRow},
		{`{"source_person_id":"019bc460-0000-7000-8000-0000000000aa","canonical_person_id":"019bc460-0000-7000-8000-0000000000dd"}`},
	}}
	store := clickHouseEvents{client: reader}
	after := &liveCursor{receivedAtMs: 1_794_999_999_000, eventID: "019bc460-d009-7000-8000-000000000000"}
	events, err := store.LiveEvents(t.Context(), testProjectID, after, 50)
	if err != nil {
		t.Fatal(err)
	}

	live := reader.queries[0]
	for _, want := range []string{"LIMIT 1 BY event_id", "(received_at, event_id) > (fromUnixTimestamp64Milli({after_ms:Int64}, 'UTC'), {after_event_id:UUID})) AS after_cursor",
		"received_at > fromUnixTimestamp64Milli({overlap_ms:Int64}, 'UTC')",
		"ORDER BY after_cursor DESC, received_at ASC, event_id ASC", "ORDER BY received_at_ms ASC, event_id ASC",
		"project_id = {project_id:UUID}", "FORMAT JSONEachRow", "element_selector"} {
		if !strings.Contains(live.SQL, want) {
			t.Errorf("live SQL lacks %q", want)
		}
	}
	if strings.Contains(live.SQL, " AS event_id") || strings.Contains(live.SQL, " AS properties,") {
		t.Fatal("an alias shadows a column used in WHERE, ORDER BY or LIMIT BY")
	}
	if strings.Contains(live.SQL, testProjectID) || strings.Contains(live.SQL, after.eventID) {
		t.Fatal("values were interpolated into SQL")
	}
	if live.Params["project_id"] != testProjectID || live.Params["limit"] != "50" || live.Params["after_ms"] != "1794999999000" ||
		live.Params["after_event_id"] != after.eventID || live.Params["overlap_ms"] != "1794999994000" {
		t.Fatalf("unexpected parameters %v", live.Params)
	}
	if live.Settings["readonly"] != "2" || live.Settings["cancel_http_readonly_queries_on_client_close"] != "1" ||
		live.Settings["max_result_rows"] != "200" || live.Settings["result_overflow_mode"] != "throw" ||
		live.Settings["max_execution_time"] != "10" || live.Settings["timeout_overflow_mode"] != "throw" {
		t.Fatalf("unexpected settings %v", live.Settings)
	}
	if len(reader.deadlines) != 2 || reader.deadlines[0] > queryTimeout || reader.deadlines[0] < queryTimeout-time.Second {
		t.Fatalf("queries ran without the %v deadline: %v", queryTimeout, reader.deadlines)
	}
	if overrides := reader.queries[1]; overrides.Params["person_ids"] !=
		"['019bc460-0000-7000-8000-0000000000aa','019bc460-0000-7000-8000-0000000000cc']" {
		t.Fatalf("override lookup parameters %v", overrides.Params)
	}

	got, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"event_id":"019bc460-d00a-7000-8000-000000000000","event":"$autocapture","type":"autocapture",` +
		`"timestamp":"2026-11-18T11:06:40.123Z","received_at":"2026-11-18T11:06:40.500Z",` +
		`"anonymous_id":"019bc460-0000-7000-8000-00000000000a","user_id":null,"person_id":"019bc460-0000-7000-8000-0000000000dd",` +
		`"session_id":"019bc460-0000-7000-8000-0000000000bb","screen":{"name":"Checkout","seq":4,"previous":"Cart"},` +
		`"properties":{"plan":"pro"},"context":{"app":{"version":"5.2.0","build":"520"},"os":{"name":"Android","version":"15"},` +
		`"device":{"model":"22071212AG","manufacturer":"Xiaomi"},"network":{"type":"wifi","carrier":null},"locale":"id-ID",` +
		`"sdk":{"name":"path-android","version":"0.1.0"}},"element":{"selector":"Button#pay","path_id":"a1b2","interaction":"tap",` +
		`"target":{"class":"android.widget.Button","res_id":"pay","text":"Pay"},"x_dp":120.5,"y_dp":640},"network":null},` +
		`{"event_id":"019bc460-d00b-7000-8000-000000000000","event":"$network","type":"track",` +
		`"timestamp":"2026-11-18T11:06:40.000Z","received_at":"2026-11-18T11:06:40.000Z",` +
		`"anonymous_id":"019bc460-0000-7000-8000-00000000000a","user_id":"u-42","person_id":"019bc460-0000-7000-8000-0000000000cc",` +
		`"session_id":"019bc460-0000-7000-8000-0000000000bb","screen":{"name":null,"seq":null,"previous":null},` +
		`"properties":{},"properties_truncated":true,"context":{"app":{"version":null,"build":null},"os":{"name":null,"version":null},` +
		`"device":{"model":null,"manufacturer":null},"network":{"type":null,"carrier":null},"locale":null,` +
		`"sdk":{"name":null,"version":null}},"element":null,"network":{"method":"POST","path":"/v1/orders/:id","status":201,"duration_ms":84.5}}]`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if events[0].receivedAtMs != 1_795_000_000_500 {
		t.Fatal("receivedAtMs was not kept for the cursor")
	}
}

func TestLiveEventsQueryWithoutCursor(t *testing.T) {
	reader := &scriptedReader{results: [][]string{{}}}
	events, err := clickHouseEvents{client: reader}.LiveEvents(t.Context(), testProjectID, nil, 100)
	if err != nil || len(events) != 0 || events == nil {
		t.Fatalf("got %v, %v", events, err)
	}
	if !strings.Contains(reader.queries[0].SQL, "ORDER BY received_at DESC, event_id DESC") {
		t.Fatal("live events without a cursor must come newest first")
	}
	if len(reader.queries) != 1 || strings.Contains(reader.queries[0].SQL, "after_ms") {
		t.Fatal("query without a cursor filtered on one, or looked up overrides for no events")
	}
}

func TestEventDetailQuery(t *testing.T) {
	detail := strings.TrimSuffix(autocaptureRow, "}") + `,"client_timestamp_ms":1795000000100,"app_id":"com.example.app",
"device_id":"dev-1","screen_width":393,"screen_height":873,"screen_density":2.75,
"element_nodes":"[{\"class\":\"android.widget.Button\",\"text\":\"Pay\"}]","element_bounds_x":10,"element_bounds_y":600,"element_bounds_w":220,"element_bounds_h":48}`
	reader := &scriptedReader{results: [][]string{{detail}, {}}}
	found, err := clickHouseEvents{client: reader}.Event(t.Context(), testProjectID, liveEventA)
	if err != nil {
		t.Fatal(err)
	}
	if reader.queries[0].Params["event_id"] != liveEventA || !strings.Contains(reader.queries[0].SQL, "element_nodes") {
		t.Fatalf("unexpected detail query %+v", reader.queries[0])
	}
	got, _ := json.Marshal(found)
	for _, want := range []string{`"client_timestamp":"2026-11-18T11:06:40.100Z"`, `"app":{"id":"com.example.app"`,
		`"device":{"id":"dev-1"`, `"screen":{"width":393,"height":873,"density":2.75}`,
		`"bounds":{"x":10,"y":600,"w":220,"h":48}`, `"nodes":[{"class":"android.widget.Button","text":"Pay"}]`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("detail JSON lacks %s\n%s", want, got)
		}
	}

	missing := &scriptedReader{results: [][]string{{}}}
	if _, err := (clickHouseEvents{client: missing}).Event(t.Context(), testProjectID, liveEventB); err != errNotFound {
		t.Fatalf("missing event: got %v, want errNotFound", err)
	}
}
