package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// apiError is an HTTP error body that follows spec/schema/v1/error-response.json.
type apiError struct {
	status     int
	Code       string `json:"code"`
	Message    string `json:"message"`
	retryAfter int
}

var (
	errUnauthorized        = apiError{status: http.StatusUnauthorized, Code: "unauthorized", Message: "Missing or invalid project write key."}
	errKeysUnavailable     = apiError{status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Write keys are not loaded or are out of date.", retryAfter: 5}
	errMalformedJSON       = apiError{status: http.StatusBadRequest, Code: "malformed_json", Message: "The request body is not a single JSON document."}
	errInvalidEnvelope     = apiError{status: http.StatusBadRequest, Code: "invalid_envelope", Message: "The batch envelope is invalid."}
	errInvalidBody         = apiError{status: http.StatusBadRequest, Code: "invalid_body", Message: "The request body is incomplete or not valid gzip."}
	errLengthRequired      = apiError{status: http.StatusLengthRequired, Code: "length_required", Message: "Send the batch with a Content-Length header."}
	errUnsupportedEncoding = apiError{status: http.StatusUnsupportedMediaType, Code: "unsupported_encoding", Message: "Content-Encoding must be gzip or omitted."}
	errUploadTimeout       = apiError{status: http.StatusRequestTimeout, Code: "upload_timeout", Message: "The upload was too slow."}
	errBatchTooLarge       = apiError{status: http.StatusRequestEntityTooLarge, Code: "batch_too_large", Message: "A batch may contain at most 2,500,000 uncompressed bytes."}
	errTooManyEvents       = apiError{status: http.StatusRequestEntityTooLarge, Code: "too_many_events", Message: "A batch may contain at most 2,000 events."}
	errCompressionRatio    = apiError{status: http.StatusRequestEntityTooLarge, Code: "compression_ratio_exceeded", Message: "Gzip expansion exceeds the decoded-to-wire ratio limit."}
	errRateLimited         = apiError{status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Retry after the indicated delay.", retryAfter: 1}
	errReplayTooLarge      = apiError{status: http.StatusRequestEntityTooLarge, Code: "chunk_too_large", Message: "A replay chunk may contain at most 1,048,576 uncompressed bytes."}
	errReplayMediaType     = apiError{status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "Send replay chunks as application/x-protobuf with Content-Encoding: gzip."}
	errReplayDisabled      = apiError{status: http.StatusForbidden, Code: "replay_disabled", Message: "Session replay is turned off for this project."}
	errReplayNotSampled    = apiError{status: http.StatusForbidden, Code: "replay_not_sampled", Message: "This session is outside the project's replay sample."}
	errStaleChunk          = apiError{status: http.StatusBadRequest, Code: "stale_chunk", Message: "Replay chunks older than seven days are not stored."}
	errSettingsUnavailable = apiError{status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Project settings are not loaded or are out of date.", retryAfter: 5}
	errReplayStoreBusy     = apiError{status: http.StatusServiceUnavailable, Code: "unavailable", Message: "Replay storage is busy.", retryAfter: 1}
	errChunkConflict       = apiError{status: http.StatusConflict, Code: "chunk_conflict", Message: "This chunk_index is already stored with different content. Do not resend it."}
	errSessionConflict     = apiError{status: http.StatusConflict, Code: "session_conflict", Message: "The session's stored chunks have another anonymous_id. Do not resend this chunk."}
	errSessionTooLarge     = apiError{status: http.StatusRequestEntityTooLarge, Code: "session_too_large", Message: "A replay session may store at most 200 MiB of chunks."}
	errInvalidConfigQuery  = apiError{status: http.StatusBadRequest, Code: "invalid_query", Message: "app_version, sdk_name and sdk_version are required and at most 255 characters."}
)

// storageUnavailable answers a batch while ClickHouse inserts are failing.
// Retry-After is at least one second, which the spec requires on 503.
func storageUnavailable(wait time.Duration) apiError {
	return apiError{
		status: http.StatusServiceUnavailable, Code: "unavailable",
		Message: "Event storage is unavailable.", retryAfter: max(1, int((wait+time.Second-1)/time.Second)),
	}
}

// invalidReplay answers a chunk that does not decode or breaks the contract.
func invalidReplay(err error) apiError {
	return apiError{status: http.StatusBadRequest, Code: "invalid_replay", Message: truncateChars(err.Error(), maxReasonChars)}
}

// replayStorageUnavailable answers while object storage or the replay index is failing.
func replayStorageUnavailable(wait time.Duration) apiError {
	e := storageUnavailable(wait)
	e.Message = "Replay storage is unavailable."
	return e
}

func writeError(w http.ResponseWriter, e apiError) {
	header := w.Header()
	if e.status == http.StatusUnauthorized {
		header.Set("WWW-Authenticate", "Bearer")
	}
	if e.retryAfter > 0 {
		header.Set("Retry-After", strconv.Itoa(e.retryAfter))
	}
	header.Set("Content-Type", "application/json")
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(e.status)
	json.NewEncoder(w).Encode(e)
}

// rejectBatch answers before the body is fully read and closes the connection
// so net/http does not drain the rest of the upload.
func rejectBatch(w http.ResponseWriter, e apiError) {
	rejectUnreadBody(w)
	writeError(w, e)
}
