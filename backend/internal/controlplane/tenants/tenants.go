// Package tenants manages the tenant registry in the control-plane DB.
// Tenants map each user to a tier (shared|dedicated) and store the encrypted
// data-plane DSN for premium users. This is the source of truth for TenantResolver.
package tenants

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
)

// Tier represents the data-plane tier assigned to a tenant.
type Tier string

const (
	TierShared    Tier = "shared"
	TierDedicated Tier = "dedicated"
)

// Status is the lifecycle state of a tenant's data plane.
type Status string

const (
	StatusActive       Status = "active"
	StatusProvisioning Status = "provisioning"
	StatusMigrating    Status = "migrating"
	StatusFailed       Status = "failed"
)

// Tenant is the control-plane record linking a user to their data-plane routing.
type Tenant struct {
	ID             uuid.UUID
	UserID         uuid.UUID
	Tier           Tier
	Status         Status
	DBDSNEncrypted string // AES-GCM ciphertext; decrypted by TenantResolver at runtime
	StorageBucket  string
	ProvisionedAt  *time.Time
	CreatedAt      time.Time
}

// Repository performs CRUD operations against the control-plane tenants table.
type Repository struct {
	store *controlplane.ControlStore
}

// NewRepository creates a Repository backed by the control-plane DB.
func NewRepository(store *controlplane.ControlStore) *Repository {
	return &Repository{store: store}
}

// GetByUserID returns the tenant record for a given user, or ErrNotFound.
func (r *Repository) GetByUserID(ctx context.Context, userID uuid.UUID) (*Tenant, error) {
	var t Tenant
	err := r.store.DB.QueryRowContext(ctx, `
		SELECT id, user_id, tier, status, db_dsn_encrypted, storage_bucket, provisioned_at, created_at
		FROM tenants
		WHERE user_id = $1
	`, userID).Scan(
		&t.ID, &t.UserID, &t.Tier, &t.Status,
		&t.DBDSNEncrypted, &t.StorageBucket, &t.ProvisionedAt, &t.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("tenants: get by user_id: %w", err)
	}
	return &t, nil
}

// GetByID returns the tenant record by tenant ID.
func (r *Repository) GetByID(ctx context.Context, id uuid.UUID) (*Tenant, error) {
	var t Tenant
	err := r.store.DB.QueryRowContext(ctx, `
		SELECT id, user_id, tier, status, db_dsn_encrypted, storage_bucket, provisioned_at, created_at
		FROM tenants
		WHERE id = $1
	`, id).Scan(
		&t.ID, &t.UserID, &t.Tier, &t.Status,
		&t.DBDSNEncrypted, &t.StorageBucket, &t.ProvisionedAt, &t.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("tenants: get by id: %w", err)
	}
	return &t, nil
}

// Create inserts a new tenant record. Called on user registration (shared tier)
// and by the provisioner when setting up a dedicated tier.
func (r *Repository) Create(ctx context.Context, t *Tenant) error {
	_, err := r.store.DB.ExecContext(ctx, `
		INSERT INTO tenants (id, user_id, tier, status, db_dsn_encrypted, storage_bucket)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, t.ID, t.UserID, t.Tier, t.Status, t.DBDSNEncrypted, t.StorageBucket)
	if err != nil {
		return fmt.Errorf("tenants: create: %w", err)
	}
	return nil
}

// UpdateStatus transitions a tenant's status and optionally sets DSN/bucket.
func (r *Repository) UpdateStatus(ctx context.Context, id uuid.UUID, status Status, dsnEnc, bucket string) error {
	now := time.Now()
	_, err := r.store.DB.ExecContext(ctx, `
		UPDATE tenants
		SET status = $2,
		    db_dsn_encrypted = CASE WHEN $3 <> '' THEN $3 ELSE db_dsn_encrypted END,
		    storage_bucket   = CASE WHEN $4 <> '' THEN $4 ELSE storage_bucket   END,
		    provisioned_at   = CASE WHEN $2 = 'active' THEN $5 ELSE provisioned_at END
		WHERE id = $1
	`, id, status, dsnEnc, bucket, now)
	return err
}

// BeginDedicatedProvisioning transitions a user's tenant to the dedicated tier and
// records the shared-to-dedicated migration in the control plane only.
func (r *Repository) BeginDedicatedProvisioning(ctx context.Context, userID uuid.UUID) (*Tenant, error) {
	tx, err := r.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("tenants: begin provisioning tx: %w", err)
	}
	defer tx.Rollback()

	var t Tenant
	err = tx.QueryRowContext(ctx, `
		INSERT INTO tenants (id, user_id, tier, status, storage_bucket)
		VALUES ($1, $2, 'shared', 'active', '')
		ON CONFLICT (user_id) DO UPDATE SET user_id = EXCLUDED.user_id
		RETURNING id, user_id, tier, status, db_dsn_encrypted, storage_bucket, provisioned_at, created_at
	`, uuid.New(), userID).Scan(
		&t.ID, &t.UserID, &t.Tier, &t.Status,
		&t.DBDSNEncrypted, &t.StorageBucket, &t.ProvisionedAt, &t.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("tenants: ensure provisioning tenant: %w", err)
	}

	bucket := fmt.Sprintf("tenant-%s", t.ID)
	err = tx.QueryRowContext(ctx, `
		UPDATE tenants
		SET tier = 'dedicated',
		    status = CASE WHEN status = 'active' AND tier = 'dedicated' THEN status ELSE 'provisioning' END,
		    storage_bucket = $2
		WHERE id = $1
		RETURNING id, user_id, tier, status, db_dsn_encrypted, storage_bucket, provisioned_at, created_at
	`, t.ID, bucket).Scan(
		&t.ID, &t.UserID, &t.Tier, &t.Status,
		&t.DBDSNEncrypted, &t.StorageBucket, &t.ProvisionedAt, &t.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("tenants: mark provisioning: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO tenant_migrations (tenant_id, from_tier, to_tier, status, started_at)
		VALUES ($1, 'shared', 'dedicated', 'pending', NOW())
		ON CONFLICT DO NOTHING
	`, t.ID)
	if err != nil {
		return nil, fmt.Errorf("tenants: create migration: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("tenants: provisioning commit: %w", err)
	}
	return &t, nil
}

// EnsureForUser creates a shared-tier tenant record if one does not exist.
// This is called during registration so every user has a tenant record immediately.
func (r *Repository) EnsureForUser(ctx context.Context, userID uuid.UUID, sharedBucket string) (*Tenant, error) {
	t, err := r.GetByUserID(ctx, userID)
	if err == nil {
		return t, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	newTenant := &Tenant{
		ID:            uuid.New(),
		UserID:        userID,
		Tier:          TierShared,
		Status:        StatusActive,
		StorageBucket: sharedBucket,
	}
	if err := r.Create(ctx, newTenant); err != nil {
		return nil, err
	}
	return newTenant, nil
}

// ErrNotFound is returned when a tenant record does not exist.
var ErrNotFound = errors.New("tenant not found")
