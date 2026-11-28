package main

import (
	"encoding/base64"
	"testing"
)

func TestCursorRoundTrip(t *testing.T) {
	tests := []liveCursor{
		{receivedAtMs: 0, eventID: "00000000-0000-0000-0000-000000000000"},
		{receivedAtMs: 1_795_000_000_123, eventID: "019bc460-d002-7000-8000-000000000000"},
		{receivedAtMs: maxCursorMillis, eventID: "ffffffff-ffff-ffff-ffff-ffffffffffff"},
	}
	for _, want := range tests {
		encoded := want.encode()
		got, err := decodeCursor(encoded)
		if err != nil {
			t.Fatalf("decode %q: %v", encoded, err)
		}
		if got != want {
			t.Fatalf("round trip: got %+v, want %+v", got, want)
		}
		for _, c := range encoded {
			if c == '+' || c == '/' || c == '=' {
				t.Fatalf("cursor %q is not unpadded base64url", encoded)
			}
		}
	}
}

func TestCursorCanonicalizesUUID(t *testing.T) {
	raw := base64.RawURLEncoding.EncodeToString([]byte("1:5:019BC460-D002-7000-8000-00000000000A"))
	got, err := decodeCursor(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.eventID != "019bc460-d002-7000-8000-00000000000a" {
		t.Fatalf("event ID %q was not lowercased", got.eventID)
	}
}

func TestDecodeCursorRejectsInvalid(t *testing.T) {
	encode := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	tests := map[string]string{
		"not base64":         "***",
		"padded":             base64.URLEncoding.EncodeToString([]byte("1:5:019bc460-d002-7000-8000-000000000000")),
		"wrong version":      encode("2:5:019bc460-d002-7000-8000-000000000000"),
		"missing part":       encode("1:5"),
		"extra part":         encode("1:5:019bc460-d002-7000-8000-000000000000:x"),
		"negative time":      encode("1:-1:019bc460-d002-7000-8000-000000000000"),
		"time out of range":  encode("1:99999999999999999:019bc460-d002-7000-8000-000000000000"),
		"non-numeric time":   encode("1:abc:019bc460-d002-7000-8000-000000000000"),
		"bad UUID":           encode("1:5:019bc460d0027000800000000000000000"),
		"UUID with SQL":      encode("1:5:019bc460-d002-7000-8000-00000000000'"),
		"too long":           encode("1:5:" + string(make([]byte, 200))),
		"empty":              "",
		"UUID with braces":   encode("1:5:{019bc460-d002-7000-8000-000000000000}"),
		"UUID wrong hyphens": encode("1:5:019bc460-d0027-000-8000-000000000000"),
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeCursor(value); err == nil {
				t.Fatalf("cursor %q was accepted", value)
			}
		})
	}
}
