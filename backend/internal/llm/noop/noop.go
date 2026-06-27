// Package noop implements a no-op LLM provider that returns empty embeddings and
// keyword-only behaviour. Used when no LLM backend is configured or available.
package noop

import (
	"context"

	"github.com/zamp/document-processor/internal/llm"
)

// Provider is the noop LLM implementation.
type Provider struct{}

// New creates a noop Provider.
func New(_ context.Context, _ llm.ProviderConfig, _ *llm.UserAPIKey) (llm.Provider, error) {
	return &Provider{}, nil
}

func (p *Provider) Name() string { return "noop" }

func (p *Provider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	result := make([][]float32, len(texts))
	for i := range result {
		result[i] = make([]float32, p.Dimensions())
	}
	return result, nil
}

func (p *Provider) Dimensions() int { return 0 }

func (p *Provider) Complete(_ context.Context, _ llm.CompletionRequest) (llm.CompletionResponse, error) {
	return llm.CompletionResponse{Content: ""}, nil
}

// Factory returns new noop Providers.
type Factory struct{}

func (f *Factory) New(ctx context.Context, cfg llm.ProviderConfig, key *llm.UserAPIKey) (llm.Provider, error) {
	return New(ctx, cfg, key)
}
