package llm

import (
	"context"
	"time"

	"github.com/zamp/document-processor/internal/platform/observability"
)

var globalMetrics *observability.Metrics

// SetMetrics registers Prometheus instruments used by EmbedTexts.
func SetMetrics(m *observability.Metrics) {
	globalMetrics = m
}

// EmbedTextsInstrumented embeds texts and records LLM metrics when m is non-nil.
func EmbedTextsInstrumented(ctx context.Context, m *observability.Metrics, p Provider, embedModel string, texts []string, purpose EmbedPurpose) ([][]float32, error) {
	start := time.Now()
	provider := "unknown"
	if p != nil {
		provider = p.Name()
	}
	out, err := p.Embed(ctx, ApplyEmbedPrefix(texts, purpose, embedModel))
	if m != nil {
		op := "embed_document"
		if purpose == EmbedQuery {
			op = "embed_query"
		}
		m.LLMRequestsTotal.WithLabelValues(provider, op).Inc()
		m.LLMRequestDuration.WithLabelValues(provider, op).Observe(time.Since(start).Seconds())
	}
	return out, err
}
