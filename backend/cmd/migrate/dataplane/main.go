// cmd/migrate/dataplane — K8s Job that applies data-plane migrations.
// Targets SHARED_DB_DSN by default; dedicated DBs are migrated by the provisioner.
// Never runs against the control-plane DB.
package main

import (
	"database/sql"
	"log/slog"
	"os"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	_ "github.com/lib/pq"

	"github.com/zamp/document-processor/internal/platform/config"
	"github.com/zamp/document-processor/internal/platform/observability"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load", "error", err)
		os.Exit(1)
	}
	observability.InitLogger(cfg.Observability)

	// Allow targeting a specific DSN via env (provisioner passes dedicated DSN).
	dsn := os.Getenv("MIGRATE_DB_DSN")
	if dsn == "" {
		dsn = cfg.Secrets.SharedDBDSN
	}

	slog.Info("migrate-dataplane: running data-plane migrations", "target", "data-plane")

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		slog.Error("open data-plane DB", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	driver, err := postgres.WithInstance(db, &postgres.Config{MigrationsTable: "schema_migrations_dataplane"})
	if err != nil {
		slog.Error("postgres driver", "error", err)
		os.Exit(1)
	}

	m, err := migrate.NewWithDatabaseInstance("file:///migrations/dataplane", "postgres", driver)
	if err != nil {
		slog.Error("migrate instance", "error", err)
		os.Exit(1)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		slog.Error("migrate up", "error", err)
		os.Exit(1)
	}

	slog.Info("migrate-dataplane: data-plane migrations complete")
}
