#!/usr/bin/env python3
"""Validate checked-in OpenEDT observability assets."""

from __future__ import annotations

import json
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
DASHBOARD = ROOT / "deployments/observability/grafana/dashboards/openedt-api.json"
PROMETHEUS = ROOT / "deployments/observability/prometheus.yml"
ALERTS = ROOT / "deployments/observability/alerts.yml"
DATASOURCE = ROOT / "deployments/observability/grafana/provisioning/datasources/openedt-prometheus.yml"
DASHBOARD_PROVIDER = ROOT / "deployments/observability/grafana/provisioning/dashboards/openedt.yml"
COMPOSE_OVERRIDE = ROOT / "deployments/docker-compose/docker-compose.observability.yml"

REQUIRED_EXPRESSIONS = {
    "openedt_http_requests_total",
    "openedt_http_errors_total",
    "openedt_artifact_upload_bytes_total",
    "openedt_impact_analysis_duration_seconds_sum",
    "openedt_impact_analysis_duration_seconds_count",
    "openedt_baseline_creation_duration_seconds_sum",
    "openedt_baseline_creation_duration_seconds_count",
}


def main() -> int:
    dashboard = json.loads(DASHBOARD.read_text(encoding="utf-8"))
    if dashboard.get("uid") != "openedt-api-operations":
        raise SystemExit("dashboard uid mismatch")
    panels = dashboard.get("panels", [])
    if len(panels) < 6:
        raise SystemExit("dashboard must define at least six panels")
    expressions = "\n".join(
        target.get("expr", "")
        for panel in panels
        for target in panel.get("targets", [])
    )
    missing = sorted(metric for metric in REQUIRED_EXPRESSIONS if metric not in expressions)
    if missing:
        raise SystemExit("dashboard missing metric expressions: " + ", ".join(missing))
    for panel in panels:
        datasource = panel.get("datasource", {})
        if datasource.get("uid") != "openedt-prometheus":
            raise SystemExit(f"panel {panel.get('id')} does not use openedt-prometheus datasource")

    prometheus = PROMETHEUS.read_text(encoding="utf-8")
    require_text(prometheus, "job_name: openedt-api", PROMETHEUS)
    require_text(prometheus, "metrics_path: /metrics", PROMETHEUS)
    require_text(prometheus, "api:8080", PROMETHEUS)
    require_text(prometheus, "rule_files:", PROMETHEUS)
    require_text(prometheus, "/etc/prometheus/alerts.yml", PROMETHEUS)

    alerts = ALERTS.read_text(encoding="utf-8")
    for alert_name in [
        "OpenEDTAPIDown",
        "OpenEDTAPIErrorRateHigh",
        "OpenEDTImpactAnalysisSlow",
        "OpenEDTBaselineCreationSlow",
    ]:
        require_text(alerts, f"alert: {alert_name}", ALERTS)
    for metric in [
        "up{job=\"openedt-api\"}",
        "openedt_http_errors_total",
        "openedt_http_requests_total",
        "openedt_impact_analysis_duration_seconds_sum",
        "openedt_impact_analysis_duration_seconds_count",
        "openedt_baseline_creation_duration_seconds_sum",
        "openedt_baseline_creation_duration_seconds_count",
    ]:
        require_text(alerts, metric, ALERTS)
    require_text(alerts, "severity: critical", ALERTS)
    require_text(alerts, "severity: warning", ALERTS)

    datasource = DATASOURCE.read_text(encoding="utf-8")
    require_text(datasource, "uid: openedt-prometheus", DATASOURCE)
    require_text(datasource, "url: http://prometheus:9090", DATASOURCE)

    provider = DASHBOARD_PROVIDER.read_text(encoding="utf-8")
    require_text(provider, "path: /var/lib/grafana/dashboards", DASHBOARD_PROVIDER)

    compose = COMPOSE_OVERRIDE.read_text(encoding="utf-8")
    require_text(compose, "prometheus:", COMPOSE_OVERRIDE)
    require_text(compose, "grafana:", COMPOSE_OVERRIDE)
    require_text(compose, "../observability/prometheus.yml", COMPOSE_OVERRIDE)
    require_text(compose, "../observability/alerts.yml", COMPOSE_OVERRIDE)

    print("observability assets ok")
    return 0


def require_text(haystack: str, needle: str, path: Path) -> None:
    if needle not in haystack:
        raise SystemExit(f"{path} missing {needle!r}")


if __name__ == "__main__":
    raise SystemExit(main())
