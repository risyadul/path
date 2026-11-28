package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		slog.Default().Error("encode response", "error", err)
		status = http.StatusInternalServerError
		body = []byte(`{"code":"internal","message":"Internal server error."}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(append(body, '\n'))
}

func writeNoContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, apiError{Code: code, Message: message})
}

func writeNotFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "Not found.")
}

func writeInternal(w http.ResponseWriter, logger *slog.Logger, r *http.Request, err error) {
	logger.Error("request failed", "method", r.Method, "route", r.Pattern, "error", err)
	writeError(w, http.StatusInternalServerError, "internal", "Internal server error.")
}

func writeUnavailable(w http.ResponseWriter, logger *slog.Logger, r *http.Request, err error) {
	logger.Warn("dependency failed", "method", r.Method, "route", r.Pattern, "error", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "Event storage is unavailable. Try again shortly.")
}
