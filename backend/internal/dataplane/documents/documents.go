// Package documents handles document metadata CRUD on the data-plane DB.
// All queries are scoped by user_id — no unscoped helpers exist.
package documents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/controlplane/audit"
	"github.com/zamp/document-processor/internal/dataplane"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

// Status tracks the processing lifecycle of a document.
type Status string

const (
	StatusPending    Status = "pending"
	StatusProcessing Status = "processing"
	StatusReady      Status = "ready"
	StatusFailed     Status = "failed"
)

// Document is the data-plane metadata record for an uploaded file.
type Document struct {
	ID            uuid.UUID       `json:"id"`
	UserID        uuid.UUID       `json:"user_id"`
	Filename      string          `json:"filename"`
	MimeType      string          `json:"mime_type"`
	SizeBytes     int64           `json:"size_bytes"`
	StorageKey    string          `json:"storage_key"`
	Status        Status          `json:"status"`
	ExtractedJSON json.RawMessage `json:"extracted_json,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

// Repository performs document CRUD on the data-plane DB.
// It receives a *dataplane.DataStore (never a raw *sql.DB) so the data/control
// plane boundary is enforced at the type level.
type Repository struct {
	store *dataplane.DataStore
}

// NewRepository creates a document Repository.
func NewRepository(store *dataplane.DataStore) *Repository {
	return &Repository{store: store}
}

// Create inserts a new document row.
func (r *Repository) Create(ctx context.Context, doc *Document) error {
	tx, err := r.store.BeginUserTx(ctx, doc.UserID, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO documents (id, user_id, filename, mime_type, size_bytes, storage_key, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, doc.ID, doc.UserID, doc.Filename, doc.MimeType, doc.SizeBytes, doc.StorageKey, doc.Status)
	if err != nil {
		return fmt.Errorf("documents: create: %w", err)
	}
	return tx.Commit()
}

// GetForUser returns a document owned by userID. Returns ErrNotFound if absent
// OR if the doc belongs to a different user (404 prevents IDOR).
func (r *Repository) GetForUser(ctx context.Context, userID, docID uuid.UUID) (*Document, error) {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var d Document
	err = tx.QueryRowContext(ctx, `
		SELECT id, user_id, filename, mime_type, size_bytes, storage_key, status,
		       COALESCE(extracted_json, 'null'::jsonb), created_at
		FROM documents
		WHERE id = $1 AND user_id = $2
	`, docID, userID).Scan(
		&d.ID, &d.UserID, &d.Filename, &d.MimeType, &d.SizeBytes,
		&d.StorageKey, &d.Status, &d.ExtractedJSON, &d.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("documents: get: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("documents: get commit: %w", err)
	}
	return &d, nil
}

// ListForUser returns a page of documents owned by userID.
func (r *Repository) ListForUser(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*Document, error) {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT id, user_id, filename, mime_type, size_bytes, storage_key, status, created_at
		FROM documents
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("documents: list: %w", err)
	}
	defer rows.Close()

	var docs []*Document
	for rows.Next() {
		var d Document
		if err := rows.Scan(&d.ID, &d.UserID, &d.Filename, &d.MimeType,
			&d.SizeBytes, &d.StorageKey, &d.Status, &d.CreatedAt); err != nil {
			return nil, fmt.Errorf("documents: scan: %w", err)
		}
		docs = append(docs, &d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("documents: list commit: %w", err)
	}
	return docs, nil
}

// DeleteForUser deletes a document only if it belongs to userID.
func (r *Repository) DeleteForUser(ctx context.Context, userID, docID uuid.UUID) error {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		DELETE FROM documents WHERE id = $1 AND user_id = $2
	`, docID, userID)
	if err != nil {
		return fmt.Errorf("documents: delete: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UpdateStatusForUser updates status only for a document owned by userID.
func (r *Repository) UpdateStatusForUser(ctx context.Context, userID, docID uuid.UUID, status Status, extractedJSON json.RawMessage) error {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var payload any
	if len(extractedJSON) > 0 {
		payload = string(extractedJSON)
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE documents
		SET status = $3, extracted_json = COALESCE($4::jsonb, extracted_json)
		WHERE id = $1 AND user_id = $2
	`, docID, userID, status, payload)
	if err != nil {
		return fmt.Errorf("documents: update status: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ── HTTP handlers ─────────────────────────────────────────────────────────────

// Handler exposes document CRUD as HTTP handlers.
// It requires a DataStore resolver func so the correct tenant DB is used per request.
type Handler struct {
	repo              *Repository
	store             *dataplane.DataStore
	enqueue           EnqueueFunc
	easterEggsEnabled bool
	audit             *audit.Logger
}

// EnqueueFunc enqueues a worker job after document metadata has been persisted.
// It is injected from cmd/api so dataplane packages do not import Redis.
type EnqueueFunc func(ctx context.Context, doc *Document) error

// HandlerOptions toggles optional, non-functional handler behavior.
type HandlerOptions struct {
	EasterEggsEnabled bool
	Audit             *audit.Logger
}

// NewHandler creates a document HTTP handler.
func NewHandler(store *dataplane.DataStore) *Handler {
	return &Handler{repo: NewRepository(store), store: store}
}

// WithAudit returns a copy of the handler with audit logging enabled.
func (h *Handler) WithAudit(a *audit.Logger) *Handler {
	h.audit = a
	return h
}

// NewHandlerWithQueue creates a document handler that enqueues processing jobs.
func NewHandlerWithQueue(store *dataplane.DataStore, enqueue EnqueueFunc) *Handler {
	return &Handler{repo: NewRepository(store), store: store, enqueue: enqueue}
}

// NewHandlerWithQueueOptions creates a handler with explicit optional behavior.
func NewHandlerWithQueueOptions(store *dataplane.DataStore, enqueue EnqueueFunc, opts HandlerOptions) *Handler {
	return &Handler{
		repo:              NewRepository(store),
		store:             store,
		enqueue:           enqueue,
		easterEggsEnabled: opts.EasterEggsEnabled,
		audit:             opts.Audit,
	}
}

// Upload handles POST /api/v1/documents.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}
	if h.store.Storage == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "STORAGE_UNAVAILABLE", "document storage is not available")
		return
	}

	if err := r.ParseMultipartForm(64 << 20); err != nil {
		httputil.WriteBadRequest(w, "expected multipart form with file field")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		httputil.WriteBadRequest(w, "file field is required")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}
	if len(data) == 0 {
		httputil.WriteBadRequest(w, "file is empty")
		return
	}

	docID := uuid.New()
	filename := sanitizeFilename(header.Filename)
	if h.easterEggsEnabled && strings.EqualFold(filename, "definitely-not-a-virus.pdf") {
		w.Header().Set("X-Vibe-Check", "suspicious-but-allowed")
	}
	mimeType := normalizeDeclaredMIME(header.Header.Get("Content-Type"))
	if mimeType == "" {
		mimeType = normalizeDeclaredMIME(mime.TypeByExtension(filepath.Ext(filename)))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	storageKey := h.buildStorageKey(userID, docID, filename)
	if err := h.store.Storage.PutObject(r.Context(), storageKey, data, mimeType); err != nil {
		slog.ErrorContext(r.Context(), "documents: put object", "error", err, "storage_key", storageKey)
		httputil.WriteInternalError(w)
		return
	}

	doc := &Document{
		ID:         docID,
		UserID:     userID,
		Filename:   filename,
		MimeType:   mimeType,
		SizeBytes:  int64(len(data)),
		StorageKey: storageKey,
		Status:     StatusPending,
	}
	if err := h.repo.Create(r.Context(), doc); err != nil {
		httputil.WriteInternalError(w)
		return
	}

	if h.enqueue != nil {
		if err := h.enqueue(r.Context(), doc); err != nil {
			slog.ErrorContext(r.Context(), "documents: enqueue processing job", "error", err, "document_id", doc.ID)
			httputil.WriteInternalError(w)
			return
		}
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), userID, audit.ActionDocumentUpload, "document", doc.ID.String(),
			httputil.RequestMeta(r, map[string]any{
				"filename":   doc.Filename,
				"size_bytes": doc.SizeBytes,
			}), r.RemoteAddr)
	}

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"document_id": doc.ID,
		"status":      doc.Status,
		"storage_key": doc.StorageKey,
	})
}

// List handles GET /api/v1/documents.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	limit, offset := parsePagination(r)
	docs, err := h.repo.ListForUser(r.Context(), userID, limit, offset)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"data":   docs,
		"limit":  limit,
		"offset": offset,
	})
}

// Get handles GET /api/v1/documents/{id}.
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	docID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httputil.WriteNotFound(w)
		return
	}

	doc, err := h.repo.GetForUser(r.Context(), userID, docID)
	if errors.Is(err, ErrNotFound) {
		httputil.WriteMappedError(w, err)
		return
	}
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, doc)
}

// Delete handles DELETE /api/v1/documents/{id}.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	docID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		httputil.WriteNotFound(w)
		return
	}

	if err := h.repo.DeleteForUser(r.Context(), userID, docID); errors.Is(err, ErrNotFound) {
		httputil.WriteMappedError(w, err)
		return
	} else if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	if h.audit != nil {
		h.audit.Log(r.Context(), userID, audit.ActionDocumentDelete, "document", docID.String(),
			httputil.RequestMeta(r, nil), r.RemoteAddr)
	}

	w.WriteHeader(http.StatusNoContent)
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func parsePagination(r *http.Request) (limit, offset int) {
	limit = 20
	offset = 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	return
}

func normalizeDeclaredMIME(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return raw
	}
	return mediaType
}

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	if name == "." || name == "" {
		return "document.bin"
	}
	return name
}

func (h *Handler) buildStorageKey(userID, docID uuid.UUID, filename string) string {
	prefix := h.store.ObjectPrefix
	if prefix == "" {
		prefix = fmt.Sprintf("users/%s/", userID)
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return fmt.Sprintf("%sdocuments/%s/%s", prefix, docID, filename)
}

// ErrNotFound is returned for missing or unauthorised documents (always 404 to prevent IDOR).
var ErrNotFound = errors.New("document not found")
