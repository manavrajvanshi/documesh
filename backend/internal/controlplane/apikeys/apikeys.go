// Package apikeys manages per-user BYOK (bring-your-own-key) API keys.
// Keys are stored encrypted in the control-plane DB and never returned in plaintext
// after initial save (only a masked preview is returned).
package apikeys

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/controlplane/audit"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

// APIKey is a user-stored provider API key.
type APIKey struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Provider     string
	EncryptedKey string
	ModelDefault string
}

// Repository handles api_keys CRUD on the control-plane DB.
type Repository struct {
	store         *controlplane.ControlStore
	encryptionKey []byte // 32-byte AES-256 key
	audit         *audit.Logger
}

// NewRepository creates a key repository.
// encryptionKeyHex must be the hex-encoded ENCRYPTION_KEY secret.
func NewRepository(store *controlplane.ControlStore, encryptionKey string, auditLogger *audit.Logger) (*Repository, error) {
	key, err := base64.StdEncoding.DecodeString(encryptionKey)
	if err != nil || len(key) != 32 {
		// Try raw bytes if not base64.
		if len(encryptionKey) == 32 {
			key = []byte(encryptionKey)
		} else {
			return nil, fmt.Errorf("apikeys: encryption key must be 32 bytes (base64-encoded or raw)")
		}
	}
	return &Repository{store: store, encryptionKey: key, audit: auditLogger}, nil
}

// LLMSettingsResponse is the JSON shape for GET /users/me/llm-settings.
type LLMSettingsResponse struct {
	Provider     string `json:"provider"`
	ModelDefault string `json:"model_default"`
	KeyPreview   string `json:"key_preview"` // e.g. "sk-...abc1" — last 4 chars only
}

// GetSettings handles GET /api/v1/users/me/llm-settings.
func (r *Repository) GetSettings(w http.ResponseWriter, req *http.Request) {
	userID := httputil.UserIDFromContext(req.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	key, err := r.getByUserID(req.Context(), userID)
	if errors.Is(err, sql.ErrNoRows) {
		httputil.WriteJSON(w, http.StatusOK, LLMSettingsResponse{Provider: "ollama"})
		return
	}
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, LLMSettingsResponse{
		Provider:     key.Provider,
		ModelDefault: key.ModelDefault,
		KeyPreview:   "***",
	})
}

// PutSettings handles PUT /api/v1/users/me/llm-settings.
func (r *Repository) PutSettings(w http.ResponseWriter, req *http.Request) {
	userID := httputil.UserIDFromContext(req.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	var body struct {
		Provider     string `json:"provider"`
		APIKey       string `json:"api_key"`
		ModelDefault string `json:"model_default"`
	}
	if err := decodeJSON(req, &body); err != nil {
		httputil.WriteBadRequest(w, "invalid request body")
		return
	}

	encrypted, err := r.encrypt(body.APIKey)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	_, dbErr := r.store.DB.ExecContext(req.Context(), `
		INSERT INTO api_keys (id, user_id, provider, encrypted_key, model_default)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id, provider)
		DO UPDATE SET encrypted_key = EXCLUDED.encrypted_key, model_default = EXCLUDED.model_default
	`, uuid.New(), userID, body.Provider, encrypted, body.ModelDefault)
	if dbErr != nil {
		httputil.WriteInternalError(w)
		return
	}

	if r.audit != nil {
		r.audit.Log(req.Context(), userID, audit.ActionAPIKeyUpdate, "api_key", body.Provider,
			httputil.RequestMeta(req, map[string]any{"provider": body.Provider}), req.RemoteAddr)
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

// DecryptKeyForUser retrieves and decrypts the API key for a user+provider pair.
// Used by the LLM registry to inject per-user keys.
func (r *Repository) DecryptKeyForUser(ctx context.Context, userID uuid.UUID, provider string) (string, error) {
	var enc string
	err := r.store.DB.QueryRowContext(ctx, `
		SELECT encrypted_key FROM api_keys WHERE user_id = $1 AND provider = $2
	`, userID, provider).Scan(&enc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("apikeys: get key: %w", err)
	}
	return r.decrypt(enc)
}

func (r *Repository) getByUserID(ctx context.Context, userID uuid.UUID) (*APIKey, error) {
	var k APIKey
	err := r.store.DB.QueryRowContext(ctx, `
		SELECT id, user_id, provider, encrypted_key, model_default
		FROM api_keys WHERE user_id = $1
		ORDER BY created_at DESC LIMIT 1
	`, userID).Scan(&k.ID, &k.UserID, &k.Provider, &k.EncryptedKey, &k.ModelDefault)
	return &k, err
}

// encrypt uses AES-256-GCM to encrypt plaintext, returning base64 ciphertext.
func (r *Repository) encrypt(plaintext string) (string, error) {
	block, err := aes.NewCipher(r.encryptionKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// decrypt reverses encrypt.
func (r *Repository) decrypt(ciphertext string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("apikeys: base64 decode: %w", err)
	}
	block, err := aes.NewCipher(r.encryptionKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", fmt.Errorf("apikeys: ciphertext too short")
	}
	nonce, cipherData := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, cipherData, nil)
	if err != nil {
		return "", fmt.Errorf("apikeys: decrypt: %w", err)
	}
	return string(plain), nil
}
