// cmd/migrate/control — K8s Job that applies control-plane migrations.
// Targets CONTROL_DB_DSN only. Never runs against data-plane DBs.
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
	slog.Info("migrate-control: running control-plane migrations")

	db, err := sql.Open("postgres", cfg.Secrets.ControlDBDSN)
	if err != nil {
		slog.Error("open control DB", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	driver, err := postgres.WithInstance(db, &postgres.Config{MigrationsTable: "schema_migrations_control"})
	if err != nil {
		slog.Error("postgres driver", "error", err)
		os.Exit(1)
	}

	m, err := migrate.NewWithDatabaseInstance("file:///migrations/control", "postgres", driver)
	if err != nil {
		slog.Error("migrate instance", "error", err)
		os.Exit(1)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		slog.Error("migrate up", "error", err)
		os.Exit(1)
	}

	slog.Info("migrate-control: control-plane migrations complete")
}
