// Package ollama implements the LLM provider for the local Ollama server.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/zamp/document-processor/internal/llm"
)

// Provider calls a local Ollama server for embeddings and chat completions.
type Provider struct {
	baseURL    string
	embedModel string
	chatModel  string
	client     *http.Client
}

// New creates an ollama Provider.
func New(_ context.Context, cfg llm.ProviderConfig, _ *llm.UserAPIKey) (llm.Provider, error) {
	base := cfg.BaseURL
	if base == "" {
		base = "http://ollama:11434"
	}
	embed := cfg.EmbedModel
	if embed == "" {
		embed = "nomic-embed-text"
	}
	chat := cfg.ChatModel
	if chat == "" {
		chat = "llama3.2"
	}
	return &Provider{
		baseURL:    base,
		embedModel: embed,
		chatModel:  chat,
		client:     &http.Client{},
	}, nil
}

func (p *Provider) Name() string    { return "ollama" }
func (p *Provider) Dimensions() int { return 768 } // nomic-embed-text default

func (p *Provider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	results := make([][]float32, 0, len(texts))
	for _, text := range texts {
		body, _ := json.Marshal(map[string]string{"model": p.embedModel, "prompt": text})
		req, _ := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/api/embeddings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")

		resp, err := p.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("ollama: embed request: %w", err)
		}
		defer resp.Body.Close()

		var result struct {
			Embedding []float32 `json:"embedding"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			return nil, fmt.Errorf("ollama: decode embed response: %w", err)
		}
		results = append(results, result.Embedding)
	}
	return results, nil
}

func (p *Provider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.CompletionResponse, error) {
	messages := []map[string]string{
		{"role": "user", "content": req.UserMessage},
	}
	if req.SystemPrompt != "" {
		messages = append([]map[string]string{{"role": "system", "content": req.SystemPrompt}}, messages...)
	}

	body, _ := json.Marshal(map[string]any{
		"model":    p.chatModel,
		"messages": messages,
		"stream":   false,
	})

	httpReq, _ := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/api/chat", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return llm.CompletionResponse{}, fmt.Errorf("ollama: chat request: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return llm.CompletionResponse{}, fmt.Errorf("ollama: decode chat response: %w", err)
	}
	return llm.CompletionResponse{Content: result.Message.Content}, nil
}

// Factory creates ollama Providers.
type Factory struct{}

func (f *Factory) New(ctx context.Context, cfg llm.ProviderConfig, key *llm.UserAPIKey) (llm.Provider, error) {
	return New(ctx, cfg, key)
}
