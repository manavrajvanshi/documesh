// cmd/reembed — re-chunks and re-embeds ready documents from stored extracted text.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/dataplane"
	dpchunks "github.com/zamp/document-processor/internal/dataplane/chunks"
	"github.com/zamp/document-processor/internal/llm"
	"github.com/zamp/document-processor/internal/llm/anthropic"
	"github.com/zamp/document-processor/internal/llm/custom"
	"github.com/zamp/document-processor/internal/llm/noop"
	"github.com/zamp/document-processor/internal/llm/ollama"
	"github.com/zamp/document-processor/internal/llm/openai"
	"github.com/zamp/document-processor/internal/platform/chunk"
	"github.com/zamp/document-processor/internal/platform/config"
	"github.com/zamp/document-processor/internal/platform/observability"
	"github.com/zamp/document-processor/internal/platform/storage"
	"github.com/zamp/document-processor/internal/tenancy"
)

type tenantUser struct {
	tenantID uuid.UUID
	userID   uuid.UUID
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load", "error", err)
		os.Exit(1)
	}
	observability.InitLogger(cfg.Observability)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	controlStore, err := controlplane.NewControlStore(cfg.Secrets.ControlDBDSN)
	if err != nil {
		slog.Error("control DB open", "error", err)
		os.Exit(1)
	}
	defer controlStore.Close()

	storageFactory := storage.NewFactory(storage.MinIOOptions{
		Endpoint:  cfg.Secrets.MinioEndpoint,
		AccessKey: cfg.Secrets.MinioAccessKey,
		SecretKey: cfg.Secrets.MinioSecretKey,
	})
	resolver, err := tenancy.NewResolver(tenancy.ResolverOptions{
		ControlStore:   controlStore,
		SharedDSN:      cfg.Secrets.SharedDBDSN,
		SharedBucket:   cfg.Tenancy.SharedBucket,
		EncryptionKey:  cfg.Secrets.EncryptionKey,
		StorageFactory: storageFactory,
		MaxCachedPools: cfg.Tenancy.MaxCachedConnectionPools,
	})
	if err != nil {
		slog.Error("tenant resolver init", "error", err)
		os.Exit(1)
	}
	defer resolver.CloseAll()

	llmRegistry := llm.NewRegistry(cfg.LLM, nil)
	llmRegistry.RegisterFactory("noop", &noop.Factory{})
	llmRegistry.RegisterFactory("ollama", &ollama.Factory{})
	llmRegistry.RegisterFactory("openai", &openai.Factory{})
	llmRegistry.RegisterFactory("anthropic", &anthropic.Factory{})
	llmRegistry.RegisterFactory("custom", &custom.Factory{})

	users, err := listTenantUsers(ctx, controlStore)
	if err != nil {
		slog.Error("reembed: list users", "error", err)
		os.Exit(1)
	}

	total := 0
	for _, tu := range users {
		_, ds, err := resolver.ResolveTenant(ctx, tu.tenantID, tu.userID)
		if err != nil {
			slog.Warn("reembed: resolve tenant", "tenant_id", tu.tenantID, "user_id", tu.userID, "error", err)
			continue
		}
		count, err := reembedUser(ctx, ds, llmRegistry, tu.userID)
		if err != nil {
			slog.Warn("reembed: user failed", "user_id", tu.userID, "error", err)
			continue
		}
		total += count
	}
	slog.Info("reembed: finished", "documents", total)
}

func listTenantUsers(ctx context.Context, store *controlplane.ControlStore) ([]tenantUser, error) {
	rows, err := store.DB.QueryContext(ctx, `
		SELECT t.id, t.user_id
		FROM tenants t
		WHERE t.status = 'active'
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []tenantUser
	for rows.Next() {
		var row tenantUser
		if err := rows.Scan(&row.tenantID, &row.userID); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func reembedUser(ctx context.Context, ds *dataplane.DataStore, registry *llm.Registry, userID uuid.UUID) (int, error) {
	tx, err := ds.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, extracted_json
		FROM documents
		WHERE status = 'ready'
		  AND COALESCE(extracted_json->>'text', '') <> ''
	`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	type docRow struct {
		id      uuid.UUID
		payload []byte
	}
	var docs []docRow
	for rows.Next() {
		var row docRow
		if err := rows.Scan(&row.id, &row.payload); err != nil {
			return 0, err
		}
		docs = append(docs, row)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}

	provider, err := registry.Resolve(ctx, userID)
	if err != nil {
		return 0, err
	}
	if provider.Dimensions() == 0 {
		return 0, nil
	}

	processed := 0
	for _, doc := range docs {
		var extracted struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(doc.payload, &extracted); err != nil || extracted.Text == "" {
			continue
		}

		textChunks := chunk.SplitText(extracted.Text)
		if len(textChunks) == 0 {
			continue
		}

		embedCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		embeddings, err := llm.EmbedTexts(embedCtx, provider, registry.EmbedModel(provider), textChunks, llm.EmbedDocument)
		cancel()
		if err != nil {
			slog.Warn("reembed: embed failed", "document_id", doc.id, "error", err)
			continue
		}
		if err := dpchunks.ReplaceDocumentChunks(ctx, ds, userID, doc.id, textChunks, embeddings); err != nil {
			slog.Warn("reembed: store chunks failed", "document_id", doc.id, "error", err)
			continue
		}
		processed++
		slog.Info("reembed: document updated", "document_id", doc.id, "chunks", len(textChunks))
	}
	return processed, nil
}
