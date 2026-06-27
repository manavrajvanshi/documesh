# DocuMesh — Unstructured to Structured Document Processor

> *PaperTrail*: We put the PDF in de-PDF.

A production-grade document ingestion and querying platform. Upload PDFs, images, Word docs — get back structured, searchable, queryable data. Built for the Zamp Engineering interview round.

## What this builds

- **Upload** any unstructured document (PDF, image, DOCX, TXT)
- **Extract** structured data via a pluggable pipeline (keyword → semantic), with OCR for scanned PDFs and images
- **Search** with keyword full-text and semantic vector search; semantic results filter by rank via the UI slider
- **Query** via REST API or the web UI
- **Redact** sensitive regions in the UI before sharing
- **Multi-tier tenancy**: shared Postgres for free users, dedicated DB for premium

## Architecture decisions

| Decision | Choice | Why |
|----------|--------|-----|
| Language | Go 1.22 | stdlib `net/http` ServeMux, zero router deps |
| Database | PostgreSQL 16 + pgvector | FTS + vector search in one system |
| Tenancy | Shared (free) / Dedicated (premium) | Balance ops cost vs isolation |
| LLM | Interface + Ollama/OpenAI/Anthropic impls | BYOK + local default |
| OCR | Tesseract sidecar (Poppler + Tesseract) | Scanned PDFs/images without bloating worker |
| Deploy | Kubernetes + Kustomize | Same manifests local and prod |
| Observability | Prometheus + OTel + slog | Metrics, traces, structured logs |

See [docs/architecture.md](docs/architecture.md) for the full design.

## Quickstart (Kubernetes-only)

### Prerequisites

```bash
# Install tools
brew install kind kubectl kustomize
```

### 1. Create cluster and deploy

```bash
make deploy    # cluster + images + manifests + migrations + seed
make clean     # destroy cluster
```

Optional demo flavor is opt-in:

```bash
EASTER_EGGS_ENABLED=true make deploy
```

### 2. Access

Services are exposed via ingress-nginx on port 80. `make deploy` prints URLs and an optional `/etc/hosts` line if hostnames do not resolve locally.

| Service | URL |
|---------|-----|
| Frontend | http://documesh.local |
| API | http://documesh.local/api/v1 |
| Grafana | http://grafana.documesh.local |
| MinIO console | http://minio.documesh.local |
| Jaeger | http://jaeger.documesh.local |

Demo login: `alan@turing` / `engima` (premium, dedicated dataplane)

### 3. API

See [docs/api.md](docs/api.md) or `GET http://documesh.local/api/v1/openapi.json`.

## Repository structure

```
.
├── backend/           # Go API, worker, provisioner, migrations
├── frontend/          # React + Vite + TypeScript
├── deploy/k8s/        # Kustomize base + local/prod overlays
└── docs/              # Architecture, API, K8s, observability guides
```

## Configuration

All config is driven by Kubernetes ConfigMaps and Secrets — no hardcoded constants. See [docs/k8s-deploy.md](docs/k8s-deploy.md) for the full config reference.

Key ConfigMaps:
- `app-config` — server, billing tiers, tenancy, feature flags
- `llm-defaults` — LLM provider settings

Key Secrets (templates in `deploy/k8s/base/*/secrets/`):
- `postgres-control-credentials`, `postgres-shared-credentials`
- `app-secrets` (JWT, encryption key), `minio-credentials`, `redis-credentials`

## Development

See [docs/development.md](docs/development.md).

## Deployment

See [docs/k8s-deploy.md](docs/k8s-deploy.md).

## Observability

See [docs/observability.md](docs/observability.md).

---

*[?](docs/EGGS.md)*
