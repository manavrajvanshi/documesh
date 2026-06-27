// Package custom implements a user-supplied OpenAI-compatible LLM endpoint (BYOK).
package custom

import (
	"context"
	"fmt"

	"github.com/zamp/document-processor/internal/llm"
	"github.com/zamp/document-processor/internal/llm/openai"
)

// Provider wraps the openai package against a custom base URL.
// Any OpenAI-compatible endpoint (e.g. Azure OpenAI, Groq, Mistral) works here.
type Provider struct {
	inner llm.Provider
}

// New creates a custom Provider using the user-supplied base URL and API key.
func New(ctx context.Context, cfg llm.ProviderConfig, userKey *llm.UserAPIKey) (llm.Provider, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("custom: base_url is required")
	}
	inner, err := openai.New(ctx, cfg, userKey)
	if err != nil {
		return nil, err
	}
	return &Provider{inner: inner}, nil
}

func (p *Provider) Name() string    { return "custom" }
func (p *Provider) Dimensions() int { return p.inner.Dimensions() }
func (p *Provider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return p.inner.Embed(ctx, texts)
}
func (p *Provider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.CompletionResponse, error) {
	return p.inner.Complete(ctx, req)
}

// Factory creates custom Providers.
type Factory struct{}

func (f *Factory) New(ctx context.Context, cfg llm.ProviderConfig, key *llm.UserAPIKey) (llm.Provider, error) {
	return New(ctx, cfg, key)
}
