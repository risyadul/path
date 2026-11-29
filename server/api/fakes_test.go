package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/password"
)

const (
	testUserID    = "11111111-1111-4111-8111-111111111111"
	testEmail     = "owner@example.com"
	testPassword  = "correct horse battery staple"
	testProjectID = "22222222-2222-4222-8222-222222222222"
	otherProject  = "33333333-3333-4333-8333-333333333333"
	testPersonID  = "55555555-5555-4555-8555-555555555555"
	// viewerProject is a project the test user can read but not change.
	viewerProject = "66666666-6666-4666-8666-666666666666"
)

var testHashParams = password.Params{MemoryKiB: 64, Passes: 1, Lanes: 1}

type fakeAuthStore struct {
	mu       sync.Mutex
	hash     string
	sessions map[string]session
	extended int
	failWith error
}

func (s *fakeAuthStore) UserCredentials(_ context.Context, email string) (user, string, error) {
	if s.failWith != nil {
		return user{}, "", s.failWith
	}
	if email != testEmail {
		return user{}, "", errNotFound
	}
	return user{ID: testUserID, Email: testEmail}, s.hash, nil
}

func (s *fakeAuthStore) CreateSession(_ context.Context, tokenHash []byte, userID string, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[string(tokenHash)] = session{user: user{ID: userID, Email: testEmail}, expiresAt: expiresAt, lastSeenAt: expiresAt.Add(-sessionLifetime)}
	return nil
}

func (s *fakeAuthStore) LookupSession(_ context.Context, tokenHash []byte) (session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found, ok := s.sessions[string(tokenHash)]
	if !ok {
		return session{}, errNotFound
	}
	return found, nil
}

func (s *fakeAuthStore) ExtendSession(_ context.Context, tokenHash []byte, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.sessions[string(tokenHash)]
	found.expiresAt = expiresAt
	found.lastSeenAt = expiresAt.Add(-sessionLifetime)
	s.sessions[string(tokenHash)] = found
	s.extended++
	return nil
}

func (s *fakeAuthStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, string(tokenHash))
	return nil
}

type fakeProjectStore struct{}

func (fakeProjectStore) ProjectsForUser(_ context.Context, userID string) ([]project, error) {
	if userID != testUserID {
		return []project{}, nil
	}
	return []project{{ID: testProjectID, Name: "Consumer app", Role: roleOwner},
		{ID: viewerProject, Name: "Partner app", Role: roleViewer}}, nil
}

func (fakeProjectStore) MemberRole(_ context.Context, userID, projectID string) (string, error) {
	if userID != testUserID {
		return "", nil
	}
	switch projectID {
	case testProjectID:
		return roleOwner, nil
	case viewerProject:
		return roleViewer, nil
	}
	return "", nil
}

type liveCall struct {
	projectID string
	after     *liveCursor
	limit     int
}

type fakeEventStore struct {
	live    []event
	detail  map[string]event
	calls   []liveCall
	failErr error
}

func (s *fakeEventStore) LiveEvents(_ context.Context, projectID string, after *liveCursor, limit int) ([]event, error) {
	s.calls = append(s.calls, liveCall{projectID, after, limit})
	if s.failErr != nil {
		return nil, s.failErr
	}
	return s.live, nil
}

func (s *fakeEventStore) Event(_ context.Context, _ string, eventID string) (event, error) {
	if s.failErr != nil {
		return event{}, s.failErr
	}
	found, ok := s.detail[eventID]
	if !ok {
		return event{}, errNotFound
	}
	return found, nil
}

// fakeAnalytics records the last validated query and returns canned results.
type fakeAnalytics struct {
	lastCall string
	last     any
	failErr  error
}

func (f *fakeAnalytics) record(call string, q any) error {
	f.lastCall, f.last = call, q
	return f.failErr
}

func (f *fakeAnalytics) EventNames(_ context.Context, _ string, search string, limit int) ([]eventName, error) {
	seen := formatMillis(0)
	return []eventName{{Event: "Order Created", Type: "track", Kind: eventNameKindEvent, Count30d: 3, LastSeen: &seen}},
		f.record("EventNames", [2]any{search, limit})
}

func (f *fakeAnalytics) PropertyKeys(_ context.Context, _ string, event string) ([]propertyKey, error) {
	return []propertyKey{{Key: "plan", Kind: filterKindProperty}}, f.record("PropertyKeys", event)
}

func (f *fakeAnalytics) Insights(_ context.Context, _ string, q insightsQuery) (insightsResponse, error) {
	return insightsResponse{Series: []insightsSeriesResult{}}, f.record("Insights", q)
}

func (f *fakeAnalytics) Funnel(_ context.Context, _ string, q funnelQuery) (funnelResponse, error) {
	return funnelResponse{Steps: []funnelStepResult{}}, f.record("Funnel", q)
}

func (f *fakeAnalytics) Retention(_ context.Context, _ string, q retentionQuery) (retentionResponse, error) {
	return retentionResponse{Cohorts: []retentionCohort{}}, f.record("Retention", q)
}

func (f *fakeAnalytics) Persons(_ context.Context, _ string, q personsQuery) (personsResponse, error) {
	return personsResponse{Persons: []personSummary{}}, f.record("Persons", q)
}

func (f *fakeAnalytics) Person(_ context.Context, _ string, personID string) (personDetail, error) {
	if personID != testPersonID {
		return personDetail{}, errNotFound
	}
	return personDetail{PersonID: personID, AnonymousIDs: []string{}, Properties: json.RawMessage(`{}`)}, f.record("Person", personID)
}

func (f *fakeAnalytics) PreviewDefinedEvent(_ context.Context, _ string, rule definedRule, rng dateRange) (definedPreview, error) {
	return definedPreview{Total: 2, Days: []previewDay{{Date: rng.from.Format(time.DateOnly), Count: 2}}, Samples: []previewSample{}},
		f.record("PreviewDefinedEvent", [2]any{rule, rng})
}

func (f *fakeAnalytics) DefinedEventStats(_ context.Context, _ string, events []definedEvent) ([]eventName, error) {
	names := make([]eventName, len(events))
	for i, d := range events {
		names[i] = definedEventName(d)
		names[i].Count30d = 7
	}
	return names, f.record("DefinedEventStats", len(events))
}

func (f *fakeAnalytics) PersonEvents(_ context.Context, _ string, personID string, before *keysetCursor, limit int) (personEventsResponse, error) {
	return personEventsResponse{Events: []event{}}, f.record("PersonEvents", [3]any{personID, before, limit})
}

// fakeReports keeps saved reports in memory, keyed by project and report ID.
type fakeReports struct {
	mu      sync.Mutex
	reports map[string]savedReport
	next    int
}

func (f *fakeReports) ListReports(_ context.Context, projectID string) ([]savedReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := []savedReport{}
	for key, r := range f.reports {
		if strings.HasPrefix(key, projectID+"/") {
			list = append(list, r)
		}
	}
	return list, nil
}

func (f *fakeReports) CreateReport(_ context.Context, projectID, _ string, in reportInput) (savedReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	r := savedReport{ID: fmt.Sprintf("44444444-4444-4444-8444-%012d", f.next), Name: in.Name, Kind: in.Kind, Query: in.Query}
	f.reports[projectID+"/"+r.ID] = r
	return r, nil
}

func (f *fakeReports) UpdateReport(_ context.Context, projectID, reportID string, in reportInput) (savedReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.reports[projectID+"/"+reportID]; !ok {
		return savedReport{}, errNotFound
	}
	r := savedReport{ID: reportID, Name: in.Name, Kind: in.Kind, Query: in.Query}
	f.reports[projectID+"/"+reportID] = r
	return r, nil
}

func (f *fakeReports) DeleteReport(_ context.Context, projectID, reportID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.reports[projectID+"/"+reportID]; !ok {
		return errNotFound
	}
	delete(f.reports, projectID+"/"+reportID)
	return nil
}

// fakeDefinedEvents keeps defined events in memory, keyed by project and ID.
type fakeDefinedEvents struct {
	mu     sync.Mutex
	events map[string]definedEvent
	next   int
}

func (f *fakeDefinedEvents) ListDefinedEvents(_ context.Context, projectID string) ([]definedEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := []definedEvent{}
	for key, d := range f.events {
		if strings.HasPrefix(key, projectID+"/") {
			list = append(list, d)
		}
	}
	slices.SortFunc(list, func(a, b definedEvent) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

func (f *fakeDefinedEvents) DefinedEventsByID(_ context.Context, projectID string, ids []string) ([]definedEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var found []definedEvent
	for _, id := range ids {
		if d, ok := f.events[projectID+"/"+id]; ok {
			found = append(found, d)
		}
	}
	return found, nil
}

func (f *fakeDefinedEvents) nameTaken(projectID, id, name string) bool {
	for key, d := range f.events {
		if strings.HasPrefix(key, projectID+"/") && d.ID != id && strings.EqualFold(d.Name, name) {
			return true
		}
	}
	return false
}

func (f *fakeDefinedEvents) CreateDefinedEvent(_ context.Context, projectID, _ string, in definedEventInput) (definedEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.nameTaken(projectID, "", in.Name) {
		return definedEvent{}, errDefinedEventNameTaken
	}
	f.next++
	d := definedEvent{ID: fmt.Sprintf("77777777-7777-4777-8777-%012d", f.next), Name: in.Name, Description: in.Description,
		Rule: in.Rule, rule: in.rule}
	f.events[projectID+"/"+d.ID] = d
	return d, nil
}

func (f *fakeDefinedEvents) UpdateDefinedEvent(_ context.Context, projectID, id string, in definedEventInput) (definedEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.events[projectID+"/"+id]; !ok {
		return definedEvent{}, errNotFound
	}
	if f.nameTaken(projectID, id, in.Name) {
		return definedEvent{}, errDefinedEventNameTaken
	}
	d := definedEvent{ID: id, Name: in.Name, Description: in.Description, Rule: in.Rule, rule: in.rule}
	f.events[projectID+"/"+id] = d
	return d, nil
}

func (f *fakeDefinedEvents) DeleteDefinedEvent(_ context.Context, projectID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.events[projectID+"/"+id]; !ok {
		return errNotFound
	}
	delete(f.events, projectID+"/"+id)
	return nil
}

type testServer struct {
	api       *api
	handler   http.Handler
	auth      *fakeAuthStore
	events    *fakeEventStore
	analytics *fakeAnalytics
	reports   *fakeReports
	defined   *fakeDefinedEvents
	settings  *fakeSettings
	replays   *fakeReplays
	heatmaps  *fakeHeatmaps
	parity    *fakeParity
	clock     *fakeClock
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	hash, err := password.Hash(testPassword, testHashParams)
	if err != nil {
		t.Fatal(err)
	}
	checker, err := newPasswordChecker(2, testHashParams)
	if err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{t: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	auth := &fakeAuthStore{hash: hash, sessions: map[string]session{}}
	events := &fakeEventStore{detail: map[string]event{}}
	analytics := &fakeAnalytics{}
	reports := &fakeReports{reports: map[string]savedReport{}}
	defined := &fakeDefinedEvents{events: map[string]definedEvent{}}
	settings := &fakeSettings{saved: map[string]projectSettings{}}
	replays := &fakeReplays{}
	heatmaps := &fakeHeatmaps{}
	parityRows := &fakeParity{}
	ok := func(context.Context) error { return nil }
	server := &api{
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		auth:          auth,
		projects:      fakeProjectStore{},
		events:        events,
		analytics:     analytics,
		reports:       reports,
		definedEvents: defined,
		settings:      settings,
		replays:       replays,
		heatmaps:      heatmaps,
		parity:        parityRows,
		passwords:     checker,
		limiter:       newLoginLimiter(clock.now),
		cookie:        cookieConfig{},
		now:           clock.now,
		clickHouse:    ok,
		postgres:      ok,
	}
	return &testServer{api: server, handler: newHandler(server), auth: auth, events: events, analytics: analytics,
		reports: reports, defined: defined, settings: settings, replays: replays, heatmaps: heatmaps, parity: parityRows, clock: clock}
}

type request struct {
	method  string
	path    string
	body    string
	cookie  *http.Cookie
	csrf    bool
	remote  string
	headers map[string]string
}

func (s *testServer) do(r request) *httptest.ResponseRecorder {
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	req := httptest.NewRequest(r.method, r.path, body)
	if r.cookie != nil {
		req.AddCookie(r.cookie)
	}
	if r.csrf {
		req.Header.Set("X-Path-CSRF", "1")
	}
	if r.remote != "" {
		req.RemoteAddr = r.remote
	}
	for key, value := range r.headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	s.handler.ServeHTTP(recorder, req)
	return recorder
}

// login signs in the test user and returns the session cookie.
func (s *testServer) login(t *testing.T) *http.Cookie {
	t.Helper()
	response := s.do(request{method: "POST", path: "/api/v1/auth/login", csrf: true,
		body: `{"email":"` + testEmail + `","password":"` + testPassword + `"}`})
	if response.Code != http.StatusNoContent {
		t.Fatalf("login returned HTTP %d: %s", response.Code, response.Body)
	}
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == secureCookieName {
			return cookie
		}
	}
	t.Fatal("login set no session cookie")
	return nil
}
