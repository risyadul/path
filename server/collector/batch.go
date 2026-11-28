package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

var uuidV7 = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

const maxEvents = 2000

type batch struct {
	SchemaVersion int         `json:"schema_version"`
	BatchID       string      `json:"batch_id"`
	SentAt        *time.Time  `json:"sent_at"`
	Events        batchEvents `json:"events"`
}

type batchEvents []json.RawMessage

func (events *batchEvents) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	open, err := decoder.Token()
	if err != nil || open != json.Delim('[') {
		return errors.New("events must be an array")
	}

	// Enforce the count while decoding so a small body cannot allocate millions of results.
	*events = (*events)[:0]
	for decoder.More() {
		if len(*events) == maxEvents {
			return errors.New("too many events")
		}
		var event json.RawMessage
		if err := decoder.Decode(&event); err != nil {
			return err
		}
		*events = append(*events, event)
	}
	// Unmarshal has already verified the complete JSON value, including the closing bracket.
	return nil
}

type eventResult struct {
	Index   int    `json:"index"`
	EventID string `json:"event_id,omitempty"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
}

func batchHandler(writeKeys [][sha256.Size]byte, budget batchBudget, trustedProxy netip.Addr, perIPLimit int) http.HandlerFunc {
	clients := clientUploads{
		clients:     make(map[netip.Addr]*uploadClient),
		inFlightMax: perIPLimit,
		clientBytes: budget.clientBytes,
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r.Header.Values("Authorization"), writeKeys) {
			rejectUnreadBody(w)
			writeUnauthorized(w)
			return
		}

		compressed, status := checkBatchFraming(r)
		if status != 0 {
			rejectBatch(w, status)
			return
		}
		client := clients.tryAcquire(clientKey(clientIP(r, trustedProxy)), time.Now())
		if client == nil {
			rejectBatch(w, http.StatusTooManyRequests)
			return
		}
		defer clients.release(client)

		reservation := batchReservation{
			budget: budget, client: client.bytes, declaredLarge: r.ContentLength > smallUploadLimit,
		}
		defer reservation.release()

		body, err := readBatchBody(w, r, compressed, &reservation)
		if err != nil {
			if errors.Is(err, errGzipRatio) {
				http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			} else {
				rejectBatch(w, bodyErrorStatus(err))
			}
			return
		}

		var payload batch
		if err := json.Unmarshal(body, &payload); err != nil ||
			payload.SchemaVersion != 1 || !uuidV7.MatchString(payload.BatchID) ||
			payload.SentAt == nil || len(payload.Events) == 0 {
			http.Error(w, "invalid batch envelope", http.StatusBadRequest)
			return
		}

		results := make([]eventResult, len(payload.Events))
		for index, event := range payload.Events {
			results[index] = validateEvent(index, event)
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Path-Ingest", "dry-run")
		json.NewEncoder(w).Encode(struct {
			Results []eventResult `json:"results"`
		}{Results: results})
	}
}

func validateEvent(index int, raw json.RawMessage) eventResult {
	if raw[0] != '{' {
		return eventResult{Index: index, Status: "drop", Reason: "invalid_event"}
	}
	var event struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal(raw, &event); err != nil || !uuidV7.MatchString(event.EventID) {
		return eventResult{Index: index, Status: "drop", Reason: "invalid_event_id"}
	}
	return eventResult{Index: index, EventID: event.EventID, Status: "accepted"}
}

func rejectUnreadBody(w http.ResponseWriter) {
	// Prevent net/http from draining unfinished request bodies on early responses.
	w.Header().Set("Connection", "close")
	http.NewResponseController(w).SetReadDeadline(time.Now())
}

func authorizeWriteKey(w http.ResponseWriter, r *http.Request, writeKeys [][sha256.Size]byte) bool {
	if authorized(r.Header.Values("Authorization"), writeKeys) {
		return true
	}
	writeUnauthorized(w)
	return false
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

func authorized(headers []string, writeKeys [][sha256.Size]byte) bool {
	if len(headers) != 1 {
		return false
	}
	scheme, token, _ := strings.Cut(headers[0], " ")
	token = strings.TrimLeft(token, " ")
	if !strings.EqualFold(scheme, "Bearer") || !bearerToken.MatchString(token) {
		return false
	}

	candidate := sha256.Sum256([]byte(token))
	match := 0
	for _, key := range writeKeys {
		match |= subtle.ConstantTimeCompare(candidate[:], key[:])
	}
	return match == 1
}

func rejectBatch(w http.ResponseWriter, status int) {
	rejectUnreadBody(w)
	if status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "1")
	}
	http.Error(w, http.StatusText(status), status)
}
