package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func loginBody(email, password string) string {
	body, _ := json.Marshal(loginRequest{Email: email, Password: password})
	return string(body)
}

func TestLogin(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		csrf   bool
		status int
		code   string
	}{
		{"success", loginBody(testEmail, testPassword), true, 204, ""},
		{"email is case-insensitive", loginBody("  Owner@Example.COM ", testPassword), true, 204, ""},
		{"wrong password", loginBody(testEmail, "wrong password"), true, 401, "invalid_credentials"},
		{"unknown user", loginBody("nobody@example.com", testPassword), true, 401, "invalid_credentials"},
		{"missing CSRF header", loginBody(testEmail, testPassword), false, 403, "csrf_required"},
		{"malformed JSON", `{"email":`, true, 400, "invalid_request"},
		{"missing password", loginBody(testEmail, ""), true, 400, "invalid_request"},
		{"oversized body", `{"email":"` + strings.Repeat("a", 5000) + `"}`, true, 400, "invalid_request"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newTestServer(t)
			response := server.do(request{method: "POST", path: "/api/v1/auth/login", body: test.body, csrf: test.csrf})
			if response.Code != test.status {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, test.status, response.Body)
			}
			if test.code != "" {
				var body apiError
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Code != test.code || body.Message == "" {
					t.Fatalf("got body %s, want code %q", response.Body, test.code)
				}
			}
			cookies := response.Result().Cookies()
			if test.status != 204 {
				if len(cookies) != 0 {
					t.Fatal("failed login set a cookie")
				}
				return
			}
			if len(cookies) != 1 {
				t.Fatalf("got %d cookies, want 1", len(cookies))
			}
			cookie := cookies[0]
			if cookie.Name != "__Host-path_session" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode ||
				cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != int(sessionLifetime.Seconds()) {
				t.Fatalf("unexpected session cookie %+v", cookie)
			}
			if len(server.auth.sessions) != 1 {
				t.Fatalf("got %d stored sessions, want 1", len(server.auth.sessions))
			}
			for hash := range server.auth.sessions {
				if hash == cookie.Value || string(hashToken(cookie.Value)) != hash {
					t.Fatal("session token is not stored as its SHA-256 hash")
				}
			}
		})
	}
}

func TestInsecureCookieForLocalhost(t *testing.T) {
	recorder := httptest.NewRecorder()
	now := time.Now()
	cookieConfig{insecure: true}.set(recorder, "token", now.Add(time.Hour), now)
	cookie := recorder.Result().Cookies()[0]
	if cookie.Name != "path_session" || cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected insecure cookie %+v", cookie)
	}
}

func TestLoginRateLimit(t *testing.T) {
	t.Run("per IP", func(t *testing.T) {
		server := newTestServer(t)
		for i := range loginIPBurst {
			response := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, remote: "192.0.2.7:4000",
				body: loginBody(fmt.Sprintf("user%d@example.com", i), "wrong password")})
			if response.Code != 401 {
				t.Fatalf("attempt %d returned HTTP %d", i+1, response.Code)
			}
		}
		response := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, remote: "192.0.2.7:4001",
			body: loginBody(testEmail, testPassword)})
		if response.Code != 429 || response.Header().Get("Retry-After") == "" || !strings.Contains(response.Body.String(), "rate_limited") {
			t.Fatalf("got HTTP %d, Retry-After %q, body %s", response.Code, response.Header().Get("Retry-After"), response.Body)
		}
		other := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, remote: "192.0.2.8:4000",
			body: loginBody(testEmail, testPassword)})
		if other.Code != 204 {
			t.Fatalf("a different IP got HTTP %d", other.Code)
		}
	})

	t.Run("per email", func(t *testing.T) {
		server := newTestServer(t)
		for i := range loginEmailBurst {
			response := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, remote: fmt.Sprintf("198.51.100.%d:1", i),
				body: loginBody(testEmail, "wrong password")})
			if response.Code != 401 {
				t.Fatalf("attempt %d returned HTTP %d", i+1, response.Code)
			}
		}
		response := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, remote: "203.0.113.50:1",
			body: loginBody(testEmail, testPassword)})
		if response.Code != 429 {
			t.Fatalf("email over its failure budget got HTTP %d", response.Code)
		}
		server.clock.advance(loginEmailEvery)
		if response := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, remote: "203.0.113.50:1",
			body: loginBody(testEmail, testPassword)}); response.Code != 204 {
			t.Fatalf("after refill got HTTP %d", response.Code)
		}
	})
}

func TestLoginStoreFailure(t *testing.T) {
	server := newTestServer(t)
	server.auth.failWith = errors.New("connection refused")
	response := server.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true, body: loginBody(testEmail, testPassword)})
	if response.Code != 500 || strings.Contains(response.Body.String(), "refused") {
		t.Fatalf("got HTTP %d, body %s", response.Code, response.Body)
	}
}

func TestSessionLifecycle(t *testing.T) {
	server := newTestServer(t)
	if response := server.do(request{method: "GET", path: "/api/v1/me"}); response.Code != 401 {
		t.Fatalf("anonymous /me returned HTTP %d", response.Code)
	}
	cookie := server.login(t)

	response := server.do(request{method: "GET", path: "/api/v1/me", cookie: cookie})
	want := `{"user":{"id":"` + testUserID + `","email":"` + testEmail + `"},"projects":[{"id":"` + testProjectID + `","name":"Consumer app","role":"owner"},` +
		`{"id":"` + viewerProject + `","name":"Partner app","role":"viewer"}]}` + "\n"
	if response.Code != 200 || response.Body.String() != want || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("got HTTP %d, body %s", response.Code, response.Body)
	}
	if len(response.Result().Cookies()) != 0 || server.auth.extended != 0 {
		t.Fatal("a fresh session was extended")
	}

	server.clock.advance(sessionTouchInterval)
	response = server.do(request{method: "GET", path: "/api/v1/me", cookie: cookie})
	if response.Code != 200 || server.auth.extended != 1 {
		t.Fatalf("got HTTP %d, extended %d", response.Code, server.auth.extended)
	}
	renewed := response.Result().Cookies()
	if len(renewed) != 1 || renewed[0].Value != cookie.Value || renewed[0].MaxAge != int(sessionLifetime.Seconds()) {
		t.Fatalf("sliding expiry did not renew the cookie: %+v", renewed)
	}

	if response := server.do(request{method: "POST", path: "/api/v1/auth/logout", cookie: cookie}); response.Code != 403 {
		t.Fatalf("logout without CSRF header returned HTTP %d", response.Code)
	}
	response = server.do(request{method: "POST", path: "/api/v1/auth/logout", cookie: cookie, csrf: true})
	cleared := response.Result().Cookies()
	if response.Code != 204 || len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatalf("logout returned HTTP %d, cookies %+v", response.Code, cleared)
	}
	if response := server.do(request{method: "GET", path: "/api/v1/me", cookie: cookie}); response.Code != 401 {
		t.Fatalf("revoked session returned HTTP %d", response.Code)
	}
}

func TestMalformedSessionCookie(t *testing.T) {
	server := newTestServer(t)
	for _, value := range []string{"short", strings.Repeat("A", 43) + "!", strings.Repeat("A", 44)} {
		response := server.do(request{method: "GET", path: "/api/v1/me", cookie: &http.Cookie{Name: secureCookieName, Value: value}})
		if response.Code != 401 {
			t.Fatalf("cookie %q returned HTTP %d", value, response.Code)
		}
	}
}

func TestClientIP(t *testing.T) {
	proxy := netip.MustParseAddr("172.31.242.13")
	tests := []struct {
		remote, forwarded, want string
	}{
		{"172.31.242.13:5000", "203.0.113.7", "203.0.113.7"},
		{"172.31.242.13:5000", "198.51.100.1, 203.0.113.7", "203.0.113.7"},
		{"172.31.242.13:5000", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::"},
		{"172.31.242.13:5000", "garbage", "172.31.242.13"},
		{"192.0.2.10:5000", "203.0.113.7", "192.0.2.10"},
	}
	for _, test := range tests {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = test.remote
		r.Header.Set("X-Forwarded-For", test.forwarded)
		if got := clientIP(r, proxy).String(); got != test.want {
			t.Errorf("clientIP(%s, %q) = %s, want %s", test.remote, test.forwarded, got, test.want)
		}
	}
}
