package s3

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Vectors from the AWS documentation: "Signature Calculations for the
// Authorization Header: Transferring Payload in a Single Chunk" (S3 examples)
// and the Signature Version 4 test suite (get-vanilla).
func TestSignAWSVectors(t *testing.T) {
	s3Creds := Credentials{AccessKey: "AKIAIOSFODNN7EXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", Region: "us-east-1", Service: "s3"}
	s3Time := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name          string
		method        string
		url           string
		headers       map[string]string
		payloadHash   string
		creds         Credentials
		now           time.Time
		signedHeaders string
		signature     string
	}{
		{
			name:          "S3 GET object with range",
			method:        "GET",
			url:           "https://examplebucket.s3.amazonaws.com/test.txt",
			headers:       map[string]string{"Range": "bytes=0-9"},
			payloadHash:   EmptyPayloadHash,
			creds:         s3Creds,
			now:           s3Time,
			signedHeaders: "host;range;x-amz-content-sha256;x-amz-date",
			signature:     "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41",
		},
		{
			name:   "S3 PUT object",
			method: "PUT",
			url:    "https://examplebucket.s3.amazonaws.com/test$file.text",
			headers: map[string]string{
				"Date":                "Fri, 24 May 2013 00:00:00 GMT",
				"X-Amz-Storage-Class": "REDUCED_REDUNDANCY",
			},
			payloadHash:   PayloadHash([]byte("Welcome to Amazon S3.")),
			creds:         s3Creds,
			now:           s3Time,
			signedHeaders: "date;host;x-amz-content-sha256;x-amz-date;x-amz-storage-class",
			signature:     "98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd",
		},
		{
			name:          "S3 GET bucket lifecycle",
			method:        "GET",
			url:           "https://examplebucket.s3.amazonaws.com/?lifecycle",
			payloadHash:   EmptyPayloadHash,
			creds:         s3Creds,
			now:           s3Time,
			signedHeaders: "host;x-amz-content-sha256;x-amz-date",
			signature:     "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543",
		},
		{
			name:          "S3 list objects",
			method:        "GET",
			url:           "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J",
			payloadHash:   EmptyPayloadHash,
			creds:         s3Creds,
			now:           s3Time,
			signedHeaders: "host;x-amz-content-sha256;x-amz-date",
			signature:     "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7",
		},
		{
			name:          "test suite get-vanilla",
			method:        "GET",
			url:           "https://example.amazonaws.com/",
			payloadHash:   EmptyPayloadHash,
			creds:         Credentials{AccessKey: "AKIDEXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", Region: "us-east-1", Service: "service"},
			now:           time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC),
			signedHeaders: "host;x-amz-date",
			signature:     "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req, err := http.NewRequest(test.method, test.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			for name, value := range test.headers {
				req.Header.Set(name, value)
			}
			Sign(req, test.creds, test.payloadHash, test.now)
			auth := req.Header.Get("Authorization")
			if !strings.Contains(auth, "SignedHeaders="+test.signedHeaders+",") {
				t.Errorf("signed headers: %s", auth)
			}
			if !strings.HasSuffix(auth, "Signature="+test.signature) {
				t.Errorf("got %s\nwant signature %s", auth, test.signature)
			}
		})
	}
}

func TestURIEncode(t *testing.T) {
	for input, want := range map[string]string{
		"replay/a b/c~d": "replay%2Fa%20b%2Fc~d",
		"test$file.text": "test%24file.text",
		"é":              "%C3%A9",
	} {
		if got := uriEncode(input); got != want {
			t.Errorf("uriEncode(%q) = %q, want %q", input, got, want)
		}
	}
}
