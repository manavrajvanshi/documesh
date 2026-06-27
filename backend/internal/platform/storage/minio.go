// Package storage implements the dataplane.StorageClient interface using MinIO (S3-compatible).
package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/zamp/document-processor/internal/dataplane"
)

// MinIOClient implements dataplane.StorageClient backed by MinIO.
type MinIOClient struct {
	client        *minio.Client
	bucket        string
	allowedPrefix string
}

var _ dataplane.StorageClient = (*MinIOClient)(nil)

// MinIOOptions configures the MinIO client.
type MinIOOptions struct {
	Endpoint  string // e.g. "minio:9000"
	AccessKey string
	SecretKey string
	UseSSL    bool
}

// NewMinIOClient creates a MinIO-backed storage client scoped to bucket and prefix.
func NewMinIOClient(opts MinIOOptions, bucket, allowedPrefix string) (*MinIOClient, error) {
	c, err := minio.New(opts.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(opts.AccessKey, opts.SecretKey, ""),
		Secure: opts.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("storage: minio new client: %w", err)
	}
	return &MinIOClient{client: c, bucket: bucket, allowedPrefix: allowedPrefix}, nil
}

// PutObject stores data under key in the configured bucket.
func (m *MinIOClient) PutObject(ctx context.Context, key string, data []byte, contentType string) error {
	if err := m.requireAllowedKey(key); err != nil {
		return err
	}
	_, err := m.client.PutObject(ctx, m.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return fmt.Errorf("storage: put object %q: %w", key, err)
	}
	return nil
}

// GetObject retrieves data from key in the configured bucket.
func (m *MinIOClient) GetObject(ctx context.Context, key string) ([]byte, error) {
	if err := m.requireAllowedKey(key); err != nil {
		return nil, err
	}
	obj, err := m.client.GetObject(ctx, m.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("storage: get object %q: %w", key, err)
	}
	defer obj.Close()
	return io.ReadAll(obj)
}

// DeleteObject removes key from the configured bucket.
func (m *MinIOClient) DeleteObject(ctx context.Context, key string) error {
	if err := m.requireAllowedKey(key); err != nil {
		return err
	}
	err := m.client.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
	if err != nil {
		return fmt.Errorf("storage: delete object %q: %w", key, err)
	}
	return nil
}

// BucketName returns the bucket this client is scoped to.
func (m *MinIOClient) BucketName() string { return m.bucket }

func (m *MinIOClient) requireAllowedKey(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "..") {
		return fmt.Errorf("storage: invalid object key %q", key)
	}
	if m.allowedPrefix != "" && !strings.HasPrefix(key, m.allowedPrefix) {
		return fmt.Errorf("storage: object key %q outside allowed prefix %q", key, m.allowedPrefix)
	}
	return nil
}

// Ping checks that the MinIO server is reachable (used by /readyz).
func (m *MinIOClient) Ping(ctx context.Context) error {
	_, err := m.client.BucketExists(ctx, m.bucket)
	return err
}

// EnsureBucket creates the bucket if it does not exist.
func (m *MinIOClient) EnsureBucket(ctx context.Context, region string) error {
	exists, err := m.client.BucketExists(ctx, m.bucket)
	if err != nil {
		return fmt.Errorf("storage: bucket exists check: %w", err)
	}
	if !exists {
		if err := m.client.MakeBucket(ctx, m.bucket, minio.MakeBucketOptions{Region: region}); err != nil {
			return fmt.Errorf("storage: make bucket %q: %w", m.bucket, err)
		}
	}
	return nil
}

// ── Factory ───────────────────────────────────────────────────────────────────

// Factory implements tenancy.StorageFactory for MinIO.
type Factory struct {
	opts MinIOOptions
}

// NewFactory creates a MinIO StorageFactory.
func NewFactory(opts MinIOOptions) *Factory {
	return &Factory{opts: opts}
}

// NewClient creates a MinIOClient scoped to the given bucket and prefix.
// Implements tenancy.StorageFactory.
func (f *Factory) NewClient(bucket, allowedPrefix string) (dataplane.StorageClient, error) {
	return NewMinIOClient(f.opts, bucket, allowedPrefix)
}
