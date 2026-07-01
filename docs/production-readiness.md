# Production Readiness Checklist

Use this checklist before demoing or submitting DocuMesh as a production-oriented system.

## Test suite

| Layer | Command | When |
|-------|---------|------|
| Backend unit | `cd backend && go test ./...` | Every change; CI on PR |
| Backend vet | `cd backend && go vet ./...` | Every change |
| Frontend unit | `cd frontend && npm ci && npm test` | Every change |
| Frontend build | `cd frontend && npm run build` | Before deploy |
| Integration | `cd backend && go test -tags=integration ./test/integration/...` | Requires Docker; CI optional job |
| Functional smoke | `make test-functional` (after deploy) | Post-deploy smoke against live stack |
| Makefile shortcut | `make test` | Backend unit tests |

Integration and functional tests use build tags so `go test ./...` stays fast in CI.

## Local observability URLs

After `make deploy`, `make print-access` prints:

| URL | Purpose |
|-----|---------|
| http://documesh.local | Frontend + API (`/api`) |
| http://grafana.documesh.local | Prometheus metrics dashboards |
| http://jaeger.documesh.local | Distributed traces |
| http://logs.documesh.local | OpenSearch Dashboards (centralized logs) |
| http://minio.documesh.local | MinIO console |

Add `/etc/hosts` entries if hostnames do not resolve (`make hosts-install` or the line printed by `make print-access`).

### Logs workflow

1. Generate traffic (upload a document, trigger API errors).
2. Open OpenSearch Dashboards at `http://logs.documesh.local`.
3. Create index pattern `documesh-logs-*` with time field `@timestamp`.
4. Search by `request_id`, `service.name`, `tenant_id`, or `document_id` (see [observability.md](observability.md)).

### Metrics and traces

- Grafana: anonymous admin enabled locally; datasource points at in-cluster Prometheus.
- Jaeger: traces from API/worker via OTel Collector.
- Correlate: match `trace_id` or `request_id` between logs and Jaeger.

## Production deployment notes

### Secrets

- Replace template Secrets in `deploy/k8s/base/` with [Sealed Secrets](https://github.com/bitnami-labs/sealed-secrets) or [External Secrets Operator](https://external-secrets.io/).
- Validate `JWT_SECRET` and `ENCRYPTION_KEY` length at startup (fail fast).
- Never commit real credentials.

### Data stores

- Use managed Postgres for control plane and data planes (RDS, Cloud SQL, etc.).
- Use S3-compatible object storage (AWS S3, GCS with S3 interop) instead of in-cluster MinIO.
- Enable automated backups and tested restore procedures.

### Logs (managed OpenSearch / Elastic)

- Do **not** deploy in-cluster OpenSearch from `deploy/k8s/base/observability/opensearch.yaml` in production.
- Point Fluent Bit output to managed OpenSearch or Elastic Cloud with TLS and auth.
- Configure index lifecycle management on `documesh-logs-*`.
- Restrict Dashboards behind SSO and ingress TLS.

### Traces

- Set `OTLP_ENDPOINT` to a production collector (Tempo, Jaeger, Honeycomb, etc.).
- Use **parent-based sampling** with `trace_sample_ratio` (e.g. `0.1` in prod) to control cost.

### Ingress and scaling

- Enable TLS via cert-manager.
- Enable HPA for API and worker Deployments (`deploy/k8s/overlays/prod/` sets replica count only).
- Add NetworkPolicy between control, data, and app tiers.

### Health and operations

- `/healthz` — liveness; includes build `VERSION` / `COMMIT` when set.
- `/readyz` — readiness; should fail when Redis, DB, or object storage is unreachable.
- API handles `SIGTERM` with graceful HTTP drain.
- Prometheus alert rules: error rate, queue backlog, LLM latency, DB pool usage (see [observability.md](observability.md)).

### Audit and security

- Audit events for auth, document mutations, quota exceeded, API key changes.
- Rate limiting enforced from `app-config`.
- Tenant isolation and IDOR tests in `backend/internal/tenancy/`.

## Reviewer quick verification

- [ ] `LOG_LEVEL=debug` changes verbosity without rebuild (env or `app-config`).
- [ ] Logs searchable in OpenSearch Dashboards with `request_id` correlation.
- [ ] All Prometheus metrics emit real data; Grafana reflects worker queue depth.
- [ ] `go test ./...` passes; integration suite passes with Docker.
- [ ] Functional smoke passes after `make deploy`.
- [ ] `/readyz` fails when a dependency is down.
- [ ] SIGTERM drains in-flight API requests.
