-- Rollback: control plane initial schema
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS usage_counters;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS tenant_migrations;
DROP TABLE IF EXISTS tenants;
DROP TABLE IF EXISTS oauth_accounts;
DROP TABLE IF EXISTS users;
