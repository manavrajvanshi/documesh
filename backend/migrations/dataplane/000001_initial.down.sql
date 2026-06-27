-- Rollback: data plane initial schema
DROP TABLE IF EXISTS redaction_sessions;
DROP TABLE IF EXISTS search_events;
DROP TABLE IF EXISTS document_chunks;
DROP TABLE IF EXISTS documents;
DROP FUNCTION IF EXISTS update_fts_document();
