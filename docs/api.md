# API Guide

Base path: `/api/v1`

All responses use JSON. Errors use:

```json
{
  "error": {
    "code": "BAD_REQUEST",
    "message": "invalid request body"
  }
}
```

## Auth

- `POST /auth/register`
- `POST /auth/login`
- `POST /auth/refresh`
- `GET /auth/oauth/{provider}/start`
- `GET /auth/oauth/{provider}/callback`

Use `Authorization: Bearer <access_token>` for protected endpoints.

## Documents

- `POST /documents` multipart field `file`
- `GET /documents`
- `GET /documents/{id}`
- `DELETE /documents/{id}`

Uploads store the blob in the data-plane object store, insert metadata in the data-plane database, increment control-plane usage, and enqueue a worker job.

## Search

- `GET /search?q=invoice` — runs keyword full-text search and semantic vector search in parallel
- `GET /search?q=vendor&min_rank=0.52` — optional minimum cosine similarity for semantic hits (0–1)

Both result sets are returned separately as `keyword_results` and `semantic_results`. Semantic results exclude documents already matched by keyword search in the UI. Free-tier users receive keyword results only; semantic search requires premium.

Search is tenant-routed. Free users search the shared pool; premium users search their dedicated data plane.

## Redaction

- `GET /documents/{id}/redaction`
- `PUT /documents/{id}/redaction`

## Settings, Billing, Stats

- `GET /users/me/llm-settings`
- `PUT /users/me/llm-settings`
- `GET /users/me/plan`
- `POST /billing/upgrade`
- `GET /users/me/tenant`
- `GET /users/me/stats`

The full machine-readable contract lives in `backend/api/openapi.yaml`.
