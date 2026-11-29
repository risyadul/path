package main

import (
	"errors"
	"net/http"
	"strconv"
)

const (
	defaultLiveLimit = 100
	maxLiveLimit     = 200
)

type projectHandler func(http.ResponseWriter, *http.Request, user, string)

// requireMember authenticates the request and checks project membership.
// Unknown projects and projects the user cannot see both return 404.
func (a *api) requireMember(next projectHandler) http.HandlerFunc {
	return a.requireProjectRole(nil, "", next)
}

// requireWriter is requireMember for changes: viewers get 403 forbidden.
func (a *api) requireWriter(next projectHandler) http.HandlerFunc {
	return a.requireProjectRole(canWrite, "Viewers can read this project but not change it. Ask a project admin for edit access.", next)
}

// requireAdmin admits owners and admins, for project settings.
func (a *api) requireAdmin(next projectHandler) http.HandlerFunc {
	return a.requireProjectRole(canAdminister, "Only project owners and admins can change project settings.", next)
}

// requireProjectRole checks membership (404 without it, so project IDs do
// not leak) and then allowed (403 with forbidden).
func (a *api) requireProjectRole(allowed func(role string) bool, forbidden string, next projectHandler) http.HandlerFunc {
	return a.requireSession(func(w http.ResponseWriter, r *http.Request, current user) {
		projectID, ok := canonicalUUID(r.PathValue("projectId"))
		if !ok {
			writeNotFound(w)
			return
		}
		role, err := a.projects.MemberRole(r.Context(), current.ID, projectID)
		if err != nil {
			writeInternal(w, a.logger, r, err)
			return
		}
		if role == "" {
			writeNotFound(w)
			return
		}
		if allowed != nil && !allowed(role) {
			writeError(w, http.StatusForbidden, "forbidden", forbidden)
			return
		}
		next(w, r, current, projectID)
	})
}

type liveEventsResponse struct {
	Events     []event `json:"events"`
	NextCursor *string `json:"next_cursor"`
}

func (a *api) liveEvents(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	query := r.URL.Query()
	limit := defaultLiveLimit
	if value := query.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > maxLiveLimit {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be an integer from 1 to 200.")
			return
		}
		limit = parsed
	}
	var after *liveCursor
	if query.Has("after") {
		parsed, err := decodeCursor(query.Get("after"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "The after cursor is not valid.")
			return
		}
		after = &parsed
	}

	events, err := a.events.LiveEvents(r.Context(), projectID, after, limit)
	if err != nil {
		writeUnavailable(w, a.logger, r, err)
		return
	}
	if events == nil {
		events = []event{}
	}
	response := liveEventsResponse{Events: events}
	switch {
	case after != nil:
		// Ascending: the last event is the newest. Overlap events at or before
		// the cursor never move it backwards.
		next := after.encode()
		if last := len(events) - 1; last >= 0 && events[last].afterCursor {
			next = liveCursor{receivedAtMs: events[last].receivedAtMs, eventID: events[last].EventID}.encode()
		}
		response.NextCursor = &next
	case len(events) > 0:
		next := liveCursor{receivedAtMs: events[0].receivedAtMs, eventID: events[0].EventID}.encode()
		response.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, response)
}

func (a *api) eventDetail(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	eventID, ok := canonicalUUID(r.PathValue("eventId"))
	if !ok {
		writeNotFound(w)
		return
	}
	found, err := a.events.Event(r.Context(), projectID, eventID)
	if errors.Is(err, errNotFound) {
		writeNotFound(w)
		return
	}
	if err != nil {
		writeUnavailable(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, found)
}
