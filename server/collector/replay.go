package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/replaywire"
	"github.com/risyadul/path/server/internal/s3"
)

const (
	// Gzip framing on top of the 1 MiB decoded limit; WebP frames do not shrink.
	maxReplayWireBytes = replaywire.MaxChunkBytes + 64<<10
	// Chunks more than this far in the future are shifted back to arrival time.
	replayFutureTolerance = time.Minute
	maxReplayAge          = 7 * 24 * time.Hour
	// A session_id timestamp may run this far ahead of the server clock.
	maxSessionClockAhead = 24 * time.Hour
	defaultMaxReplayPuts = 16
	// An upload waits this long for a PUT slot before its body is read.
	replaySlotWait    = 500 * time.Millisecond
	replayPutTimeout  = 10 * time.Second
	replayContentType = "application/x-protobuf"
	// Stored chunks of one session may add up to this many wire bytes.
	maxReplaySessionBytes = 200 << 20
	// The object metadata name that holds the SHA-256 of the decoded chunk.
	contentHashMetadata = "sha256"
)

// objectStore writes replay chunks; *s3.Client implements it.
type objectStore interface {
	PutIfAbsent(ctx context.Context, key string, body []byte, contentType, contentEncoding string, metadata map[string]string) error
	Head(ctx context.Context, key string) (map[string]string, error)
}

// replayIndexStore writes path.replay_index rows and reads what a session
// has stored so far.
type replayIndexStore interface {
	storeReplay(ctx context.Context, row replayIndexRow) error
	replaySession(ctx context.Context, projectID, sessionID string, chunkIndex uint64) (replaySession, error)
}

// replaySession is what path.replay_index holds for one session.
type replaySession struct {
	// FirstAnonymousID is the anonymous_id of the lowest stored chunk, or
	// empty when the session has none.
	FirstAnonymousID string
	StoredBytes      uint64
	// ChunkIndexed reports an index row for the uploaded chunk_index, whose
	// content hash is ChunkSHA256.
	ChunkIndexed bool
	ChunkSHA256  string
}

// replayIndexRow is one path.replay_index row in JSONEachRow form.
type replayIndexRow struct {
	ProjectID        string   `json:"project_id"`
	SessionID        string   `json:"session_id"`
	ChunkIndex       uint64   `json:"chunk_index"`
	ObjectKey        string   `json:"object_key"`
	StartedAt        string   `json:"started_at"`
	EndedAt          string   `json:"ended_at"`
	ReceivedAt       string   `json:"received_at"`
	ExpiresAt        string   `json:"expires_at"`
	ClockOffsetMs    int64    `json:"clock_offset_ms"`
	AnonymousID      string   `json:"anonymous_id"`
	UserID           *string  `json:"user_id"`
	PersonID         string   `json:"person_id"`
	ScreenNames      []string `json:"screen_names"`
	FrameScreens     []string `json:"frame_screens"`
	FrameRecords     []uint32 `json:"frame_records"`
	RecordCount      int      `json:"record_count"`
	FrameCount       int      `json:"frame_count"`
	SecureFrameCount int      `json:"secure_frame_count"`
	TouchCount       int      `json:"touch_count"`
	EventCount       int      `json:"event_count"`
	ByteSize         int      `json:"byte_size"`
	AppVersion       string   `json:"app_version"`
	AppBuild         string   `json:"app_build"`
	OSName           string   `json:"os_name"`
	OSVersion        string   `json:"os_version"`
	DeviceModel      string   `json:"device_model"`
	SDKName          string   `json:"sdk_name"`
	SDKVersion       string   `json:"sdk_version"`
	ContentSHA256    string   `json:"content_sha256"`
}

type replayIngest struct {
	logger       *slog.Logger
	keys         *writeKeyCache
	settings     *settingsCache
	objects      objectStore
	index        replayIndexStore
	inserts      *insertGate
	puts         chan struct{}
	putBreaker   *circuitBreaker
	now          func() time.Time
	budget       batchBudget
	clients      *clientUploads
	trustedProxy netip.Addr
}

func (h *replayIngest) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	receivedAt := h.now().UTC()
	projectID, failure := authorizeProject(r, h.keys)
	if failure != nil {
		rejectBatch(w, *failure)
		return
	}
	if failure := checkReplayFraming(r); failure != nil {
		rejectBatch(w, *failure)
		return
	}
	config, loaded := h.settings.config(projectID)
	switch {
	case !loaded:
		rejectBatch(w, errSettingsUnavailable)
		return
	case !config.settings.ReplayEnabled || config.settings.KillSwitch:
		rejectBatch(w, errReplayDisabled)
		return
	case h.objects == nil || h.index == nil:
		rejectBatch(w, replayStorageUnavailable(time.Second))
		return
	}
	if wait, open := h.putBreaker.unavailable(); open {
		rejectBatch(w, replayStorageUnavailable(wait))
		return
	}
	if wait, open := h.inserts.breaker.unavailable(); open {
		rejectBatch(w, replayStorageUnavailable(wait))
		return
	}
	client := h.clients.tryAcquire(clientKey(clientIP(r, h.trustedProxy)), time.Now())
	if client == nil {
		rejectBatch(w, errRateLimited)
		return
	}
	defer h.clients.release(client)
	// The PUT slot is taken before the body is read, so an upload never
	// holds memory while it waits for object storage to free up.
	releaseSlot, failure := h.acquirePutSlot(r.Context())
	if failure != nil {
		rejectBatch(w, *failure)
		return
	}
	defer releaseSlot()
	reservation := batchReservation{budget: h.budget, client: client.bytes, declaredLarge: r.ContentLength > smallUploadLimit, replay: true}
	defer reservation.release()

	wire, row, failure := h.readReplay(w, r, projectID, receivedAt, config.settings, &reservation)
	if failure != nil {
		writeError(w, *failure)
		return
	}
	// The decoded chunk is gone; only the wire bytes stay until the PUT ends.
	reservation.shrink(int64(len(wire)))
	if failure := h.store(r.Context(), wire, row); failure != nil {
		writeError(w, *failure)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"accepted"}`+"\n")
}

// readReplay reads, decodes and checks a chunk and returns its wire bytes
// and index row. The decoded chunk does not outlive this call.
func (h *replayIngest) readReplay(w http.ResponseWriter, r *http.Request, projectID string, receivedAt time.Time,
	settings projectSettings, reservation *batchReservation) ([]byte, replayIndexRow, *apiError) {
	wire, hash, chunk, failure := readReplayChunk(w, r, reservation)
	if failure != nil {
		return nil, replayIndexRow{}, failure
	}
	if !replaySampled(chunk.SessionID, settings.SampleRate) {
		return nil, replayIndexRow{}, &errReplayNotSampled
	}
	row, failure := buildReplayRow(projectID, chunk, len(wire), hash, receivedAt, settings.RetentionDays)
	if failure != nil {
		return nil, replayIndexRow{}, failure
	}
	return wire, row, nil
}

// acquirePutSlot waits briefly for one of the object store's PUT slots.
func (h *replayIngest) acquirePutSlot(ctx context.Context) (func(), *apiError) {
	timer := time.NewTimer(replaySlotWait)
	defer timer.Stop()
	select {
	case h.puts <- struct{}{}:
		return func() { <-h.puts }, nil
	case <-timer.C:
		return nil, &errReplayStoreBusy
	case <-ctx.Done():
		return nil, &errReplayStoreBusy
	}
}

func checkReplayFraming(r *http.Request) *apiError {
	if r.ContentLength < 0 || (r.ContentLength == 0 && r.Header.Get("Content-Length") == "") {
		return &errLengthRequired
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	encoding := strings.ToLower(strings.TrimSpace(strings.Join(r.Header.Values("Content-Encoding"), ",")))
	if err != nil || mediaType != replayContentType || encoding != "gzip" {
		return &errReplayMediaType
	}
	if r.ContentLength > maxReplayWireBytes {
		return &errReplayTooLarge
	}
	return nil
}

// readReplayChunk reads the gzip body, charging the wire bytes and then the
// decoded bytes to the reservation, and decodes and validates the chunk. It
// also returns the SHA-256 of the decoded chunk: a resend that the SDK
// compressed again (another gzip header or level) has the same hash.
func readReplayChunk(w http.ResponseWriter, r *http.Request, reservation *batchReservation) ([]byte, string, *replaywire.Chunk, *apiError) {
	controller := http.NewResponseController(w)
	start := time.Now()
	overall := start.Add(uploadDuration(r.ContentLength))
	controller.SetWriteDeadline(overall.Add(responseTimeout))
	upload := &uploadReader{
		body:             http.MaxBytesReader(w, r.Body, r.ContentLength),
		chargeWire:       true,
		controller:       controller,
		reservation:      reservation,
		overall:          overall,
		progressDeadline: start.Add(uploadGrace),
	}
	wire, err := io.ReadAll(upload)
	controller.SetWriteDeadline(time.Now().Add(responseTimeout))
	if err == nil && int64(len(wire)) != r.ContentLength {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		failure := replayBodyError(err)
		return nil, "", nil, &failure
	}
	controller.SetReadDeadline(time.Time{})

	decoded, err := gunzipReplay(wire, reservation)
	if err != nil {
		failure := replayBodyError(err)
		return nil, "", nil, &failure
	}
	chunk, err := replaywire.Decode(decoded)
	if err == nil {
		err = chunk.Validate()
	}
	if err != nil {
		failure := invalidReplay(err)
		return nil, "", nil, &failure
	}
	return wire, contentHash(decoded), chunk, nil
}

func replayBodyError(err error) apiError {
	var sizeError *http.MaxBytesError
	if errors.As(err, &sizeError) {
		return errReplayTooLarge
	}
	return bodyError(err)
}

// gunzipReplay decodes the whole gzip stream, bounded by the 1 MiB chunk
// limit and the gzip expansion ratio, and charges the decoded bytes.
func gunzipReplay(wire []byte, reservation *batchReservation) ([]byte, error) {
	zip, err := gzip.NewReader(bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	defer zip.Close()
	ratioLimit := gzipRatioLimit(int64(len(wire)))
	limit := min(int64(replaywire.MaxChunkBytes), ratioLimit)
	decoded, err := io.ReadAll(io.LimitReader(zip, limit+1))
	if err != nil {
		return nil, err
	}
	switch {
	case int64(len(decoded)) > replaywire.MaxChunkBytes:
		return nil, &http.MaxBytesError{Limit: replaywire.MaxChunkBytes}
	case int64(len(decoded)) > ratioLimit:
		return nil, errGzipRatio
	}
	if !reservation.grow(int64(len(wire) + len(decoded))) {
		return nil, errBatchBudget
	}
	return decoded, nil
}

// buildReplayRow corrects a chunk that arrived from the future, rejects
// stale chunks and summarizes the chunk for the index.
//
// The object key's date is the session start from the session_id UUIDv7,
// not the chunk start, so a resent chunk always maps to the same key and
// replay_index partition even when its clock correction differs.
func buildReplayRow(projectID string, chunk *replaywire.Chunk, wireBytes int, hash string, receivedAt time.Time, retentionDays int) (replayIndexRow, *apiError) {
	var offset int64
	if limit := receivedAt.Add(replayFutureTolerance).UnixMilli(); chunk.EndedAtMs > limit {
		offset = receivedAt.UnixMilli() - chunk.EndedAtMs
	}
	started := time.UnixMilli(chunk.StartedAtMs + offset).UTC()
	ended := time.UnixMilli(chunk.EndedAtMs + offset).UTC()
	if started.Before(receivedAt.Add(-maxReplayAge)) {
		return replayIndexRow{}, &errStaleChunk
	}
	sessionStart := uuidV7Time(chunk.SessionID)
	switch {
	case sessionStart.After(receivedAt.Add(maxSessionClockAhead)):
		failure := invalidReplay(errors.New("the session_id timestamp is more than a day ahead of the server clock"))
		return replayIndexRow{}, &failure
	case sessionStart.Before(receivedAt.Add(-maxReplayAge - maxSessionClockAhead)):
		return replayIndexRow{}, &errStaleChunk
	}
	personID, err := personIDFor(projectID, chunk.UserID, chunk.AnonymousID)
	if err != nil {
		failure := invalidReplay(fmt.Errorf("identity: %w", err))
		return replayIndexRow{}, &failure
	}
	if retentionDays <= 0 {
		retentionDays = defaultRetentionDays
	}
	sessionID := strings.ToLower(chunk.SessionID)
	summary := chunk.Summarize()
	row := replayIndexRow{
		ProjectID:  projectID,
		SessionID:  sessionID,
		ChunkIndex: chunk.ChunkIndex,
		ObjectKey: fmt.Sprintf("replay/%s/%04d/%02d/%02d/%s/%08d.pb.gz",
			projectID, sessionStart.Year(), sessionStart.Month(), sessionStart.Day(), sessionID, chunk.ChunkIndex),
		StartedAt:        formatTime(started),
		EndedAt:          formatTime(ended),
		ReceivedAt:       formatTime(receivedAt),
		ExpiresAt:        started.Add(time.Duration(retentionDays) * 24 * time.Hour).Format(time.DateTime),
		ClockOffsetMs:    offset,
		AnonymousID:      strings.ToLower(chunk.AnonymousID),
		PersonID:         personID,
		ScreenNames:      nonNil(summary.Screens),
		FrameScreens:     nonNil(summary.FrameScreens),
		FrameRecords:     summary.FrameRecords,
		RecordCount:      summary.Records,
		FrameCount:       summary.Frames,
		SecureFrameCount: summary.SecureFrames,
		TouchCount:       summary.Touches,
		EventCount:       summary.Events,
		ByteSize:         wireBytes,
		AppVersion:       chunk.Context.AppVersion,
		AppBuild:         chunk.Context.AppBuild,
		OSName:           chunk.Context.OSName,
		OSVersion:        chunk.Context.OSVersion,
		DeviceModel:      chunk.Context.DeviceModel,
		SDKName:          chunk.Context.SDKName,
		SDKVersion:       chunk.Context.SDKVersion,
		ContentSHA256:    hash,
	}
	if row.FrameRecords == nil {
		row.FrameRecords = []uint32{}
	}
	if chunk.UserID != "" {
		row.UserID = &chunk.UserID
	}
	return row, nil
}

// uuidV7Time reads the Unix millisecond timestamp in the first 48 bits of a
// validated UUIDv7.
func uuidV7Time(id string) time.Time {
	ms, _ := strconv.ParseUint(id[:8]+id[9:13], 16, 64)
	return time.UnixMilli(int64(ms)).UTC()
}

func contentHash(decoded []byte) string {
	sum := sha256.Sum256(decoded)
	return hex.EncodeToString(sum[:])
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// store writes the object first, then its index row: a chunk is listed only
// once its bytes are readable. Chunks are first-write-wins: a resend with the
// same bytes succeeds without writing, one with other bytes gets 409, and so
// does a chunk whose anonymous_id differs from the session's lowest stored
// chunk. A retry after a failure in either write converges.
func (h *replayIngest) store(ctx context.Context, wire []byte, row replayIndexRow) *apiError {
	// Finish writes the client stopped waiting for, like event inserts.
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	var session replaySession
	err := h.inserts.run(storeCtx, func(ctx context.Context) error {
		var err error
		session, err = h.index.replaySession(ctx, row.ProjectID, row.SessionID, row.ChunkIndex)
		return err
	})
	if failure := h.indexFailure(row, "replay session lookup failed", err); failure != nil {
		return failure
	}
	switch {
	case session.ChunkIndexed && session.ChunkSHA256 == row.ContentSHA256:
		return nil
	case session.ChunkIndexed:
		return &errChunkConflict
	case session.FirstAnonymousID != "" && session.FirstAnonymousID != row.AnonymousID:
		return &errSessionConflict
	case session.StoredBytes+uint64(row.ByteSize) > maxReplaySessionBytes:
		return &errSessionTooLarge
	}
	if failure := h.putObject(storeCtx, row.ObjectKey, wire, row.ContentSHA256); failure != nil {
		return failure
	}
	err = h.inserts.run(storeCtx, func(ctx context.Context) error { return h.index.storeReplay(ctx, row) })
	return h.indexFailure(row, "replay index insert failed", err)
}

func (h *replayIngest) indexFailure(row replayIndexRow, message string, err error) *apiError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errCircuitOpen):
		wait, _ := h.inserts.breaker.unavailable()
		failure := replayStorageUnavailable(wait)
		return &failure
	case errors.Is(err, errInsertBusy):
		return &errReplayStoreBusy
	}
	h.logger.Warn(message, "project_id", row.ProjectID, "error", err)
	failure := replayStorageUnavailable(time.Second)
	return &failure
}

// putObject writes the chunk unless its key already holds one. An existing
// object with the same content hash counts as written: an earlier attempt
// stored it and then failed to index it.
func (h *replayIngest) putObject(ctx context.Context, key string, wire []byte, hash string) *apiError {
	admitted, probe := h.putBreaker.admit()
	if !admitted {
		wait, _ := h.putBreaker.unavailable()
		failure := replayStorageUnavailable(wait)
		return &failure
	}
	putCtx, cancel := context.WithTimeout(ctx, replayPutTimeout)
	defer cancel()
	err := h.objects.PutIfAbsent(putCtx, key, wire, replayContentType, "gzip", map[string]string{contentHashMetadata: hash})
	if errors.Is(err, s3.ErrPreconditionFailed) {
		var metadata map[string]string
		metadata, err = h.objects.Head(putCtx, key)
		if err == nil && metadata[contentHashMetadata] != hash {
			h.putBreaker.record(probe, true)
			return &errChunkConflict
		}
	}
	h.putBreaker.record(probe, err == nil)
	if err != nil {
		h.logger.Warn("replay object write failed", "error", err)
		failure := replayStorageUnavailable(time.Second)
		return &failure
	}
	return nil
}

// storeReplay inserts one index row. Re-inserting a chunk is harmless:
// ReplacingMergeTree keeps the newest row per chunk.
func (s clickHouseStore) storeReplay(ctx context.Context, row replayIndexRow) error {
	body, err := json.Marshal(row)
	if err != nil {
		return fmt.Errorf("encode replay index row: %w", err)
	}
	settings := map[string][]string{"async_insert": {"1"}, "wait_for_async_insert": {"1"}}
	if err := s.client.InsertJSONEachRow(ctx, "path.replay_index", settings, bytes.NewReader(append(body, '\n'))); err != nil {
		return fmt.Errorf("insert path.replay_index row: %w", err)
	}
	return nil
}

// replaySessionSQL reads what one session has stored. FINAL collapses
// copies of a chunk that two concurrent identical uploads both inserted.
const replaySessionSQL = `SELECT
	count() AS chunks,
	toString(argMin(anonymous_id, chunk_index)) AS first_anonymous_id,
	sum(byte_size) AS stored_bytes,
	countIf(chunk_index = {chunk_index:UInt64}) AS chunk_rows,
	anyIf(content_sha256, chunk_index = {chunk_index:UInt64}) AS chunk_sha256
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND session_id = {session_id:UUID}
FORMAT JSONEachRow`

func (s clickHouseStore) replaySession(ctx context.Context, projectID, sessionID string, chunkIndex uint64) (replaySession, error) {
	var session replaySession
	found := false
	err := s.reader.ReadRows(ctx, clickhouse.ReadQuery{
		SQL:    replaySessionSQL,
		Params: map[string]string{"project_id": projectID, "session_id": sessionID, "chunk_index": strconv.FormatUint(chunkIndex, 10)},
		Settings: map[string]string{
			"output_format_json_quote_64bit_integers": "0",
			"max_execution_time":                      "5",
		},
		MaxResponseBytes: 4 << 10,
	}, func(raw json.RawMessage) error {
		var row struct {
			Chunks           uint64 `json:"chunks"`
			FirstAnonymousID string `json:"first_anonymous_id"`
			StoredBytes      uint64 `json:"stored_bytes"`
			ChunkRows        uint64 `json:"chunk_rows"`
			ChunkSHA256      string `json:"chunk_sha256"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode replay session: %w", err)
		}
		found = true
		if row.Chunks > 0 {
			session = replaySession{FirstAnonymousID: row.FirstAnonymousID, StoredBytes: row.StoredBytes,
				ChunkIndexed: row.ChunkRows > 0, ChunkSHA256: row.ChunkSHA256}
		}
		return nil
	})
	if err != nil {
		return replaySession{}, fmt.Errorf("read replay session: %w", err)
	}
	if !found {
		return replaySession{}, errors.New("read replay session: no result row")
	}
	return session, nil
}
