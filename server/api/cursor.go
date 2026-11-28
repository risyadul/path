package main

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
)

// Cursors are opaque base64url strings of "<version>:<millis>:<uuid>". The
// version names the cursor kind so a cursor from one endpoint never decodes
// at another. Order follows ClickHouse's (time, UUID) tuple ordering.
const (
	liveCursorVersion        = "1"  // (received_at, event_id) of live events
	personCursorVersion      = "p1" // (last_seen, person_id) of the persons list
	personEventCursorVersion = "e1" // (timestamp, event_id) of a person's events
)

// liveCursor marks the newest event a client has seen.
type liveCursor struct {
	receivedAtMs int64
	eventID      string
}

// keysetCursor is the position after which a newest-first page continues.
type keysetCursor struct {
	millis int64
	id     string
}

var errInvalidCursor = errors.New("invalid cursor")

// Upper bound for cursor times in milliseconds (year 2300) keeps decoded values sane.
const maxCursorMillis = 10_413_792_000_000

func encodeCursor(version string, millis int64, id string) string {
	raw := version + ":" + strconv.FormatInt(millis, 10) + ":" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursorVersion(version, value string) (keysetCursor, error) {
	if len(value) > 128 {
		return keysetCursor{}, errInvalidCursor
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return keysetCursor{}, errInvalidCursor
	}
	parts := strings.Split(string(raw), ":")
	if len(parts) != 3 || parts[0] != version {
		return keysetCursor{}, errInvalidCursor
	}
	millis, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || millis < 0 || millis > maxCursorMillis {
		return keysetCursor{}, errInvalidCursor
	}
	id, ok := canonicalUUID(parts[2])
	if !ok {
		return keysetCursor{}, errInvalidCursor
	}
	return keysetCursor{millis: millis, id: id}, nil
}

func (c liveCursor) encode() string {
	return encodeCursor(liveCursorVersion, c.receivedAtMs, c.eventID)
}

func decodeCursor(value string) (liveCursor, error) {
	c, err := decodeCursorVersion(liveCursorVersion, value)
	if err != nil {
		return liveCursor{}, err
	}
	return liveCursor{receivedAtMs: c.millis, eventID: c.id}, nil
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
