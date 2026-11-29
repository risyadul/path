//go:build integration

package integration

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// SeaweedFS's master, volume and filer servers have no authentication. Only
// the signed S3 gateway may be reachable, and only from the collector and
// API on the storage network (review finding: a fresh container could read,
// write and delete objects through the filer).
func TestComposeObjectStoreIsolation(t *testing.T) {
	address := compose(t, "exec", "-T", "seaweedfs", "hostname", "-i")
	if address == "" || strings.ContainsAny(address, " \n") {
		t.Fatalf("SeaweedFS has addresses %q, want one", address)
	}

	// Caddy is not on the storage network: neither the name nor the address works.
	for _, target := range []string{"seaweedfs:8888", "seaweedfs:9333", "seaweedfs:8333",
		address + ":8888", address + ":9333", address + ":8080", address + ":8333", address + ":18333"} {
		if output, err := fetchFrom(t, "caddy", "http://"+target+"/"); err == nil || strings.Contains(output, "HTTP/") {
			t.Errorf("caddy reached %s: %v %s", target, err, output)
		}
	}

	// From the collector, the unauthenticated servers refuse connections.
	for _, port := range []string{"8888", "9333", "8080", "18888", "19333", "18080"} {
		output, err := fetchFrom(t, "collector", "http://seaweedfs:"+port+"/")
		if err == nil || !refused(output) {
			t.Errorf("collector reached seaweedfs:%s: %v %s", port, err, output)
		}
	}
	// The S3 gateway answers, but refuses an unsigned request.
	bucket := composeEnv(t, "collector", "PATH_S3_BUCKET")
	for _, path := range []string{"/" + bucket + "/", "/" + bucket + "/healthcheck/probe"} {
		output, err := fetchFrom(t, "collector", "http://seaweedfs:8333"+path)
		if err == nil || !strings.Contains(output, "403") {
			t.Errorf("unsigned S3 GET %s: %v %s", path, err, output)
		}
	}
}

// fetchFrom runs a short busybox wget inside a service container.
func fetchFrom(t *testing.T, service, url string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "docker", "compose", "-f", "../../deploy/docker-compose.yml",
		"exec", "-T", service, "wget", "-q", "-T", "3", "-O", "/dev/null", url)
	output, err := command.CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func refused(output string) bool {
	for _, marker := range []string{"refused", "can't connect", "Connection reset"} {
		if strings.Contains(output, marker) {
			return true
		}
	}
	return false
}
