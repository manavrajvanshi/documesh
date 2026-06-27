// cmd/api — PaperTrail API server.
//
// Startup banner: "PaperTrail starting up… We put the PDF in de-PDF"
//
// Wiring order:
//  1. Load config (YAML + env)
//  2. Init logger + tracer
//  3. Open control-plane DB (ControlStore)
//  4. Build TenantResolver (sole bridge to data plane)
//  5. Build service layer (auth, billing, apikeys, usage, audit)
//  6. Build LLM registry
//  7. Wire HTTP handlers onto stdlib ServeMux
//  8. Start HTTP server
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/controlplane/apikeys"
	"github.com/zamp/document-processor/internal/controlplane/audit"
	"github.com/zamp/document-processor/internal/controlplane/auth"
	"github.com/zamp/document-processor/internal/controlplane/billing"
	"github.com/zamp/document-processor/internal/controlplane/tenants"
	"github.com/zamp/document-processor/internal/controlplane/usage"
	appcopy "github.com/zamp/document-processor/internal/copy"
	"github.com/zamp/document-processor/internal/dataplane"
	"github.com/zamp/document-processor/internal/dataplane/documents"
	"github.com/zamp/document-processor/internal/dataplane/redaction"
	"github.com/zamp/document-processor/internal/dataplane/search"
	"github.com/zamp/document-processor/internal/dataplane/stats"
	"github.com/zamp/document-processor/internal/llm"
	"github.com/zamp/document-processor/internal/llm/anthropic"
	"github.com/zamp/document-processor/internal/llm/custom"
	"github.com/zamp/document-processor/internal/llm/noop"
	"github.com/zamp/document-processor/internal/llm/ollama"
	"github.com/zamp/document-processor/internal/llm/openai"
	"github.com/zamp/document-processor/internal/platform/config"
	httputil "github.com/zamp/document-processor/internal/platform/http"
	"github.com/zamp/document-processor/internal/platform/observability"
	"github.com/zamp/document-processor/internal/platform/storage"
	"github.com/zamp/document-processor/internal/tenancy"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// ── 1. Config ─────────────────────────────────────────────────────────────
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load failed", "error", err)
		os.Exit(1)
	}

	// ── 2. Observability ──────────────────────────────────────────────────────
	observability.InitLogger(cfg.Observability)

	slog.Info("PaperTrail starting up…", "motto", "We put the PDF in de-PDF",
		"service", cfg.Observability.ServiceName)

	shutdownTracer, err := observability.InitTracer(ctx, cfg.Observability)
	if err != nil {
		slog.Warn("tracing init failed — continuing without traces", "error", err)
	}
	defer shutdownTracer(context.Background())

	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	metrics := observability.NewMetrics(reg)

	// ── 3. Control-plane DB ───────────────────────────────────────────────────
	controlStore, err := controlplane.NewControlStore(cfg.Secrets.ControlDBDSN)
	if err != nil {
		slog.Error("control-plane DB open failed", "error", err)
		os.Exit(1)
	}
	defer controlStore.Close()

	// ── 4. TenantResolver (sole bridge to data plane) ─────────────────────────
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

	// ── 5. Service layer ──────────────────────────────────────────────────────
	authSvc := auth.NewService(controlStore, cfg.Secrets.JWTSecret)
	billingSvc := billing.NewService(controlStore, cfg.Billing)
	usageRepo := usage.NewRepository(controlStore)
	auditLogger := audit.NewLogger(controlStore)
	keyRepo, err := apikeys.NewRepository(controlStore, cfg.Secrets.EncryptionKey)
	if err != nil {
		slog.Error("apikeys repository init failed", "error", err)
		os.Exit(1)
	}

	// ── 6. LLM registry ───────────────────────────────────────────────────────
	llmRegistry := llm.NewRegistry(cfg.LLM, keyRepo)
	llmRegistry.RegisterFactory("noop", &noop.Factory{})
	llmRegistry.RegisterFactory("ollama", &ollama.Factory{})
	llmRegistry.RegisterFactory("openai", &openai.Factory{})
	llmRegistry.RegisterFactory("anthropic", &anthropic.Factory{})
	llmRegistry.RegisterFactory("custom", &custom.Factory{})

	// Redis queue for async document processing.
	rdb := redis.NewClient(redisOptions(cfg.Secrets.RedisURL))

	// Suppress unused variable warning for audit until richer audit hooks are wired.
	_ = auditLogger

	// ── 7. HTTP routing ───────────────────────────────────────────────────────

	// Per-request data-plane handler factory.
	// Each request resolves the user's DataStore via TenantResolver then builds handlers.
	apiMux := buildAPIMux(cfg, authSvc, billingSvc, usageRepo, keyRepo, resolver, llmRegistry, rdb, metrics)

	server := httputil.NewServer(apiMux, httputil.ServerOptions{
		Port:              cfg.Server.Port,
		ReadTimeout:       cfg.Server.ReadTimeout,
		WriteTimeout:      cfg.Server.WriteTimeout,
		IdleTimeout:       cfg.Server.IdleTimeout,
		Metrics:           metrics,
		Registry:          reg,
		ReadinessChecker:  apiReadinessChecker{controlStore: controlStore},
		EasterEggsEnabled: cfg.Features.EasterEggsEnabled,
	})

	// ── 8. Start ──────────────────────────────────────────────────────────────
	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server exited", "error", err)
		}
	}()

	<-ctx.Done()
	slog.Info("shutdown signal received — draining…")
}

// buildAPIMux constructs the /api/v1/* mux with auth middleware applied.
// Data-plane handlers are created lazily per-request via TenantResolver.
func buildAPIMux(
	cfg *config.Config,
	authSvc *auth.Service,
	billingSvc *billing.Service,
	usageRepo *usage.Repository,
	keyRepo *apikeys.Repository,
	resolver *tenancy.Resolver,
	llmRegistry *llm.Registry,
	rdb *redis.Client,
	metrics *observability.Metrics,
) http.Handler {
	mux := http.NewServeMux()
	messages := appcopy.For(cfg.Features.EasterEggsEnabled)

	// ── Auth endpoints (no JWT required) ────────────────────────────────────
	mux.HandleFunc("POST /api/v1/auth/register", authSvc.Register)
	mux.HandleFunc("POST /api/v1/auth/login", authSvc.Login)
	mux.HandleFunc("POST /api/v1/auth/refresh", authSvc.Refresh)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/start", authSvc.OAuthStart)
	mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/callback", authSvc.OAuthCallback)
	mux.HandleFunc("GET /api/v1/openapi.json", serveOpenAPI)

	// Easter egg: GET /api/v1/yeet (when enabled)
	if cfg.Features.EasterEggsEnabled {
		mux.HandleFunc("GET /api/v1/yeet", easterEggYeet)
	}

	// ── Authenticated sub-mux ─────────────────────────────────────────────
	authed := http.NewServeMux()

	// Control-plane endpoints.
	authed.HandleFunc("GET /api/v1/users/me/plan", billingSvc.GetPlan)
	authed.HandleFunc("POST /api/v1/billing/upgrade", billingSvc.Upgrade)

	// Per-user LLM settings (control-plane DB — apikeys).
	authed.HandleFunc("GET /api/v1/users/me/llm-settings", keyRepo.GetSettings)
	authed.HandleFunc("PUT /api/v1/users/me/llm-settings", keyRepo.PutSettings)

	// Data-plane endpoints — resolved per request via TenantResolver.
	authed.HandleFunc("POST /api/v1/documents", func(w http.ResponseWriter, r *http.Request) {
		userID := httputil.UserIDFromContext(r.Context())
		counter, err := usageRepo.Get(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		if err := billingSvc.CheckUploadQuota(r.Context(), userID, counter.UploadsCount); errors.Is(err, billing.ErrQuotaExceeded) {
			httputil.WritePremiumRequired(w, messages.Premium402)
			return
		} else if err != nil {
			httputil.WriteInternalError(w)
			return
		}

		tenant, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		enqueue := func(ctx context.Context, doc *documents.Document) error {
			payload := map[string]any{
				"tenant_id":   tenant.ID,
				"user_id":     doc.UserID,
				"document_id": doc.ID,
				"trace_id":    httputil.RequestIDFromContext(ctx),
			}
			b, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			if rdb != nil {
				if err := rdb.RPush(ctx, "queue:jobs", string(b)).Err(); err != nil {
					return err
				}
			}
			if err := usageRepo.IncrementUploads(ctx, doc.UserID, 1); err != nil {
				return err
			}
			if metrics != nil {
				metrics.DocsUploadedTotal.WithLabelValues(string(tenant.Tier)).Inc()
			}
			return nil
		}
		documents.NewHandlerWithQueueOptions(ds, enqueue, documents.HandlerOptions{
			EasterEggsEnabled: cfg.Features.EasterEggsEnabled,
		}).Upload(w, r)
	})

	authed.HandleFunc("GET /api/v1/documents", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		documents.NewHandler(ds).List(w, r)
	})

	authed.HandleFunc("GET /api/v1/documents/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		documents.NewHandler(ds).Get(w, r)
	})

	authed.HandleFunc("DELETE /api/v1/documents/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		documents.NewHandler(ds).Delete(w, r)
	})

	authed.HandleFunc("GET /api/v1/documents/{id}/redaction", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		redaction.NewHandler(ds).Get(w, r)
	})

	authed.HandleFunc("PUT /api/v1/documents/{id}/redaction", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		redaction.NewHandler(ds).Put(w, r)
	})

	authed.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		userID := httputil.UserIDFromContext(r.Context())
		counter, err := usageRepo.Get(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		if err := billingSvc.CheckSearchQuota(r.Context(), userID, counter.SearchCount); errors.Is(err, billing.ErrQuotaExceeded) {
			httputil.WritePremiumRequired(w, messages.Premium402)
			return
		} else if err != nil {
			httputil.WriteInternalError(w)
			return
		}

		q := r.URL.Query().Get("q")

		semanticAllowed, err := billingSvc.SemanticSearchAllowed(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}

		if cfg.Features.EasterEggsEnabled && q == "chaos" {
			_ = usageRepo.IncrementSearches(r.Context(), userID, 1)
			if metrics != nil {
				metrics.SearchRequestsTotal.Inc()
			}
			chaosResult := dataplane.SearchResult{
				DocumentID: "easter-egg-chaos",
				Filename:   "README.md (emotionally)",
				Snippet:    "The search index found vibes, not rows.",
				Rank:       0.99,
			}
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"keyword_results":  []dataplane.SearchResult{chaosResult},
				"semantic_results": []dataplane.SearchResult{chaosResult},
				"query":            q,
			})
			return
		}

		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		minRank := float32(0)
		if raw := r.URL.Query().Get("min_rank"); raw != "" {
			parsed, err := strconv.ParseFloat(raw, 32)
			if err != nil || parsed < 0 || parsed > 1 {
				httputil.WriteBadRequest(w, "min_rank must be a number between 0 and 1")
				return
			}
			minRank = float32(parsed)
		}

		var semanticEmbedding []float32
		if semanticAllowed {
			provider, err := llmRegistry.Resolve(r.Context(), userID)
			if err != nil {
				slog.ErrorContext(r.Context(), "search: resolve llm provider", "error", err)
				httputil.WriteInternalError(w)
				return
			}
			embedCtx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			embeddings, err := llm.EmbedTexts(embedCtx, provider, llmRegistry.EmbedModel(provider), []string{q}, llm.EmbedQuery)
			cancel()
			if err != nil || len(embeddings) == 0 || len(embeddings[0]) == 0 {
				slog.ErrorContext(r.Context(), "search: embed query", "error", err, "provider", provider.Name())
			} else {
				semanticEmbedding = embeddings[0]
			}
		}
		_ = usageRepo.IncrementSearches(r.Context(), userID, 1)
		if metrics != nil {
			metrics.SearchRequestsTotal.Inc()
		}
		search.NewHandlerWithSemanticEmbedding(ds, semanticEmbedding, minRank).Query(w, r)
	})

	authed.HandleFunc("GET /api/v1/users/me/stats", func(w http.ResponseWriter, r *http.Request) {
		userID := httputil.UserIDFromContext(r.Context())
		_, ds, err := resolveDataPlane(r, resolver, metrics)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		dataStats, err := stats.NewRepository(ds).GetForUser(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		counter, err := usageRepo.Get(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"documents": dataStats,
			"usage": map[string]any{
				"period":        counter.Period,
				"uploads_count": counter.UploadsCount,
				"search_count":  counter.SearchCount,
				"llm_tokens":    counter.LLMTokens,
			},
		})
	})

	authed.HandleFunc("GET /api/v1/users/me/tenant", func(w http.ResponseWriter, r *http.Request) {
		userID := httputil.UserIDFromContext(r.Context())
		tenant, _, err := resolver.Resolve(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"tenant_id": tenant.ID,
			"tier":      tenant.Tier,
			"status":    tenant.Status,
			"bucket":    tenant.StorageBucket,
		})
	})

	// Wrap authed mux with JWT middleware.
	mux.Handle("/api/v1/", authSvc.Middleware(authed))

	return mux
}

type apiReadinessChecker struct {
	controlStore *controlplane.ControlStore
}

func (c apiReadinessChecker) CheckReadiness() map[string]error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	return map[string]error{
		"control_db": c.controlStore.Ping(ctx),
	}
}

// resolveDataPlane extracts the user ID from context and calls TenantResolver.
func resolveDataPlane(r *http.Request, resolver *tenancy.Resolver, metrics *observability.Metrics) (
	*tenants.Tenant, *dataplane.DataStore, error,
) {
	userID := httputil.UserIDFromContext(r.Context())
	tenant, ds, err := resolver.Resolve(r.Context(), userID)
	if err != nil {
		slog.ErrorContext(r.Context(), "resolver: resolve failed", "user_id", userID, "error", err)
		return nil, nil, err
	}
	if metrics != nil {
		metrics.TenantResolverDuration.WithLabelValues(string(tenant.Tier)).Observe(0)
	}
	return tenant, ds, nil
}

// easterEggYeet handles GET /api/v1/yeet when easter eggs are enabled.
func easterEggYeet(w http.ResponseWriter, _ *http.Request) {
	line := "PDFs: the last format that makes everyone sad."
	if len(appcopy.Oneliners) > 0 {
		line = appcopy.Oneliners[time.Now().Nanosecond()%len(appcopy.Oneliners)]
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{
		"message": line,
	})
}

func serveOpenAPI(w http.ResponseWriter, _ *http.Request) {
	for _, path := range []string{"/api/openapi.yaml", "api/openapi.yaml", "backend/api/openapi.yaml"} {
		b, err := os.ReadFile(path)
		if err == nil {
			w.Header().Set("Content-Type", "application/yaml")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
			return
		}
	}
	httputil.WriteNotFound(w)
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
