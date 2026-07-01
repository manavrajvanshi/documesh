// Package http wires the stdlib ServeMux and middleware chain for the API server.
package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/zamp/document-processor/internal/platform/observability"
)

// Server wraps http.Server with application-level configuration.
type Server struct {
	inner   *http.Server
	metrics *observability.Metrics
}

// ServerOptions configures the HTTP server.
type ServerOptions struct {
	Port              int
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	Metrics           *observability.Metrics
	Registry          prometheus.Gatherer
	ReadinessChecker  ReadinessChecker
	EasterEggsEnabled bool
	Version           string
	Commit            string
}

// NewServer constructs a Server with the middleware chain applied.
// Caller provides a configured *http.ServeMux for /api/v1/* routes.
func NewServer(apiMux http.Handler, opts ServerOptions) *Server {
	root := http.NewServeMux()

	// Health and observability endpoints — no auth middleware.
	root.HandleFunc("GET /healthz", livenessHandler(opts.EasterEggsEnabled, opts.Version, opts.Commit))
	root.HandleFunc("GET /api/v1/healthz", livenessHandler(opts.EasterEggsEnabled, opts.Version, opts.Commit))
	root.HandleFunc("GET /readyz", readinessHandler(opts.ReadinessChecker, opts.EasterEggsEnabled))
	root.Handle("GET /metrics", promhttp.HandlerFor(
		opts.Registry,
		promhttp.HandlerOpts{EnableOpenMetrics: true},
	))

	// All /api/v1/* requests pass through the full middleware chain then the
	// caller-supplied mux.
	root.Handle("/api/v1/", apiMux)

	chain := Chain(
		RequestID,
		Recover,
		Logging,
		Tracing,
		MetricsMiddleware(opts.Metrics),
	)

	addr := fmt.Sprintf(":%d", opts.Port)
	return &Server{
		inner: &http.Server{
			Addr:         addr,
			Handler:      chain(root),
			ReadTimeout:  opts.ReadTimeout,
			WriteTimeout: opts.WriteTimeout,
			IdleTimeout:  opts.IdleTimeout,
		},
		metrics: opts.Metrics,
	}
}

// ListenAndServe starts the server and blocks until it exits.
func (s *Server) ListenAndServe() error {
	slog.Info("PaperTrail API server starting", "addr", s.inner.Addr)
	return s.inner.ListenAndServe()
}

// Shutdown gracefully drains the server with the provided context.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.inner.Shutdown(ctx)
}

func livenessHandler(easterEggsEnabled bool, version, commit string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if version == "" {
			version = "dev"
		}
		if commit == "" {
			commit = "unknown"
		}
		fmt.Fprintf(w, `{"status":"ok","version":%q,"commit":%q%s}`,
			version, commit, moodFragment(r, easterEggsEnabled))
	}
}

// ReadinessChecker is called by the readiness handler to verify dependencies.
type ReadinessChecker interface {
	CheckReadiness() map[string]error
}

func readinessHandler(checker ReadinessChecker, easterEggsEnabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mood := moodFragment(r, easterEggsEnabled)

		if checker == nil {
			w.WriteHeader(http.StatusOK)
			fmt.Fprintf(w, `{"status":"ok"%s}`, mood)
			return
		}

		results := checker.CheckReadiness()
		allOK := true
		for _, err := range results {
			if err != nil {
				allOK = false
				break
			}
		}

		if allOK {
			w.WriteHeader(http.StatusOK)
			fmt.Fprintf(w, `{"status":"ok"%s}`, mood)
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, `{"status":"unavailable"%s}`, mood)
		}
	}
}

func moodFragment(r *http.Request, easterEggsEnabled bool) string {
	if !easterEggsEnabled || r.Header.Get("X-Paper-Trail") != "true" {
		return ""
	}
	return `,"mood":" caffeinated and index-heavy "`
}
