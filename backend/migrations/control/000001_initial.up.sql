-- Control plane: initial schema
-- Applied ONLY to postgres-control (docmesh_control)
-- Never contains document content, embeddings, or storage keys.

CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- ── Users ────────────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS users (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT,        -- nullable for OAuth-only users
    plan          TEXT NOT NULL DEFAULT 'free' CHECK (plan IN ('free', 'premium')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_email ON users (email);

-- ── OAuth accounts ────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS oauth_accounts (
    id               UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider         TEXT NOT NULL,          -- 'google' | 'github'
    provider_user_id TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (provider, provider_user_id)
);

-- ── Tenants (routing registry) ────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS tenants (
    id                UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id           UUID NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    tier              TEXT NOT NULL DEFAULT 'shared' CHECK (tier IN ('shared', 'dedicated')),
    status            TEXT NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active', 'provisioning', 'migrating', 'failed')),
    db_dsn_encrypted  TEXT NOT NULL DEFAULT '',  -- AES-GCM ciphertext; empty for shared tier
    storage_bucket    TEXT NOT NULL DEFAULT '',
    provisioned_at    TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_tenants_user_id ON tenants (user_id);
CREATE INDEX IF NOT EXISTS idx_tenants_status  ON tenants (status) WHERE status != 'active';

-- ── Tenant migrations (shared → dedicated move tracking) ─────────────────────

CREATE TABLE IF NOT EXISTS tenant_migrations (
    id          UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    from_tier   TEXT NOT NULL,
    to_tier     TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'running', 'complete', 'failed')),
    started_at  TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ── BYOK API keys ─────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS api_keys (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider      TEXT NOT NULL,   -- 'openai' | 'anthropic' | 'custom'
    encrypted_key TEXT NOT NULL,   -- AES-GCM encrypted; never returned in plaintext
    model_default TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, provider)
);

CREATE INDEX IF NOT EXISTS idx_api_keys_user_id ON api_keys (user_id);

-- RLS: users can only see their own API keys.
ALTER TABLE api_keys ENABLE ROW LEVEL SECURITY;
CREATE POLICY api_keys_isolation ON api_keys
    USING (user_id::text = current_setting('app.current_user_id', true));

-- ── Usage counters ────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS usage_counters (
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    period        TEXT NOT NULL,   -- 'YYYY-MM'
    uploads_count INT  NOT NULL DEFAULT 0,
    search_count  INT  NOT NULL DEFAULT 0,
    llm_tokens    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, period)
);

-- ── Audit logs ────────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS audit_logs (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    actor_id      UUID NOT NULL,         -- references users.id; not FK to allow system actors
    action        TEXT NOT NULL,
    resource_type TEXT NOT NULL DEFAULT '',
    resource_id   TEXT NOT NULL DEFAULT '',
    metadata      JSONB NOT NULL DEFAULT '{}',
    ip            TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_actor ON audit_logs (actor_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_action ON audit_logs (action);
