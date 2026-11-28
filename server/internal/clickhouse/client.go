package clickhouse

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	origin   string
	user     string
	password string
	http     *http.Client
}

func ParseOrigin(value string) (*url.URL, error) {
	endpoint, err := url.Parse(value)
	if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
		endpoint.User != nil || (endpoint.Path != "" && endpoint.Path != "/") ||
		endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" {
		return nil, fmt.Errorf("CLICKHOUSE_URL must be an HTTP(S) origin")
	}
	if port := endpoint.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return nil, fmt.Errorf("CLICKHOUSE_URL port must be between 1 and 65535")
		}
	}
	endpoint.Path = "/"
	return endpoint, nil
}

// Option configures a Client.
type Option func(*http.Transport)

// idleConnTimeout stays below ClickHouse's default keep_alive_timeout of
// 10 seconds, so the client does not pick a connection the server is closing.
// Streamed insert bodies cannot be replayed on another connection.
const idleConnTimeout = 5 * time.Second

// WithMaxConns caps open connections to ClickHouse and keeps that many idle,
// so bursts reuse connections instead of opening new ones. Requests beyond
// the cap wait for a free connection until their context ends.
func WithMaxConns(n int) Option {
	return func(transport *http.Transport) {
		transport.MaxConnsPerHost = n
		transport.MaxIdleConnsPerHost = n
		transport.MaxIdleConns = n
		transport.IdleConnTimeout = idleConnTimeout
	}
}

func NewClient(origin *url.URL, user, password string, options ...Option) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	for _, option := range options {
		option(transport)
	}
	return &Client{
		origin:   origin.String(),
		user:     user,
		password: password,
		http: &http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) Close() {
	c.http.CloseIdleConnections()
}

func (c *Client) Ping(ctx context.Context) error {
	body, err := c.Query(ctx, "SELECT 1")
	if err != nil {
		return err
	}
	if body != "1\n" {
		return fmt.Errorf("unexpected SELECT 1 response")
	}
	return nil
}

func (c *Client) Query(ctx context.Context, sql string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin, strings.NewReader(sql))
	if err != nil {
		return "", err
	}
	request.SetBasicAuth(c.user, c.password)

	response, err := c.http.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	// Drain ordinary success and error responses so the connection can be reused.
	const maxResponseBytes = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxResponseBytes {
		return "", fmt.Errorf("ClickHouse response exceeds %d bytes", maxResponseBytes)
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ClickHouse returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	return string(body), nil
}
