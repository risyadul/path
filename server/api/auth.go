package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/risyadul/path/server/internal/password"
)

const (
	maxLoginBodyBytes   = 4 << 10
	maxEmailLength      = 254
	invalidLoginMessage = "Send a JSON object with email and password."
)

// passwordChecker bounds concurrent argon2id work (19 MiB each) and hashes a
// dummy value for unknown users so both failure paths cost about the same.
type passwordChecker struct {
	slots  chan struct{}
	dummy  string
	verify func(encoded, plain string) error
}

func newPasswordChecker(concurrency int, params password.Params) (*passwordChecker, error) {
	dummy, err := password.Hash("path-dummy-password-for-unknown-users", params)
	if err != nil {
		return nil, fmt.Errorf("prepare dummy password hash: %w", err)
	}
	return &passwordChecker{slots: make(chan struct{}, concurrency), dummy: dummy, verify: password.Verify}, nil
}

// check reports whether plain matches encoded. With found false it compares
// against the dummy hash and always reports false.
func (p *passwordChecker) check(ctx context.Context, encoded string, found bool, plain string) (bool, error) {
	select {
	case p.slots <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-p.slots }()
	if !found {
		_ = p.verify(p.dummy, plain)
		return false, nil
	}
	err := p.verify(encoded, plain)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, password.ErrMismatch):
		return false, nil
	default:
		return false, fmt.Errorf("verify password: %w", err)
	}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *api) login(w http.ResponseWriter, r *http.Request) {
	var body loginRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLoginBodyBytes))
	if err := decoder.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", invalidLoginMessage)
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || len(email) > maxEmailLength || body.Password == "" || len(body.Password) > password.MaxLength {
		writeError(w, http.StatusBadRequest, "invalid_request", invalidLoginMessage)
		return
	}

	if ok, wait := a.limiter.allow(clientIP(r, a.trustedProxy).String(), email); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many sign-in attempts. Try again later.")
		return
	}

	account, hash, err := a.auth.UserCredentials(r.Context(), email)
	found := err == nil
	if err != nil && !errors.Is(err, errNotFound) {
		writeInternal(w, a.logger, r, err)
		return
	}
	ok, err := a.passwords.check(r.Context(), hash, found, body.Password)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	if !ok {
		a.limiter.failed(email)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "The email or password is incorrect.")
		return
	}

	token, err := newSessionToken()
	if err != nil {
		writeInternal(w, a.logger, r, fmt.Errorf("generate session token: %w", err))
		return
	}
	now := a.now()
	expiresAt := now.Add(sessionLifetime)
	if err := a.auth.CreateSession(r.Context(), hashToken(token), account.ID, expiresAt); err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	a.cookie.set(w, token, expiresAt, now)
	writeNoContent(w)
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	if token, ok := a.cookie.sessionToken(r); ok {
		if err := a.auth.DeleteSession(r.Context(), hashToken(token)); err != nil {
			writeInternal(w, a.logger, r, err)
			return
		}
	}
	a.cookie.clear(w)
	writeNoContent(w)
}

type meResponse struct {
	User     user      `json:"user"`
	Projects []project `json:"projects"`
}

func (a *api) me(w http.ResponseWriter, r *http.Request, current user) {
	projects, err := a.projects.ProjectsForUser(r.Context(), current.ID)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, meResponse{User: current, Projects: projects})
}

// clientIP trusts X-Forwarded-For only from Caddy, which overwrites it with
// the resolved client address. IPv6 clients are keyed by their /64.
func clientIP(r *http.Request, trustedProxy netip.Addr) netip.Addr {
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr().Unmap()
	if trustedProxy.IsValid() && ip == trustedProxy {
		values := r.Header.Values("X-Forwarded-For")
		if len(values) > 0 {
			value := values[len(values)-1]
			value = value[strings.LastIndexByte(value, ',')+1:]
			if forwarded, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil && forwarded.Zone() == "" {
				ip = forwarded.Unmap()
			}
		}
	}
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	return ip
}
