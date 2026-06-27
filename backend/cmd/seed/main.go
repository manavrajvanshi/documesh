// cmd/seed — seeds the demo user and sample document for local development.
//
// Demo user: alan@turing / engima (premium, dedicated dataplane)
// Sample doc: Invoice_Or_Is_It_Pizza.pdf (metadata only, no real blob)
package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/dataplane"
	"github.com/zamp/document-processor/internal/dataplane/documents"
	"github.com/zamp/document-processor/internal/platform/config"
	"github.com/zamp/document-processor/internal/platform/observability"
	"github.com/zamp/document-processor/internal/platform/storage"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load", "error", err)
		os.Exit(1)
	}
	observability.InitLogger(cfg.Observability)
	slog.Info("seed: starting demo data seeding")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if cfg.Secrets.DedicatedDBDSN == "" {
		slog.Error("seed: DEDICATED_DB_DSN is required for premium demo user")
		os.Exit(1)
	}

	// ── Control plane: create demo user ───────────────────────────────────────
	controlStore, err := controlplane.NewControlStore(cfg.Secrets.ControlDBDSN)
	if err != nil {
		slog.Error("control DB open", "error", err)
		os.Exit(1)
	}
	defer controlStore.Close()

	hash, _ := bcrypt.GenerateFromPassword([]byte("engima"), 12)

	var userID uuid.UUID
	err = controlStore.DB.QueryRowContext(ctx, `
		INSERT INTO users (email, password_hash, plan)
		VALUES ('alan@turing', $1, 'premium')
		ON CONFLICT (email) DO UPDATE
		  SET password_hash = EXCLUDED.password_hash,
		      plan = 'premium'
		RETURNING id
	`, string(hash)).Scan(&userID)
	if err != nil {
		slog.Error("seed: insert user", "error", err)
		os.Exit(1)
	}
	slog.Info("seed: demo user ready", "email", "alan@turing", "user_id", userID, "plan", "premium")

	// Upsert dedicated tenant (mirrors billing upgrade path).
	var tenantID uuid.UUID
	var tenantBucket string
	tenantBucket = "tenant-" + strings.ReplaceAll(userID.String(), "-", "")
	err = controlStore.DB.QueryRowContext(ctx, `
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
		RETURNING id, storage_bucket
	`, userID, tenantBucket).Scan(&tenantID, &tenantBucket)
	if err != nil {
		slog.Error("seed: upsert tenant", "error", err)
		os.Exit(1)
	}

	_, err = controlStore.DB.ExecContext(ctx, `
		INSERT INTO tenant_migrations (tenant_id, from_tier, to_tier, status, started_at)
		VALUES ($1, 'shared', 'dedicated', 'pending', NOW())
		ON CONFLICT DO NOTHING
	`, tenantID)
	if err != nil {
		slog.Error("seed: record tenant migration", "error", err)
		os.Exit(1)
	}

	// Inline provision so Alan is active immediately (mirrors MovingDay provisioner).
	dedicatedClient, err := storage.NewMinIOClient(storage.MinIOOptions{
		Endpoint:  cfg.Secrets.MinioEndpoint,
		AccessKey: cfg.Secrets.MinioAccessKey,
		SecretKey: cfg.Secrets.MinioSecretKey,
	}, tenantBucket, "")
	if err != nil {
		slog.Error("seed: dedicated storage client", "error", err)
		os.Exit(1)
	}
	if err := dedicatedClient.EnsureBucket(ctx, ""); err != nil {
		slog.Error("seed: ensure dedicated bucket", "bucket", tenantBucket, "error", err)
		os.Exit(1)
	}

	encryptedDSN, err := encrypt(cfg.Secrets.EncryptionKey, cfg.Secrets.DedicatedDBDSN)
	if err != nil {
		slog.Error("seed: encrypt DSN", "error", err)
		os.Exit(1)
	}

	tx, err := controlStore.DB.BeginTx(ctx, nil)
	if err != nil {
		slog.Error("seed: begin provision tx", "error", err)
		os.Exit(1)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		UPDATE tenants
		SET status = 'active',
		    db_dsn_encrypted = $2,
		    storage_bucket = $3,
		    provisioned_at = NOW()
		WHERE id = $1
	`, tenantID, encryptedDSN, tenantBucket); err != nil {
		slog.Error("seed: activate tenant", "error", err)
		os.Exit(1)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE tenant_migrations
		SET status = 'complete', completed_at = NOW()
		WHERE tenant_id = $1 AND status IN ('pending', 'running')
	`, tenantID); err != nil {
		slog.Error("seed: complete tenant migration", "error", err)
		os.Exit(1)
	}

	if err := tx.Commit(); err != nil {
		slog.Error("seed: commit provision", "error", err)
		os.Exit(1)
	}
	slog.Info("seed: tenant ready", "tenant_id", tenantID, "tier", "dedicated", "bucket", tenantBucket)

	// Ensure shared bucket exists for subsequently registered free users.
	sharedClient, err := storage.NewMinIOClient(storage.MinIOOptions{
		Endpoint:  cfg.Secrets.MinioEndpoint,
		AccessKey: cfg.Secrets.MinioAccessKey,
		SecretKey: cfg.Secrets.MinioSecretKey,
	}, cfg.Tenancy.SharedBucket, "")
	if err != nil {
		slog.Error("seed: shared storage client", "error", err)
		os.Exit(1)
	}
	if err := sharedClient.EnsureBucket(ctx, ""); err != nil {
		slog.Error("seed: ensure shared bucket", "bucket", cfg.Tenancy.SharedBucket, "error", err)
		os.Exit(1)
	}
	slog.Info("seed: shared bucket ready", "bucket", cfg.Tenancy.SharedBucket)

	// ── Data plane: insert sample document on dedicated DB ────────────────────
	dataStore, err := dataplane.NewDataStore(cfg.Secrets.DedicatedDBDSN, "dedicated-seed", nil, nil)
	if err != nil {
		slog.Error("dedicated DB open", "error", err)
		os.Exit(1)
	}
	defer dataStore.Close()

	docID := uuid.New()
	docRepo := documents.NewRepository(dataStore)
	err = docRepo.Create(ctx, &documents.Document{
		ID:         docID,
		UserID:     userID,
		Filename:   "Invoice_Or_Is_It_Pizza.pdf",
		MimeType:   "application/pdf",
		SizeBytes:  42000,
		StorageKey: "users/" + userID.String() + "/documents/" + docID.String() + "/Invoice_Or_Is_It_Pizza.pdf",
		Status:     documents.StatusReady,
	})
	if err != nil {
		slog.Error("seed: insert document", "error", err)
		os.Exit(1)
	}
	slog.Info("seed: sample document ready", "document_id", docID)
	slog.Info("seed: done", "email", "alan@turing", "plan", "premium", "tier", "dedicated")
}

func encrypt(keyStr, plaintext string) (string, error) {
	key, err := decodeKey(keyStr)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := append(nonce, gcm.Seal(nil, nonce, []byte(plaintext), nil)...)
	return base64.StdEncoding.EncodeToString(out), nil
}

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
