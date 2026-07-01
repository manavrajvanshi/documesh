package http_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/zamp/document-processor/internal/controlplane/auth"
	"github.com/zamp/document-processor/internal/controlplane/billing"
	"github.com/zamp/document-processor/internal/dataplane/documents"
	httputil "github.com/zamp/document-processor/internal/platform/http"

	_ "github.com/zamp/document-processor/internal/controlplane/auth"
	_ "github.com/zamp/document-processor/internal/controlplane/billing"
	_ "github.com/zamp/document-processor/internal/dataplane/documents"
)

func TestMapError(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"document not found", documents.ErrNotFound, http.StatusNotFound, "NOT_FOUND"},
		{"quota exceeded", billing.ErrQuotaExceeded, http.StatusPaymentRequired, "PREMIUM_REQUIRED"},
		{"email taken", auth.ErrEmailTaken, http.StatusConflict, "EMAIL_TAKEN"},
		{"invalid credentials", auth.ErrInvalidCredentials, http.StatusUnauthorized, "INVALID_CREDENTIALS"},
		{"unknown error", errors.New("boom"), http.StatusInternalServerError, "INTERNAL"},
		{"nil error", nil, http.StatusInternalServerError, "INTERNAL"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, code, msg := httputil.MapError(tt.err)
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
			if code != tt.wantCode {
				t.Fatalf("code = %q, want %q", code, tt.wantCode)
			}
			if msg == "" {
				t.Fatal("expected non-empty message")
			}
		})
	}
}
