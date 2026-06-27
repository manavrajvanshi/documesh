// Package controlplane — store.go provides the ControlStore, which wraps the
// control-plane Postgres connection pool.
//
// Rule: This package and all sub-packages (auth, billing, tenants, usage, audit,
// apikeys) ONLY use ControlStore.DB. They must never receive or hold a reference
// to any data-plane *sql.DB. Compile-time enforcement is achieved by the type
// system: callers pass *ControlStore, not *sql.DB.
package controlplane

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	// Postgres driver — blank import registers the "postgres" driver.
	_ "github.com/lib/pq"
)

// ControlStore wraps the control-plane Postgres connection pool.
// It is the only DB handle that controlplane sub-packages are allowed to use.
type ControlStore struct {
	DB *sql.DB
}

// NewControlStore opens a connection pool to the control-plane Postgres.
// dsn must be the value of CONTROL_DB_DSN (e.g. from K8s Secret).
func NewControlStore(dsn string) (*ControlStore, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("controlplane: open db: %w", err)
	}

	// Pool tuning — control plane is low-throughput (auth, billing, tenant lookups).
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)

	return &ControlStore{DB: db}, nil
}

// Close releases the connection pool.
func (cs *ControlStore) Close() error {
	return cs.DB.Close()
}

// Ping checks that the control-plane DB is reachable (used by /readyz).
func (cs *ControlStore) Ping(ctx context.Context) error {
	return cs.DB.PingContext(ctx)
}
