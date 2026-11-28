package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/risyadul/path/spec"
)

const maxEvents = 2000

var (
	errEnvelopeSyntax = errors.New("malformed envelope JSON")
	errEnvelopeSchema = errors.New("invalid batch envelope")
	errEventCount     = errors.New("too many events")
)

type batchEnvelope struct {
	batchID string
	sentAt  time.Time
	events  []json.RawMessage
}

// parseEnvelope decodes one JSON document as the batch envelope. Events stay
// raw so each is validated on its own. The event count is enforced while
// decoding, so a small body cannot allocate millions of entries.
func parseEnvelope(body []byte) (batchEnvelope, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return batchEnvelope{}, errEnvelopeSyntax
	}
	fields := make(map[string]any)
	var events []json.RawMessage
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return batchEnvelope{}, errEnvelopeSyntax
		}
		key := token.(string)
		if _, duplicate := fields[key]; duplicate {
			return batchEnvelope{}, errEnvelopeSchema
		}
		if key == "events" {
			if events, err = decodeEvents(decoder); err != nil {
				return batchEnvelope{}, err
			}
			// The envelope schema accepts any value per entry; only the count matters.
			fields[key] = make([]any, len(events))
			continue
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return batchEnvelope{}, errEnvelopeSyntax
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return batchEnvelope{}, errEnvelopeSyntax
	}
	if _, err := decoder.Token(); err != io.EOF {
		return batchEnvelope{}, errEnvelopeSyntax
	}
	return checkEnvelope(fields, events)
}

func decodeEvents(decoder *json.Decoder) ([]json.RawMessage, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, errEnvelopeSyntax
	}
	if token != json.Delim('[') {
		// Objects and scalars are not arrays; the schema would reject them anyway.
		return nil, errEnvelopeSchema
	}
	var events []json.RawMessage
	for decoder.More() {
		if len(events) == maxEvents {
			return nil, errEventCount
		}
		var event json.RawMessage
		if err := decoder.Decode(&event); err != nil {
			return nil, errEnvelopeSyntax
		}
		events = append(events, event)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, errEnvelopeSyntax
	}
	return events, nil
}

func checkEnvelope(fields map[string]any, events []json.RawMessage) (batchEnvelope, error) {
	if err := spec.ValidateValue(spec.KindBatchRequest, fields); err != nil {
		return batchEnvelope{}, errEnvelopeSchema
	}
	sentAt, err := time.Parse(time.RFC3339Nano, fields["sent_at"].(string))
	if err != nil {
		return batchEnvelope{}, errEnvelopeSchema
	}
	return batchEnvelope{batchID: fields["batch_id"].(string), sentAt: sentAt, events: events}, nil
}

func envelopeError(err error) apiError {
	switch {
	case errors.Is(err, errEventCount):
		return errTooManyEvents
	case errors.Is(err, errEnvelopeSyntax):
		return errMalformedJSON
	default:
		return errInvalidEnvelope
	}
}
