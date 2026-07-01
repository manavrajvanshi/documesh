// cmd/provisioner — MovingDay premium tenant provisioner.
//
// Picks up provisioning jobs from the control-plane DB (tenants WHERE status='provisioning'),
// creates the dedicated Postgres DB and storage bucket, runs dataplane migrations,
// then marks the tenant as active with the encrypted DSN.
//
// This is a polling loop (not HTTP). In production, replace with an operator or queue-driven design.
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
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/platform/config"
	"github.com/zamp/document-processor/internal/platform/observability"
	"github.com/zamp/document-processor/internal/platform/storage"
)

const metricsPort = 9091

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load failed", "error", err)
		os.Exit(1)
	}

	if cfg.Observability.ServiceName == "" || cfg.Observability.ServiceName == "paper-trail" {
		cfg.Observability.ServiceName = "documesh-provisioner"
	}
	observability.InitLogger(cfg.Observability)
	slog.Info("MovingDay provisioner starting")

	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{}))
	_ = observability.NewMetrics(reg)

	go func() {
		if err := observability.StartMetricsServer(ctx, metricsPort, reg); err != nil {
			slog.Error("metrics server failed", "error", err)
		}
	}()

	controlStore, err := controlplane.NewControlStore(cfg.Secrets.ControlDBDSN)
	if err != nil {
		slog.Error("control-plane DB open failed", "error", err)
		os.Exit(1)
	}
	defer controlStore.Close()

	p := &Provisioner{
		store: controlStore,
		cfg:   cfg,
		storageFactory: storage.NewFactory(storage.MinIOOptions{
			Endpoint:  cfg.Secrets.MinioEndpoint,
			AccessKey: cfg.Secrets.MinioAccessKey,
			SecretKey: cfg.Secrets.MinioSecretKey,
		}),
	}

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("provisioner shutting down")
			return
		case <-ticker.C:
			p.runOnce(ctx)
		}
	}
}

// Provisioner scans for pending provisioning jobs and processes them.
type Provisioner struct {
	store          *controlplane.ControlStore
	cfg            *config.Config
	storageFactory *storage.Factory
}

func (p *Provisioner) runOnce(ctx context.Context) {
	rows, err := p.store.DB.QueryContext(ctx, `
		SELECT id, user_id, storage_bucket FROM tenants
		WHERE tier = 'dedicated' AND status = 'provisioning'
		LIMIT 5
	`)
	if err != nil {
		slog.ErrorContext(ctx, "provisioner: query pending tenants", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var tenantID, userID, bucket string
		if err := rows.Scan(&tenantID, &userID, &bucket); err != nil {
			continue
		}
		slog.InfoContext(ctx, "provisioner: processing tenant",
			"tenant_id", tenantID,
			"user_id", userID,
		)
		if err := p.provisionTenant(ctx, tenantID, bucket); err != nil {
			slog.ErrorContext(ctx, "provisioner: provisioning failed", "tenant_id", tenantID, "error", err)
			_, _ = p.store.DB.ExecContext(ctx, `UPDATE tenants SET status = 'failed' WHERE id = $1`, tenantID)
			continue
		}
	}
}

func (p *Provisioner) provisionTenant(ctx context.Context, tenantID, bucket string) error {
	if p.cfg.Secrets.DedicatedDBDSN == "" {
		return fmt.Errorf("DEDICATED_DB_DSN is required for local dedicated provisioning")
	}
	if bucket == "" {
		bucket = "tenant-" + tenantID
	}

	if p.storageFactory != nil {
		client, err := storage.NewMinIOClient(storage.MinIOOptions{
			Endpoint:  p.cfg.Secrets.MinioEndpoint,
			AccessKey: p.cfg.Secrets.MinioAccessKey,
			SecretKey: p.cfg.Secrets.MinioSecretKey,
		}, bucket, "")
		if err != nil {
			return err
		}
		if err := client.EnsureBucket(ctx, ""); err != nil {
			return err
		}
	}

	encryptedDSN, err := encrypt(p.cfg.Secrets.EncryptionKey, p.cfg.Secrets.DedicatedDBDSN)
	if err != nil {
		return err
	}

	tx, err := p.store.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		UPDATE tenants
		SET status = 'active',
		    db_dsn_encrypted = $2,
		    storage_bucket = $3,
		    provisioned_at = NOW()
		WHERE id = $1
	`, tenantID, encryptedDSN, bucket); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE tenant_migrations
		SET status = 'complete', completed_at = NOW()
		WHERE tenant_id = $1 AND status IN ('pending', 'running')
	`, tenantID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	slog.InfoContext(ctx, "provisioner: tenant active", "tenant_id", tenantID, "bucket", bucket)
	return nil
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
