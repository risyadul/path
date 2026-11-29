// Package s3 is a small client for the S3 object API (SeaweedFS, AWS S3,
// Cloudflare R2, Backblaze B2 and other compatible stores). It signs requests
// with AWS Signature Version 4 using only the standard library.
package s3

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	signingAlgorithm = "AWS4-HMAC-SHA256"
	amzDateFormat    = "20060102T150405Z"
	// EmptyPayloadHash is the SHA-256 of an empty body.
	EmptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// Credentials sign requests for one region and service.
type Credentials struct {
	AccessKey string
	SecretKey string
	Region    string
	Service   string
}

// Sign adds X-Amz-Date, X-Amz-Content-Sha256 when the service is s3, and
// the Authorization header. It signs Host and every header already set on
// the request, so callers set the headers they want covered before signing.
// payloadHash is the hex SHA-256 of the body or "UNSIGNED-PAYLOAD".
func Sign(req *http.Request, creds Credentials, payloadHash string, now time.Time) {
	stamp := now.UTC().Format(amzDateFormat)
	req.Header.Set("X-Amz-Date", stamp)
	if creds.Service == "s3" {
		req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	}
	scope := stamp[:8] + "/" + creds.Region + "/" + creds.Service + "/aws4_request"
	canonical, signedHeaders := canonicalRequest(req, payloadHash)
	digest := sha256.Sum256([]byte(canonical))
	toSign := signingAlgorithm + "\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(digest[:])

	key := hmacSHA256([]byte("AWS4"+creds.SecretKey), stamp[:8])
	key = hmacSHA256(key, creds.Region)
	key = hmacSHA256(key, creds.Service)
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, toSign))

	req.Header.Set("Authorization", signingAlgorithm+" Credential="+creds.AccessKey+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+signature)
}

// canonicalRequest builds the SigV4 canonical request and the signed header list.
func canonicalRequest(req *http.Request, payloadHash string) (string, string) {
	headers := map[string]string{"host": hostHeader(req)}
	for name, values := range req.Header {
		lower := strings.ToLower(name)
		if lower == "authorization" || lower == "user-agent" {
			continue
		}
		trimmed := make([]string, len(values))
		for i, value := range values {
			trimmed[i] = strings.Join(strings.Fields(value), " ")
		}
		headers[lower] = strings.Join(trimmed, ",")
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	slices.Sort(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + headers[name] + "\n")
	}
	signed := strings.Join(names, ";")
	return strings.Join([]string{
		req.Method,
		canonicalPath(req.URL),
		canonicalQuery(req.URL.Query()),
		canonicalHeaders.String(),
		signed,
		payloadHash,
	}, "\n"), signed
}

func hostHeader(req *http.Request) string {
	if req.Host != "" {
		return req.Host
	}
	return req.URL.Host
}

// canonicalPath URI-encodes each path segment once, as S3 expects.
func canonicalPath(u *url.URL) string {
	path := u.Path
	if path == "" {
		return "/"
	}
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		segments[i] = uriEncode(segment)
	}
	return strings.Join(segments, "/")
}

func canonicalQuery(values url.Values) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var parts []string
	for _, key := range keys {
		vals := slices.Clone(values[key])
		slices.Sort(vals)
		for _, value := range vals {
			parts = append(parts, uriEncode(key)+"="+uriEncode(value))
		}
	}
	return strings.Join(parts, "&")
}

// uriEncode percent-encodes everything except RFC 3986 unreserved characters.
func uriEncode(value string) string {
	const hexDigits = "0123456789ABCDEF"
	var out strings.Builder
	for i := range len(value) {
		c := value[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			out.WriteByte(c)
			continue
		}
		out.WriteByte('%')
		out.WriteByte(hexDigits[c>>4])
		out.WriteByte(hexDigits[c&15])
	}
	return out.String()
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

// PayloadHash returns the hex SHA-256 of body.
func PayloadHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
