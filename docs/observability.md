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

All services log JSON to stdout using `log/slog`. Request logs include `request_id`, method, path, status, and duration. Worker logs include `tenant_id`, `document_id`, and processing stage.

Never log document contents, extracted text, JWTs, or API keys.

## Tracing

OpenTelemetry is wired through the HTTP middleware and can export to OTLP. The local overlay includes an OTel Collector and Jaeger. Production can point `OTLP_ENDPOINT` to Tempo, Jaeger, Honeycomb, or another compatible backend.

## Alerts

Recommended alerts:

- `HighErrorRate`: 5xx rate above 5% for 5 minutes.
- `QueueBacklog`: queue depth above 100 for 10 minutes.
- `LLMLatencyHigh`: p99 LLM latency above 30 seconds.
- `PostgresConnectionsHigh`: pool usage above 80%.
