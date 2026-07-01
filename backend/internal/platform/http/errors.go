package http

import (
	"errors"
	"net/http"
)

type errorMapper func(error) (status int, code, message string, ok bool)

var errorMappers []errorMapper

// RegisterErrorMapper adds a domain-specific error mapper. Mappers are consulted in
// registration order; the first mapper that returns ok=true wins.
func RegisterErrorMapper(fn errorMapper) {
	errorMappers = append(errorMappers, fn)
}

// MapError maps sentinel and domain errors to HTTP status, machine code, and message.
func MapError(err error) (status int, code, message string) {
	if err == nil {
		return http.StatusInternalServerError, "INTERNAL", "internal server error"
	}
	for _, mapErr := range errorMappers {
		if status, code, message, ok := mapErr(err); ok {
			return status, code, message
		}
	}
	return http.StatusInternalServerError, "INTERNAL", "internal server error"
}

// WriteMappedError writes the standard error envelope for err using MapError.
func WriteMappedError(w http.ResponseWriter, err error) {
	status, code, message := MapError(err)
	WriteError(w, status, code, message)
}

// RegisterNotFoundMapper registers a mapper for a sentinel not-found error (404).
func RegisterNotFoundMapper(target error) {
	RegisterErrorMapper(func(err error) (int, string, string, bool) {
		if errors.Is(err, target) {
			return http.StatusNotFound, "NOT_FOUND", "not found", true
		}
		return 0, "", "", false
	})
}
