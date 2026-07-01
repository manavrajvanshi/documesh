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
	"errors"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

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
	// deadLetterQueue holds jobs that failed permanently or exhausted retries.
	deadLetterQueue = "queue:jobs:dlq"
	maxJobRetries   = 3
	metricsPort     = 9090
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

	if cfg.Observability.ServiceName == "" || cfg.Observability.ServiceName == "paper-trail" {
		cfg.Observability.ServiceName = "documesh-worker"
	}
	observability.InitLogger(cfg.Observability)
	slog.Info("UnstructureYourHeart worker starting", "queue", InboxZeroNever)

	shutdownTracer, _ := observability.InitTracer(ctx, cfg.Observability)
	defer shutdownTracer(context.Background())

	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	metrics := observability.NewMetrics(reg)
	llm.SetMetrics(metrics)

	go func() {
		if err := observability.StartMetricsServer(ctx, metricsPort, reg); err != nil {
			slog.Error("metrics server failed", "error", err)
		}
	}()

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
		Metrics:        metrics,
	})
	if err != nil {
		slog.Error("tenant resolver init failed", "error", err)
		os.Exit(1)
	}
	defer resolver.CloseAll()

	observability.StartDBConnectionCollector(ctx, 30*time.Second, metrics,
		observability.DBPool{Label: "control", DB: controlStore.DB},
	)
	go collectResolverDBPools(ctx, metrics, resolver)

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
		metrics:     metrics,
	}

	go w.pollQueueDepth(ctx)

	slog.Info("worker ready, polling queue", "queue", InboxZeroNever)
	w.Run(ctx)
}

func collectResolverDBPools(ctx context.Context, metrics *observability.Metrics, resolver *tenancy.Resolver) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, pool := range resolver.DBPools() {
				metrics.DBConnectionsInUse.WithLabelValues(pool.Label).Set(float64(pool.DB.Stats().InUse))
			}
		}
	}
}

// Worker polls Redis and processes document jobs.
type Worker struct {
	resolver    *tenancy.Resolver
	llmRegistry *llm.Registry
	extractor   *extraction.Registry
	rdb         *redis.Client
	metrics     *observability.Metrics
}

func (w *Worker) pollQueueDepth(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if w.rdb == nil || w.metrics == nil {
				continue
			}
			depth, err := w.rdb.LLen(ctx, InboxZeroNever).Result()
			if err != nil {
				slog.WarnContext(ctx, "worker: queue depth poll failed", "error", err)
				continue
			}
			w.metrics.QueueDepth.WithLabelValues(InboxZeroNever).Set(float64(depth))
		}
	}
}

func (w *Worker) recordJob(queue, status, tier string) {
	if w.metrics == nil {
		return
	}
	w.metrics.QueueJobsProcessed.WithLabelValues(queue, status).Inc()
	if tier != "" {
		w.metrics.DocsProcessedTotal.WithLabelValues(tier, status).Inc()
	}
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
			w.recordJob(InboxZeroNever, "error", "")
			continue
		}

		w.processJobWithRetry(ctx, job, result[1])
	}
}

func (w *Worker) processJobWithRetry(parentCtx context.Context, job JobPayload, rawPayload string) {
	var lastErr error
	var lastStage string
	var tier string

	for attempt := 1; attempt <= maxJobRetries; attempt++ {
		tier, lastStage, lastErr = w.processJob(parentCtx, job)
		if lastErr == nil {
			return
		}

		class := errorClass(lastErr)
		if class == "transient" && attempt < maxJobRetries {
			backoff := time.Duration(attempt) * time.Second
			slog.WarnContext(parentCtx, "worker: transient failure, retrying",
				"document_id", job.DocumentID,
				"tenant_id", job.TenantID,
				"stage", lastStage,
				"error_class", class,
				"attempt", attempt,
				"backoff", backoff.String(),
				"error", lastErr,
			)
			time.Sleep(backoff)
			continue
		}
		break
	}

	class := errorClass(lastErr)
	slog.ErrorContext(parentCtx, "worker: job failed",
		"document_id", job.DocumentID,
		"tenant_id", job.TenantID,
		"stage", lastStage,
		"error_class", class,
		"error", lastErr,
	)
	w.moveToDLQ(parentCtx, rawPayload, job, lastErr, lastStage)
	w.recordJob(InboxZeroNever, "dlq", tier)
}

func (w *Worker) moveToDLQ(ctx context.Context, raw string, job JobPayload, err error, stage string) {
	entry := map[string]any{
		"job":         raw,
		"document_id": job.DocumentID.String(),
		"tenant_id":   job.TenantID.String(),
		"user_id":     job.UserID.String(),
		"stage":       stage,
		"error":       err.Error(),
		"failed_at":   time.Now().UTC().Format(time.RFC3339),
	}
	b, marshalErr := json.Marshal(entry)
	if marshalErr != nil {
		slog.ErrorContext(ctx, "worker: marshal dlq entry", "error", marshalErr)
		return
	}
	if err := w.rdb.RPush(ctx, deadLetterQueue, string(b)).Err(); err != nil {
		slog.ErrorContext(ctx, "worker: dlq push failed", "error", err, "document_id", job.DocumentID)
	}
}

func errorClass(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, documents.ErrNotFound) {
		return "permanent"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "transient"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary()) {
		return "transient"
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "429") || strings.Contains(msg, "503") || strings.Contains(msg, "connection refused") {
		return "transient"
	}
	return "permanent"
}

// processJob processes a single document job. Returns tier, failing stage, and error.
func (w *Worker) processJob(parentCtx context.Context, job JobPayload) (tier string, stage string, err error) {
	ctx := observability.ContextWithRemoteTraceID(parentCtx, job.TraceID)
	tracer := observability.Tracer("worker")
	ctx, rootSpan := tracer.Start(ctx, "process_job")
	rootSpan.SetAttributes(
		attribute.String("document_id", job.DocumentID.String()),
		attribute.String("tenant_id", job.TenantID.String()),
		attribute.String("user_id", job.UserID.String()),
	)
	defer rootSpan.End()

	logger := observability.LoggerFromContext(ctx)
	logger.Info("worker: processing job",
		"document_id", job.DocumentID,
		"tenant_id", job.TenantID,
		"stage", "start",
	)

	var tierVal string
	var jobStatus string
	defer func() {
		if jobStatus != "" {
			w.recordJob(InboxZeroNever, jobStatus, tierVal)
		}
	}()

	tenant, ds, err := w.resolver.ResolveTenant(ctx, job.TenantID, job.UserID)
	if err != nil {
		logger.Error("worker: resolve tenant", "error", err)
		rootSpan.RecordError(err)
		rootSpan.SetStatus(codes.Error, err.Error())
		jobStatus = "error"
		return "", "resolve", err
	}
	tierVal = string(tenant.Tier)

	docRepo := documents.NewRepository(ds)
	doc, err := docRepo.GetForUser(ctx, job.UserID, job.DocumentID)
	if err != nil {
		logger.Warn("worker: document ownership check failed", "error", err)
		jobStatus = "error"
		return tierVal, "ownership", err
	}
	if ds.Storage == nil {
		logger.Error("worker: storage unavailable")
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		jobStatus = "failed"
		return tierVal, "storage", errors.New("storage unavailable")
	}

	if err := docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusProcessing, nil); err != nil {
		logger.Error("worker: mark processing", "error", err)
		jobStatus = "error"
		return tierVal, "mark_processing", err
	}

	blob, err := ds.Storage.GetObject(ctx, doc.StorageKey)
	if err != nil {
		logger.Error("worker: get object", "error", err)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		jobStatus = "failed"
		return tierVal, "fetch_object", err
	}

	extractCtx, extractSpan := tracer.Start(ctx, "extract")
	result, err := w.extractor.Extract(extractCtx, blob, doc.MimeType, doc.Filename)
	extractSpan.End()
	if err != nil {
		logger.Error("worker: extract text",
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
		jobStatus = "failed"
		return tierVal, "extract", err
	}
	extractedText := result.Text

	_, chunkSpan := tracer.Start(ctx, "chunk")
	textChunks := chunk.SplitText(extractedText)
	chunkSpan.SetAttributes(attribute.Int("chunk_count", len(textChunks)))
	chunkSpan.End()

	provider, err := w.llmRegistry.Resolve(ctx, job.UserID)
	if err != nil {
		logger.Warn("worker: resolve llm provider", "error", err)
	} else if len(textChunks) > 0 && provider.Dimensions() > 0 {
		embedCtx, embedSpan := tracer.Start(ctx, "embed")
		embeddings, embedErr := llm.EmbedTexts(embedCtx, provider, w.llmRegistry.EmbedModel(provider), textChunks, llm.EmbedDocument)
		embedSpan.End()
		if embedErr != nil {
			logger.Warn("worker: embeddings failed", "error", embedErr)
		} else {
			persistCtx, persistSpan := tracer.Start(ctx, "persist")
			if err := dpchunks.ReplaceDocumentChunks(persistCtx, ds, job.UserID, job.DocumentID, textChunks, embeddings); err != nil {
				logger.Warn("worker: store embeddings failed", "error", err)
				persistSpan.RecordError(err)
				persistSpan.SetStatus(codes.Error, err.Error())
			}
			persistSpan.End()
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
		logger.Error("worker: marshal extraction payload", "error", err)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		jobStatus = "failed"
		return tierVal, "marshal", err
	}
	if err := docRepo.UpdateStatusForUser(ctx, job.UserID, doc.ID, documents.StatusReady, payload); err != nil {
		logger.Error("worker: mark ready", "error", err)
		_ = docRepo.UpdateStatusForUser(ctx, job.UserID, job.DocumentID, documents.StatusFailed, nil)
		jobStatus = "failed"
		return tierVal, "mark_ready", err
	}

	logger.Info("worker: job complete", "stage", "ready")
	jobStatus = "success"
	return tierVal, "", nil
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
