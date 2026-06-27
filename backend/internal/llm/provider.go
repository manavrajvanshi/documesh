// Package llm defines the LLMProvider interfaces and shared types.
// Handlers and the worker always use these interfaces; they never import provider packages directly.
package llm

import "context"

// ── Interfaces ────────────────────────────────────────────────────────────────

// Embedder generates vector embeddings from text.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	Dimensions() int
}

// CompletionRequest is the input to a ChatCompleter.
type CompletionRequest struct {
	SystemPrompt string
	UserMessage  string
	MaxTokens    int
}

// CompletionResponse is the output of a ChatCompleter.
type CompletionResponse struct {
	Content    string
	TokensUsed int
}

// ChatCompleter generates text completions.
type ChatCompleter interface {
	Complete(ctx context.Context, req CompletionRequest) (CompletionResponse, error)
}

// Provider bundles all LLM capabilities for a single backend.
type Provider interface {
	Name() string
	Embedder
	ChatCompleter
}

// UserAPIKey carries a per-user BYOK key decrypted at runtime.
type UserAPIKey struct {
	Provider string
	Key      string
	Model    string
}

// ProviderConfig is the per-provider configuration from llm-defaults ConfigMap.
type ProviderConfig struct {
	BaseURL    string
	EmbedModel string
	ChatModel  string
}

// Factory creates a Provider from config and an optional user key.
type Factory interface {
	New(ctx context.Context, cfg ProviderConfig, userKey *UserAPIKey) (Provider, error)
}
