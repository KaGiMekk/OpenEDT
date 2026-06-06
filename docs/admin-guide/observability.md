# Observability

OpenEDT exposes Prometheus-compatible API metrics from:

```bash
GET /metrics
```

The endpoint currently reports:

- HTTP request counts by method, route, and status.
- HTTP request duration sum/count by method, route, and status.
- HTTP error counts.
- Accepted artifact upload bytes.
- Impact-analysis duration sum/count.
- Baseline-creation duration sum/count.

## Optional Compose Stack

Start the normal stack with Prometheus and Grafana:

```bash
docker compose \
  -f deployments/docker-compose/docker-compose.yml \
  -f deployments/docker-compose/docker-compose.observability.yml \
  up --build
```

Prometheus is available at:

```text
http://localhost:9090
```

Grafana is available at:

```text
http://localhost:3000
```

The development credentials are:

```text
username: openedt
password: openedt_dev
```

Replace these credentials before using the stack outside local development.

The provisioned dashboard is `OpenEDT / OpenEDT API Operations`. It includes request rate, error rate, upload throughput, impact-analysis latency, baseline-creation latency, and route-level request rate panels.

The Compose observability stack also loads Prometheus alert rules from:

```text
deployments/observability/alerts.yml
```

The checked-in rules cover API scrape availability, elevated API error rate, slow impact analysis, and slow baseline creation. They are intended as a production starting point; adjust thresholds to match the deployment's SLOs before routing pages.

## Production Notes

- Expose `/metrics`, Prometheus, and Grafana only on trusted networks or behind an authenticated reverse proxy.
- Treat Grafana credentials as secrets and rotate them before production use.
- Keep dashboard JSON in source control with the metrics it depends on.
- Review the checked-in alert rules and connect Prometheus to the deployment's alert routing system.
- Retain Prometheus data according to the deployment's audit and incident-response needs.

## Validation

The observability assets are validated by:

```bash
python scripts/validate_observability.py
docker compose \
  -f deployments/docker-compose/docker-compose.yml \
  -f deployments/docker-compose/docker-compose.observability.yml \
  config
```
