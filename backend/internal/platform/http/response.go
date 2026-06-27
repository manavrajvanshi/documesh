// Package http — JSON response helpers and error envelope.
package http

import (
	"encoding/json"
	"net/http"
)

// ErrorDetail is the standard error envelope returned by all API endpoints.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type errorResponse struct {
	Error ErrorDetail `json:"error"`
}

// WriteJSON encodes v as JSON with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes a standard error envelope.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, errorResponse{
		Error: ErrorDetail{Code: code, Message: message},
	})
}

// WriteNotFound writes a 404 error — always 404 (not 403) to prevent IDOR leaks.
func WriteNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "NOT_FOUND", "not found")
}

// WriteBadRequest writes a 400 error.
func WriteBadRequest(w http.ResponseWriter, message string) {
	WriteError(w, http.StatusBadRequest, "BAD_REQUEST", message)
}

// WriteUnauthorized writes a 401 error.
func WriteUnauthorized(w http.ResponseWriter) {
	WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
}

// WriteForbidden writes a 403 error.
func WriteForbidden(w http.ResponseWriter) {
	WriteError(w, http.StatusForbidden, "FORBIDDEN", "insufficient permissions")
}

// WriteInternalError writes a 500 error without leaking internal details.
func WriteInternalError(w http.ResponseWriter) {
	WriteError(w, http.StatusInternalServerError, "INTERNAL", "internal server error")
}

// WritePremiumRequired writes the 402 response shown when a free user hits a quota limit.
func WritePremiumRequired(w http.ResponseWriter, msg string) {
	WriteError(w, http.StatusPaymentRequired, "PREMIUM_REQUIRED", msg)
}
