package s3_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/risyadul/path/server/internal/s3"
	"github.com/risyadul/path/server/internal/s3/s3test"
)

func TestClientRoundTrip(t *testing.T) {
	server := s3test.New(t)
	client := s3.New(server.Config(), 4)
	defer client.Close()
	ctx := t.Context()

	if err := client.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	key := "replay/p/2026/11/29/s/00000001.pb.gz"
	if err := client.Put(ctx, key, []byte("chunk"), "application/x-protobuf", "gzip"); err != nil {
		t.Fatal(err)
	}
	object, err := client.Get(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(object.Body)
	object.Body.Close()
	if string(body) != "chunk" || object.ContentEncoding != "gzip" || object.ContentType != "application/x-protobuf" || object.Size != 5 {
		t.Fatalf("got %q %+v", body, object)
	}
	if _, err := client.Get(ctx, "missing"); !errors.Is(err, s3.ErrNotFound) {
		t.Fatalf("missing object: %v", err)
	}
	if err := client.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, ok := server.Object(key); ok {
		t.Fatal("object survived delete")
	}
}

func TestClientPutIfAbsentAndHead(t *testing.T) {
	server := s3test.New(t)
	client := s3.New(server.Config(), 4)
	ctx := t.Context()
	key := "replay/p/2026/11/29/s/00000002.pb.gz"

	if _, err := client.Head(ctx, key); !errors.Is(err, s3.ErrNotFound) {
		t.Fatalf("head of a missing object: %v", err)
	}
	if err := client.PutIfAbsent(ctx, key, []byte("first"), "application/x-protobuf", "gzip", map[string]string{"sha256": "aaa"}); err != nil {
		t.Fatal(err)
	}
	err := client.PutIfAbsent(ctx, key, []byte("second"), "application/x-protobuf", "gzip", map[string]string{"sha256": "bbb"})
	if !errors.Is(err, s3.ErrPreconditionFailed) {
		t.Fatalf("second conditional put: %v", err)
	}
	object, _ := server.Object(key)
	if string(object.Body) != "first" {
		t.Fatalf("conditional put replaced the object with %q", object.Body)
	}
	metadata, err := client.Head(ctx, key)
	if err != nil || metadata["sha256"] != "aaa" {
		t.Fatalf("head metadata %v, error %v", metadata, err)
	}
}

func TestClientListAndDeleteObjects(t *testing.T) {
	server := s3test.New(t)
	client := s3.New(server.Config(), 4)
	ctx := t.Context()
	var keys []string
	for day := 1; day <= 3; day++ {
		for chunk := range 3 {
			key := fmt.Sprintf("replay/p/2026/11/%02d/s/%08d.pb.gz", day, chunk)
			keys = append(keys, key)
			server.PutObject(key, s3test.Object{Body: []byte("x")})
		}
	}

	var prefixes []string
	continuation := ""
	for {
		page, err := client.List(ctx, "replay/p/2026/11/", "/", continuation, 2)
		if err != nil {
			t.Fatal(err)
		}
		prefixes = append(prefixes, page.CommonPrefixes...)
		if !page.IsTruncated {
			break
		}
		continuation = page.NextContinuation
	}
	want := []string{"replay/p/2026/11/01/", "replay/p/2026/11/02/", "replay/p/2026/11/03/"}
	if !slices.Equal(prefixes, want) {
		t.Fatalf("prefixes %v", prefixes)
	}

	if err := client.DeleteObjects(ctx, keys[:3]); err != nil {
		t.Fatal(err)
	}
	for _, key := range server.Keys() {
		if strings.Contains(key, "/11/01/") {
			t.Fatalf("%s survived DeleteObjects", key)
		}
	}
}

func TestClientReportsServerErrors(t *testing.T) {
	server := s3test.New(t)
	client := s3.New(server.Config(), 4)
	server.SetFailure(http.StatusServiceUnavailable)
	err := client.Put(t.Context(), "k", []byte("x"), "application/octet-stream", "")
	if err == nil || errors.Is(err, s3.ErrNotFound) || !strings.Contains(err.Error(), "503") {
		t.Fatalf("got %v", err)
	}
}

func TestClientRejectsWrongSecret(t *testing.T) {
	server := s3test.New(t)
	cfg := server.Config()
	cfg.SecretKey = "wrong"
	err := s3.New(cfg, 1).Put(t.Context(), "k", []byte("x"), "text/plain", "")
	if err == nil || !strings.Contains(err.Error(), "SignatureDoesNotMatch") {
		t.Fatalf("got %v", err)
	}
}

func TestLoadConfig(t *testing.T) {
	base := map[string]string{
		"PATH_S3_ENDPOINT":   "http://seaweedfs:8333",
		"PATH_S3_BUCKET":     "path-replay",
		"PATH_S3_ACCESS_KEY": "access",
		"PATH_S3_SECRET_KEY": "secret-value",
	}
	getenv := func(overrides map[string]string) func(string) string {
		return func(key string) string {
			if value, ok := overrides[key]; ok {
				return value
			}
			return base[key]
		}
	}
	cfg, err := s3.LoadConfig(getenv(nil))
	if err != nil || cfg.Region != "us-east-1" || !cfg.ForcePathStyle || cfg.Endpoint.String() != "http://seaweedfs:8333" {
		t.Fatalf("defaults: %+v %v", cfg, err)
	}
	cfg, err = s3.LoadConfig(getenv(map[string]string{"PATH_S3_FORCE_PATH_STYLE": "0", "PATH_S3_REGION": "auto"}))
	if err != nil || cfg.ForcePathStyle || cfg.Region != "auto" {
		t.Fatalf("overrides: %+v %v", cfg, err)
	}
	for name, overrides := range map[string]map[string]string{
		"missing endpoint":  {"PATH_S3_ENDPOINT": ""},
		"endpoint path":     {"PATH_S3_ENDPOINT": "http://host/bucket"},
		"endpoint userinfo": {"PATH_S3_ENDPOINT": "http://a:b@host"},
		"ftp endpoint":      {"PATH_S3_ENDPOINT": "ftp://host"},
		"bad bucket":        {"PATH_S3_BUCKET": "Path_Replay"},
		"missing secret":    {"PATH_S3_SECRET_KEY": ""},
		"bad path style":    {"PATH_S3_FORCE_PATH_STYLE": "yes"},
	} {
		if _, err := s3.LoadConfig(getenv(overrides)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "secret-value") {
			t.Errorf("%s: error echoes the secret", name)
		}
	}
}
