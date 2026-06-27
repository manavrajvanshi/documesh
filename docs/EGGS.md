# Easter Eggs

This file spoils the jokes. You were warned.

All runtime eggs are opt-in. Set `EASTER_EGGS_ENABLED=true` for backend/API behavior and build the frontend with `VITE_EASTER_EGGS=true` (or run `EASTER_EGGS_ENABLED=true make deploy` for the local K8s path).

## Codenames

- API server: `PaperTrail`
- Worker: `UnstructureYourHeart`
- Provisioner: `MovingDay`
- TenantResolver: `Bouncer`
- Shared Postgres: `ThePile`
- Dedicated Postgres: `TheVelvetRope`
- Redis queue: `InboxZeroNever`
- MinIO: `TheCloset`
- Semantic search: `NeedleInAHaystack`
- Redaction UI: `RedactOrDieTrying`

## Hidden API Bits

- `GET /api/v1/yeet` returns a document-processing one-liner when easter eggs are enabled.
- `X-Paper-Trail: true` on `GET /api/v1/healthz` or readiness adds a tiny mood field.
- `GET /api/v1/search?q=chaos` returns `README.md (emotionally)` when easter eggs are enabled.
- Uploading `definitely-not-a-virus.pdf` may earn a suspicious vibe check.

## UI Bits

- Dashboard Konami code shows fake premium confetti.
- Empty states reference `misc_final_FINAL_v2(1).pdf`.
- The search placeholder rotates between mildly haunted document jokes.

## Rules

The jokes never change auth, billing, data isolation, or production resource names.
