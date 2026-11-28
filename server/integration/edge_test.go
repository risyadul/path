//go:build integration

package integration

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestComposeCaddyConnectionLimit(t *testing.T) {
	const capPerSource = 256
	origin := publishedBaseURL(t)
	address, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	caddyID := compose(t, "ps", "-q", "caddy")
	if caddyRestarts(t) != 0 {
		t.Fatal("Caddy had already restarted before the test")
	}
	dial := func() net.Conn {
		t.Helper()
		conn, err := net.DialTimeout("tcp", address.Host, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		return conn
	}
	var idle []net.Conn
	t.Cleanup(func() {
		for _, conn := range idle {
			conn.Close()
		}
	})
	openIdle := func() {
		t.Helper()
		conn := dial()
		idle = append(idle, conn)
		if _, err := fmt.Fprintf(conn, "GET /healthz HTTP/1.1\r\nHost: %s\r\n\r\n", address.Host); err != nil {
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("could not open idle connection %d: %v", len(idle), err)
		}
		_, err = io.Copy(io.Discard, response.Body)
		err = errors.Join(err, response.Body.Close())
		if err != nil || response.StatusCode != http.StatusOK || response.Close {
			t.Fatalf("idle connection %d got HTTP %d, close %t, error %v", len(idle), response.StatusCode, response.Close, err)
		}
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	key := writeKey(t)
	checkUpload := func() {
		t.Helper()
		status, err := postBatch(t.Context(), client, origin, key, batchFixture, 0)
		if err != nil || status != http.StatusOK {
			t.Fatalf("upload with %d idle connections got HTTP %d, error %v", len(idle), status, err)
		}
	}

	checkUpload()
	for range capPerSource {
		openIdle()
		if len(idle) == capPerSource-2 {
			checkUpload()
		}
	}
	overflow := dial()
	defer overflow.Close()
	_, _ = fmt.Fprintf(overflow, "GET /healthz HTTP/1.1\r\nHost: %s\r\n\r\n", address.Host)
	response, err := http.ReadResponse(bufio.NewReader(overflow), nil)
	if err == nil {
		response.Body.Close()
		t.Fatalf("connection over the edge limit got HTTP %d", response.StatusCode)
	}
	var readErr net.Error
	if errors.As(err, &readErr) && readErr.Timeout() {
		t.Fatalf("connection over the edge limit waited for a timeout: %v", err)
	}
	for _, conn := range idle {
		conn.Close()
	}
	idle = nil
	checkUpload()
	if caddyRestarts(t) != 0 || compose(t, "ps", "-q", "caddy") != caddyID {
		t.Fatal("Caddy restarted or was replaced")
	}
	t.Logf("baseline 1/0/0; connection cap %d, overflow rejected, legit uploads 2/0/0, Caddy restarts 0 (HTTP 200/429/408)", capPerSource)
}

func TestComposeCGNATArrivals(t *testing.T) {
	const attempts = 100
	const size = 48 << 10
	const rate = 12 << 10
	const uploadTime = time.Duration(size) * time.Second / rate
	origin, key := publishedBaseURL(t), writeKey(t)
	body := batchFixture + strings.Repeat(" ", size-len(batchFixture))

	for _, target := range []int{3, 6} {
		t.Run(fmt.Sprintf("offered_%d", target), func(t *testing.T) {
			client := &http.Client{Timeout: 15 * time.Second}
			defer client.CloseIdleConnections()
			rng := rand.New(rand.NewPCG(8, 37))
			meanInterval := uploadTime / time.Duration(target)
			results := make(chan int, attempts)
			var requests sync.WaitGroup
			first := time.Now()
			next := first
			for i := range attempts {
				if i > 0 {
					next = next.Add(time.Duration(rng.ExpFloat64() * float64(meanInterval)))
					time.Sleep(time.Until(next))
				}
				requests.Go(func() {
					status, err := postBatch(t.Context(), client, origin, key, body, rate)
					if err != nil {
						t.Error(err)
					}
					results <- status
				})
			}
			last := time.Now()
			requests.Wait()
			close(results)
			counts := make(map[int]int)
			for status := range results {
				counts[status]++
			}
			restarts := caddyRestarts(t)
			offered := float64(attempts-1) * uploadTime.Seconds() / last.Sub(first).Seconds()
			t.Logf("offered %.2f, HTTP 200/429/408 %d/%d/%d, Caddy restarts %d",
				offered, counts[200], counts[429], counts[408], restarts)
			if counts[200]+counts[429] != attempts || restarts != 0 {
				t.Fatalf("unexpected response counts %v or restart count %d", counts, restarts)
			}
			if target == 3 && counts[429] > attempts/100 {
				t.Fatalf("HTTP 429 exceeded 1%% at offered load %.2f", offered)
			}
		})
	}
}

func postBatch(ctx context.Context, client *http.Client, origin, key, body string, rate int) (int, error) {
	var reader io.Reader = strings.NewReader(body)
	if rate > 0 {
		reader = &phoneUpload{body: reader, bytesPerSecond: rate}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/v1/batch", reader)
	if err != nil {
		return 0, err
	}
	request.ContentLength = int64(len(body))
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		return response.StatusCode, err
	}
	if response.StatusCode == http.StatusOK && response.Header.Get("X-Path-Ingest") != "dry-run" {
		return response.StatusCode, errors.New("missing dry-run response header")
	}
	if response.StatusCode == http.StatusTooManyRequests && response.Header.Get("Retry-After") != "1" {
		return response.StatusCode, errors.New("missing Retry-After response header")
	}
	return response.StatusCode, nil
}

func caddyRestarts(t *testing.T) int {
	t.Helper()
	id := compose(t, "ps", "-q", "caddy")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "docker", "inspect", "--format", "{{.RestartCount}}", id).CombinedOutput()
	if err != nil {
		t.Fatalf("inspect Caddy restart count: %v: %s", err, output)
	}
	count, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil {
		t.Fatal(err)
	}
	return count
}
