# DocuMesh — Unstructured to Structured Document Processor

[![CI](https://github.com/manavrajvanshi/documesh/actions/workflows/ci.yaml/badge.svg)](https://github.com/manavrajvanshi/documesh/actions/workflows/ci.yaml)
[![Docker Build](https://github.com/manavrajvanshi/documesh/actions/workflows/docker-build.yaml/badge.svg)](https://github.com/manavrajvanshi/documesh/actions/workflows/docker-build.yaml)

A production-grade document ingestion and querying platform. Upload PDFs, images, Word docs, and plain text — get back structured, searchable, queryable data. Built for the Zamp Engineering interview round.

## Table of contents

- [Features](#features)
- [Architecture](#architecture)
- [Prerequisites](#prerequisites)
- [Quick start](#quick-start)
- [Using the web UI](#using-the-web-ui)
- [Using the API](#using-the-api)
- [Demo accounts](#demo-accounts)
- [Makefile reference](#makefile-reference)
- [Development](#development)
- [Testing](#testing)
- [Configuration](#configuration)
- [Observability](#observability)
- [Repository structure](#repository-structure)
- [Documentation](#documentation)
- [Production deployment](#production-deployment)
- [Contributing](#contributing)
- [License](#license)

## Features

- **Upload** PDF, DOCX, TXT, PNG, JPEG, WebP, and TIFF
- **Extract** text and metadata via a pluggable pipeline (in-process + OCR sidecar for scanned content)
- **Search** with PostgreSQL full-text search and pgvector semantic search
- **Query** through the React web UI or REST API (`/api/v1`)
- **Redact** sensitive regions in the document viewer before sharing
- **Multi-tier tenancy** — shared Postgres for free users, dedicated DB + bucket for premium
- **BYOK LLM** — Ollama (local default), OpenAI, Anthropic, or custom providers
- **Observability** — Prometheus metrics, OpenTelemetry traces, structured JSON logs → OpenSearch

## Architecture

DocuMesh splits into a **control plane** (identity, billing, tenant routing, audit) and a **data plane** (documents, chunks, search indexes, object storage). The `TenantResolver` is the sole bridge between them — no cross-plane SQL joins.

| Decision | Choice | Why |
|----------|--------|-----|
| Language | Go 1.24 | stdlib `net/http` ServeMux, zero router deps |
| Database | PostgreSQL 16 + pgvector | FTS + vector search in one system |
| Tenancy | Shared (free) / Dedicated (premium) | Balance ops cost vs isolation |
| LLM | Interface + Ollama/OpenAI/Anthropic impls | BYOK + local default |
| OCR | Tesseract sidecar (Poppler + Tesseract) | Scanned PDFs/images without bloating worker |
| Deploy | Kubernetes + Kustomize | Same manifests local and prod |
| Observability | Prometheus + OTel + slog | Metrics, traces, structured logs |

```
┌─────────────┐     ┌─────────────┐     ┌──────────────────┐
│  React UI   │────▶│   Go API    │────▶│  Control Postgres │
└─────────────┘     └──────┬──────┘     └──────────────────┘
                           │
                    TenantResolver
                           │
              ┌────────────┴────────────┐
              ▼                         ▼
     ┌────────────────┐        ┌────────────────┐
     │ Shared Data DB │        │ Dedicated DB   │
     └────────────────┘        └────────────────┘
              ▲
              │  Redis queue
       ┌──────┴──────┐
       │   Worker    │──▶ OCR sidecar
       └─────────────┘
```

See [docs/architecture.md](docs/architecture.md) for the full design.

## Prerequisites

**Required for `make deploy` (recommended path):**

| Tool | Purpose | Install (macOS) |
|------|---------|-----------------|
| [Docker](https://docs.docker.com/get-docker/) | Build images, local registry | Docker Desktop |
| [kind](https://kind.sigs.k8s.io/) | Local Kubernetes cluster | `brew install kind` |
| [kubectl](https://kubernetes.io/docs/tasks/tools/) | Cluster management | `brew install kubectl` |
| [kustomize](https://kustomize.io/) | Manifest overlays | `brew install kustomize` |

**Optional for local development without Kubernetes:**

| Tool | Version | Purpose |
|------|---------|---------|
| Go | 1.24+ | Backend unit tests, `go vet` |
| Node.js | 20+ | Frontend dev server and tests |
| Docker | — | Integration tests (testcontainers) |

DocuMesh is **Kubernetes-first**. There is no Docker Compose path — `make deploy` is the supported end-to-end setup.

## Quick start

### 1. Clone and deploy

```bash
git clone <repo-url> documesh
cd documesh

make deploy
```

`make deploy` runs the full bootstrap:

1. Creates a kind cluster (`documesh-local`) with ingress-nginx
2. Starts a local Docker registry on port `5001`
3. Builds and pushes API, worker, provisioner, OCR, and frontend images
4. Applies Kustomize manifests to the `documesh` namespace
5. Runs database migration jobs (control + shared + dedicated demo data planes)
6. Seeds a demo premium user and sample document
7. Prints access URLs

First deploy takes several minutes (image builds + Ollama model pull). Subsequent deploys are faster if images are cached.

### 2. Configure hostnames

Services are exposed via ingress-nginx on port 80 using `*.documesh.local` hostnames. If they do not resolve, add the hosts line printed by `make print-access`:

```bash
make print-access   # shows URLs and the /etc/hosts line

# Optional — adds entries automatically (requires sudo)
make hosts-install
```

Default hosts line:

```
127.0.0.1 documesh.local grafana.documesh.local minio.documesh.local jaeger.documesh.local logs.documesh.local
```

### 3. Open the app

| Service | URL |
|---------|-----|
| **Web UI** | http://documesh.local |
| **API** | http://documesh.local/api/v1 |
| **OpenAPI spec** | http://documesh.local/api/v1/openapi.json |
| **Grafana** | http://grafana.documesh.local |
| **Jaeger (traces)** | http://jaeger.documesh.local |
| **OpenSearch Dashboards (logs)** | http://logs.documesh.local |
| **MinIO console** | http://minio.documesh.local |

### 4. Tear down

```bash
make clean          # destroy kind cluster and local registry

# Optional — remove /etc/hosts entries
make hosts-uninstall
```

## Using the web UI

### Register or log in

1. Open http://documesh.local
2. Click **Register** to create a free-tier account, or use the [demo account](#demo-accounts)
3. After login you land on **Your corpus**

### Upload a document

1. On the home page, use the **Upload** card to select a file (PDF, DOCX, TXT, or image)
2. The document appears in the list with status `pending` → `processing` → `ready`
3. Click a document row to open the detail view with extracted text

Processing is asynchronous: the API stores the file in MinIO, enqueues a Redis job, and the worker extracts text, chunks it, and generates embeddings.

### Search

1. Use the **Search** card on the home page
2. Enter a query and press search
3. **Keyword results** use PostgreSQL full-text search (available on all plans)
4. **Semantic results** use vector similarity (premium only)
5. Adjust the **similarity slider** to filter semantic hits by minimum cosine score

### Redact

1. Open a document from the list
2. Select regions to redact in the viewer
3. Save the redaction session — stored per document in the data plane

### Billing and settings

| Page | Path | Description |
|------|------|-------------|
| Usage | `/usage` | Upload and search quotas for the current month |
| Billing | `/billing` | Upgrade to premium (triggers dedicated data-plane provisioning) |
| Settings | `/settings` | Configure LLM provider and BYOK API keys |

Free-tier users search the shared data pool. Premium users get a dedicated Postgres database, isolated object-storage prefix, and semantic search.

## Using the API

Base path: `/api/v1`. All responses are JSON. Authenticated endpoints require `Authorization: Bearer <access_token>`.

Full reference: [docs/api.md](docs/api.md) and `GET /api/v1/openapi.json`.

### Register and get a token

```bash
API=http://documesh.local/api/v1

curl -s -X POST "$API/auth/register" \
  -H "Content-Type: application/json" \
  -d '{"email":"you@example.com","password":"password12345"}' | jq .

# Response includes access_token and refresh_token
export TOKEN="<access_token>"
```

### Upload a document

```bash
curl -s -X POST "$API/documents" \
  -H "Authorization: Bearer $TOKEN" \
  -F "file=@/path/to/document.pdf" | jq .
```

### Check processing status

```bash
DOC_ID="<document_id from upload response>"

curl -s "$API/documents/$DOC_ID" \
  -H "Authorization: Bearer $TOKEN" | jq '.status'
# pending → processing → ready (or failed)
```

### Search

```bash
# Keyword + semantic (semantic requires premium)
curl -s "$API/search?q=invoice" \
  -H "Authorization: Bearer $TOKEN" | jq .

# Filter semantic results by minimum similarity (0–1)
curl -s "$API/search?q=vendor&min_rank=0.5" \
  -H "Authorization: Bearer $TOKEN" | jq .
```

### Other endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/auth/login` | Login with email and password |
| `POST` | `/auth/refresh` | Refresh access token |
| `GET` | `/documents` | List documents (paginated) |
| `DELETE` | `/documents/{id}` | Delete a document |
| `GET` | `/documents/{id}/redaction` | Get redaction session |
| `PUT` | `/documents/{id}/redaction` | Save redaction session |
| `GET` | `/users/me/plan` | Current plan and usage quotas |
| `POST` | `/billing/upgrade` | Upgrade to premium |
| `GET` | `/users/me/llm-settings` | LLM provider settings |
| `PUT` | `/users/me/llm-settings` | Update LLM provider / BYOK keys |
| `GET` | `/users/me/stats` | Document and search statistics |
| `GET` | `/healthz` | Liveness (no auth) |
| `GET` | `/readyz` | Readiness — fails if dependencies are down |

### Error format

```json
{
  "error": {
    "code": "BAD_REQUEST",
    "message": "invalid request body"
  }
}
```

## Demo accounts

`make deploy` seeds a premium user with a dedicated data plane and a sample document:

| Field | Value |
|-------|-------|
| Email | `alan@turing` |
| Password | `engima` |
| Plan | Premium (dedicated DB, semantic search enabled) |

New registrations default to the **free** tier (shared data pool, keyword search only). Upgrade via the Billing page or `POST /api/v1/billing/upgrade`.

## Makefile reference

Run `make help` for the full list.

| Command | Description |
|---------|-------------|
| `make deploy` | Full bootstrap: cluster, images, deploy, migrate, seed |
| `make clean` | Destroy kind cluster and local registry |
| `make print-access` | Print service URLs and `/etc/hosts` hint |
| `make hosts-install` | Add `*.documesh.local` to `/etc/hosts` (sudo) |
| `make hosts-uninstall` | Remove `*.documesh.local` from `/etc/hosts` (sudo) |
| `make migrate` | Re-run database migration jobs |
| `make seed` | Re-run demo user + sample document seed job |
| `make reembed` | Re-chunk and re-embed all ready documents |
| `make redeploy-frontend` | Rebuild and rollout frontend only |
| `make logs` | Stream API pod logs |
| `make test` | Backend unit tests + frontend unit tests |
| `make test-integration` | Backend integration tests (requires Docker) |
| `make test-functional` | Post-deploy smoke test against live stack |
| `make lint` | `go vet` + frontend TypeScript check |

### Easter eggs (optional)

Easter eggs are **enabled by default** in the Makefile. To deploy without them:

```bash
EASTER_EGGS_ENABLED=false make deploy
```

See [docs/EGGS.md](docs/EGGS.md) for details.

## Development

### Backend

```bash
cd backend
go vet ./...
go test ./...
```

Package layout:

- `internal/controlplane/` — auth, billing, tenants, audit, API keys (control DB only)
- `internal/dataplane/` — documents, search, redaction, chunks (data DB only)
- `internal/tenancy/` — `TenantResolver`, the sole bridge between planes
- `cmd/api`, `cmd/worker`, `cmd/provisioner`, `cmd/ocr` — service entrypoints

The backend uses stdlib `net/http.ServeMux` with plain middleware — no framework router.

### Frontend

```bash
cd frontend
npm install
npm run dev       # local dev server (needs API reachable separately)
npm run build     # production build
npm test          # Vitest unit tests
npm run test:e2e  # Playwright E2E (requires running cluster)
```

The frontend is React 18 + Vite + TypeScript + TanStack Query. Pages cover auth, upload, search, document detail, usage, billing, and settings.

### Rebuild after code changes

For backend or worker changes:

```bash
make deploy-local   # rebuild images, push, and rollout
```

For frontend-only changes:

```bash
make redeploy-frontend
```

See [docs/development.md](docs/development.md) for more detail.

## Testing

| Layer | Command | Requirements |
|-------|---------|--------------|
| Backend unit | `cd backend && go test ./...` | Go 1.24+ |
| Backend vet | `cd backend && go vet ./...` | Go 1.24+ |
| Frontend unit | `cd frontend && npm ci && npm test` | Node 20+ |
| Frontend build | `cd frontend && npm run build` | Node 20+ |
| Integration | `make test-integration` | Docker (testcontainers) |
| Functional smoke | `make test-functional` | Running cluster (`make deploy`) |
| E2E (Playwright) | `cd frontend && npm run test:e2e` | Running cluster at `documesh.local` |
| All (Makefile) | `make test` | Go + Node |

Integration and functional tests use Go build tags so `go test ./...` stays fast in CI.

CI (`.github/workflows/ci.yaml`) runs backend unit tests, integration tests, and frontend test + build on every push and PR.

| Workflow | Trigger | What it does |
|----------|---------|--------------|
| [CI](.github/workflows/ci.yaml) | Push / PR to `main` or `master` | `go vet`, unit tests, integration tests, frontend lint/test/build |
| [Docker Build](.github/workflows/docker-build.yaml) | Push / PR (backend or frontend paths) | Validates all service Dockerfiles build |
| [Playwright E2E](.github/workflows/playwright.yaml) | Manual (`workflow_dispatch`) | Browser E2E against a deployed stack |

[Dependabot](.github/dependabot.yml) opens weekly PRs for Go, npm, and GitHub Actions updates.

See [docs/production-readiness.md](docs/production-readiness.md) for the full verification checklist.

## Configuration

All runtime config comes from Kubernetes ConfigMaps and Secrets — no hardcoded constants in application code.

**ConfigMaps:**

| Name | Contents |
|------|----------|
| `app-config` | Server ports/timeouts, billing tiers, tenancy, rate limits, feature flags, observability |
| `llm-defaults` | Default LLM provider, model names, embedding settings |

**Secrets** (templates in `deploy/k8s/base/*/secrets/` — replace in production):

| Name | Contents |
|------|----------|
| `postgres-control-credentials` | Control-plane Postgres DSN |
| `postgres-shared-credentials` | Shared data-plane Postgres DSN |
| `postgres-dedicated-demo-credentials` | Demo premium data-plane DSN |
| `app-secrets` | `JWT_SECRET`, `ENCRYPTION_KEY` |
| `minio-credentials` | Object storage credentials |
| `redis-credentials` | Redis connection URL |

To change config after deploy:

```bash
kubectl edit configmap app-config -n documesh
kubectl rollout restart deployment/api deployment/worker -n documesh
```

See [docs/k8s-deploy.md](docs/k8s-deploy.md) for the full config reference and production overlay.

## Observability

After `make deploy`, observability tools are available at the URLs above.

| Signal | Tool | Local URL |
|--------|------|-----------|
| Metrics | Prometheus + Grafana | http://grafana.documesh.local |
| Traces | OpenTelemetry → Jaeger | http://jaeger.documesh.local |
| Logs | Fluent Bit → OpenSearch | http://logs.documesh.local |

**Health endpoints** (no auth):

- `GET /healthz` — liveness; returns version and commit when set
- `GET /readyz` — readiness; fails when Redis, DB, or object storage is unreachable
- `GET /metrics` — Prometheus scrape endpoint

**Log correlation:** every API request gets an `X-Request-ID` header. Search logs in OpenSearch Dashboards by `request_id`, `trace_id`, `tenant_id`, or `document_id`.

**OpenSearch setup (first time):**

1. Open http://logs.documesh.local
2. Create index pattern `documesh-logs-*` with time field `@timestamp`
3. Use Discover to query logs

See [docs/observability.md](docs/observability.md) for metrics catalog, log field schema, alert rules, and production guidance.

## Repository structure

```
.
├── backend/
│   ├── cmd/                  # api, worker, provisioner, ocr, migrate, seed, reembed
│   ├── internal/
│   │   ├── controlplane/     # auth, billing, tenants, audit, apikeys, usage
│   │   ├── dataplane/        # documents, search, redaction, chunks, stats
│   │   ├── tenancy/          # TenantResolver (sole control↔data bridge)
│   │   ├── extraction/       # PDF, DOCX, text, image, OCR client
│   │   ├── llm/              # Provider interface + Ollama/OpenAI/Anthropic/custom
│   │   └── platform/         # config, http, observability, storage, chunk
│   ├── migrations/           # control + dataplane SQL migrations
│   ├── api/openapi.yaml      # OpenAPI 3.1 spec
│   └── test/                 # integration + functional tests
├── frontend/                 # React + Vite + TypeScript
│   ├── src/                  # pages, components, API client
│   └── e2e/                  # Playwright specs
├── deploy/
│   ├── k8s/base/             # Kustomize base manifests
│   ├── k8s/overlays/local/   # kind + ingress hostnames
│   ├── k8s/overlays/prod/    # replica scaling patch
│   └── kind-config.yaml
├── docs/                     # architecture, API, K8s, observability guides
└── Makefile                  # deploy, test, and ops shortcuts
```

## Documentation

| Document | Description |
|----------|-------------|
| [docs/architecture.md](docs/architecture.md) | Control/data plane design, tenancy, search, scope |
| [docs/api.md](docs/api.md) | REST API guide with endpoint summary |
| [docs/development.md](docs/development.md) | Local dev workflow and testing philosophy |
| [docs/k8s-deploy.md](docs/k8s-deploy.md) | Kubernetes layout, config, migrations, prod checklist |
| [docs/observability.md](docs/observability.md) | Metrics, logs, traces, alerts |
| [docs/production-readiness.md](docs/production-readiness.md) | Pre-submission / pre-demo verification checklist |
| [backend/api/openapi.yaml](backend/api/openapi.yaml) | Machine-readable API contract |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to contribute code and docs |
| [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) | Community standards |
| [SECURITY.md](SECURITY.md) | Vulnerability reporting |
| [LICENSE](LICENSE) | MIT license text |

## Production deployment

DocuMesh includes a `deploy/k8s/overlays/prod/` overlay that scales API and worker replicas. For real production:

- Replace template Secrets with [Sealed Secrets](https://github.com/bitnami-labs/sealed-secrets) or [External Secrets Operator](https://external-secrets.io/)
- Use managed Postgres (RDS, Cloud SQL) for control and data planes
- Use S3-compatible object storage instead of in-cluster MinIO
- Enable Ingress TLS (cert-manager)
- Point Fluent Bit at managed OpenSearch / Elastic Cloud (do not run in-cluster OpenSearch)
- Set `OTLP_ENDPOINT` to a production trace backend with sampling
- Add HPA, NetworkPolicy, and automated backups

See [docs/production-readiness.md](docs/production-readiness.md) and [docs/k8s-deploy.md](docs/k8s-deploy.md) for the full checklist.

## Contributing

Contributions are welcome. Please read:

- [CONTRIBUTING.md](CONTRIBUTING.md) — setup, code guidelines, testing, and pull request process
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) — community standards
- [SECURITY.md](SECURITY.md) — responsible disclosure for vulnerabilities

Quick checklist before opening a PR:

```bash
cd backend && go vet ./... && go test ./...
cd frontend && npm test && npm run build
```

## License

DocuMesh is released under the [MIT License](LICENSE).

Copyright (c) 2026 Manav Rajvanshi

---

*[?](docs/EGGS.md)*
