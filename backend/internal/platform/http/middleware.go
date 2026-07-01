// Package http — middleware chain for the stdlib ServeMux.
// Middleware is plain func(http.Handler) http.Handler; no framework magic.
package http

import (
	"context"
	"fmt"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"

	"github.com/zamp/document-processor/internal/platform/observability"
)

// RequestIDFromContext retrieves the request ID from ctx, or "" if absent.
func RequestIDFromContext(ctx context.Context) string {
	return observability.RequestIDFromContext(ctx)
}

// UserIDFromContext retrieves the authenticated user ID from ctx.
// Returns uuid.Nil if the request is unauthenticated.
func UserIDFromContext(ctx context.Context) uuid.UUID {
	return observability.UserIDFromContext(ctx)
}

// WithUserID returns a context annotated with the authenticated user ID.
func WithUserID(ctx context.Context, id uuid.UUID) context.Context {
	return observability.WithUserID(ctx, id)
}

// RequestMeta builds audit metadata with request_id and remote_addr.
func RequestMeta(r *http.Request, extra map[string]any) map[string]any {
	meta := map[string]any{
		"request_id":  RequestIDFromContext(r.Context()),
		"remote_addr": r.RemoteAddr,
	}
	for k, v := range extra {
		meta[k] = v
	}
	return meta
}

// MiddlewareFunc is the standard middleware type.
type MiddlewareFunc func(http.Handler) http.Handler

// Chain composes middlewares left-to-right; outermost executes first.
//
// Middleware chain order: RequestID → Recover → Logging → Tracing → Metrics → Auth → Handler
func Chain(mw ...MiddlewareFunc) MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		for i := len(mw) - 1; i >= 0; i-- {
			next = mw[i](next)
		}
		return next
	}
}

// ── RequestID ────────────────────────────────────────────────────────────────

// RequestID injects a UUID into the context and echoes it as X-Request-ID.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = uuid.New().String()
		}
		ctx := observability.WithRequestID(r.Context(), id)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ── Recover ───────────────────────────────────────────────────────────────────

// Recover catches panics, logs them, and returns 500.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				observability.LoggerFromContext(r.Context()).Error("panic recovered",
					"path", routePattern(r),
					"panic", fmt.Sprintf("%v", rec),
					"stack", string(debug.Stack()),
				)
				http.Error(w, `{"error":{"code":"INTERNAL","message":"internal server error"}}`, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ── Logging ───────────────────────────────────────────────────────────────────

// responseRecorder captures the status code written by downstream handlers.
type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (rr *responseRecorder) WriteHeader(code int) {
	rr.status = code
	rr.ResponseWriter.WriteHeader(code)
}

// Logging emits a structured JSON log line for every request.
// Never logs document content, API keys, or JWTs.
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		observability.LoggerFromContext(r.Context()).Info("request",
			"method", r.Method,
			"path", routePattern(r),
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"user_agent", r.UserAgent(),
		)
	})
}

// ── Tracing ───────────────────────────────────────────────────────────────────

// Tracing injects an OpenTelemetry span for each request, propagating the
// traceparent header from upstream callers.
func Tracing(next http.Handler) http.Handler {
	propagator := otel.GetTextMapPropagator()
	tracer := otel.Tracer("platform/http")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, r.Method+" "+routePattern(r))

		span.SetAttributes(
			attribute.String("http.method", r.Method),
			attribute.String("http.route", routePattern(r)),
		)
		defer span.End()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ── Metrics ───────────────────────────────────────────────────────────────────

// MetricsMiddleware records http_requests_total and http_request_duration_seconds.
func MetricsMiddleware(m *observability.Metrics) MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		if m == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)

			route := routePattern(r)
			status := strconv.Itoa(rec.status)
			m.HTTPRequestsTotal.WithLabelValues(r.Method, route, status).Inc()
			m.HTTPRequestDuration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
		})
	}
}

// routeTemplates maps raw URL paths to low-cardinality route labels for metrics.
var (
	routeTemplatesMu sync.RWMutex
	routeTemplates   = map[string]string{
		"/healthz":                              "/healthz",
		"/readyz":                               "/readyz",
		"/metrics":                              "/metrics",
		"/api/v1/healthz":                       "/api/v1/healthz",
		"/api/v1/openapi.json":                  "/api/v1/openapi.json",
		"/api/v1/auth/register":                 "POST /api/v1/auth/register",
		"/api/v1/auth/login":                    "POST /api/v1/auth/login",
		"/api/v1/auth/refresh":                  "POST /api/v1/auth/refresh",
		"/api/v1/documents":                     "/api/v1/documents",
		"/api/v1/search":                        "GET /api/v1/search",
		"/api/v1/users/me/plan":                 "GET /api/v1/users/me/plan",
		"/api/v1/users/me/stats":              "GET /api/v1/users/me/stats",
		"/api/v1/users/me/tenant":               "GET /api/v1/users/me/tenant",
		"/api/v1/users/me/llm-settings":       "/api/v1/users/me/llm-settings",
		"/api/v1/billing/upgrade":               "POST /api/v1/billing/upgrade",
		"/api/v1/yeet":                          "GET /api/v1/yeet",
	}
)

// RegisterRouteTemplate records a path → template mapping at mux registration time.
func RegisterRouteTemplate(path, template string) {
	routeTemplatesMu.Lock()
	defer routeTemplatesMu.Unlock()
	routeTemplates[path] = template
}

// routePattern extracts a low-cardinality route label from the request.
func routePattern(r *http.Request) string {
	if p := r.Pattern; p != "" {
		return p
	}
	path := r.URL.Path
	routeTemplatesMu.RLock()
	if tmpl, ok := routeTemplates[path]; ok {
		routeTemplatesMu.RUnlock()
		return tmpl
	}
	routeTemplatesMu.RUnlock()

	// Heuristic fallbacks for parameterized paths.
	switch {
	case matchPrefix(path, "/api/v1/documents/") && matchSuffix(path, "/redaction"):
		return "/api/v1/documents/{id}/redaction"
	case matchPrefix(path, "/api/v1/documents/"):
		return "/api/v1/documents/{id}"
	case matchPrefix(path, "/api/v1/auth/oauth/") && matchSuffix(path, "/start"):
		return "GET /api/v1/auth/oauth/{provider}/start"
	case matchPrefix(path, "/api/v1/auth/oauth/") && matchSuffix(path, "/callback"):
		return "GET /api/v1/auth/oauth/{provider}/callback"
	default:
		return path
	}
}

func matchPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func matchSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}
