package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	maxBatchBytes = 10_000_000
	// Allow for gzip framing while bounding headers and empty gzip members.
	maxGzipBytes     = maxBatchBytes + 1_000_000
	uploadChunkBytes = 32 << 10
	smallUploadLimit = 256 << 10
	maxGzipRatio     = 50
	gzipRatioFloor   = 64 << 10
	uploadGrace      = 10 * time.Second
	minUploadRate    = 1 << 10
	minUploadTime    = 30 * time.Second
	maxUploadTime    = 120 * time.Second
	uploadSizingRate = 2 << 10
	responseTimeout  = 20 * time.Second
)

var (
	errBatchBudget = errors.New("batch byte budget exhausted")
	errGzipRatio   = errors.New("gzip expansion exceeds the decoded-to-wire ratio limit")
)

func checkBatchFraming(r *http.Request) (compressed bool, status int) {
	if r.ContentLength < 0 || (r.ContentLength == 0 && r.Header.Get("Content-Length") == "") {
		return false, http.StatusLengthRequired
	}
	limit := int64(maxBatchBytes)
	switch strings.ToLower(strings.TrimSpace(strings.Join(r.Header.Values("Content-Encoding"), ","))) {
	case "", "identity":
	case "gzip":
		compressed, limit = true, maxGzipBytes
	default:
		return false, http.StatusUnsupportedMediaType
	}
	if r.ContentLength > limit {
		return false, http.StatusRequestEntityTooLarge
	}
	return compressed, 0
}

type uploadReader struct {
	body             io.Reader
	controller       *http.ResponseController
	reservation      *batchReservation
	overall          time.Time
	progressDeadline time.Time
	wireBytes        int64
}

func (r *uploadReader) Read(p []byte) (int, error) {
	deadline := minTime(r.overall, r.progressDeadline)
	if !time.Now().Before(deadline) {
		return 0, os.ErrDeadlineExceeded
	}
	if err := r.controller.SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return 0, err
	}
	n, err := r.body.Read(p[:min(len(p), uploadChunkBytes)])
	if _, oversized := err.(*http.MaxBytesError); oversized {
		return 0, err
	}
	if n > 0 {
		now := time.Now()
		if !now.Before(deadline) {
			return 0, os.ErrDeadlineExceeded
		}
		// Bytes buy time at the minimum rate, up to one grace period of credit.
		credit := time.Duration(n) * time.Second / minUploadRate
		r.progressDeadline = minTime(r.progressDeadline.Add(credit), now.Add(uploadGrace))
		r.wireBytes += int64(n)
		if !r.reservation.grow(r.wireBytes) {
			return 0, errBatchBudget
		}
	}
	return n, err
}

func uploadDuration(length int64) time.Duration {
	scaled := time.Duration(length) * time.Second / uploadSizingRate
	return min(max(scaled, minUploadTime), maxUploadTime)
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

type decodeReader struct {
	gzip        io.Reader
	reservation *batchReservation
	wireBytes   int64
	decoded     int64
	ratioLimit  int64
}

func (r *decodeReader) Read(p []byte) (int, error) {
	limit := min(int64(maxBatchBytes), r.ratioLimit)
	n, err := r.gzip.Read(p[:min(int64(len(p)), limit-r.decoded+1, uploadChunkBytes)])
	if r.decoded+int64(n) > maxBatchBytes {
		return 0, &http.MaxBytesError{Limit: maxBatchBytes}
	}
	if r.decoded+int64(n) > r.ratioLimit {
		return 0, errGzipRatio
	}
	r.decoded += int64(n)
	if !r.reservation.grow(r.wireBytes + r.decoded) {
		return 0, errBatchBudget
	}
	return n, err
}

func readBatchBody(w http.ResponseWriter, r *http.Request, compressed bool, reservation *batchReservation) ([]byte, error) {
	controller := http.NewResponseController(w)
	start := time.Now()
	overall := start.Add(uploadDuration(r.ContentLength))
	// The server's write timeout starts before it has read the request body.
	controller.SetWriteDeadline(overall.Add(responseTimeout))
	upload := &uploadReader{
		body:             http.MaxBytesReader(w, r.Body, r.ContentLength),
		controller:       controller,
		reservation:      reservation,
		overall:          overall,
		progressDeadline: start.Add(uploadGrace),
	}
	body, err := io.ReadAll(upload)
	controller.SetWriteDeadline(time.Now().Add(responseTimeout))
	if err != nil {
		return nil, err
	}
	if upload.wireBytes != r.ContentLength {
		return nil, io.ErrUnexpectedEOF
	}
	controller.SetReadDeadline(time.Time{})
	if compressed {
		return decompressBatch(body, reservation)
	}
	return body, nil
}

func decompressBatch(body []byte, reservation *batchReservation) ([]byte, error) {
	zip, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer zip.Close()
	wireBytes := int64(len(body))
	reader := &decodeReader{
		gzip:        zip,
		reservation: reservation,
		wireBytes:   wireBytes,
		ratioLimit:  max(gzipRatioFloor, wireBytes*maxGzipRatio),
	}
	return io.ReadAll(reader)
}

func bodyErrorStatus(err error) int {
	var sizeError *http.MaxBytesError
	var networkError net.Error
	switch {
	case errors.Is(err, errBatchBudget):
		return http.StatusTooManyRequests
	case errors.As(err, &sizeError):
		return http.StatusRequestEntityTooLarge
	case errors.As(err, &networkError) && networkError.Timeout():
		return http.StatusRequestTimeout
	default:
		return http.StatusBadRequest
	}
}
