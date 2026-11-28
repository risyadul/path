package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sync/semaphore"
)

func TestUploadChargesReceivedBytes(t *testing.T) {
	const budgetBytes = 16 << 20
	budget := newBatchBudget(budgetBytes)
	client := semaphore.NewWeighted(budget.clientBytes)
	reservation := batchReservation{budget: budget, client: client, declaredLarge: true}
	start := time.Now()
	upload := &uploadReader{
		body:             strings.NewReader(strings.Repeat(" ", 3*32<<10)),
		chargeWire:       true,
		controller:       http.NewResponseController(httptest.NewRecorder()),
		reservation:      &reservation,
		overall:          start.Add(minUploadTime),
		progressDeadline: start.Add(uploadGrace),
	}
	chunk := make([]byte, 32<<10)
	for _, received := range []int64{32 << 10, 64 << 10, 96 << 10} {
		if n, err := upload.Read(chunk); err != nil || n != len(chunk) {
			t.Fatalf("read %d bytes, error %v", n, err)
		}
		want := received * heapBytesPerDecodedByte
		if reservation.bytes != want || reservation.largeBytes != want {
			t.Fatalf("charged %d total/%d large, want %d", reservation.bytes, reservation.largeBytes, want)
		}
	}
	reservation.release()
	if !budget.total.TryAcquire(budgetBytes) || !budget.large.TryAcquire(budgetBytes*4/5) ||
		!client.TryAcquire(budget.clientBytes) {
		t.Fatal("wire charges were not released")
	}
}

func TestBatchReadFailuresReleaseAdmission(t *testing.T) {
	const clientBytes = 120 << 10
	const budgetBytes = clientBytes * heapBytesPerDecodedByte * clientBudgetDivisor
	payload := envelope(event(eventID))
	underBudget := payload + strings.Repeat(" ", clientBytes-len(payload))
	ratioFixture := payload + strings.Repeat(" ", gzipRatioFloor+1-len(payload))
	for _, test := range []struct {
		name     string
		body     string
		length   int64
		encoding string
		status   int
	}{
		{"mid-read budget exhaustion", underBudget + " ", clientBytes + 1, "", 429},
		{"short read", payload, int64(len(payload) + 1), "", 400},
		{"over-length read", underBudget, clientBytes - 1, "", 413},
		{"invalid gzip", payload, int64(len(payload)), "gzip", 400},
		{"gzip ratio limit", string(gzipBytes(t, ratioFixture)), -1, "gzip", 413},
		{"invalid JSON", "{}", 2, "", 400},
		{"success", underBudget, clientBytes, "", 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			budget := newBatchBudget(budgetBytes)
			handler := testBatchHandler(budget, netip.Addr{}, 1)
			request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer "+testKey)
			request.Header.Set("Content-Encoding", test.encoding)
			if test.length >= 0 {
				request.ContentLength = test.length
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, test.status, response.Body.String())
			}
			if test.status == 429 && response.Header().Get("Retry-After") != "1" {
				t.Fatal("missing Retry-After")
			}
			if test.name == "gzip ratio limit" && !strings.Contains(response.Body.String(), "decoded-to-wire ratio") {
				t.Fatal("missing gzip ratio rejection reason")
			}
			if !budget.total.TryAcquire(budgetBytes) || !budget.large.TryAcquire(budgetBytes*4/5) {
				t.Fatal("request leaked budget")
			}
			budget.total.Release(budgetBytes)
			budget.large.Release(budgetBytes * 4 / 5)
			request = httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(underBudget))
			request.Header.Set("Authorization", "Bearer "+testKey)
			response = httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("next request returned HTTP %d", response.Code)
			}
		})
	}
}

func TestDecodedBytesRespectLargeAllowance(t *testing.T) {
	const budgetBytes = heapBytesPerDecodedByte * 400 << 10
	budget := newBatchBudget(budgetBytes)
	hold := batchReservation{budget: budget, client: semaphore.NewWeighted(budgetBytes), declaredLarge: true}
	if !hold.grow(100 << 10) {
		t.Fatal("could not reserve large-upload capacity")
	}
	defer hold.release()

	const wireSize = 8 << 10
	reservation := batchReservation{budget: budget, client: semaphore.NewWeighted(budgetBytes)}
	defer reservation.release()

	// Gzip charges decoded bytes only; crossing the small-upload limit promotes
	// the reservation to the large allowance, which the hold has exhausted.
	reader := decodeReader{
		gzip:        strings.NewReader(strings.Repeat(" ", smallUploadLimit+1)),
		reservation: &reservation,
		ratioLimit:  wireSize * maxGzipRatio,
	}
	if _, err := io.ReadAll(&reader); !errors.Is(err, errBatchBudget) {
		t.Fatalf("got %v, want large-allowance failure", err)
	}
	if reservation.bytes < wireSize || reservation.largeBytes != 0 {
		t.Fatalf("partial charge total=%d large=%d", reservation.bytes, reservation.largeBytes)
	}
	if !budget.total.TryAcquire(budgetBytes - hold.bytes - reservation.bytes) {
		t.Fatal("failed promotion leaked global budget")
	}
	if !budget.large.TryAcquire(budgetBytes*4/5 - hold.largeBytes) {
		t.Fatal("failed promotion leaked large-upload budget")
	}
}

func TestGzipRatioBoundary(t *testing.T) {
	for _, wire := range []int64{512, 2048} {
		limit := max(gzipRatioFloor, wire*maxGzipRatio)
		for _, length := range []int64{limit, limit + 1} {
			reservation := batchReservation{budget: newBatchBudget(defaultBatchBudget), client: semaphore.NewWeighted(defaultBatchBudget / clientBudgetDivisor)}
			reader := decodeReader{
				gzip:        strings.NewReader(strings.Repeat(" ", int(length))),
				reservation: &reservation,
				ratioLimit:  gzipRatioLimit(wire),
			}
			decoded, err := io.ReadAll(&reader)
			reservation.release()
			if length == limit && (err != nil || int64(len(decoded)) != limit) {
				t.Fatalf("wire %d: decoded %d, error %v", wire, len(decoded), err)
			}
			if length > limit && !errors.Is(err, errGzipRatio) {
				t.Fatalf("wire %d: got %v, want ratio error", wire, err)
			}
		}
	}
}

type readDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *readDeadlineRecorder) SetReadDeadline(deadline time.Time) error {
	w.deadline = deadline
	return nil
}

type readFunc func(p []byte) (int, error)

func (read readFunc) Read(p []byte) (int, error) {
	return read(p)
}

func TestUploadProgressDeadline(t *testing.T) {
	writer := &readDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now().Add(-time.Second)
	budget := newBatchBudget(defaultBatchBudget)
	reservation := batchReservation{budget: budget, client: semaphore.NewWeighted(budget.clientBytes)}
	defer reservation.release()
	upload := &uploadReader{
		controller:       http.NewResponseController(writer),
		reservation:      &reservation,
		overall:          start.Add(minUploadTime),
		progressDeadline: start.Add(uploadGrace),
		body:             strings.NewReader("x"),
	}
	chunk := make([]byte, 1)
	if _, err := upload.Read(chunk); err != nil || !writer.deadline.Equal(start.Add(uploadGrace)) {
		t.Fatalf("initial deadline %v, error %v", writer.deadline, err)
	}
	progressDeadline := start.Add(uploadGrace + time.Second/minUploadRate)
	if !upload.progressDeadline.Equal(progressDeadline) {
		t.Fatalf("one byte extended deadline to %v, want %v", upload.progressDeadline, progressDeadline)
	}
	upload.body = readFunc(func([]byte) (int, error) { return 0, nil })
	if _, err := upload.Read(chunk); err != nil || !writer.deadline.Equal(progressDeadline) ||
		!upload.progressDeadline.Equal(progressDeadline) {
		t.Fatalf("read without progress changed timing: deadline %v, error %v", writer.deadline, err)
	}
	upload.overall = time.Now().Add(time.Second)
	if _, err := upload.Read(chunk); err != nil || !writer.deadline.Equal(upload.overall) {
		t.Fatalf("overall deadline was not enforced: deadline %v, error %v", writer.deadline, err)
	}
	upload.progressDeadline = time.Now().Add(-time.Millisecond)
	upload.body = unreadBody{t}
	if _, err := upload.Read(chunk); !errors.Is(err, os.ErrDeadlineExceeded) || bodyError(err).status != http.StatusRequestTimeout {
		t.Fatalf("got %v, want HTTP 408 progress timeout", err)
	}
	for size, want := range map[int64]time.Duration{
		16 << 10: minUploadTime, 200 << 10: 100 * time.Second, maxBatchBytes: maxUploadTime,
	} {
		if got := uploadDuration(size); got != want {
			t.Errorf("size %d: upload deadline %v, want %v", size, got, want)
		}
	}
}
