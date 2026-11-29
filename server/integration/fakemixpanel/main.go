// Command fakemixpanel serves the parts of Mixpanel's Query API that the
// parity job uses, for the compose integration test. Counts come from a
// fixture the test uploads with POST /__fixture. The first /events request
// answers 429 with Retry-After: 1 so the job's retry path runs for real.
package main

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
)

type fixture struct {
	Names  []string                     `json:"names"`
	Counts map[string]map[string]uint64 `json:"counts"`
}

type server struct {
	mu        sync.Mutex
	fixture   fixture
	requests  map[string]int
	authFails int
	limited   bool
	user      string
	secret    string
	projectID string
}

func main() {
	s := &server{
		requests:  map[string]int{},
		user:      os.Getenv("FAKE_MIXPANEL_USER"),
		secret:    os.Getenv("FAKE_MIXPANEL_SECRET"),
		projectID: os.Getenv("FAKE_MIXPANEL_PROJECT_ID"),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /__fixture", s.putFixture)
	mux.HandleFunc("GET /__requests", s.stats)
	mux.HandleFunc("GET /api/query/events/names", s.authorized(s.names))
	mux.HandleFunc("GET /api/query/events", s.authorized(s.events))
	log.Fatal(http.ListenAndServe(":8080", mux))
}

func (s *server) putFixture(w http.ResponseWriter, r *http.Request) {
	var f fixture
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&f); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.fixture, s.requests, s.authFails, s.limited = f, map[string]int{}, 0, false
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) stats(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	json.NewEncoder(w).Encode(map[string]any{"requests": s.requests, "auth_failures": s.authFails, "rate_limited": s.limited})
}

func (s *server) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, secret, ok := r.BasicAuth()
		s.mu.Lock()
		s.requests[r.URL.Path]++
		valid := ok && subtle.ConstantTimeCompare([]byte(user), []byte(s.user)) == 1 &&
			subtle.ConstantTimeCompare([]byte(secret), []byte(s.secret)) == 1
		if !valid {
			s.authFails++
		}
		s.mu.Unlock()
		if !valid {
			http.Error(w, `{"error":"Invalid credentials"}`, http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("project_id") != s.projectID {
			http.Error(w, `{"error":"unknown project"}`, http.StatusBadRequest)
			return
		}
		next(w, r)
	}
}

func (s *server) names(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	json.NewEncoder(w).Encode(s.fixture.Names)
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.limited {
		s.limited = true
		w.Header().Set("Retry-After", "1")
		http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
		return
	}
	q := r.URL.Query()
	var asked []string
	if err := json.Unmarshal([]byte(q.Get("event")), &asked); err != nil || q.Get("unit") != "day" || q.Get("type") != "general" {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	from, to := q.Get("from_date"), q.Get("to_date")
	values := map[string]map[string]uint64{}
	for _, event := range asked {
		for day, count := range s.fixture.Counts[event] {
			if day >= from && day <= to {
				if values[event] == nil {
					values[event] = map[string]uint64{}
				}
				values[event][day] = count
			}
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"series": []string{from, to}, "values": values}, "legend_size": len(values)})
}
