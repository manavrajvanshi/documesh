// cmd/worker — UnstructureYourHeart async document processing worker.
//
// Dequeues jobs from Redis, resolves the tenant's DataStore via TenantResolver,
// extracts text, generates embeddings, and updates document status.
//
// Job payload: { tenant_id, user_id, document_id, trace_id }
// Worker re-validates document ownership before processing (guards against stale/forged jobs).
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/zamp/document-processor/internal/controlplane"
	dpchunks "github.com/zamp/document-processor/internal/dataplane/chunks"
	"github.com/zamp/document-processor/internal/dataplane/documents"
	"github.com/zamp/document-processor/internal/extraction"
	"github.com/zamp/document-processor/internal/extraction/docx"
	"github.com/zamp/document-processor/internal/extraction/image"
	"github.com/zamp/document-processor/internal/extraction/ocr"
	"github.com/zamp/document-processor/internal/extraction/pdf"
	"github.com/zamp/document-processor/internal/extraction/text"
	"github.com/zamp/document-processor/internal/platform/chunk"
	"github.com/zamp/document-processor/internal/llm"
	"github.com/zamp/document-processor/internal/llm/anthropic"
	"github.com/zamp/document-processor/internal/llm/custom"
	"github.com/zamp/document-processor/internal/llm/noop"
	"github.com/zamp/document-processor/internal/llm/ollama"
	"github.com/zamp/document-processor/internal/llm/openai"
	"github.com/zamp/document-processor/internal/platform/config"
	"github.com/zamp/document-processor/internal/platform/observability"
	"github.com/zamp/document-processor/internal/platform/storage"
	"github.com/zamp/document-processor/internal/tenancy"
)

const (
	// InboxZeroNever is the Redis list key for the default job queue.
	InboxZeroNever = "queue:jobs"
)

// JobPayload is the schema of a queued processing job.
type JobPayload struct {
	TenantID   uuid.UUID `json:"tenant_id"`
	UserID     uuid.UUID `json:"user_id"`
	DocumentID uuid.UUID `json:"document_id"`
	TraceID    string    `json:"trace_id,omitempty"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load failed", "error", err)
		os.Exit(1)
	}

	observability.InitLogger(cfg.Observability)
	slog.Info("UnstructureYourHeart worker starting",
		"queue", InboxZeroNever,
		"service", cfg.Observability.ServiceName,
	)

	shutdownTracer, _ := observability.InitTracer(ctx, cfg.Observability)
	defer shutdownTracer(context.Background())

	// Control-plane DB — for TenantResolver only (reads tenant routing).
	controlStore, err := controlplane.NewControlStore(cfg.Secrets.ControlDBDSN)
	if err != nil {
		slog.Error("control-plane DB open failed", "error", err)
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
		slog.Error("tenant resolver init failed", "error", err)
		os.Exit(1)
	}
	defer resolver.CloseAll()

	// LLM registry.
	llmRegistry := llm.NewRegistry(cfg.LLM, nil)
	llmRegistry.RegisterFactory("noop", &noop.Factory{})
	llmRegistry.RegisterFactory("ollama", &ollama.Factory{})
	llmRegistry.RegisterFactory("openai", &openai.Factory{})
	llmRegistry.RegisterFactory("anthropic", &anthropic.Factory{})
	llmRegistry.RegisterFactory("custom", &custom.Factory{})

	extractorRegistry := extraction.NewRegistry()
	extractorRegistry.Register(&pdf.Factory{})
	extractorRegistry.Register(&text.Factory{})
	extractorRegistry.Register(&docx.Factory{})
	if cfg.Extraction.OCREnabled {
		if cfg.Extraction.OCRURL == "" {
			slog.Warn("OCR enabled but ocr_url is empty; OCR disabled")
		} else {
			ocrClient := ocr.NewHTTPClient(cfg.Extraction.OCRURL)
			extractorRegistry.SetOCR(ocrClient)
			extractorRegistry.Register(image.Factory{OCR: ocrClient})
			slog.Info("OCR enabled", "url", cfg.Extraction.OCRURL)
		}
	}

	// Redis.
	rdb := redis.NewClient(redisOptions(cfg.Secrets.RedisURL))

	w := &Worker{
		resolver:    resolver,
		llmRegistry: llmRegistry,
		extractor:   extractorRegistry,
		rdb:         rdb,
	}

	slog.Info("worker ready, polling queue", "queue", InboxZeroNever)
	w.Run(ctx)
}

// Worker polls Redis and processes document jobs.
type Worker struct {
	resolver    *tenancy.Resolver
	llmRegistry *llm.Registry
	extractor   *extraction.Registry
	rdb         *redis.Client
}

// Run polls the Redis queue until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			slog.Info("worker shutting down")
			return
		default:
		}

		result, err := w.rdb.BLPop(ctx, 5*time.Second, InboxZeroNever).Result()
		if err == redis.Nil {
			continue
		}
		if err != nil {
			slog.ErrorContext(ctx, "worker: redis blpop", "error", err)
			time.Sleep(1 * time.Second)
			continue
		}

		if len(result) < 2 {
			continue
		}

		var job JobPayload
		if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
			slog.ErrorContext(ctx, "worker: unmarshal job", "error", err, "raw", result[1])
			continue
		}

		w.processJob(ctx, job)
	}
}

// processJob processes a single document job.
func (w *Worker) processJob(ctx context.Context, job JobPayload) {
	slog.InfoContext(ctx, "worker: processing job",
		"job_id", job.DocumentID,
		"tenant_id", job.TenantID,
		"document_id", job.DocumentID,
		"stage", "start",
	)

	tenant, ds, err := w.resolver.ResolveTenant(ctx, job.TenantID, job.UserID)
	if err != nil {
		slog.ErrorContext(ctx, "worker: resolve tenant", "error", err, "tenant_id", job.TenantID, "user_id", job.UserID)
		return
	}

	// Re-validate document ownership before processing. This scoped repository
	// call sets the RLS tenant context and returns ErrNotFound for IDOR attempts.
	docRepo := documents.NewRepository(ds)
	doc, err := docRepo.GetForUser(ctx, job.UserID, job.DocumentID)
	if err != nil {
		slog.WarnContext(ctx, "worker: document ownership check failed",
			"document_id", job.DocumentID,
			"user_id", job.UserID,
			"error", err,
		)
		return
	}
	if ds.Storage == nil {
		slog.ErrorContext(ctx, "worker: storage unavailable", "document_id", job.DocumentID)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		return
	}

	// Mark as processing.
	if err := docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusProcessing, nil); err != nil {
		slog.ErrorContext(ctx, "worker: mark processing", "document_id", job.DocumentID, "error", err)
		return
	}

	blob, err := ds.Storage.GetObject(ctx, doc.StorageKey)
	if err != nil {
		slog.ErrorContext(ctx, "worker: get object", "document_id", job.DocumentID, "error", err)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		return
	}
	result, err := w.extractor.Extract(ctx, blob, doc.MimeType, doc.Filename)
	if err != nil {
		slog.ErrorContext(ctx, "worker: extract text",
			"document_id", job.DocumentID,
			"error", err,
			"declared_mime", doc.MimeType,
			"detected_mime", result.DetectedMIME,
		)
		failPayload, marshalErr := json.Marshal(map[string]any{
			"error": err.Error(),
			"format": extraction.FormatMeta{
				DetectedMIMEType: result.DetectedMIME,
				DeclaredMIMEType: result.DeclaredMIME,
				MIMEMismatch:     result.MIMEMismatch,
				Extractor:        result.Extractor,
			},
		})
		if marshalErr != nil {
			failPayload = nil
		}
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, failPayload)
		return
	}
	extractedText := result.Text

	provider, err := w.llmRegistry.Resolve(ctx, job.UserID)
	if err != nil {
		slog.WarnContext(ctx, "worker: resolve llm provider", "error", err)
	} else {
		textChunks := chunk.SplitText(extractedText)
		if len(textChunks) > 0 && provider.Dimensions() > 0 {
			embedCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
			embeddings, embedErr := llm.EmbedTexts(embedCtx, provider, w.llmRegistry.EmbedModel(provider), textChunks, llm.EmbedDocument)
			cancel()
			if embedErr != nil {
				slog.WarnContext(ctx, "worker: embeddings failed", "error", embedErr, "document_id", job.DocumentID)
			} else if err := dpchunks.ReplaceDocumentChunks(ctx, ds, job.UserID, job.DocumentID, textChunks, embeddings); err != nil {
				slog.WarnContext(ctx, "worker: store embeddings failed", "error", err, "document_id", job.DocumentID)
			}
		}
	}

	payload, err := json.Marshal(map[string]any{
		"text": extractedText,
		"format": extraction.FormatMeta{
			DetectedMIMEType: result.DetectedMIME,
			DeclaredMIMEType: result.DeclaredMIME,
			MIMEMismatch:     result.MIMEMismatch,
			Extractor:        result.Extractor,
		},
	})
	if err != nil {
		slog.ErrorContext(ctx, "worker: marshal extraction payload", "document_id", job.DocumentID, "error", err)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		return
	}
	if err := docRepo.UpdateStatusForUser(ctx, job.UserID, doc.ID, documents.StatusReady, payload); err != nil {
		slog.ErrorContext(ctx, "worker: mark ready", "document_id", job.DocumentID, "error", err)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		return
	}

	slog.InfoContext(ctx, "worker: job complete",
		"document_id", job.DocumentID,
		"tenant_id", tenant.ID,
		"stage", "ready",
	)
}

func redisOptions(url string) *redis.Options {
	if url == "" {
		return &redis.Options{Addr: "redis:6379"}
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return &redis.Options{Addr: url}
	}
	return opts
}
