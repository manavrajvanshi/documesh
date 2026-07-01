// Package tenancy provides TenantResolver — the SOLE bridge between the control
// plane and the data plane.
//
// Architectural contract:
//   - Handlers call controlplane packages directly for auth/billing/usage (control DB).
//   - Handlers call Resolver.Resolve() to get a *dataplane.DataStore for document/search ops.
//   - No other code may open a data-plane DB connection or construct a DataStore directly.
//   - Cross-plane SQL JOINs are forbidden; user_id is the join key in application code only.
//
// The resolver caches DataStore instances by tenant ID (keyed on DSN) to avoid
// opening a new pool per request. The cache is bounded by MaxCachedConnectionPools.
package tenancy

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/controlplane/tenants"
	"github.com/zamp/document-processor/internal/dataplane"
	"github.com/zamp/document-processor/internal/dataplane/search"
	"github.com/zamp/document-processor/internal/platform/observability"
)

// StorageFactory creates a StorageClient scoped to a bucket.
type StorageFactory interface {
	NewClient(bucket, allowedPrefix string) (dataplane.StorageClient, error)
}

// Resolver resolves a user's tier and returns the appropriate DataStore.
// It is constructed once at startup and safe for concurrent use.
type Resolver struct {
	controlStore   *controlplane.ControlStore
	tenantRepo     *tenants.Repository
	sharedDSN      string
	sharedBucket   string
	encryptionKey  []byte
	storageFactory StorageFactory
	maxPools       int
	metrics        *observability.Metrics

	mu    sync.Mutex
	pools map[uuid.UUID]*dataplane.DataStore // keyed by tenant ID
}

// ResolverOptions configures the TenantResolver.
type ResolverOptions struct {
	ControlStore   *controlplane.ControlStore
	SharedDSN      string
	SharedBucket   string
	EncryptionKey  string // base64 or raw 32-byte key
	StorageFactory StorageFactory
	MaxCachedPools int
	Metrics        *observability.Metrics
}

// NewResolver creates the TenantResolver (Bouncer).
func NewResolver(opts ResolverOptions) (*Resolver, error) {
	key, err := decodeKey(opts.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("tenancy: resolver: %w", err)
	}

	r := &Resolver{
		controlStore:   opts.ControlStore,
		tenantRepo:     tenants.NewRepository(opts.ControlStore),
		sharedDSN:      opts.SharedDSN,
		sharedBucket:   opts.SharedBucket,
		encryptionKey:  key,
		storageFactory: opts.StorageFactory,
		maxPools:       opts.MaxCachedPools,
		metrics:        opts.Metrics,
		pools:          make(map[uuid.UUID]*dataplane.DataStore),
	}
	if r.maxPools <= 0 {
		r.maxPools = 50
	}
	return r, nil
}

// Resolve returns the tenant record and its DataStore for the given user.
// This is the ONLY entry point for handlers to obtain a data-plane handle.
//
// Codename: Bouncer — "Bouncer sent user to VIP room" (dedicated tier, debug log).
func (r *Resolver) Resolve(ctx context.Context, userID uuid.UUID) (*tenants.Tenant, *dataplane.DataStore, error) {
	start := time.Now()

	tenant, err := r.tenantRepo.GetByUserID(ctx, userID)
	if errors.Is(err, tenants.ErrNotFound) {
		// Auto-provision a shared-tier tenant on first resolve (race-safe via DB upsert).
		slog.InfoContext(ctx, "tenancy: auto-provisioning shared tenant", "user_id", userID)
		tenant, err = r.tenantRepo.EnsureForUser(ctx, userID, r.sharedBucket)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("tenancy: resolve tenant: %w", err)
	}

	ds, err := r.getOrCreatePool(ctx, tenant)
	if err != nil {
		return nil, nil, fmt.Errorf("tenancy: get pool: %w", err)
	}

	tier := string(tenant.Tier)
	elapsed := time.Since(start).Seconds()
	if r.metrics != nil {
		r.metrics.TenantResolverDuration.WithLabelValues(tier).Observe(elapsed)
	}
	slog.DebugContext(ctx, "tenancy: resolved",
		"user_id", userID,
		"tenant_id", tenant.ID,
		"tier", tier,
		"elapsed_ms", time.Since(start).Milliseconds(),
	)

	if tenant.Tier == tenants.TierDedicated {
		slog.DebugContext(ctx, "Bouncer sent user to VIP room",
			"tenant_id", tenant.ID,
		)
	}

	return tenant, ds, nil
}

// ResolveTenant returns a data plane for an explicit tenant and verifies the job/request
// user owns that tenant. Workers use this to reject forged queue payloads.
func (r *Resolver) ResolveTenant(ctx context.Context, tenantID, userID uuid.UUID) (*tenants.Tenant, *dataplane.DataStore, error) {
	tenant, err := r.tenantRepo.GetByID(ctx, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("tenancy: resolve tenant by id: %w", err)
	}
	if tenant.UserID != userID {
		return nil, nil, fmt.Errorf("tenancy: tenant %s is not owned by user %s", tenantID, userID)
	}

	ds, err := r.getOrCreatePool(ctx, tenant)
	if err != nil {
		return nil, nil, fmt.Errorf("tenancy: get pool: %w", err)
	}
	return tenant, ds, nil
}

// getOrCreatePool returns a cached DataStore or creates a new one.
func (r *Resolver) getOrCreatePool(ctx context.Context, tenant *tenants.Tenant) (*dataplane.DataStore, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if ds, ok := r.pools[tenant.ID]; ok {
		return ds, nil
	}

	if len(r.pools) >= r.maxPools {
		// Pool cap reached — evict a random entry to avoid unbounded growth.
		for id := range r.pools {
			_ = r.pools[id].Close()
			delete(r.pools, id)
			break
		}
	}

	dsn, poolLabel, bucket, err := r.resolveDSN(tenant)
	if err != nil {
		return nil, err
	}
	objectPrefix := storagePrefixForTenant(tenant)

	var storage dataplane.StorageClient
	if r.storageFactory != nil {
		storage, err = r.storageFactory.NewClient(bucket, objectPrefix)
		if err != nil {
			return nil, fmt.Errorf("tenancy: storage client: %w", err)
		}
	}

	ds, err := dataplane.NewDataStore(dsn, poolLabel, storage, nil)
	if err != nil {
		return nil, err
	}
	ds.ObjectPrefix = objectPrefix

	// Wire the SQL search backend now that the DataStore is open.
	ds.Search = search.NewSQLSearchBackend(ds)

	r.pools[tenant.ID] = ds
	slog.InfoContext(ctx, "tenancy: opened new data-plane pool",
		"tenant_id", tenant.ID,
		"pool_label", poolLabel,
		"total_pools", len(r.pools),
	)
	return ds, nil
}

// resolveDSN returns the connection string for a tenant's data plane.
// Shared tenants always use the shared DSN; dedicated tenants decrypt from control DB.
func (r *Resolver) resolveDSN(tenant *tenants.Tenant) (dsn, poolLabel, bucket string, err error) {
	switch tenant.Tier {
	case tenants.TierShared:
		return r.sharedDSN, "shared", r.sharedBucket, nil

	case tenants.TierDedicated:
		if tenant.DBDSNEncrypted == "" {
			return "", "", "", fmt.Errorf("tenancy: dedicated tenant %s has no DSN", tenant.ID)
		}
		plain, decErr := r.decrypt(tenant.DBDSNEncrypted)
		if decErr != nil {
			return "", "", "", fmt.Errorf("tenancy: decrypt DSN: %w", decErr)
		}
		return plain, "dedicated-" + tenant.ID.String()[:8], tenant.StorageBucket, nil

	default:
		return "", "", "", fmt.Errorf("tenancy: unknown tier %q", tenant.Tier)
	}
}

func storagePrefixForTenant(tenant *tenants.Tenant) string {
	if tenant == nil || tenant.UserID == uuid.Nil {
		return ""
	}
	if tenant.Tier == tenants.TierShared {
		return fmt.Sprintf("shared/users/%s/", tenant.UserID)
	}
	return fmt.Sprintf("users/%s/", tenant.UserID)
}

// CloseAll releases all cached connection pools. Called on graceful shutdown.
func (r *Resolver) CloseAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, ds := range r.pools {
		if err := ds.Close(); err != nil {
			slog.Warn("tenancy: close pool", "tenant_id", id, "error", err)
		}
		delete(r.pools, id)
	}
}

// SharedDataStore returns the shared-tier DataStore for use in health checks.
func (r *Resolver) SharedDataStore(ctx context.Context) (*dataplane.DataStore, error) {
	// Synthesise a fake shared tenant to get/create the shared pool.
	fakeID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	r.mu.Lock()
	ds, ok := r.pools[fakeID]
	r.mu.Unlock()
	if ok {
		return ds, nil
	}

	// Open directly without caching under a fake tenant ID.
	var storage dataplane.StorageClient
	if r.storageFactory != nil {
		var err error
		storage, err = r.storageFactory.NewClient(r.sharedBucket, "")
		if err != nil {
			return nil, err
		}
	}
	ds, err := dataplane.NewDataStore(r.sharedDSN, "shared", storage, nil)
	if err != nil {
		return nil, err
	}
	ds.Search = search.NewSQLSearchBackend(ds)

	r.mu.Lock()
	r.pools[fakeID] = ds
	r.mu.Unlock()
	return ds, nil
}

// DBPools returns all open data-plane pools for metrics collection.
func (r *Resolver) DBPools() []observability.DBPool {
	r.mu.Lock()
	defer r.mu.Unlock()
	pools := make([]observability.DBPool, 0, len(r.pools))
	for _, ds := range r.pools {
		if ds != nil && ds.DB != nil && ds.PoolLabel != "" {
			pools = append(pools, observability.DBPool{Label: ds.PoolLabel, DB: ds.DB})
		}
	}
	return pools
}

// ControlDB returns the control-plane pool for metrics collection.
func (r *Resolver) ControlDB() *sql.DB {
	if r.controlStore == nil {
		return nil
	}
	return r.controlStore.DB
}

// ── Encryption helpers ────────────────────────────────────────────────────────

func decodeKey(keyStr string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(keyStr)
	if err == nil && len(key) == 32 {
		return key, nil
	}
	if len(keyStr) == 32 {
		return []byte(keyStr), nil
	}
	return nil, fmt.Errorf("encryption key must be 32 bytes (base64 or raw)")
}

func (r *Resolver) decrypt(ciphertext string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}
	block, err := aes.NewCipher(r.encryptionKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce, enc := data[:gcm.NonceSize()], data[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, enc, nil)
	if err != nil {
		return "", fmt.Errorf("aes-gcm open: %w", err)
	}
	return string(plain), nil
}
