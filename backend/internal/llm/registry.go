// Package llm — Registry resolves the correct LLM Provider per request.
// Resolution order: user llm-settings override → llm-defaults ConfigMap → noop fallback.
package llm

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/platform/config"
)

// KeyDecryptor retrieves and decrypts a per-user API key from the control-plane DB.
// Implemented by controlplane/apikeys.Repository.
type KeyDecryptor interface {
	DecryptKeyForUser(ctx context.Context, userID uuid.UUID, provider string) (string, error)
}

// Registry resolves Provider instances per request/job owner.
type Registry struct {
	factories    map[string]Factory
	cfg          config.LLMConfig
	keyDecryptor KeyDecryptor

	mu    sync.Mutex
	cache map[string]Provider // keyed by provider name (platform-level, not per-user)
}

// NewRegistry builds a Registry from the LLM config and registered factories.
func NewRegistry(cfg config.LLMConfig, kd KeyDecryptor) *Registry {
	r := &Registry{
		factories:    make(map[string]Factory),
		cfg:          cfg,
		keyDecryptor: kd,
		cache:        make(map[string]Provider),
	}
	return r
}

// RegisterFactory adds a named provider factory.
func (r *Registry) RegisterFactory(name string, f Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[name] = f
}

// Resolve returns the Provider to use for a given user.
// It checks for a per-user BYOK key first, then falls back to platform defaults.
func (r *Registry) Resolve(ctx context.Context, userID uuid.UUID) (Provider, error) {
	// Check for per-user key override.
	if r.keyDecryptor != nil {
		for provName := range r.cfg.Providers {
			key, err := r.keyDecryptor.DecryptKeyForUser(ctx, userID, provName)
			if err != nil {
				slog.WarnContext(ctx, "llm: key decrypt error", "provider", provName, "error", err)
				continue
			}
			if key != "" {
				return r.buildProvider(ctx, provName, &UserAPIKey{Provider: provName, Key: key})
			}
		}
	}

	// Fall back to platform default provider.
	return r.buildProvider(ctx, r.cfg.DefaultProvider, nil)
}

func (r *Registry) buildProvider(ctx context.Context, name string, userKey *UserAPIKey) (Provider, error) {
	r.mu.Lock()
	f, ok := r.factories[name]
	r.mu.Unlock()

	if !ok {
		// Fallback to noop if provider not registered.
		slog.WarnContext(ctx, "llm: unknown provider, falling back to noop", "provider", name)
		r.mu.Lock()
		f, ok = r.factories["noop"]
		r.mu.Unlock()
		if !ok {
			return nil, fmt.Errorf("llm: provider %q not registered and noop unavailable", name)
		}
		name = "noop"
	}

	provCfg := ProviderConfig{}
	if pc, ok := r.cfg.Providers[name]; ok {
		provCfg = ProviderConfig{
			BaseURL:    pc.BaseURL,
			EmbedModel: pc.EmbedModel,
			ChatModel:  pc.ChatModel,
		}
	}

	return f.New(ctx, provCfg, userKey)
}

// EmbedModel returns the configured embed model for a resolved provider.
func (r *Registry) EmbedModel(p Provider) string {
	if pc, ok := r.cfg.Providers[p.Name()]; ok && pc.EmbedModel != "" {
		return pc.EmbedModel
	}
	return ""
}
