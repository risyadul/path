package s3

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound reports a missing object or bucket.
var ErrNotFound = errors.New("s3: not found")

// ErrPreconditionFailed reports a conditional write whose key already holds an object.
var ErrPreconditionFailed = errors.New("s3: precondition failed")

const metadataPrefix = "X-Amz-Meta-"

const (
	maxErrorBody = 16 << 10
	maxListBody  = 8 << 20
	// DeleteObjects accepts at most this many keys per request.
	maxDeleteKeys = 1000
)

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

// Config names the store and its credentials.
type Config struct {
	Endpoint       *url.URL
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	ForcePathStyle bool
}

// LoadConfig reads PATH_S3_* settings. Errors never echo the secret key.
func LoadConfig(getenv func(string) string) (Config, error) {
	raw := strings.TrimSpace(getenv("PATH_S3_ENDPOINT"))
	endpoint, err := url.Parse(raw)
	if raw == "" || err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" ||
		endpoint.User != nil || (endpoint.Path != "" && endpoint.Path != "/") || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return Config{}, errors.New("PATH_S3_ENDPOINT must be an http or https origin such as https://s3.eu-central-1.amazonaws.com")
	}
	endpoint.Path = ""
	region := strings.TrimSpace(getenv("PATH_S3_REGION"))
	if region == "" {
		region = "us-east-1"
	}
	bucket := strings.TrimSpace(getenv("PATH_S3_BUCKET"))
	if !bucketName.MatchString(bucket) {
		return Config{}, errors.New("PATH_S3_BUCKET must be a lowercase S3 bucket name")
	}
	access, secret := getenv("PATH_S3_ACCESS_KEY"), getenv("PATH_S3_SECRET_KEY")
	if strings.TrimSpace(access) == "" || secret == "" {
		return Config{}, errors.New("PATH_S3_ACCESS_KEY and PATH_S3_SECRET_KEY are required")
	}
	forcePathStyle := true
	switch getenv("PATH_S3_FORCE_PATH_STYLE") {
	case "", "1", "true":
	case "0", "false":
		forcePathStyle = false
	default:
		return Config{}, errors.New("PATH_S3_FORCE_PATH_STYLE must be 0 or 1")
	}
	return Config{Endpoint: endpoint, Region: region, Bucket: bucket, AccessKey: access, SecretKey: secret, ForcePathStyle: forcePathStyle}, nil
}

// Client talks to one bucket.
type Client struct {
	cfg  Config
	http *http.Client
	now  func() time.Time
}

// New returns a client with a bounded connection pool. maxConns caps open
// connections to the store; 0 means 16.
func New(cfg Config, maxConns int) *Client {
	if maxConns <= 0 {
		maxConns = 16
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxConnsPerHost:       maxConns,
		MaxIdleConnsPerHost:   maxConns,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		// Objects keep their own Content-Encoding; never let the transport
		// decompress a body we pass through.
		DisableCompression: true,
	}
	return &Client{cfg: cfg, http: &http.Client{Transport: transport, CheckRedirect: noRedirects}, now: time.Now}
}

func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Bucket names the configured bucket.
func (c *Client) Bucket() string { return c.cfg.Bucket }

// Close releases idle connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) objectURL(key string, query url.Values) *url.URL {
	u := *c.cfg.Endpoint
	if c.cfg.ForcePathStyle {
		u.Path = "/" + c.cfg.Bucket + "/" + key
	} else {
		u.Host = c.cfg.Bucket + "." + u.Host
		u.Path = "/" + key
	}
	if key == "" {
		u.Path = strings.TrimSuffix(u.Path, "/")
		if u.Path == "" {
			u.Path = "/"
		}
	}
	// Encode the path the same way the signer does so both agree.
	u.RawPath = canonicalPath(&u)
	u.RawQuery = canonicalQuery(query)
	return &u
}

func (c *Client) do(ctx context.Context, method string, u *url.URL, body []byte, header http.Header) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return nil, fmt.Errorf("build S3 request: %w", err)
	}
	for name, values := range header {
		req.Header[name] = values
	}
	hash := EmptyPayloadHash
	if body != nil {
		hash = PayloadHash(body)
		req.ContentLength = int64(len(body))
	}
	Sign(req, Credentials{AccessKey: c.cfg.AccessKey, SecretKey: c.cfg.SecretKey, Region: c.cfg.Region, Service: "s3"}, hash, c.now())
	response, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("S3 %s: %w", method, err)
	}
	return response, nil
}

// Put stores body under key, replacing any existing object.
func (c *Client) Put(ctx context.Context, key string, body []byte, contentType, contentEncoding string) error {
	header := http.Header{"Content-Type": {contentType}}
	if contentEncoding != "" {
		header.Set("Content-Encoding", contentEncoding)
	}
	response, err := c.do(ctx, http.MethodPut, c.objectURL(key, nil), body, header)
	if err != nil {
		return err
	}
	defer drain(response)
	if response.StatusCode/100 != 2 {
		return responseError("PUT", response)
	}
	return nil
}

// PutIfAbsent stores body under key only when the key holds no object
// (If-None-Match: *), and returns ErrPreconditionFailed when it does.
// Metadata is stored as x-amz-meta-* headers; names must be lower case.
// A store without conditional writes ignores the header and replaces the
// object, so callers that need first-write-wins also compare metadata.
func (c *Client) PutIfAbsent(ctx context.Context, key string, body []byte, contentType, contentEncoding string, metadata map[string]string) error {
	header := http.Header{"Content-Type": {contentType}, "If-None-Match": {"*"}}
	if contentEncoding != "" {
		header.Set("Content-Encoding", contentEncoding)
	}
	for name, value := range metadata {
		header.Set(metadataPrefix+name, value)
	}
	response, err := c.do(ctx, http.MethodPut, c.objectURL(key, nil), body, header)
	if err != nil {
		return err
	}
	defer drain(response)
	if response.StatusCode == http.StatusPreconditionFailed {
		return fmt.Errorf("S3 PUT %s: %w", key, ErrPreconditionFailed)
	}
	if response.StatusCode/100 != 2 {
		return responseError("PUT", response)
	}
	return nil
}

// Head returns the user metadata of the object at key, keyed by lower-case
// name without the x-amz-meta- prefix. It returns ErrNotFound when the
// object does not exist.
func (c *Client) Head(ctx context.Context, key string) (map[string]string, error) {
	response, err := c.do(ctx, http.MethodHead, c.objectURL(key, nil), nil, nil)
	if err != nil {
		return nil, err
	}
	defer drain(response)
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("S3 HEAD %s: %w", key, ErrNotFound)
	}
	if response.StatusCode/100 != 2 {
		return nil, responseError("HEAD", response)
	}
	metadata := map[string]string{}
	for name, values := range response.Header {
		if len(name) > len(metadataPrefix) && strings.EqualFold(name[:len(metadataPrefix)], metadataPrefix) && len(values) > 0 {
			metadata[strings.ToLower(name[len(metadataPrefix):])] = values[0]
		}
	}
	return metadata, nil
}

// Object is an open object body. Callers close Body.
type Object struct {
	Body            io.ReadCloser
	Size            int64
	ContentType     string
	ContentEncoding string
}

// Get opens the object at key. It returns ErrNotFound when it does not exist.
func (c *Client) Get(ctx context.Context, key string) (*Object, error) {
	response, err := c.do(ctx, http.MethodGet, c.objectURL(key, nil), nil, nil)
	if err != nil {
		return nil, err
	}
	if response.StatusCode/100 != 2 {
		defer drain(response)
		return nil, responseError("GET", response)
	}
	return &Object{
		Body:            response.Body,
		Size:            response.ContentLength,
		ContentType:     response.Header.Get("Content-Type"),
		ContentEncoding: response.Header.Get("Content-Encoding"),
	}, nil
}

// Delete removes the object at key. Deleting a missing object succeeds.
func (c *Client) Delete(ctx context.Context, key string) error {
	response, err := c.do(ctx, http.MethodDelete, c.objectURL(key, nil), nil, nil)
	if err != nil {
		return err
	}
	defer drain(response)
	if response.StatusCode/100 != 2 && response.StatusCode != http.StatusNotFound {
		return responseError("DELETE", response)
	}
	return nil
}

type deleteRequest struct {
	XMLName xml.Name       `xml:"Delete"`
	Quiet   bool           `xml:"Quiet"`
	Objects []deleteObject `xml:"Object"`
}

type deleteObject struct {
	Key string `xml:"Key"`
}

type deleteResult struct {
	Errors []struct {
		Key     string `xml:"Key"`
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	} `xml:"Error"`
}

// DeleteObjects removes keys in batches of up to 1,000 per request.
func (c *Client) DeleteObjects(ctx context.Context, keys []string) error {
	for start := 0; start < len(keys); start += maxDeleteKeys {
		batch := keys[start:min(start+maxDeleteKeys, len(keys))]
		request := deleteRequest{Quiet: true, Objects: make([]deleteObject, len(batch))}
		for i, key := range batch {
			request.Objects[i] = deleteObject{Key: key}
		}
		body, err := xml.Marshal(request)
		if err != nil {
			return fmt.Errorf("encode S3 delete request: %w", err)
		}
		sum := md5.Sum(body)
		header := http.Header{
			"Content-Type": {"application/xml"},
			"Content-Md5":  {base64.StdEncoding.EncodeToString(sum[:])},
		}
		response, err := c.do(ctx, http.MethodPost, c.objectURL("", url.Values{"delete": {""}}), body, header)
		if err != nil {
			return err
		}
		if response.StatusCode/100 != 2 {
			err := responseError("DeleteObjects", response)
			drain(response)
			return err
		}
		var result deleteResult
		err = xml.NewDecoder(io.LimitReader(response.Body, maxListBody)).Decode(&result)
		drain(response)
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("decode S3 delete result: %w", err)
		}
		if len(result.Errors) > 0 {
			first := result.Errors[0]
			return fmt.Errorf("S3 DeleteObjects: %d keys failed, first %q: %s", len(result.Errors), first.Key, first.Code)
		}
	}
	return nil
}

// ListPage is one page of ListObjectsV2.
type ListPage struct {
	Keys             []string
	CommonPrefixes   []string
	NextContinuation string
	IsTruncated      bool
}

type listResult struct {
	Contents []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
	CommonPrefixes []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// List returns one page of keys under prefix. With a delimiter, keys that
// contain it after the prefix are grouped into CommonPrefixes.
func (c *Client) List(ctx context.Context, prefix, delimiter, continuation string, maxKeys int) (ListPage, error) {
	query := url.Values{"list-type": {"2"}, "prefix": {prefix}, "max-keys": {strconv.Itoa(max(1, min(maxKeys, 1000)))}}
	if delimiter != "" {
		query.Set("delimiter", delimiter)
	}
	if continuation != "" {
		query.Set("continuation-token", continuation)
	}
	response, err := c.do(ctx, http.MethodGet, c.objectURL("", query), nil, nil)
	if err != nil {
		return ListPage{}, err
	}
	defer drain(response)
	if response.StatusCode/100 != 2 {
		return ListPage{}, responseError("LIST", response)
	}
	var result listResult
	if err := xml.NewDecoder(io.LimitReader(response.Body, maxListBody)).Decode(&result); err != nil {
		return ListPage{}, fmt.Errorf("decode S3 list: %w", err)
	}
	page := ListPage{IsTruncated: result.IsTruncated, NextContinuation: result.NextContinuationToken}
	for _, item := range result.Contents {
		page.Keys = append(page.Keys, item.Key)
	}
	for _, item := range result.CommonPrefixes {
		page.CommonPrefixes = append(page.CommonPrefixes, item.Prefix)
	}
	if page.IsTruncated && page.NextContinuation == "" {
		return ListPage{}, errors.New("S3 list is truncated without a continuation token")
	}
	return page, nil
}

// Ping checks that the bucket exists and the credentials can reach it.
func (c *Client) Ping(ctx context.Context) error {
	response, err := c.do(ctx, http.MethodHead, c.objectURL("", nil), nil, nil)
	if err != nil {
		return err
	}
	defer drain(response)
	if response.StatusCode/100 != 2 {
		return responseError("HEAD bucket", response)
	}
	return nil
}

type errorBody struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func responseError(operation string, response *http.Response) error {
	var body errorBody
	_ = xml.NewDecoder(io.LimitReader(response.Body, maxErrorBody)).Decode(&body)
	if response.StatusCode == http.StatusNotFound || body.Code == "NoSuchKey" || body.Code == "NoSuchBucket" {
		return fmt.Errorf("S3 %s: HTTP %d %s: %w", operation, response.StatusCode, body.Code, ErrNotFound)
	}
	return fmt.Errorf("S3 %s: HTTP %d %s", operation, response.StatusCode, body.Code)
}

// drain reads a little of the body so the connection can be reused, then closes it.
func drain(response *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxErrorBody))
	response.Body.Close()
}
