package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/risyadul/path/server/internal/replaywire"
)

const (
	// Gzip framing on top of the 1 MiB decoded limit; WebP frames do not shrink.
	maxReplayWireBytes = replaywire.MaxChunkBytes + 64<<10
	// Chunks more than this far in the future are shifted back to arrival time.
	replayFutureTolerance = time.Minute
	maxReplayAge          = 7 * 24 * time.Hour
	defaultMaxReplayPuts  = 16
	replayPutWait         = 2 * time.Second
	replayPutTimeout      = 10 * time.Second
	replayContentType     = "application/x-protobuf"
)

// objectStore writes replay chunks; *s3.Client implements it.
type objectStore interface {
	Put(ctx context.Context, key string, body []byte, contentType, contentEncoding string) error
}

// replayIndexStore writes path.replay_index rows.
type replayIndexStore interface {
	storeReplay(ctx context.Context, row replayIndexRow) error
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
	reservation := batchReservation{budget: h.budget, client: client.bytes, declaredLarge: r.ContentLength > smallUploadLimit}
	defer reservation.release()

	wire, chunk, failure := readReplayChunk(w, r, &reservation)
	if failure != nil {
		writeError(w, *failure)
		return
	}
	if !replaySampled(chunk.SessionID, config.settings.SampleRate) {
		writeError(w, errReplayNotSampled)
		return
	}
	row, failure := buildReplayRow(projectID, chunk, len(wire), receivedAt, config.settings.RetentionDays)
	if failure != nil {
		writeError(w, *failure)
		return
	}
	if failure := h.store(r.Context(), wire, row); failure != nil {
		writeError(w, *failure)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"status":"accepted"}`+"\n")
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
// decoded bytes to the reservation, and decodes and validates the chunk.
func readReplayChunk(w http.ResponseWriter, r *http.Request, reservation *batchReservation) ([]byte, *replaywire.Chunk, *apiError) {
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
		return nil, nil, &failure
	}
	controller.SetReadDeadline(time.Time{})

	decoded, err := gunzipReplay(wire, reservation)
	if err != nil {
		failure := replayBodyError(err)
		return nil, nil, &failure
	}
	chunk, err := replaywire.Decode(decoded)
	if err == nil {
		err = chunk.Validate()
	}
	if err != nil {
		failure := invalidReplay(err)
		return nil, nil, &failure
	}
	return wire, chunk, nil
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
func buildReplayRow(projectID string, chunk *replaywire.Chunk, wireBytes int, receivedAt time.Time, retentionDays int) (replayIndexRow, *apiError) {
	var offset int64
	if limit := receivedAt.Add(replayFutureTolerance).UnixMilli(); chunk.EndedAtMs > limit {
		offset = receivedAt.UnixMilli() - chunk.EndedAtMs
	}
	started := time.UnixMilli(chunk.StartedAtMs + offset).UTC()
	ended := time.UnixMilli(chunk.EndedAtMs + offset).UTC()
	if started.Before(receivedAt.Add(-maxReplayAge)) {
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
			projectID, started.Year(), started.Month(), started.Day(), sessionID, chunk.ChunkIndex),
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
	}
	if row.FrameRecords == nil {
		row.FrameRecords = []uint32{}
	}
	if chunk.UserID != "" {
		row.UserID = &chunk.UserID
	}
	return row, nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// store writes the object first, then its index row: a chunk is listed only
// once its bytes are readable. Both writes are idempotent, so a retry after
// a failure in either step converges.
func (h *replayIngest) store(ctx context.Context, wire []byte, row replayIndexRow) *apiError {
	// Finish writes the client stopped waiting for, like event inserts.
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if failure := h.putObject(storeCtx, row.ObjectKey, wire); failure != nil {
		return failure
	}
	err := h.inserts.run(storeCtx, func(ctx context.Context) error { return h.index.storeReplay(ctx, row) })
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
	h.logger.Warn("replay index insert failed", "project_id", row.ProjectID, "error", err)
	failure := replayStorageUnavailable(time.Second)
	return &failure
}

func (h *replayIngest) putObject(ctx context.Context, key string, wire []byte) *apiError {
	admitted, probe := h.putBreaker.admit()
	if !admitted {
		wait, _ := h.putBreaker.unavailable()
		failure := replayStorageUnavailable(wait)
		return &failure
	}
	timer := time.NewTimer(replayPutWait)
	defer timer.Stop()
	select {
	case h.puts <- struct{}{}:
	case <-timer.C:
		h.putBreaker.abandon(probe)
		return &errReplayStoreBusy
	case <-ctx.Done():
		h.putBreaker.abandon(probe)
		return &errReplayStoreBusy
	}
	defer func() { <-h.puts }()
	putCtx, cancel := context.WithTimeout(ctx, replayPutTimeout)
	defer cancel()
	err := h.objects.Put(putCtx, key, wire, replayContentType, "gzip")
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
