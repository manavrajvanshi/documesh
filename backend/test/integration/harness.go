//go:build integration

package integration

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/lib/pq"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/controlplane/auth"
	"github.com/zamp/document-processor/internal/controlplane/billing"
	"github.com/zamp/document-processor/internal/controlplane/usage"
	"github.com/zamp/document-processor/internal/dataplane"
	"github.com/zamp/document-processor/internal/dataplane/documents"
	"github.com/zamp/document-processor/internal/dataplane/search"
	"github.com/zamp/document-processor/internal/platform/config"
	httputil "github.com/zamp/document-processor/internal/platform/http"
	"github.com/zamp/document-processor/internal/platform/observability"
	"github.com/zamp/document-processor/internal/platform/storage"
	"github.com/zamp/document-processor/internal/tenancy"
)

const (
	testJWTSecret    = "integration-test-jwt-secret-key"
	testEncryptKey   = "01234567890123456789012345678901"
	sharedBucketName = "documesh-shared"
)

// Env holds wired dependencies and an in-process API server for integration tests.
type Env struct {
	ControlDSN string
	SharedDSN  string
	Server     *httptest.Server
	Redis      *redis.Client
	Minio      *minio.Client
	t          testing.TB
}

// Setup spins up postgres (pgvector), redis, and minio, runs migrations, and starts the API.
func Setup(t *testing.T) *Env {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	ctx := context.Background()

	pgContainer, err := tcpostgres.Run(ctx,
		"pgvector/pgvector:pg16",
		tcpostgres.WithDatabase("postgres"),
		tcpostgres.WithUsername("documesh"),
		tcpostgres.WithPassword("documesh"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
		),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() {
		_ = pgContainer.Terminate(ctx)
	})

	pgHost, err := pgContainer.Host(ctx)
	if err != nil {
		t.Fatalf("postgres host: %v", err)
	}
	pgPort, err := pgContainer.MappedPort(ctx, "5432/tcp")
	if err != nil {
		t.Fatalf("postgres port: %v", err)
	}

	adminDSN := fmt.Sprintf("postgres://documesh:documesh@%s:%s/postgres?sslmode=disable", pgHost, pgPort.Port())
	adminDB, err := sql.Open("postgres", adminDSN)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	for _, dbName := range []string{"docmesh_control", "docmesh_shared"} {
		if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+dbName); err != nil && !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("create database %s: %v", dbName, err)
		}
	}
	_ = adminDB.Close()

	controlDSN := fmt.Sprintf("postgres://documesh:documesh@%s:%s/docmesh_control?sslmode=disable", pgHost, pgPort.Port())
	sharedDSN := fmt.Sprintf("postgres://documesh:documesh@%s:%s/docmesh_shared?sslmode=disable", pgHost, pgPort.Port())

	runMigrations(t, controlDSN, migrationsPath("control"), "schema_migrations_control")
	runMigrations(t, sharedDSN, migrationsPath("dataplane"), "schema_migrations_dataplane")

	redisContainer, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		t.Fatalf("start redis: %v", err)
	}
	t.Cleanup(func() {
		_ = redisContainer.Terminate(ctx)
	})
	redisURL, err := redisContainer.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("redis connection string: %v", err)
	}
	redisOpts, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatalf("parse redis url: %v", err)
	}
	rdb := redis.NewClient(redisOpts)
	t.Cleanup(func() { _ = rdb.Close() })

	minioHost, minioPort, minioClient := startMinIO(t, ctx)

	controlStore, err := controlplane.NewControlStore(controlDSN)
	if err != nil {
		t.Fatalf("control store: %v", err)
	}
	t.Cleanup(func() { _ = controlStore.Close() })

	storageFactory := storage.NewFactory(storage.MinIOOptions{
		Endpoint:  fmt.Sprintf("%s:%s", minioHost, minioPort),
		AccessKey: "minioadmin",
		SecretKey: "minioadmin",
		UseSSL:    false,
	})
	minioStorage, err := storage.NewMinIOClient(storage.MinIOOptions{
		Endpoint:  fmt.Sprintf("%s:%s", minioHost, minioPort),
		AccessKey: "minioadmin",
		SecretKey: "minioadmin",
		UseSSL:    false,
	}, sharedBucketName, "")
	if err != nil {
		t.Fatalf("minio client: %v", err)
	}
	if err := minioStorage.EnsureBucket(ctx, "us-east-1"); err != nil {
		t.Fatalf("ensure bucket: %v", err)
	}

	resolver, err := tenancy.NewResolver(tenancy.ResolverOptions{
		ControlStore:   controlStore,
		SharedDSN:      sharedDSN,
		SharedBucket:   sharedBucketName,
		EncryptionKey:  testEncryptKey,
		StorageFactory: storageFactory,
		MaxCachedPools: 10,
	})
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	t.Cleanup(func() { resolver.CloseAll() })

	authSvc := auth.NewService(controlStore, testJWTSecret, nil)
	billingSvc := billing.NewService(controlStore, config.BillingConfig{
		FreeTier: config.TierConfig{
			MaxUploadsPerMonth:  100,
			MaxSearchesPerMonth: 1000,
			SemanticSearch:      true,
		},
	})
	usageRepo := usage.NewRepository(controlStore)
	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)

	mux := buildTestMux(authSvc, billingSvc, usageRepo, resolver, rdb, metrics)
	chain := httputil.Chain(
		httputil.RequestID,
		httputil.Recover,
		httputil.MetricsMiddleware(metrics),
	)
	server := httptest.NewServer(chain(mux))
	t.Cleanup(server.Close)

	return &Env{
		ControlDSN: controlDSN,
		SharedDSN:  sharedDSN,
		Server:     server,
		Redis:      rdb,
		Minio:      minioClient,
		t:          t,
	}
}

func (e *Env) BaseURL() string {
	return e.Server.URL + "/api/v1"
}

func (e *Env) Register(email, password string) auth.TokenPair {
	e.t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	resp, err := http.Post(e.BaseURL()+"/auth/register", "application/json", bytes.NewReader(body))
	if err != nil {
		e.t.Fatalf("register: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		e.t.Fatalf("register status = %d", resp.StatusCode)
	}
	var pair auth.TokenPair
	if err := json.NewDecoder(resp.Body).Decode(&pair); err != nil {
		e.t.Fatalf("decode register response: %v", err)
	}
	return pair
}

func (e *Env) AuthGet(path, token string) *http.Response {
	e.t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.BaseURL()+path, nil)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("auth get: %v", err)
	}
	return resp
}

func (e *Env) UploadDocument(token, filename, content string) map[string]any {
	e.t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		e.t.Fatalf("create form file: %v", err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		e.t.Fatalf("write file: %v", err)
	}
	_ = writer.Close()

	req, err := http.NewRequest(http.MethodPost, e.BaseURL()+"/documents", &buf)
	if err != nil {
		e.t.Fatalf("new upload request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("upload: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		e.t.Fatalf("upload status = %d body = %s", resp.StatusCode, string(body))
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		e.t.Fatalf("decode upload response: %v", err)
	}
	return out
}

func startMinIO(t *testing.T, ctx context.Context) (string, string, *minio.Client) {
	t.Helper()
	req := testcontainers.ContainerRequest{
		Image:        "minio/minio:latest",
		ExposedPorts: []string{"9000/tcp"},
		Env: map[string]string{
			"MINIO_ROOT_USER":     "minioadmin",
			"MINIO_ROOT_PASSWORD": "minioadmin",
		},
		Cmd:        []string{"server", "/data"},
		WaitingFor: wait.ForHTTP("/minio/health/live").WithPort("9000/tcp"),
	}
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	t.Cleanup(func() {
		_ = container.Terminate(ctx)
	})

	host, err := container.Host(ctx)
	if err != nil {
		t.Fatalf("minio host: %v", err)
	}
	port, err := container.MappedPort(ctx, "9000/tcp")
	if err != nil {
		t.Fatalf("minio port: %v", err)
	}

	client, err := minio.New(fmt.Sprintf("%s:%s", host, port.Port()), &minio.Options{
		Creds:  credentials.NewStaticV4("minioadmin", "minioadmin", ""),
		Secure: false,
	})
	if err != nil {
		t.Fatalf("minio client: %v", err)
	}
	return host, port.Port(), client
}

func migrationsPath(kind string) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return filepath.Join("migrations", kind)
	}
	backendRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return filepath.Join(backendRoot, "migrations", kind)
}

func runMigrations(t *testing.T, dsn, dir, table string) {
	t.Helper()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("open db for migrations: %v", err)
	}
	defer db.Close()

	driver, err := postgres.WithInstance(db, &postgres.Config{MigrationsTable: table})
	if err != nil {
		t.Fatalf("migration driver: %v", err)
	}
	m, err := migrate.NewWithDatabaseInstance("file://"+dir, "postgres", driver)
	if err != nil {
		t.Fatalf("migrate instance: %v", err)
	}
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("migrate up: %v", err)
	}
}

func buildTestMux(
	authSvc *auth.Service,
	billingSvc *billing.Service,
	usageRepo *usage.Repository,
	resolver *tenancy.Resolver,
	rdb *redis.Client,
	metrics *observability.Metrics,
) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/register", authSvc.Register)
	mux.HandleFunc("POST /api/v1/auth/login", authSvc.Login)
	mux.HandleFunc("POST /api/v1/auth/refresh", authSvc.Refresh)

	authed := http.NewServeMux()
	authed.HandleFunc("GET /api/v1/users/me/plan", billingSvc.GetPlan)
	authed.HandleFunc("POST /api/v1/documents", func(w http.ResponseWriter, r *http.Request) {
		userID := httputil.UserIDFromContext(r.Context())
		counter, err := usageRepo.Get(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		if err := billingSvc.CheckUploadQuota(r.Context(), userID, counter.UploadsCount); err != nil {
			httputil.WriteInternalError(w)
			return
		}
		_, ds, err := resolver.Resolve(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		enqueue := func(ctx context.Context, doc *documents.Document) error {
			payload := map[string]any{
				"user_id":     doc.UserID,
				"document_id": doc.ID,
			}
			b, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			return rdb.RPush(ctx, "queue:jobs", string(b)).Err()
		}
		documents.NewHandlerWithQueue(ds, enqueue).Upload(w, r)
	})
	authed.HandleFunc("GET /api/v1/documents", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolver.Resolve(r.Context(), httputil.UserIDFromContext(r.Context()))
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		documents.NewHandler(ds).List(w, r)
	})
	authed.HandleFunc("GET /api/v1/documents/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, ds, err := resolver.Resolve(r.Context(), httputil.UserIDFromContext(r.Context()))
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		documents.NewHandler(ds).Get(w, r)
	})
	authed.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		userID := httputil.UserIDFromContext(r.Context())
		_, ds, err := resolver.Resolve(r.Context(), userID)
		if err != nil {
			httputil.WriteInternalError(w)
			return
		}
		search.NewHandler(ds).Query(w, r)
	})

	mux.Handle("/api/v1/", authSvc.Middleware(authed))
	return mux
}

func seedSearchableDocument(t *testing.T, sharedDSN string, userID uuid.UUID, text string) uuid.UUID {
	t.Helper()
	ds, err := dataplane.NewDataStore(sharedDSN, "shared", nil, nil)
	if err != nil {
		t.Fatalf("data store: %v", err)
	}
	defer ds.Close()
	ds.Search = search.NewSQLSearchBackend(ds)

	docID := uuid.New()
	repo := documents.NewRepository(ds)
	doc := &documents.Document{
		ID:         docID,
		UserID:     userID,
		Filename:   "notes.txt",
		MimeType:   "text/plain",
		SizeBytes:  int64(len(text)),
		StorageKey: fmt.Sprintf("shared/users/%s/documents/%s/notes.txt", userID, docID),
		Status:     documents.StatusPending,
	}
	if err := repo.Create(context.Background(), doc); err != nil {
		t.Fatalf("seed document: %v", err)
	}

	tx, err := ds.BeginUserTx(context.Background(), userID, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer tx.Rollback()
	extracted := fmt.Sprintf(`{"text":%q}`, text)
	if _, err := tx.ExecContext(context.Background(), `
		UPDATE documents
		SET status = 'ready', extracted_json = $1::jsonb
		WHERE id = $2 AND user_id = $3
	`, extracted, docID, userID); err != nil {
		t.Fatalf("update seeded document: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seeded document: %v", err)
	}
	return docID
}

func waitForRedisJob(t *testing.T, rdb *redis.Client, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for {
		n, err := rdb.LLen(ctx, "queue:jobs").Result()
		if err != nil {
			t.Fatalf("redis llen: %v", err)
		}
		if n > 0 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for redis job enqueue")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func parseUserIDFromToken(t *testing.T, token string) uuid.UUID {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		t.Fatal("malformed jwt")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode jwt payload: %v", err)
	}
	var claims struct {
		UID string `json:"uid"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	id, err := uuid.Parse(claims.UID)
	if err != nil {
		t.Fatalf("parse uid: %v", err)
	}
	return id
}
