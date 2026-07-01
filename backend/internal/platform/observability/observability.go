// Package observability initialises structured logging, Prometheus metrics, and
// OpenTelemetry tracing for all application binaries.
package observability

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/zamp/document-processor/internal/platform/config"
)

// ── Logging ──────────────────────────────────────────────────────────────────

// InitLogger configures the global slog logger according to ObservabilityConfig.
// Default attributes: service.name, service.version, deployment.environment.
func InitLogger(cfg config.ObservabilityConfig) {
	level := slog.LevelInfo
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler
	if strings.ToLower(cfg.LogFormat) == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	version := resolveVersion()
	serviceName := cfg.ServiceName
	if serviceName == "" {
		serviceName = "documesh"
	}
	environment := cfg.Environment
	if environment == "" {
		environment = "local"
	}

	logger := slog.New(handler).With(
		"service.name", serviceName,
		"service.version", version,
		"deployment.environment", environment,
	)
	slog.SetDefault(logger)
}

func resolveVersion() string {
	if v := os.Getenv("VERSION"); v != "" {
		return v
	}
	return Version
}

// ── Prometheus metrics ────────────────────────────────────────────────────────

// Metrics holds all Prometheus instruments for the application.
type Metrics struct {
	HTTPRequestsTotal      *prometheus.CounterVec
	HTTPRequestDuration    *prometheus.HistogramVec
	DocsUploadedTotal      *prometheus.CounterVec
	DocsProcessedTotal     *prometheus.CounterVec
	SearchRequestsTotal    prometheus.Counter
	QueueDepth             *prometheus.GaugeVec
	QueueJobsProcessed     *prometheus.CounterVec
	LLMRequestsTotal       *prometheus.CounterVec
	LLMRequestDuration     *prometheus.HistogramVec
	DBConnectionsInUse     *prometheus.GaugeVec
	TenantResolverDuration *prometheus.HistogramVec
}

// NewMetrics creates and registers all Prometheus collectors.
func NewMetrics(reg prometheus.Registerer) *Metrics {
	f := promauto.With(reg)
	return &Metrics{
		HTTPRequestsTotal: f.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests.",
		}, []string{"method", "route", "status"}),

		HTTPRequestDuration: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),

		DocsUploadedTotal: f.NewCounterVec(prometheus.CounterOpts{
			Name: "documents_uploaded_total",
			Help: "Total documents uploaded.",
		}, []string{"tier"}),

		DocsProcessedTotal: f.NewCounterVec(prometheus.CounterOpts{
			Name: "documents_processed_total",
			Help: "Total documents processed by the worker.",
		}, []string{"tier", "status"}),

		SearchRequestsTotal: f.NewCounter(prometheus.CounterOpts{
			Name: "search_requests_total",
			Help: "Total search requests.",
		}),

		QueueDepth: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "queue_depth",
			Help: "Current depth of worker queues.",
		}, []string{"queue"}),

		QueueJobsProcessed: f.NewCounterVec(prometheus.CounterOpts{
			Name: "queue_jobs_processed_total",
			Help: "Total jobs processed.",
		}, []string{"queue", "status"}),

		LLMRequestsTotal: f.NewCounterVec(prometheus.CounterOpts{
			Name: "llm_requests_total",
			Help: "Total LLM API requests.",
		}, []string{"provider", "operation"}),

		LLMRequestDuration: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "llm_request_duration_seconds",
			Help:    "LLM request latency in seconds.",
			Buckets: []float64{0.1, 0.5, 1, 2, 5, 10, 30, 60},
		}, []string{"provider", "operation"}),

		DBConnectionsInUse: f.NewGaugeVec(prometheus.GaugeOpts{
			Name: "db_connections_in_use",
			Help: "Current DB connections in use per pool.",
		}, []string{"pool"}),

		TenantResolverDuration: f.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "tenant_resolver_duration_seconds",
			Help:    "TenantResolver latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"tier"}),
	}
}

// ── OpenTelemetry tracing ─────────────────────────────────────────────────────

// ShutdownFunc is called to flush and close the tracer provider.
type ShutdownFunc func(context.Context) error

// InitTracer sets up an OTLP gRPC exporter and installs it as the global
// TracerProvider. Returns a shutdown function that should be deferred.
func InitTracer(ctx context.Context, cfg config.ObservabilityConfig) (ShutdownFunc, error) {
	if !cfg.TracingEnabled || cfg.OTLPEndpoint == "" {
		otel.SetTracerProvider(trace.NewNoopTracerProvider())
		return func(context.Context) error { return nil }, nil
	}

	exp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(cfg.OTLPEndpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, fmt.Errorf("observability: otlp exporter: %w", err)
	}

	version := resolveVersion()
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(cfg.ServiceName),
			semconv.ServiceVersion(version),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("observability: otel resource: %w", err)
	}

	ratio := cfg.TraceSampleRatio
	if ratio <= 0 {
		ratio = 0.1
	}
	sampler := sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sampler),
	)
	otel.SetTracerProvider(tp)

	return func(ctx context.Context) error {
		shutCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return tp.Shutdown(shutCtx)
	}, nil
}

// Tracer returns a named tracer from the global provider.
func Tracer(name string) trace.Tracer {
	return otel.Tracer(name)
}

// TraceIDFromContext returns the hex trace ID from the active span, or "".
func TraceIDFromContext(ctx context.Context) string {
	sc := trace.SpanFromContext(ctx).SpanContext()
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// ContextWithRemoteTraceID attaches a remote trace ID to ctx for worker job correlation.
func ContextWithRemoteTraceID(ctx context.Context, traceIDHex string) context.Context {
	if traceIDHex == "" {
		return ctx
	}
	tid, err := trace.TraceIDFromHex(traceIDHex)
	if err != nil {
		return ctx
	}
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: tid,
		Remote:  true,
	})
	return trace.ContextWithSpanContext(ctx, sc)
}
