package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func validationMessage[Q any](t *testing.T, body string, v validatable[Q]) string {
	t.Helper()
	if err := json.Unmarshal([]byte(body), v); err != nil {
		t.Fatalf("fixture %s: %v", body, err)
	}
	_, err := v.validate()
	if err == nil {
		return ""
	}
	invalidRequest, ok := err.(requestError)
	if !ok {
		t.Fatalf("got %T, want requestError", err)
	}
	return invalidRequest.message
}

func TestInsightsValidation(t *testing.T) {
	const series = `"series":[{"event":"Order Created","measure":"total"}]`
	tests := []struct {
		name string
		body string
		want string // substring of the message; empty means valid
	}{
		{"valid day", `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day",` + series + `}`, ""},
		{"366 days", `{"date_from":"2025-12-01","date_to":"2026-12-01","granularity":"week",` + series + `}`, ""},
		{"367 days", `{"date_from":"2025-11-30","date_to":"2026-12-01","granularity":"week",` + series + `}`, "at most 366 days"},
		{"31 hourly days", `{"date_from":"2026-11-01","date_to":"2026-12-01","granularity":"hour",` + series + `}`, ""},
		{"32 hourly days", `{"date_from":"2026-11-01","date_to":"2026-12-02","granularity":"hour",` + series + `}`, "Hourly insights may span at most 31 days"},
		{"reversed", `{"date_from":"2026-11-02","date_to":"2026-11-01","granularity":"day",` + series + `}`, "must not be before"},
		{"bad date", `{"date_from":"2026-11-1","date_to":"2026-11-02","granularity":"day",` + series + `}`, "YYYY-MM-DD"},
		{"impossible date", `{"date_from":"2026-02-30","date_to":"2026-03-02","granularity":"day",` + series + `}`, "YYYY-MM-DD"},
		{"datetime", `{"date_from":"2026-11-01T00:00:00Z","date_to":"2026-11-02","granularity":"day",` + series + `}`, "YYYY-MM-DD"},
		{"ancient", `{"date_from":"1999-12-31","date_to":"2000-01-02","granularity":"day",` + series + `}`, "between 2000-01-01"},
		{"granularity", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"month",` + series + `}`, "granularity"},
		{"no series", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day","series":[]}`, "1 to 5"},
		{"six series", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day","series":[` +
			strings.Repeat(`{"event":"a","measure":"total"},`, 5) + `{"event":"a","measure":"total"}]}`, "1 to 5"},
		{"empty event", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day","series":[{"event":"","measure":"total"}]}`, "series[0].event"},
		{"long event", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day","series":[{"event":"` +
			strings.Repeat("e", 256) + `","measure":"total"}]}`, "1 to 255"},
		{"measure", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day","series":[{"event":"a","measure":"sum"}]}`, "measure"},
		{"context key", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"breakdown":{"kind":"context","key":"user_id"}}`, "context keys"},
		{"breakdown kind", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"breakdown":{"kind":"cohort","key":"x"}}`, "property or context"},
		{"filter op", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"filters":[{"kind":"property","key":"plan","op":"gt","value":"1"}]}`, "filters[0].op"},
		{"missing value", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"filters":[{"kind":"property","key":"plan","op":"eq"}]}`, "value is required"},
		{"value on set", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"filters":[{"kind":"property","key":"plan","op":"set","value":"x"}]}`, "must be omitted"},
		{"empty contains", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"filters":[{"kind":"context","key":"locale","op":"contains","value":""}]}`, "must not be empty"},
		{"empty eq is allowed", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"filters":[{"kind":"context","key":"locale","op":"eq","value":""}]}`, ""},
		{"long value", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series +
			`,"filters":[{"kind":"property","key":"plan","op":"eq","value":"` + strings.Repeat("v", 1025) + `"}]}`, "at most 1024"},
		{"series filter", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day","series":[{"event":"a","measure":"total",` +
			`"filters":[{"kind":"property","key":"","op":"set"}]}]}`, "series[0].filters[0].key"},
		{"too many filters", `{"date_from":"2026-11-01","date_to":"2026-11-02","granularity":"day",` + series + `,"filters":[` +
			strings.Repeat(`{"kind":"property","key":"k","op":"set"},`, 20) + `{"kind":"property","key":"k","op":"set"}]}`, "at most 20"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := validationMessage[insightsQuery](t, test.body, &insightsRequest{})
			if (test.want == "") != (got == "") || !strings.Contains(got, test.want) {
				t.Fatalf("got %q, want message containing %q", got, test.want)
			}
		})
	}
}

func TestFunnelAndRetentionValidation(t *testing.T) {
	const dates = `"date_from":"2026-11-01","date_to":"2026-11-29"`
	const steps = `"steps":[{"event":"a"},{"event":"b"}]`
	funnels := map[string]string{
		`{` + dates + `,` + steps + `,"window_seconds":86400}`:                                          "",
		`{` + dates + `,"steps":[{"event":"a"}],"window_seconds":86400}`:                                "2 to 10",
		`{` + dates + `,` + steps + `,"window_seconds":0}`:                                              "window_seconds",
		`{` + dates + `,` + steps + `,"window_seconds":7776001}`:                                        "window_seconds",
		`{` + dates + `,"steps":[{"event":"a"},{"event":""}],"window_seconds":60}`:                      "steps[1].event",
		`{` + dates + `,` + steps + `,"window_seconds":60,"breakdown":{"kind":"context","key":"nope"}}`: "context keys",
		`{"date_from":"2024-01-01","date_to":"2026-11-29",` + steps + `,"window_seconds":60}`:           "366 days",
	}
	for body, want := range funnels {
		got := validationMessage[funnelQuery](t, body, &funnelRequest{})
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("funnel %s: got %q, want %q", body, got, want)
		}
	}
	retention := map[string]string{
		`{` + dates + `,"start_event":"a","return_event":"b","period":"day","periods":8}`:   "",
		`{` + dates + `,"start_event":"a","return_event":"b","period":"week","periods":52}`: "",
		`{` + dates + `,"start_event":"a","return_event":"b","period":"week","periods":53}`: "1 to 52",
		`{` + dates + `,"start_event":"a","return_event":"b","period":"day","periods":0}`:   "1 to 90",
		`{` + dates + `,"start_event":"a","return_event":"b","period":"month","periods":3}`: "period must be",
		`{` + dates + `,"start_event":"","return_event":"b","period":"day","periods":3}`:    "start_event",
	}
	for body, want := range retention {
		got := validationMessage[retentionQuery](t, body, &retentionRequest{})
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("retention %s: got %q, want %q", body, got, want)
		}
	}
}

func TestDateRanges(t *testing.T) {
	rng, err := parseDateRange("2026-11-01", "2026-11-14", maxRangeDays)
	if err != nil {
		t.Fatal(err)
	}
	if rng.days() != 14 || !rng.end.Equal(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("range %+v", rng)
	}
	previous := rng.previous()
	if !previous.from.Equal(time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)) || !previous.end.Equal(rng.from) {
		t.Fatalf("previous %+v", previous)
	}
	for in, want := range map[string]string{"2026-11-02": "2026-11-02", "2026-11-08": "2026-11-02", "2026-11-09": "2026-11-09", "2026-11-01": "2026-10-26"} {
		day, _ := time.Parse(time.DateOnly, in)
		if got := mondayOf(day).Format(time.DateOnly); got != want {
			t.Errorf("mondayOf(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestReportValidation(t *testing.T) {
	tests := []struct {
		in   reportInput
		want string
	}{
		{reportInput{Name: "  Orders  ", Kind: "insights", Query: json.RawMessage(` {"a":1} `)}, ""},
		{reportInput{Name: " ", Kind: "insights", Query: json.RawMessage(`{}`)}, "name"},
		{reportInput{Name: strings.Repeat("n", 201), Kind: "insights", Query: json.RawMessage(`{}`)}, "name"},
		{reportInput{Name: "x", Kind: "heatmaps", Query: json.RawMessage(`{}`)}, "kind"},
		{reportInput{Name: "x", Kind: "funnels", Query: json.RawMessage(`[1]`)}, "JSON object"},
		{reportInput{Name: "x", Kind: "funnels"}, "JSON object"},
		{reportInput{Name: "x", Kind: "retention", Query: json.RawMessage(`{"a":"` + strings.Repeat("q", 32<<10) + `"}`)}, "at most"},
	}
	for _, test := range tests {
		got, err := test.in.validate()
		if test.want == "" {
			if err != nil || got.Name != "Orders" || string(got.Query) != `{"a":1}` {
				t.Fatalf("valid input: %+v, %v", got, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%+v: got %v, want %q", test.in.Name, err, test.want)
		}
	}
}

func TestCursorVersionsDoNotCross(t *testing.T) {
	const id = "019bc460-d002-7000-8000-000000000000"
	persons := encodeCursor(personCursorVersion, 5, id)
	events := encodeCursor(personEventCursorVersion, 5, id)
	live := liveCursor{receivedAtMs: 5, eventID: id}.encode()
	if got, err := decodeCursorVersion(personCursorVersion, persons); err != nil || got != (keysetCursor{millis: 5, id: id}) {
		t.Fatalf("persons cursor round trip: %+v, %v", got, err)
	}
	for _, pair := range [][2]string{{personCursorVersion, events}, {personCursorVersion, live}, {personEventCursorVersion, persons},
		{liveCursorVersion, persons}} {
		if _, err := decodeCursorVersion(pair[0], pair[1]); err == nil {
			t.Errorf("a %s cursor accepted %q", pair[0], pair[1])
		}
	}
}
