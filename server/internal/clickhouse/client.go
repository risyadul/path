package clickhouse

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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

func NewClient(origin *url.URL, user, password string) *Client {
	return &Client{
		origin:   origin.String(),
		user:     user,
		password: password,
		http: &http.Client{
			Transport: http.DefaultTransport.(*http.Transport).Clone(),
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
