package main

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

// liveCursor marks the newest event a client has seen. Order follows
// ClickHouse's (received_at, event_id) tuple ordering.
type liveCursor struct {
	receivedAtMs int64
	eventID      string
}

var errInvalidCursor = errors.New("invalid cursor")

const cursorVersion = "1"

// Upper bound for received_at in milliseconds (year 2300) keeps decoded values sane.
const maxCursorMillis = 10_413_792_000_000

func (c liveCursor) encode() string {
	raw := cursorVersion + ":" + strconv.FormatInt(c.receivedAtMs, 10) + ":" + c.eventID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(value string) (liveCursor, error) {
	if len(value) > 128 {
		return liveCursor{}, errInvalidCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return liveCursor{}, errInvalidCursor
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[0] != cursorVersion {
		return liveCursor{}, errInvalidCursor
	}
	millis, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || millis < 0 || millis > maxCursorMillis {
		return liveCursor{}, errInvalidCursor
	}
	eventID, ok := canonicalUUID(parts[2])
	if !ok {
		return liveCursor{}, errInvalidCursor
	}
	return liveCursor{receivedAtMs: millis, eventID: eventID}, nil
}

// canonicalUUID accepts the 8-4-4-4-12 hex form and returns it in lowercase.
func canonicalUUID(value string) (string, bool) {
	if len(value) != 36 {
		return "", false
	}
	for i := range len(value) {
		c := value[i]
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return "", false
			}
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return "", false
		}
	}
	return strings.ToLower(value), true
}
