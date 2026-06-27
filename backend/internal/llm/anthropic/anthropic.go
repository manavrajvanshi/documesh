// Package anthropic implements the LLM provider for the Anthropic Claude API.
// Embeddings are not native to Anthropic; the stub returns empty vectors (use OpenAI for embeddings).
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/zamp/document-processor/internal/llm"
)

// Provider calls the Anthropic Messages API.
type Provider struct {
	baseURL   string
	chatModel string
	apiKey    string
	client    *http.Client
}

// New creates an anthropic Provider.
func New(_ context.Context, cfg llm.ProviderConfig, userKey *llm.UserAPIKey) (llm.Provider, error) {
	base := cfg.BaseURL
	if base == "" {
		base = "https://api.anthropic.com"
	}
	key := ""
	if userKey != nil {
		key = userKey.Key
	}
	return &Provider{
		baseURL:   base,
		chatModel: cfg.ChatModel,
		apiKey:    key,
		client:    &http.Client{},
	}, nil
}

func (p *Provider) Name() string    { return "anthropic" }
func (p *Provider) Dimensions() int { return 0 } // no native embeddings

func (p *Provider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	// Anthropic does not provide an embeddings API; return empty vectors.
	// Callers should fall back to OpenAI or noop for embeddings.
	out := make([][]float32, len(texts))
	return out, nil
}

func (p *Provider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.CompletionResponse, error) {
	maxTok := req.MaxTokens
	if maxTok == 0 {
		maxTok = 1024
	}

	payload := map[string]any{
		"model":      p.chatModel,
		"max_tokens": maxTok,
		"messages": []map[string]string{
			{"role": "user", "content": req.UserMessage},
		},
	}
	if req.SystemPrompt != "" {
		payload["system"] = req.SystemPrompt
	}

	body, _ := json.Marshal(payload)
	httpReq, _ := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/v1/messages", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return llm.CompletionResponse{}, fmt.Errorf("anthropic: request: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return llm.CompletionResponse{}, fmt.Errorf("anthropic: decode: %w", err)
	}
	if len(result.Content) == 0 {
		return llm.CompletionResponse{}, nil
	}
	return llm.CompletionResponse{
		Content:    result.Content[0].Text,
		TokensUsed: result.Usage.InputTokens + result.Usage.OutputTokens,
	}, nil
}

// Factory creates anthropic Providers.
type Factory struct{}

func (f *Factory) New(ctx context.Context, cfg llm.ProviderConfig, key *llm.UserAPIKey) (llm.Provider, error) {
	return New(ctx, cfg, key)
}
