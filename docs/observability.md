# Observability

DocuMesh includes metrics, logs, traces, and dashboards from the first scaffold.

## Metrics

The API, worker, and provisioner expose Prometheus metrics:

- `http_requests_total`
- `http_request_duration_seconds`
- `documents_uploaded_total`
- `documents_processed_total`
- `search_requests_total`
- `queue_depth`
- `queue_jobs_processed_total`
- `llm_requests_total`
- `llm_request_duration_seconds`
- `db_connections_in_use`
- `tenant_resolver_duration_seconds`

The Kubernetes base scrapes pod annotations with Prometheus and includes a Grafana dashboard ConfigMap. A `ServiceMonitor` manifest is available for clusters that already run Prometheus Operator.

## Logs

All services log JSON to stdout using `log/slog` (12-factor). A Fluent Bit DaemonSet tails container logs in the `documesh` namespace, parses JSON, enriches records with Kubernetes metadata, and ships them to OpenSearch. OpenSearch Dashboards is exposed locally at `http://logs.documesh.local`.

### Pipeline

```text
App stdout (JSON) → Fluent Bit (tail + kubernetes filter + JSON parser) → OpenSearch → Dashboards
```

Indices use the `documesh-logs-*` pattern (daily rollover via Logstash format). An index template is applied on deploy (`opensearch-index-template` Job) with keyword mappings for correlation fields.

### Log field schema

| Field | Type | Source | Description |
|-------|------|--------|-------------|
| `@timestamp` | date | Fluent Bit | Ingest time (Logstash format) |
| `time` | string | slog JSON | Original log timestamp |
| `level` | keyword | slog JSON | `DEBUG`, `INFO`, `WARN`, `ERROR` |
| `msg` | text | slog JSON | Log message (e.g. `request`, `worker: job complete`) |
| `service.name` | keyword | slog JSON | Binary identity (`documesh-api`, `documesh-worker`, `documesh-provisioner`) |
| `service.version` | keyword | slog JSON | Build version from `-ldflags` |
| `deployment.environment` | keyword | slog JSON | `local`, `staging`, `production` |
| `request_id` | keyword | HTTP middleware | Per-request UUID; echoed as `X-Request-ID` |
| `trace_id` | keyword | OTel / worker job | Correlates logs with Jaeger traces |
| `method` | keyword | HTTP middleware | HTTP verb |
| `path` | keyword | HTTP middleware | Request path |
| `status` | integer | HTTP middleware | Response status code |
| `duration_ms` | long | HTTP middleware | Request duration in milliseconds |
| `tenant_id` | keyword | Worker / handlers | Tenant UUID for data-plane jobs |
| `document_id` | keyword | Worker / handlers | Document UUID |
| `user_id` | keyword | Handlers | Authenticated user UUID when present |
| `kubernetes.namespace_name` | keyword | Fluent Bit | Pod namespace |
| `kubernetes.pod_name` | keyword | Fluent Bit | Pod name |
| `kubernetes.container_name` | keyword | Fluent Bit | Container name |

### Querying in OpenSearch Dashboards

After `make deploy`, open `http://logs.documesh.local`. Create an index pattern for `documesh-logs-*` with `@timestamp` as the time field, then use Discover or Dev Tools.

Example queries (KQL in Discover or Lucene in Dev Tools):

| Goal | Query |
|------|-------|
| API 5xx errors | `service.name:documesh-api AND status:>=500` |
| Trace a request | `request_id:"<uuid-from-X-Request-ID>"` |
| Worker failures for a document | `service.name:documesh-worker AND document_id:"<uuid>" AND level:ERROR` |
| All logs for a tenant | `tenant_id:"<uuid>"` |
| Panics | `msg:"panic recovered"` |

Correlate with traces: copy `request_id` or `trace_id` from a log line, then search the same value in Jaeger (`http://jaeger.documesh.local`).

### Never log

Never log document contents, extracted text, JWTs, API keys, or encryption material. The HTTP logging middleware documents this policy in code.

### Production (managed Elastic / OpenSearch)

Do not run the in-cluster OpenSearch Deployment in production. Instead:

1. Provision managed OpenSearch (AWS OpenSearch Service) or Elastic Cloud.
2. Point the Fluent Bit `opensearch` output at the managed endpoint with TLS and credentials (via Kubernetes Secret + env vars or External Secrets).
3. Use IAM or API-key auth as required by the provider.
4. Set index lifecycle policies (hot/warm/delete) on `documesh-logs-*`.
5. Restrict Dashboards ingress behind SSO and TLS.

The `deploy/k8s/overlays/prod/` overlay scales API/worker replicas but does not include a local OpenSearch stack; wire Fluent Bit output in a prod-specific patch or ExternalSecret.

## Tracing

OpenTelemetry is wired through the HTTP middleware and can export to OTLP. The local overlay includes an OTel Collector and Jaeger. Production can point `OTLP_ENDPOINT` to Tempo, Jaeger, Honeycomb, or another compatible backend.

## Alerts

Recommended alerts:

- `HighErrorRate`: 5xx rate above 5% for 5 minutes.
- `QueueBacklog`: queue depth above 100 for 10 minutes.
- `LLMLatencyHigh`: p99 LLM latency above 30 seconds.
- `PostgresConnectionsHigh`: pool usage above 80%.
