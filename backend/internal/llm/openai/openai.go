// Package openai implements the LLM provider for the OpenAI API.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/zamp/document-processor/internal/llm"
)

// Provider calls the OpenAI API.
type Provider struct {
	baseURL    string
	embedModel string
	chatModel  string
	apiKey     string
	client     *http.Client
}

// New creates an openai Provider. Accepts a per-user BYOK key if set.
func New(_ context.Context, cfg llm.ProviderConfig, userKey *llm.UserAPIKey) (llm.Provider, error) {
	base := cfg.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	key := ""
	if userKey != nil {
		key = userKey.Key
	}
	return &Provider{
		baseURL:    base,
		embedModel: cfg.EmbedModel,
		chatModel:  cfg.ChatModel,
		apiKey:     key,
		client:     &http.Client{},
	}, nil
}

func (p *Provider) Name() string    { return "openai" }
func (p *Provider) Dimensions() int { return 1536 } // text-embedding-3-small

func (p *Provider) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	body, _ := json.Marshal(map[string]any{"model": p.embedModel, "input": texts})
	req, _ := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/embeddings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openai: embed: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("openai: decode embed: %w", err)
	}

	embeddings := make([][]float32, len(result.Data))
	for i, d := range result.Data {
		embeddings[i] = d.Embedding
	}
	return embeddings, nil
}

func (p *Provider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.CompletionResponse, error) {
	messages := []map[string]string{}
	if req.SystemPrompt != "" {
		messages = append(messages, map[string]string{"role": "system", "content": req.SystemPrompt})
	}
	messages = append(messages, map[string]string{"role": "user", "content": req.UserMessage})

	body, _ := json.Marshal(map[string]any{
		"model":      p.chatModel,
		"messages":   messages,
		"max_tokens": req.MaxTokens,
	})

	httpReq, _ := http.NewRequestWithContext(ctx, "POST", p.baseURL+"/chat/completions", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return llm.CompletionResponse{}, fmt.Errorf("openai: complete: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return llm.CompletionResponse{}, fmt.Errorf("openai: decode complete: %w", err)
	}
	if len(result.Choices) == 0 {
		return llm.CompletionResponse{}, nil
	}
	return llm.CompletionResponse{
		Content:    result.Choices[0].Message.Content,
		TokensUsed: result.Usage.TotalTokens,
	}, nil
}

// Factory creates openai Providers.
type Factory struct{}

func (f *Factory) New(ctx context.Context, cfg llm.ProviderConfig, key *llm.UserAPIKey) (llm.Provider, error) {
	return New(ctx, cfg, key)
}
