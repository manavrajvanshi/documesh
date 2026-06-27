# Development

## Backend

```bash
cd backend
go test ./...
go vet ./...
```

The backend uses Go stdlib routing (`net/http.ServeMux`) and plain middleware functions. Control-plane code lives under `internal/controlplane`; data-plane code lives under `internal/dataplane`; `internal/tenancy` is the only bridge.

## Frontend

```bash
cd frontend
npm install
npm run dev
npm run build
```

The frontend is a Vite React app with simple pages for auth, dashboard, upload, document details, search, settings, and billing.

## Kubernetes

Use the local overlay for end-to-end testing:

```bash
make deploy
make clean      # removes cluster and /etc/hosts entries when done
```

## Testing Philosophy

Tests focus on boundaries that matter:

- Plane separation between control and data stores
- IDOR-safe document access
- Storage key prefix isolation
- Tenant routing
- UI smoke tests for core workflows
