package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
)

const (
	secureCookieName   = "__Host-path_session"
	insecureCookieName = "path_session" // __Host- cookies require Secure.
	sessionLifetime    = 14 * 24 * time.Hour
	// Extend the sliding expiry at most this often to avoid a write per poll.
	sessionTouchInterval = 5 * time.Minute
	tokenBytes           = 32
)

type cookieConfig struct {
	insecure bool
}

func (c cookieConfig) name() string {
	if c.insecure {
		return insecureCookieName
	}
	return secureCookieName
}

func (c cookieConfig) set(w http.ResponseWriter, token string, expiresAt time.Time, now time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     c.name(),
		Value:    token,
		Path:     "/",
		Expires:  expiresAt.UTC(),
		MaxAge:   int(expiresAt.Sub(now).Seconds()),
		HttpOnly: true,
		Secure:   !c.insecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (c cookieConfig) clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     c.name(),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   !c.insecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func newSessionToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// sessionToken returns the cookie value if it has the shape of a token we issued.
func (c cookieConfig) sessionToken(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(c.name())
	if err != nil {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(raw) != tokenBytes {
		return "", false
	}
	return cookie.Value, true
}

type sessionHandler func(http.ResponseWriter, *http.Request, user)

// requireSession authenticates the request and slides the session expiry.
func (a *api) requireSession(next sessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := a.cookie.sessionToken(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Sign in to continue.")
			return
		}
		tokenHash := hashToken(token)
		found, err := a.auth.LookupSession(r.Context(), tokenHash)
		if errors.Is(err, errNotFound) {
			a.cookie.clear(w)
			writeError(w, http.StatusUnauthorized, "unauthenticated", "Your session has expired. Sign in again.")
			return
		}
		if err != nil {
			writeInternal(w, a.logger, r, err)
			return
		}
		now := a.now()
		if now.Sub(found.lastSeenAt) >= sessionTouchInterval {
			a.extendSession(r.Context(), w, token, tokenHash, now)
		}
		next(w, r, found.user)
	}
}

func (a *api) extendSession(ctx context.Context, w http.ResponseWriter, token string, tokenHash []byte, now time.Time) {
	expiresAt := now.Add(sessionLifetime)
	if err := a.auth.ExtendSession(ctx, tokenHash, expiresAt); err != nil {
		// The session stays valid until its current expiry; serve the request anyway.
		a.logger.Warn("could not extend session", "error", err)
		return
	}
	a.cookie.set(w, token, expiresAt, now)
}

// requireCSRFHeader rejects state-changing /api/ requests without X-Path-CSRF: 1.
// Browsers cannot add custom headers to cross-site form posts, and a
// cross-origin fetch with one needs a CORS preflight that this API never approves.
func requireCSRFHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !isSafeMethod(r.Method) && r.Header.Get("X-Path-CSRF") != "1" {
			writeError(w, http.StatusForbidden, "csrf_required", "Missing X-Path-CSRF header.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
