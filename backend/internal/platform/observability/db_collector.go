package observability

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

// DBPool describes a database pool to poll for connection stats.
type DBPool struct {
	Label string
	DB    *sql.DB
}

// StartDBConnectionCollector polls sql.DB.Stats() on the given pools and updates
// db_connections_in_use until ctx is cancelled.
func StartDBConnectionCollector(ctx context.Context, interval time.Duration, m *Metrics, pools ...DBPool) {
	if m == nil || len(pools) == 0 {
		return
	}
	if interval <= 0 {
		interval = 30 * time.Second
	}

	collect := func() {
		for _, pool := range pools {
			if pool.DB == nil || pool.Label == "" {
				continue
			}
			stats := pool.DB.Stats()
			m.DBConnectionsInUse.WithLabelValues(pool.Label).Set(float64(stats.InUse))
		}
	}

	collect()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				collect()
			}
		}
	}()
	slog.Info("db connection collector started", "interval", interval.String(), "pools", len(pools))
}
