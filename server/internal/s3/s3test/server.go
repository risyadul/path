// Package s3test is an in-memory S3 bucket for tests. It verifies SigV4
// signatures with the s3 package's signer and implements the subset of the
// API the s3 client uses.
package s3test

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/s3"
)

const (
	AccessKey = "path-test-access"
	SecretKey = "path-test-secret-key"
	Bucket    = "path-replay"
)

// Object is one stored object.
type Object struct {
	Body            []byte
	ContentType     string
	ContentEncoding string
	// Metadata holds x-amz-meta-* headers by lower-case name without the prefix.
	Metadata map[string]string
}

// Server is a fake S3 endpoint with one bucket, using path-style addressing.
type Server struct {
	*httptest.Server
	mu      sync.Mutex
	objects map[string]Object
	// Fail, when set, answers every request with this status.
	fail int
	puts int
}

// New starts a server and stops it when the test ends.
func New(t testing.TB) *Server {
	s := &Server{objects: map[string]Object{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Config returns client settings for this server.
func (s *Server) Config() s3.Config {
	endpoint, _ := url.Parse(s.URL)
	return s3.Config{Endpoint: endpoint, Region: "us-east-1", Bucket: Bucket, AccessKey: AccessKey, SecretKey: SecretKey, ForcePathStyle: true}
}

// SetFailure makes every request fail with status; 0 restores service.
func (s *Server) SetFailure(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = status
}

// Object returns a stored object.
func (s *Server) Object(key string) (Object, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	object, ok := s.objects[key]
	return object, ok
}

// Keys lists stored keys in order.
func (s *Server) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := make([]string, 0, len(s.objects))
	for key := range s.objects {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// Puts counts successful PUT requests.
func (s *Server) Puts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.puts
}

// PutObject stores an object directly.
func (s *Server) PutObject(key string, object Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = object
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	fail := s.fail
	s.mu.Unlock()
	if fail != 0 {
		writeError(w, fail, "InternalError")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "IncompleteBody")
		return
	}
	if !validSignature(r, body) {
		writeError(w, http.StatusForbidden, "SignatureDoesNotMatch")
		return
	}
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if bucket != Bucket {
		writeError(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	query := r.URL.Query()
	switch {
	case key == "" && r.Method == http.MethodHead:
	case key == "" && r.Method == http.MethodGet && query.Get("list-type") == "2":
		s.list(w, query)
	case key == "" && r.Method == http.MethodPost && query.Has("delete"):
		s.deleteObjects(w, body)
	case key != "" && r.Method == http.MethodPut:
		s.mu.Lock()
		_, exists := s.objects[key]
		if exists && r.Header.Get("If-None-Match") == "*" {
			s.mu.Unlock()
			writeError(w, http.StatusPreconditionFailed, "PreconditionFailed")
			return
		}
		s.objects[key] = Object{Body: body, ContentType: r.Header.Get("Content-Type"),
			ContentEncoding: r.Header.Get("Content-Encoding"), Metadata: metadata(r.Header)}
		s.puts++
		s.mu.Unlock()
	case key != "" && r.Method == http.MethodHead:
		object, ok := s.Object(key)
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		for name, value := range object.Metadata {
			w.Header().Set("X-Amz-Meta-"+name, value)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(object.Body)))
	case key != "" && r.Method == http.MethodGet:
		object, ok := s.Object(key)
		if !ok {
			writeError(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		w.Header().Set("Content-Type", object.ContentType)
		if object.ContentEncoding != "" {
			w.Header().Set("Content-Encoding", object.ContentEncoding)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(object.Body)))
		w.Write(object.Body)
	case key != "" && r.Method == http.MethodDelete:
		s.mu.Lock()
		delete(s.objects, key)
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, http.StatusNotImplemented, "NotImplemented")
	}
}

func metadata(header http.Header) map[string]string {
	values := map[string]string{}
	for name, value := range header {
		if lower := strings.ToLower(name); strings.HasPrefix(lower, "x-amz-meta-") && len(value) > 0 {
			values[strings.TrimPrefix(lower, "x-amz-meta-")] = value[0]
		}
	}
	return values
}

func validSignature(r *http.Request, body []byte) bool {
	auth := r.Header.Get("Authorization")
	stamp, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil || r.Header.Get("X-Amz-Content-Sha256") != s3.PayloadHash(body) {
		return false
	}
	_, signedPart, ok := strings.Cut(auth, "SignedHeaders=")
	if !ok {
		return false
	}
	signed, _, _ := strings.Cut(signedPart, ",")
	check, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), nil)
	for _, name := range strings.Split(signed, ";") {
		if name == "host" {
			continue
		}
		if value := r.Header.Values(name); len(value) > 0 {
			check.Header[http.CanonicalHeaderKey(name)] = value
		}
	}
	s3.Sign(check, s3.Credentials{AccessKey: AccessKey, SecretKey: SecretKey, Region: "us-east-1", Service: "s3"}, s3.PayloadHash(body), stamp)
	return check.Header.Get("Authorization") == auth
}

type listResult struct {
	XMLName               xml.Name `xml:"ListBucketResult"`
	Contents              []struct{ Key string }
	CommonPrefixes        []struct{ Prefix string }
	IsTruncated           bool
	NextContinuationToken string `xml:",omitempty"`
}

func (s *Server) list(w http.ResponseWriter, query url.Values) {
	prefix, delimiter := query.Get("prefix"), query.Get("delimiter")
	limit, _ := strconv.Atoi(query.Get("max-keys"))
	if limit <= 0 {
		limit = 1000
	}
	after := query.Get("continuation-token")
	var result listResult
	seen := map[string]bool{}
	count := 0
	for _, key := range s.Keys() {
		if !strings.HasPrefix(key, prefix) || key <= after {
			continue
		}
		entry := key
		if delimiter != "" {
			if index := strings.Index(key[len(prefix):], delimiter); index >= 0 {
				entry = key[:len(prefix)+index+len(delimiter)]
			}
		}
		if seen[entry] {
			continue
		}
		if count == limit {
			result.IsTruncated = true
			break
		}
		seen[entry] = true
		count++
		if entry != key {
			result.CommonPrefixes = append(result.CommonPrefixes, struct{ Prefix string }{entry})
			result.NextContinuationToken = entry + "\xff"
		} else {
			result.Contents = append(result.Contents, struct{ Key string }{key})
			result.NextContinuationToken = key
		}
	}
	if !result.IsTruncated {
		result.NextContinuationToken = ""
	}
	w.Header().Set("Content-Type", "application/xml")
	xml.NewEncoder(w).Encode(result)
}

func (s *Server) deleteObjects(w http.ResponseWriter, body []byte) {
	var request struct {
		Objects []struct{ Key string } `xml:"Object"`
	}
	if err := xml.Unmarshal(body, &request); err != nil {
		writeError(w, http.StatusBadRequest, "MalformedXML")
		return
	}
	s.mu.Lock()
	for _, object := range request.Objects {
		delete(s.objects, object.Key)
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/xml")
	io.WriteString(w, `<DeleteResult></DeleteResult>`)
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	io.WriteString(w, "<Error><Code>"+code+"</Code></Error>")
}
