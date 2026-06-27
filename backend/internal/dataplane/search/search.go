// Package search handles FTS keyword and pgvector semantic search on the data-plane DB.
package search

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/zamp/document-processor/internal/dataplane"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

// Handler exposes search endpoints for a single tenant's data store.
type Handler struct {
	store             *dataplane.DataStore
	semanticEmbedding []float32
	minRank           float32
}

// NewHandler creates a search Handler for a given DataStore.
func NewHandler(store *dataplane.DataStore) *Handler {
	return &Handler{store: store}
}

// NewHandlerWithSemanticEmbedding creates a search Handler with a precomputed query
// embedding and optional semantic similarity threshold.
func NewHandlerWithSemanticEmbedding(store *dataplane.DataStore, embedding []float32, minRank float32) *Handler {
	return &Handler{store: store, semanticEmbedding: embedding, minRank: minRank}
}

// Query handles GET /api/v1/search.
// Runs keyword FTS and semantic vector search in parallel and returns both result sets.
func (h *Handler) Query(w http.ResponseWriter, r *http.Request) {
	userID := httputil.UserIDFromContext(r.Context())
	if userID == uuid.Nil {
		httputil.WriteUnauthorized(w)
		return
	}

	q := r.URL.Query().Get("q")
	if q == "" {
		httputil.WriteBadRequest(w, "q is required")
		return
	}

	minRank := h.minRank
	if raw := r.URL.Query().Get("min_rank"); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 32)
		if err != nil || parsed < 0 || parsed > 1 {
			httputil.WriteBadRequest(w, "min_rank must be a number between 0 and 1")
			return
		}
		minRank = float32(parsed)
	}

	const resultLimit = 20
	ctx := r.Context()
	var keywordResults, semanticResults []dataplane.SearchResult
	var keywordErr, semanticErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		keywordResults, keywordErr = h.store.Search.Keyword(ctx, userID, q, resultLimit)
	}()
	go func() {
		defer wg.Done()
		if len(h.semanticEmbedding) > 0 {
			semanticResults, semanticErr = h.store.Search.Semantic(ctx, userID, q, h.semanticEmbedding, resultLimit, minRank)
		}
	}()
	wg.Wait()

	if keywordErr != nil {
		slog.ErrorContext(r.Context(), "search: keyword failed", "error", keywordErr, "query", q)
		httputil.WriteInternalError(w)
		return
	}
	if semanticErr != nil {
		slog.ErrorContext(r.Context(), "search: semantic failed", "error", semanticErr, "query", q)
		httputil.WriteInternalError(w)
		return
	}
	if keywordResults == nil {
		keywordResults = []dataplane.SearchResult{}
	}
	if semanticResults == nil {
		semanticResults = []dataplane.SearchResult{}
	}

	totalResults := len(keywordResults) + len(semanticResults)
	if err := h.recordSearchEvent(r.Context(), userID, q, totalResults); err != nil {
		slog.ErrorContext(r.Context(), "search: record event", "error", err)
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"keyword_results":  keywordResults,
		"semantic_results": semanticResults,
		"query":            q,
		"min_rank":         minRank,
	})
}

func (h *Handler) recordSearchEvent(ctx context.Context, userID uuid.UUID, query string, resultCount int) error {
	tx, err := h.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO search_events (user_id, query, result_count)
		VALUES ($1, $2, $3)
	`, userID, query, resultCount)
	if err != nil {
		return fmt.Errorf("search: record event: %w", err)
	}
	return tx.Commit()
}

// ── SQL search backend ────────────────────────────────────────────────────────

// SQLSearchBackend implements dataplane.SearchBackend using Postgres FTS + pgvector.
type SQLSearchBackend struct {
	store *dataplane.DataStore
}

// NewSQLSearchBackend creates a search backend backed by the given DataStore.
func NewSQLSearchBackend(store *dataplane.DataStore) *SQLSearchBackend {
	return &SQLSearchBackend{store: store}
}

// headlineOptions controls ts_headline so multiple match fragments are returned per document.
const headlineOptions = "MaxFragments=10, MaxWords=50, MinWords=10"

// Keyword runs a PostgreSQL tsvector full-text search scoped to userID.
func (s *SQLSearchBackend) Keyword(ctx context.Context, userID fmt.Stringer, query string, limit int) ([]dataplane.SearchResult, error) {
	tx, err := s.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	wordPattern := wordBoundaryPattern(query)
	rows, err := tx.QueryContext(ctx, `
		WITH search_input AS (
			SELECT plainto_tsquery('english', $2) AS tsq, $4 AS pattern, $5 AS word_pattern
		)
		SELECT d.id::text, d.filename,
		       CASE
		         WHEN d.fts_document @@ si.tsq THEN
		           ts_headline('english', COALESCE(d.extracted_json->>'text', ''), si.tsq, '` + headlineOptions + `')
		         ELSE
		           substring(
		             COALESCE(d.extracted_json->>'text', d.filename)
		             FROM greatest(
		               nullif(regexp_instr(
		                 COALESCE(d.extracted_json->>'text', d.filename),
		                 si.word_pattern,
		                 1, 1, 0, 'i'
		               ), 0) - 80,
		               1
		             )
		             FOR 240
		           )
		       END AS snippet,
		       CASE
		         WHEN d.fts_document @@ si.tsq THEN ts_rank(d.fts_document, si.tsq)
		         ELSE 0.01
		       END AS rank
		FROM documents d
		CROSS JOIN search_input si
		WHERE d.user_id = $1
		  AND (
		    d.fts_document @@ si.tsq
		    OR d.filename ILIKE si.pattern ESCAPE '\'
		    OR COALESCE(d.extracted_json->>'text', '') ~* si.word_pattern
		  )
		ORDER BY rank DESC
		LIMIT $3
	`, userID.String(), query, limit, likePattern(query), wordPattern)
	if err != nil {
		return nil, fmt.Errorf("search: keyword: %w", err)
	}
	defer rows.Close()

	results := make([]dataplane.SearchResult, 0)
	for rows.Next() {
		var res dataplane.SearchResult
		if err := rows.Scan(&res.DocumentID, &res.Filename, &res.Snippet, &res.Rank); err != nil {
			return nil, fmt.Errorf("search: keyword scan: %w", err)
		}
		results = append(results, res)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("search: keyword commit: %w", err)
	}
	return results, nil
}

func likePattern(query string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
	return "%" + escaped + "%"
}

// wordBoundaryPattern builds a case-insensitive whole-word regex for PostgreSQL (~*).
func wordBoundaryPattern(query string) string {
	terms := strings.Fields(strings.TrimSpace(query))
	if len(terms) == 0 {
		return "(?!)"
	}
	parts := make([]string, 0, len(terms))
	for _, term := range terms {
		if len(term) < 2 {
			continue
		}
		parts = append(parts, `\m`+escapeRegexLiteral(term)+`\M`)
	}
	if len(parts) == 0 {
		return "(?!)"
	}
	return strings.Join(parts, "|")
}

func escapeRegexLiteral(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '.', '^', '$', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Semantic runs a pgvector cosine similarity search scoped to userID.
// Returns one best-matching chunk per document with an excerpt from the chunk.
func (s *SQLSearchBackend) Semantic(ctx context.Context, userID fmt.Stringer, query string, embedding []float32, limit int, minRank float32) ([]dataplane.SearchResult, error) {
	if len(embedding) == 0 {
		return []dataplane.SearchResult{}, nil
	}
	tx, err := s.store.BeginUserTx(ctx, userID, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	vec := floatsToVector(padEmbedding(embedding))

	rows, err := tx.QueryContext(ctx, `
		WITH ranked AS (
			SELECT d.id::text AS document_id,
			       d.filename,
			       c.content,
			       1 - (c.embedding <=> $2::vector) AS rank,
			       ROW_NUMBER() OVER (
			         PARTITION BY d.id
			         ORDER BY c.embedding <=> $2::vector
			       ) AS rn
			FROM document_chunks c
			JOIN documents d ON d.id = c.document_id
			WHERE d.user_id = $1::uuid
			  AND c.embedding IS NOT NULL
		)
		SELECT document_id,
		       filename,
		       left(content, 600) AS snippet,
		       rank
		FROM ranked
		WHERE rn = 1
		  AND ($3::float8 <= 0 OR rank >= $3::float8)
		ORDER BY rank DESC
		LIMIT $4::int
	`, userID.String(), vec, float64(minRank), limit)
	if err != nil {
		return nil, fmt.Errorf("search: semantic: %w", err)
	}
	defer rows.Close()

	results := make([]dataplane.SearchResult, 0)
	for rows.Next() {
		var res dataplane.SearchResult
		if err := rows.Scan(&res.DocumentID, &res.Filename, &res.Snippet, &res.Rank); err != nil {
			return nil, fmt.Errorf("search: semantic scan: %w", err)
		}
		results = append(results, res)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("search: semantic commit: %w", err)
	}
	return results, nil
}

const vectorDimensions = 1536

func padEmbedding(embedding []float32) []float32 {
	if len(embedding) == vectorDimensions {
		return embedding
	}
	out := make([]float32, vectorDimensions)
	copy(out, embedding)
	return out
}

// floatsToVector formats a float slice as a Postgres vector literal "[1,2,3]".
func floatsToVector(f []float32) string {
	if len(f) == 0 {
		return "[]"
	}
	out := make([]byte, 0, len(f)*8)
	out = append(out, '[')
	for i, v := range f {
		if i > 0 {
			out = append(out, ',')
		}
		out = fmt.Appendf(out, "%g", v)
	}
	out = append(out, ']')
	return string(out)
}
