// Package billing manages plan information and upgrade flows in the control-plane DB.
package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/platform/config"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

// Service handles billing operations against the control-plane DB.
type Service struct {
	store *controlplane.ControlStore
	cfg   config.BillingConfig
}

// NewService creates a billing Service.
func NewService(store *controlplane.ControlStore, cfg config.BillingConfig) *Service {
	return &Service{store: store, cfg: cfg}
}

// PlanResponse is the JSON response for GET /users/me/plan.
type PlanResponse struct {
	Plan             string `json:"plan"`
	UploadsThisMonth int    `json:"uploads_this_month"`
	MaxUploads       int    `json:"max_uploads_per_month"`
	SearchThisMonth  int    `json:"searches_this_month"`
	MaxSearches      int    `json:"max_searches_per_month"`
}

// GetPlan handles GET /api/v1/users/me/plan.
func (s *Service) GetPlan(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	plan, err := s.getUserPlan(r.Context(), userID)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	var maxUploads, maxSearches int
	if plan == "premium" {
		maxUploads = s.cfg.PremiumTier.MaxUploadsPerMonth
		maxSearches = s.cfg.PremiumTier.MaxSearchesPerMonth
	} else {
		maxUploads = s.cfg.FreeTier.MaxUploadsPerMonth
		maxSearches = s.cfg.FreeTier.MaxSearchesPerMonth
	}
	uploads, searches, err := s.currentUsage(r.Context(), userID)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, PlanResponse{
		Plan:             plan,
		UploadsThisMonth: uploads,
		MaxUploads:       maxUploads,
		SearchThisMonth:  searches,
		MaxSearches:      maxSearches,
	})
}

// Upgrade handles POST /api/v1/billing/upgrade.
func (s *Service) Upgrade(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	if err := s.requestDedicatedTenant(r.Context(), userID); err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusAccepted, map[string]string{
		"status":  "provisioning",
		"message": "Upgrade request received. Your dedicated environment is being provisioned.",
	})
}

// CheckUploadQuota returns an error if the user has exceeded their upload limit.
// Called before a document upload — uses control-plane DB only.
func (s *Service) CheckUploadQuota(ctx context.Context, userID uuid.UUID, currentUploads int) error {
	plan, err := s.getUserPlan(ctx, userID)
	if err != nil {
		return fmt.Errorf("billing: check quota: %w", err)
	}

	limit := s.cfg.FreeTier.MaxUploadsPerMonth
	if plan == "premium" {
		limit = s.cfg.PremiumTier.MaxUploadsPerMonth
	}

	if currentUploads >= limit {
		return ErrQuotaExceeded
	}
	return nil
}

// CheckSearchQuota returns an error if the user has exceeded their search limit.
func (s *Service) CheckSearchQuota(ctx context.Context, userID uuid.UUID, currentSearches int) error {
	plan, err := s.getUserPlan(ctx, userID)
	if err != nil {
		return fmt.Errorf("billing: check search quota: %w", err)
	}

	limit := s.cfg.FreeTier.MaxSearchesPerMonth
	if plan == "premium" {
		limit = s.cfg.PremiumTier.MaxSearchesPerMonth
	}

	if currentSearches >= limit {
		return ErrQuotaExceeded
	}
	return nil
}

// SemanticSearchAllowed reports whether the user's plan includes semantic vector search.
func (s *Service) SemanticSearchAllowed(ctx context.Context, userID uuid.UUID) (bool, error) {
	plan, err := s.getUserPlan(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("billing: semantic search allowed: %w", err)
	}
	if plan == "premium" {
		return s.cfg.PremiumTier.SemanticSearch, nil
	}
	return s.cfg.FreeTier.SemanticSearch, nil
}

func (s *Service) getUserPlan(ctx context.Context, userID uuid.UUID) (string, error) {
	var plan string
	err := s.store.DB.QueryRowContext(ctx, `SELECT plan FROM users WHERE id = $1`, userID).Scan(&plan)
	if err != nil {
		return "", fmt.Errorf("billing: get plan: %w", err)
	}
	return plan, nil
}

func (s *Service) currentUsage(ctx context.Context, userID uuid.UUID) (uploads int, searches int, err error) {
	period := time.Now().UTC().Format("2006-01")
	err = s.store.DB.QueryRowContext(ctx, `
		SELECT uploads_count, search_count
		FROM usage_counters
		WHERE user_id = $1 AND period = $2
	`, userID, period).Scan(&uploads, &searches)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("billing: current usage: %w", err)
	}
	return uploads, searches, nil
}

func (s *Service) requestDedicatedTenant(ctx context.Context, userID uuid.UUID) error {
	tx, err := s.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("billing: begin upgrade: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `UPDATE users SET plan = 'premium' WHERE id = $1`, userID); err != nil {
		return fmt.Errorf("billing: mark premium: %w", err)
	}

	var tenantID uuid.UUID
	bucket := "tenant-" + strings.ReplaceAll(userID.String(), "-", "")
	err = tx.QueryRowContext(ctx, `
		INSERT INTO tenants (user_id, tier, status, storage_bucket)
		VALUES ($1, 'dedicated', 'provisioning', $2)
		ON CONFLICT (user_id) DO UPDATE
		SET tier = 'dedicated',
		    status = CASE
		        WHEN tenants.status = 'active' AND tenants.db_dsn_encrypted <> '' THEN 'active'
		        ELSE 'provisioning'
		    END,
		    storage_bucket = CASE
		        WHEN tenants.storage_bucket <> '' THEN tenants.storage_bucket
		        ELSE $2
		    END
		RETURNING id
	`, userID, bucket).Scan(&tenantID)
	if err != nil {
		return fmt.Errorf("billing: upsert tenant: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO tenant_migrations (tenant_id, from_tier, to_tier, status, started_at)
		VALUES ($1, 'shared', 'dedicated', 'pending', NOW())
		ON CONFLICT DO NOTHING
	`, tenantID)
	if err != nil {
		return fmt.Errorf("billing: record tenant migration: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("billing: commit upgrade: %w", err)
	}
	return nil
}

// ErrQuotaExceeded is returned when a user has hit their tier limit.
var ErrQuotaExceeded = errors.New("quota exceeded")
