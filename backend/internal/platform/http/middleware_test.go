package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/zamp/document-processor/internal/platform/observability"
)

func TestRequestIDPropagatesHeaderAndContext(t *testing.T) {
	const wantID = "test-request-id-123"
	var gotID string
	handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set("X-Request-ID", wantID)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if gotID != wantID {
		t.Fatalf("context request_id = %q, want %q", gotID, wantID)
	}
	if rec.Header().Get("X-Request-ID") != wantID {
		t.Fatalf("response X-Request-ID = %q, want %q", rec.Header().Get("X-Request-ID"), wantID)
	}
}

func TestRequestIDGeneratesWhenMissing(t *testing.T) {
	var gotID string
	handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = RequestIDFromContext(r.Context())
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))

	if gotID == "" {
		t.Fatal("expected generated request id in context")
	}
	if rec.Header().Get("X-Request-ID") != gotID {
		t.Fatal("response header should echo generated request id")
	}
	if _, err := uuid.Parse(gotID); err != nil {
		t.Fatalf("generated request id is not a UUID: %v", err)
	}
}

func TestRecoverReturns500OnPanic(t *testing.T) {
	handler := Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("test panic")
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if !strings.Contains(rec.Body.String(), "INTERNAL") {
		t.Fatalf("body = %q, want INTERNAL error envelope", rec.Body.String())
	}
}

func TestMetricsMiddlewareIncrementsCounters(t *testing.T) {
	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)
	handler := MetricsMiddleware(metrics)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/documents", nil))

	mfs, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}

	var total *dto.MetricFamily
	for _, mf := range mfs {
		if mf.GetName() == "http_requests_total" {
			total = mf
			break
		}
	}
	if total == nil {
		t.Fatal("http_requests_total metric not registered")
	}
	if len(total.Metric) == 0 {
		t.Fatal("expected at least one http_requests_total sample")
	}
}

func TestWithUserIDRoundTrip(t *testing.T) {
	id := uuid.New()
	ctx := WithUserID(t.Context(), id)
	if got := UserIDFromContext(ctx); got != id {
		t.Fatalf("UserIDFromContext = %v, want %v", got, id)
	}
}
