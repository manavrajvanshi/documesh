# Architecture

DocuMesh turns messy documents into structured, searchable data. The design is intentionally split into a small control plane and a scalable data plane.

## Problem Framing

The project focuses on one user workflow: upload unstructured documents, let the system extract useful text and metadata, then search the corpus by keywords or semantics. Scanned PDFs and images are handled by a Tesseract OCR sidecar when enabled.

## Planes

```mermaid
flowchart TB
  UI[React UI] --> API[Go API]
  API --> CP[(Control Postgres)]
  API --> Resolver[TenantResolver]
  Resolver --> Shared[(Shared Data Postgres)]
  Resolver --> Dedicated[(Dedicated Data Postgres)]
  API --> MinIO[(MinIO)]
  API --> Redis[(Redis Queue)]
  Redis --> Worker[Worker]
  Worker --> Resolver
  Worker --> OCR[OCR Sidecar]
```

The control plane owns identity, tenant routing, billing, usage, audit logs, and encrypted BYOK API keys. The data plane owns documents, chunks, redaction sessions, full-text indexes, vector embeddings, and object storage.

## Extraction

Text-based PDFs, DOCX, and plain text are extracted in-process. When a PDF has no embedded text layer, or the upload is a raster image (PNG/JPEG/WebP/TIFF), the worker calls the OCR sidecar (`POST /v1/extract`), which rasterizes PDF pages with Poppler and runs Tesseract.

There are no cross-plane SQL joins, foreign keys, or transactions. The application uses `user_id` as an opaque application-level key when it needs to combine usage and document stats.

## Tenancy

Free users resolve to the shared data pool. Premium users resolve to a dedicated data-plane database and bucket. This keeps free-tier costs low while giving premium users smaller indexes, more predictable search latency, and a smaller blast radius.

The `TenantResolver` is the sole bridge. It reads the tenant registry from the control plane and returns a `DataStore` for the correct data plane.

## Search

Keyword search uses PostgreSQL full-text search. Semantic search is wired through pgvector-compatible tables and the `LLMProvider` interface, with `noop`, Ollama, OpenAI, Anthropic, and custom providers available.

## Deliberately Out Of Scope

- Real payment processor integration
- Multi-user organizations
- OpenSearch sharding
- Dynamic Kubernetes operator for every premium tenant
