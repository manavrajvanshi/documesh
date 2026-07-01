package observability

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/zamp/document-processor/internal/platform/config"
)

func TestInitLoggerAcceptsLevels(t *testing.T) {
	for _, level := range []string{"debug", "warn", "warning", "error", "info", ""} {
		t.Run(level, func(t *testing.T) {
			InitLogger(config.ObservabilityConfig{
				LogLevel:  level,
				LogFormat: "json",
			})
		})
	}
}

func TestNewMetricsRegistersAllCollectors(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	checks := []struct {
		name string
		ok   bool
	}{
		{"HTTPRequestsTotal", m.HTTPRequestsTotal != nil},
		{"HTTPRequestDuration", m.HTTPRequestDuration != nil},
		{"DocsUploadedTotal", m.DocsUploadedTotal != nil},
		{"DocsProcessedTotal", m.DocsProcessedTotal != nil},
		{"SearchRequestsTotal", m.SearchRequestsTotal != nil},
		{"QueueDepth", m.QueueDepth != nil},
		{"QueueJobsProcessed", m.QueueJobsProcessed != nil},
		{"LLMRequestsTotal", m.LLMRequestsTotal != nil},
		{"LLMRequestDuration", m.LLMRequestDuration != nil},
		{"DBConnectionsInUse", m.DBConnectionsInUse != nil},
		{"TenantResolverDuration", m.TenantResolverDuration != nil},
	}
	for _, c := range checks {
		if !c.ok {
			t.Fatalf("metric %s was not initialized", c.name)
		}
	}

	m.HTTPRequestsTotal.WithLabelValues("GET", "/healthz", "200").Inc()
	m.HTTPRequestDuration.WithLabelValues("GET", "/healthz").Observe(0.01)
	if _, err := reg.Gather(); err != nil {
		t.Fatalf("gather: %v", err)
	}
}

func TestInitTracerDisabledReturnsNoopShutdown(t *testing.T) {
	shutdown, err := InitTracer(t.Context(), config.ObservabilityConfig{
		TracingEnabled: false,
	})
	if err != nil {
		t.Fatalf("InitTracer: %v", err)
	}
	if err := shutdown(t.Context()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}
