// Package stats computes per-user document and search aggregates from the data-plane DB.
// Billing/usage summaries (upload count, plan) come from the control plane and are merged
// in the API handler layer — never in this package.
package stats

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/dataplane"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

// UserStats is the data-plane portion of GET /users/me/stats.
type UserStats struct {
	UploadCount  int             `json:"upload_count"`
	LargestDocs  []DocSummary    `json:"largest_docs"`
	MostSearched []SearchSummary `json:"most_searched"`
}

// DocSummary is a compact document summary for the stats response.
type DocSummary struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
}

// SearchSummary summarises a frequently-used search query.
type SearchSummary struct {
	Query string `json:"query"`
	Count int    `json:"count"`
}

// Repository queries stats aggregates from the data-plane DB.
type Repository struct {
	store *dataplane.DataStore
}

// NewRepository creates a stats Repository.
func NewRepository(store *dataplane.DataStore) *Repository {
	return &Repository{store: store}
}

// GetForUser returns aggregate stats for a user.
func (r *Repository) GetForUser(ctx context.Context, userID uuid.UUID) (*UserStats, error) {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	stats := &UserStats{}

	// Upload count.
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM documents WHERE user_id = $1
	`, userID).Scan(&stats.UploadCount)
	if err != nil {
		return nil, fmt.Errorf("stats: upload count: %w", err)
	}

	// Largest docs (top 5).
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, filename, size_bytes
		FROM documents
		WHERE user_id = $1
		ORDER BY size_bytes DESC
		LIMIT 5
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("stats: largest docs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d DocSummary
		if err := rows.Scan(&d.ID, &d.Filename, &d.SizeBytes); err != nil {
			return nil, err
		}
		stats.LargestDocs = append(stats.LargestDocs, d)
	}

	// Most searched queries (top 10).
	rows2, err := tx.QueryContext(ctx, `
		SELECT query, COUNT(*) AS cnt
		FROM search_events
		WHERE user_id = $1
		GROUP BY query
		ORDER BY cnt DESC
		LIMIT 10
	`, userID)
	if err != nil {
		return nil, fmt.Errorf("stats: most searched: %w", err)
	}
	defer rows2.Close()
	for rows2.Next() {
		var s SearchSummary
		if err := rows2.Scan(&s.Query, &s.Count); err != nil {
			return nil, err
		}
		stats.MostSearched = append(stats.MostSearched, s)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("stats: commit: %w", err)
	}
	return stats, nil
}

// Handler exposes the stats endpoint.
type Handler struct {
	repo *Repository
}

// NewHandler creates a stats HTTP handler.
func NewHandler(store *dataplane.DataStore) *Handler {
	return &Handler{repo: NewRepository(store)}
}

// GetStats handles GET /api/v1/users/me/stats.
// The handler is responsible for merging data-plane stats (here) with
// control-plane usage counters (billing service) — done in api/main.go wiring.
func (h *Handler) GetStats(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	s, err := h.repo.GetForUser(r.Context(), userID)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, s)
}
