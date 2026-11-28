//go:build integration

package integration

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestComposeReadiness(t *testing.T) {
	for _, service := range []string{"collector", "api"} {
		output := compose(t, "exec", "-T", service, "wget", "-qO-", "http://127.0.0.1:8080/readyz")
		if output != "ok" {
			t.Fatalf("%s readiness returned %q", service, output)
		}
	}

	client := &http.Client{Timeout: 5 * time.Second}
	origin := baseURL(t)
	for _, path := range []string{"/readyz", "/api/readyz"} {
		response, err := client.Get(origin + path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s returned HTTP %d, read error %v", path, response.StatusCode, err)
		}
	}
}

const batchFixture = `{"schema_version":1,"batch_id":"019bc460-d001-7000-8000-000000000000","sent_at":"2026-11-28T00:00:00Z","events":[{"event_id":"019bc460-d002-7000-8000-000000000000"}]}`

func TestComposeSlowPhoneUploads(t *testing.T) {
	origin, key := baseURL(t), writeKey(t)
	client := &http.Client{Timeout: 70 * time.Second}
	for _, rate := range []int{4, 8, 12} {
		t.Run(fmt.Sprintf("%d KiB per second", rate), func(t *testing.T) {
			t.Parallel()
			for _, size := range []int{16, 48, 200} {
				t.Run(fmt.Sprintf("%d KiB", size), func(t *testing.T) {
					body := batchFixture + strings.Repeat(" ", (size<<10)-len(batchFixture))
					request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/v1/batch",
						&phoneUpload{body: strings.NewReader(body), bytesPerSecond: rate << 10})
					if err != nil {
						t.Fatal(err)
					}
					request.ContentLength = int64(len(body))
					request.Header.Set("Authorization", "Bearer "+key)
					start := time.Now()
					response, err := client.Do(request)
					if err != nil {
						t.Fatal(err)
					}
					defer response.Body.Close()
					if response.StatusCode != http.StatusOK || response.Header.Get("X-Path-Ingest") != "dry-run" {
						body, _ := io.ReadAll(response.Body)
						t.Fatalf("phone upload returned HTTP %d: %s", response.StatusCode, body)
					}
					if _, err := io.Copy(io.Discard, response.Body); err != nil {
						t.Fatal(err)
					}
					t.Logf("HTTP %d in %s, Caddy restarts %d", response.StatusCode, time.Since(start).Round(time.Millisecond), caddyRestarts(t))
				})
			}
		})
	}
}

type phoneUpload struct {
	body           io.Reader
	bytesPerSecond int
}

func (p *phoneUpload) Read(out []byte) (int, error) {
	n, err := p.body.Read(out[:min(len(out), 1<<10)])
	time.Sleep(time.Duration(n) * time.Second / time.Duration(p.bytesPerSecond))
	return n, err
}

func TestComposeGzipRatioLimit(t *testing.T) {
	var wire bytes.Buffer
	zip := gzip.NewWriter(&wire)
	body := batchFixture + strings.Repeat(" ", (64<<10)+1-len(batchFixture))
	if _, err := io.WriteString(zip, body); err != nil {
		t.Fatal(err)
	}
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", &wire)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	request.Header.Set("Content-Encoding", "gzip")
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	message, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusRequestEntityTooLarge ||
		!strings.Contains(string(message), "decoded-to-wire ratio") {
		t.Fatalf("gzip ratio fixture returned HTTP %d, body %q, read error %v", response.StatusCode, message, err)
	}
}

func TestComposeIdleUpload(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	go func() {
		io.WriteString(writer, batchFixture[:1])
	}()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", reader)
	if err != nil {
		t.Fatal(err)
	}
	request.ContentLength = int64(len(batchFixture))
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	client := &http.Client{Timeout: 15 * time.Second}
	started := time.Now()
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	elapsed := time.Since(started)
	if response.StatusCode != http.StatusRequestTimeout || elapsed < 9*time.Second || elapsed > 13*time.Second {
		t.Fatalf("stalled upload returned HTTP %d in %v, want HTTP 408 near ten seconds", response.StatusCode, elapsed)
	}
	t.Logf("stalled upload returned HTTP %d in %s", response.StatusCode, elapsed.Round(time.Millisecond))
}

func TestComposeConfigRange(t *testing.T) {
	client := &http.Client{Timeout: 5 * time.Second}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL(t)+"/v1/config?app_version=1.0.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	request.Header.Set("Range", "bytes=0-0")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("Content-Range") != "" || !json.Valid(body) {
		t.Fatalf("Range returned HTTP %d, Content-Range %q, body %q, error %v", response.StatusCode, response.Header.Get("Content-Range"), body, err)
	}
}

func TestComposeBatchRequiresLength(t *testing.T) {
	t.Run("empty POST without a length header", testComposeEmptyPOSTWithoutLength)
	t.Run("chunked POST", testComposeChunkedPOST)
}

func testComposeChunkedPOST(t *testing.T) {
	client := &http.Client{Timeout: 5 * time.Second}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", io.NopCloser(strings.NewReader("{}")))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusLengthRequired {
		t.Fatalf("got HTTP %d, want 411", response.StatusCode)
	}
}

func testComposeEmptyPOSTWithoutLength(t *testing.T) {
	origin, err := url.Parse(baseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", origin.Host, 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "POST /v1/batch HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nConnection: close\r\n\r\n", origin.Host, writeKey(t)); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusLengthRequired {
		t.Fatalf("got HTTP %d, want 411", response.StatusCode)
	}
}

func writeKey(t *testing.T) string {
	t.Helper()
	keys := compose(t, "exec", "-T", "collector", "printenv", "PATH_WRITE_KEYS")
	key, _, _ := strings.Cut(keys, ",")
	return strings.TrimSpace(key)
}

func baseURL(t *testing.T) string {
	t.Helper()
	if value := os.Getenv("PATH_BASE_URL"); value != "" {
		return strings.TrimRight(value, "/")
	}
	return publishedBaseURL(t)
}

func publishedBaseURL(t *testing.T) string {
	t.Helper()
	return "http://" + compose(t, "port", "edge", "8080")
}

func compose(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "docker", append([]string{"compose", "-f", "../../deploy/docker-compose.yml"}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("docker compose %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}
