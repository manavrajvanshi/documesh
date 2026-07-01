// Package audit records platform events to the control-plane audit_logs table.
// Log entries are append-only and never deleted.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane"
)

// Action describes what happened.
type Action string

const (
	ActionUserRegister         Action = "user.register"
	ActionAuthLoginSuccess     Action = "auth.login_success"
	ActionAuthLoginFailed      Action = "auth.login_failed"
	ActionDocumentUpload       Action = "document.upload"
	ActionDocumentDelete       Action = "document.delete"
	ActionDocumentAccess       Action = "document.access"
	ActionBillingUpgrade       Action = "billing.upgrade"
	ActionBillingQuotaExceeded Action = "billing.quota_exceeded"
	ActionAPIKeyCreate         Action = "apikey.create"
	ActionAPIKeyUpdate         Action = "apikey.update"
	ActionAPIKeyDelete         Action = "apikey.delete"
)

// Entry is a single audit log record.
type Entry struct {
	ID           uuid.UUID
	ActorID      uuid.UUID
	Action       Action
	ResourceType string
	ResourceID   string
	Metadata     map[string]any
	IP           string
	CreatedAt    time.Time
}

// Logger writes audit entries to the control-plane DB.
type Logger struct {
	store *controlplane.ControlStore
}

// NewLogger creates an audit Logger.
func NewLogger(store *controlplane.ControlStore) *Logger {
	return &Logger{store: store}
}

// Log writes an audit entry. Errors are non-fatal — logged to slog but not returned
// so a failing audit write never blocks the primary operation.
func (l *Logger) Log(ctx context.Context, actorID uuid.UUID, action Action, resourceType, resourceID string, metadata map[string]any, ip string) {
	meta, _ := json.Marshal(metadata)
	_, err := l.store.DB.ExecContext(ctx, `
		INSERT INTO audit_logs (id, actor_id, action, resource_type, resource_id, metadata, ip)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, uuid.New(), actorID, action, resourceType, resourceID, string(meta), ip)
	if err != nil {
		slog.ErrorContext(ctx, "audit: write entry", "error", fmt.Sprintf("%v", err), "action", action)
	}
}
