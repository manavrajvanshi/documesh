package auth

import (
	"errors"
	"net/http"

	httputil "github.com/zamp/document-processor/internal/platform/http"
)

func init() {
	httputil.RegisterErrorMapper(func(err error) (int, string, string, bool) {
		if errors.Is(err, ErrEmailTaken) {
			return http.StatusConflict, "EMAIL_TAKEN", "email already registered", true
		}
		if errors.Is(err, ErrInvalidCredentials) {
			return http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid credentials", true
		}
		return 0, "", "", false
	})
}
