-- Data plane: initial schema
-- Applied to BOTH postgres-shared AND each dedicated postgres.
-- Never contains password hashes, JWT secrets, or tenant routing DSNs.

CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "vector";   -- pgvector for semantic search

-- ── Documents ─────────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS documents (
    id             UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id        UUID NOT NULL,           -- opaque UUID; no FK to control-plane users
    filename       TEXT NOT NULL,
    mime_type      TEXT NOT NULL DEFAULT 'application/octet-stream',
    size_bytes     BIGINT NOT NULL DEFAULT 0,
    storage_key    TEXT NOT NULL,           -- MinIO object key; set server-side only
    status         TEXT NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'processing', 'ready', 'failed')),
    extracted_json JSONB,                   -- structured extraction result from worker
    fts_document   TSVECTOR,                -- updated by trigger after extraction
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_documents_user_id    ON documents (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_documents_status     ON documents (status) WHERE status != 'ready';
CREATE INDEX IF NOT EXISTS idx_documents_fts        ON documents USING GIN (fts_document);

-- Trigger: auto-update fts_document when extracted_json changes.
CREATE OR REPLACE FUNCTION update_fts_document() RETURNS TRIGGER AS $$
BEGIN
    NEW.fts_document :=
        to_tsvector('english',
            COALESCE(NEW.filename, '') || ' ' ||
            COALESCE(NEW.extracted_json->>'text', '')
        );
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_documents_fts ON documents;
CREATE TRIGGER trg_documents_fts
    BEFORE INSERT OR UPDATE OF filename, extracted_json ON documents
    FOR EACH ROW EXECUTE FUNCTION update_fts_document();

-- RLS: every user sees only their own documents (mandatory on shared tier).
ALTER TABLE documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE documents FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS documents_isolation ON documents;
CREATE POLICY documents_isolation ON documents
    USING (user_id::text = current_setting('app.current_user_id', true));

-- ── Document chunks (for vector search) ──────────────────────────────────────

CREATE TABLE IF NOT EXISTS document_chunks (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    document_id UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    chunk_index INT NOT NULL,
    content     TEXT NOT NULL,
    embedding   vector(1536),   -- nomic-embed-text = 768 dims; text-embedding-3-small = 1536
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (document_id, chunk_index)
);

CREATE INDEX IF NOT EXISTS idx_chunks_document ON document_chunks (document_id);
-- HNSW index for fast approximate nearest-neighbour search.
-- m=16, ef_construction=64 are good defaults for moderate corpus sizes.
CREATE INDEX IF NOT EXISTS idx_chunks_embedding ON document_chunks
    USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

ALTER TABLE document_chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_chunks FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS document_chunks_isolation ON document_chunks;
CREATE POLICY document_chunks_isolation ON document_chunks
    USING (
        EXISTS (
            SELECT 1
            FROM documents d
            WHERE d.id = document_chunks.document_id
              AND d.user_id::text = current_setting('app.current_user_id', true)
        )
    );

-- ── Search events ─────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS search_events (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id      UUID NOT NULL,
    query        TEXT NOT NULL,
    result_count INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_search_events_user ON search_events (user_id, created_at DESC);

ALTER TABLE search_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE search_events FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS search_events_isolation ON search_events;
CREATE POLICY search_events_isolation ON search_events
    USING (user_id::text = current_setting('app.current_user_id', true));

-- ── Redaction sessions ────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS redaction_sessions (
    document_id UUID PRIMARY KEY REFERENCES documents(id) ON DELETE CASCADE,
    regions     JSONB NOT NULL DEFAULT '[]',   -- array of {page, x, y, width, height}
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE redaction_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE redaction_sessions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS redaction_sessions_isolation ON redaction_sessions;
CREATE POLICY redaction_sessions_isolation ON redaction_sessions
    USING (
        EXISTS (
            SELECT 1
            FROM documents d
            WHERE d.id = redaction_sessions.document_id
              AND d.user_id::text = current_setting('app.current_user_id', true)
        )
    );
