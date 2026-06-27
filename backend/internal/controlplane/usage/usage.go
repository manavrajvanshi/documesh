// Package usage manages usage_counters in the control-plane DB.
// Increment and quota-check operations run here; data-plane operations are separate.
package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
)

// Counter holds the current usage totals for a user in a billing period.
type Counter struct {
	UserID       uuid.UUID
	Period       string // "2025-01" (YYYY-MM)
	UploadsCount int
	SearchCount  int
	LLMTokens    int64
}

// Repository is the usage_counters data access object (control-plane DB only).
type Repository struct {
	store *controlplane.ControlStore
}

// NewRepository creates a usage Repository.
func NewRepository(store *controlplane.ControlStore) *Repository {
	return &Repository{store: store}
}

// currentPeriod returns the billing period string for now.
func currentPeriod() string {
	return time.Now().UTC().Format("2006-01")
}

// Get returns the counter for a user in the current billing period.
// Returns a zero Counter if no row exists yet.
func (r *Repository) Get(ctx context.Context, userID uuid.UUID) (*Counter, error) {
	period := currentPeriod()
	var c Counter
	err := r.store.DB.QueryRowContext(ctx, `
		SELECT user_id, period, uploads_count, search_count, llm_tokens
		FROM usage_counters
		WHERE user_id = $1 AND period = $2
	`, userID, period).Scan(&c.UserID, &c.Period, &c.UploadsCount, &c.SearchCount, &c.LLMTokens)

	if errors.Is(err, sql.ErrNoRows) {
		return &Counter{UserID: userID, Period: period}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("usage: get counter: %w", err)
	}
	return &c, nil
}

// IncrementUploads atomically increments the upload counter for the current period.
func (r *Repository) IncrementUploads(ctx context.Context, userID uuid.UUID, delta int) error {
	period := currentPeriod()
	_, err := r.store.DB.ExecContext(ctx, `
		INSERT INTO usage_counters (user_id, period, uploads_count)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, period)
		DO UPDATE SET uploads_count = usage_counters.uploads_count + EXCLUDED.uploads_count
	`, userID, period, delta)
	if err != nil {
		return fmt.Errorf("usage: increment uploads: %w", err)
	}
	return nil
}

// IncrementSearches atomically increments the search counter.
func (r *Repository) IncrementSearches(ctx context.Context, userID uuid.UUID, delta int) error {
	period := currentPeriod()
	_, err := r.store.DB.ExecContext(ctx, `
		INSERT INTO usage_counters (user_id, period, search_count)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, period)
		DO UPDATE SET search_count = usage_counters.search_count + EXCLUDED.search_count
	`, userID, period, delta)
	if err != nil {
		return fmt.Errorf("usage: increment searches: %w", err)
	}
	return nil
}

// IncrementLLMTokens atomically increments the LLM token counter.
func (r *Repository) IncrementLLMTokens(ctx context.Context, userID uuid.UUID, tokens int64) error {
	period := currentPeriod()
	_, err := r.store.DB.ExecContext(ctx, `
		INSERT INTO usage_counters (user_id, period, llm_tokens)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, period)
		DO UPDATE SET llm_tokens = usage_counters.llm_tokens + EXCLUDED.llm_tokens
	`, userID, period, tokens)
	if err != nil {
		return fmt.Errorf("usage: increment llm_tokens: %w", err)
	}
	return nil
}
