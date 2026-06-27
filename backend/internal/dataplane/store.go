// Package dataplane — store.go provides DataStore, which wraps a data-plane
// Postgres connection pool plus storage and search handles.
//
// Rule: This package and all sub-packages (documents, search, redaction,
// stats) ONLY use DataStore.DB, DataStore.Storage, and DataStore.Search.
// They must never receive or hold a reference to the control-plane *ControlStore.
// The TenantResolver (tenancy package) is the ONLY code that creates a DataStore.
package dataplane

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

// StorageClient is the interface for object storage (MinIO/S3).
// Each DataStore carries a client scoped to one tenant's bucket.
type StorageClient interface {
	// PutObject stores bytes under the given key.
	PutObject(ctx context.Context, key string, data []byte, contentType string) error
	// GetObject retrieves bytes by key.
	GetObject(ctx context.Context, key string) ([]byte, error)
	// DeleteObject removes an object by key.
	DeleteObject(ctx context.Context, key string) error
	// BucketName returns the bucket this client is scoped to.
	BucketName() string
}

// SearchBackend abstracts full-text and vector search operations.
// Implementations are tenant-aware (operate on data in DataStore.DB).
type SearchBackend interface {
	// Keyword runs a PostgreSQL FTS query scoped to the given userID.
	Keyword(ctx context.Context, userID fmt.Stringer, query string, limit int) ([]SearchResult, error)
	// Semantic runs a pgvector cosine similarity search scoped to userID.
	// minRank filters out hits below the cosine-similarity threshold (0 = no filter).
	Semantic(ctx context.Context, userID fmt.Stringer, query string, embedding []float32, limit int, minRank float32) ([]SearchResult, error)
}

// SearchResult is a single ranked search hit.
type SearchResult struct {
	DocumentID string   `json:"document_id"`
	Filename   string   `json:"filename"`
	Snippet    string   `json:"snippet"`
	Rank       float32 `json:"rank"`
}

// DataStore holds a data-plane DB pool plus its associated storage and search.
// It is created by TenantResolver.Resolve and must not be constructed elsewhere.
type DataStore struct {
	DB      *sql.DB
	Storage StorageClient
	Search  SearchBackend
	// ObjectPrefix is the only object-store prefix repositories may write under.
	ObjectPrefix string
	// pool label for Prometheus db_connections_in_use metric.
	PoolLabel string
}

// NewDataStore opens a connection pool to a data-plane Postgres.
// dsn is the tenant's data plane DSN (shared or dedicated).
// storage and search may be nil if not yet provisioned (provisioning state).
func NewDataStore(dsn, poolLabel string, storage StorageClient, search SearchBackend) (*DataStore, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("dataplane: open db (%s): %w", poolLabel, err)
	}

	// Pool tuning — dedicated pools may have tighter limits to cap total connections.
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)

	return &DataStore{
		DB:        db,
		Storage:   storage,
		Search:    search,
		PoolLabel: poolLabel,
	}, nil
}

// SetRLSUserID sets the PostgreSQL session variable used by data-plane RLS
// policies. Repositories call this before every user-scoped query.
func (ds *DataStore) SetRLSUserID(ctx context.Context, userID fmt.Stringer) error {
	if ds == nil || ds.DB == nil {
		return fmt.Errorf("dataplane: nil store")
	}
	if userID == nil {
		return fmt.Errorf("dataplane: nil user id")
	}
	if _, err := ds.DB.ExecContext(ctx, `SELECT set_config('app.current_user_id', $1, false)`, userID.String()); err != nil {
		return fmt.Errorf("rls: set current user: %w", err)
	}
	return nil
}

// BeginUserTx starts a transaction and sets the transaction-local RLS user on the
// same connection that will run subsequent queries.
func (ds *DataStore) BeginUserTx(ctx context.Context, userID fmt.Stringer, opts *sql.TxOptions) (*sql.Tx, error) {
	if ds == nil || ds.DB == nil {
		return nil, fmt.Errorf("dataplane: nil store")
	}
	if userID == nil {
		return nil, fmt.Errorf("dataplane: nil user id")
	}
	tx, err := ds.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("dataplane: begin user tx: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.current_user_id', $1, true)`, userID.String()); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("rls: set current user: %w", err)
	}
	return tx, nil
}

// Close releases the connection pool.
func (ds *DataStore) Close() error {
	return ds.DB.Close()
}

// Ping checks that the data-plane DB is reachable (used by /readyz).
func (ds *DataStore) Ping(ctx context.Context) error {
	return ds.DB.PingContext(ctx)
}
