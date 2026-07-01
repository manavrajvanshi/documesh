package billing

import (
	"errors"
	"net/http"

	httputil "github.com/zamp/document-processor/internal/platform/http"
)

func init() {
	httputil.RegisterErrorMapper(func(err error) (int, string, string, bool) {
		if errors.Is(err, ErrQuotaExceeded) {
			return http.StatusPaymentRequired, "PREMIUM_REQUIRED", "quota exceeded — upgrade required", true
		}
		return 0, "", "", false
	})
}
