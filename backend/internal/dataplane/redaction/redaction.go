// Package redaction persists UI redaction regions in the data-plane DB.
package redaction

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/dataplane"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

// Session holds persisted redaction regions for a document.
type Session struct {
	DocumentID uuid.UUID       `json:"document_id"`
	Regions    json.RawMessage `json:"regions"` // array of {page, x, y, width, height}
}

// Repository handles redaction_sessions CRUD on the data-plane DB.
type Repository struct {
	store *dataplane.DataStore
}

// NewRepository creates a redaction Repository.
func NewRepository(store *dataplane.DataStore) *Repository {
	return &Repository{store: store}
}

// Get returns the redaction session for a document owned by userID.
func (r *Repository) Get(ctx context.Context, userID, docID uuid.UUID) (*Session, error) {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM documents WHERE id = $1 AND user_id = $2)
	`, docID, userID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("redaction: ownership check: %w", err)
	}
	if !exists {
		return nil, ErrNotFound
	}

	var s Session
	err = tx.QueryRowContext(ctx, `
		SELECT rs.document_id, rs.regions
		FROM redaction_sessions rs
		JOIN documents d ON d.id = rs.document_id
		WHERE rs.document_id = $1 AND d.user_id = $2
	`, docID, userID).Scan(&s.DocumentID, &s.Regions)

	if errors.Is(err, sql.ErrNoRows) {
		return &Session{DocumentID: docID, Regions: json.RawMessage("[]")}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("redaction: get: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("redaction: get commit: %w", err)
	}
	return &s, nil
}

// Upsert saves redaction regions, verifying document ownership.
func (r *Repository) Upsert(ctx context.Context, userID, docID uuid.UUID, regions json.RawMessage) error {
	tx, err := r.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `
		INSERT INTO redaction_sessions (document_id, regions)
		SELECT $1, $2
		WHERE EXISTS (SELECT 1 FROM documents WHERE id = $1 AND user_id = $3)
		ON CONFLICT (document_id) DO UPDATE SET regions = EXCLUDED.regions
	`, docID, string(regions), userID)
	if err != nil {
		return fmt.Errorf("redaction: upsert: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// Handler exposes redaction endpoints.
type Handler struct {
	repo *Repository
}

// NewHandler creates a redaction HTTP handler.
func NewHandler(store *dataplane.DataStore) *Handler {
	return &Handler{repo: NewRepository(store)}
}

// Get handles GET /api/v1/documents/{id}/redaction.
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
	session, err := h.repo.Get(r.Context(), userID, docID)
	if errors.Is(err, ErrNotFound) {
		httputil.WriteNotFound(w)
		return
	}
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, session)
}

// Put handles PUT /api/v1/documents/{id}/redaction.
func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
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

	var body struct {
		Regions json.RawMessage `json:"regions"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Regions == nil {
		httputil.WriteBadRequest(w, "regions array required")
		return
	}

	if err := h.repo.Upsert(r.Context(), userID, docID, body.Regions); errors.Is(err, ErrNotFound) {
		httputil.WriteNotFound(w)
		return
	} else if err != nil {
		httputil.WriteInternalError(w)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ErrNotFound hides absent and unauthorized documents to prevent IDOR leaks.
var ErrNotFound = errors.New("redaction target not found")
