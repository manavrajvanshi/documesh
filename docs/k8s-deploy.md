# Kubernetes Deployment

DocuMesh is Kubernetes-first. There is intentionally no Docker Compose path.

## Local Quickstart

```bash
make deploy
make clean      # when done — removes cluster and /etc/hosts entries
```

The local overlay deploys the same logical stack used in production, but with smaller resource requests. Services are reachable via ingress-nginx on port 80 using `*.documesh.local` hostnames (kind maps host port 80 to the cluster). `make deploy` installs the `/etc/hosts` entries; `make clean` removes them.

Easter eggs are disabled by default. To opt into them for a local demo, build and deploy with:

```bash
EASTER_EGGS_ENABLED=true make deploy
```

That builds the frontend with `VITE_EASTER_EGGS=true` and sets the backend `EASTER_EGGS_ENABLED` value in `app-config`.

## Layout

```text
deploy/k8s/base/
  control-plane/   postgres-control and control-plane secrets
  data-plane/      postgres-shared, postgres-dedicated-demo, MinIO
  app/             api, worker, provisioner, frontend, Redis, Ollama, OCR
  config/          app-config and llm-defaults ConfigMaps
  observability/   Prometheus, Grafana, OTel Collector, Fluent Bit, OpenSearch, Dashboards
```

## Configuration

Runtime configuration comes from ConfigMaps and Secrets:

- `app-config` controls server, billing, tenancy, feature flags, and observability.
- `llm-defaults` controls default LLM provider and model names.
- `postgres-control-credentials`, `postgres-shared-credentials`, and `postgres-dedicated-demo-credentials` provide plane-specific DSNs.
- `app-secrets` holds `JWT_SECRET` and `ENCRYPTION_KEY`.

Do not commit real secrets. The checked-in Secret manifests are local templates only.

## Migration Jobs

Run migrations independently when you need to re-run them without a full deploy:

```bash
make migrate
```

This applies independent jobs for:

- `migrate-control` against `postgres-control`.
- `migrate-dataplane-shared` against the shared data-plane Postgres.
- `migrate-dataplane-dedicated-demo` against the static premium demo Postgres.

The provisioner uses the same data-plane migration binary for future dedicated tenants.

## Local Access (Ingress)

| Host | Service |
|------|---------|
| `documesh.local` | Frontend (`/`) and API (`/api`) |
| `grafana.documesh.local` | Grafana (local overlay) |
| `minio.documesh.local` | MinIO console (local overlay) |
| `jaeger.documesh.local` | Jaeger UI (local overlay) |
| `logs.documesh.local` | OpenSearch Dashboards (local overlay) |

`make deploy` adds the required `/etc/hosts` entries. The kind cluster config maps host ports 80/443 to ingress-nginx.

## Production Checklist

- Replace template Secrets with Sealed Secrets or External Secrets Operator.
- Use managed Postgres for control and data planes.
- Enable Ingress TLS via cert-manager.
- Enable HPA for API and worker.
- Add backups for Postgres and MinIO/S3.
- Enable NetworkPolicy between control/data/app namespaces.
- Point `OTLP_ENDPOINT` to the production collector.
