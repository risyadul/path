package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseEnvelope(t *testing.T) {
	single := envelope(event(eventID))
	tooMany := envelope(strings.TrimSuffix(strings.Repeat("0,", maxEvents+1), ","))
	tests := []struct {
		name string
		body string
		want error
	}{
		{"valid", single, nil},
		{"trailing data", single + "{}", errEnvelopeSyntax},
		{"not an object", "[]", errEnvelopeSyntax},
		{"truncated", single[:len(single)-1], errEnvelopeSyntax},
		{"duplicate key", strings.Replace(single, `"batch_id"`, `"sent_at":"x","batch_id"`, 1), errEnvelopeSchema},
		{"events object", strings.Replace(single, "["+event(eventID)+"]", "{}", 1), errEnvelopeSchema},
		{"too many events", tooMany, errEventCount},
		{"huge exponent in envelope", strings.Replace(single, `"schema_version":1`, `"schema_version":1e9999`, 1), errEnvelopeSchema},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := parseEnvelope([]byte(test.body))
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			if err == nil && (parsed.batchID != batchID || len(parsed.events) != 1 || parsed.sentAt.IsZero()) {
				t.Fatalf("unexpected envelope %+v", parsed)
			}
		})
	}
}

func TestOverLimitErrorsAreDeterministic413(t *testing.T) {
	single := envelope(event(eventID))
	tests := []struct {
		name, body, code string
	}{
		{"too many events", envelope(strings.TrimSuffix(strings.Repeat("0,", maxEvents+1), ",")), "too_many_events"},
		{"too many bytes", single + strings.Repeat(" ", maxBatchBytes+1-len(single)), "batch_too_large"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for range 3 {
				request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(test.body))
				request.Header.Set("Authorization", "Bearer "+testKey)
				recorder := httptest.NewRecorder()
				testHandler(nil).ServeHTTP(recorder, request)
				if recorder.Code != http.StatusRequestEntityTooLarge || checkErrorBody(t, recorder) != test.code {
					t.Fatalf("got HTTP %d %s", recorder.Code, recorder.Body.String())
				}
			}
		})
	}
}
