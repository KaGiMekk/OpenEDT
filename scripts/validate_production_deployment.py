#!/usr/bin/env python3
"""Validate the production Docker Compose contract without starting containers."""

from __future__ import annotations

import json
import subprocess
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
COMPOSE_FILE = ROOT / "deployments/docker-compose/docker-compose.production.yml"
ENV_FILE = ROOT / "deployments/docker-compose/production.env.example"
CADDYFILE = ROOT / "deployments/docker-compose/Caddyfile"


def main() -> int:
    result = subprocess.run(
        [
            "docker",
            "compose",
            "--env-file",
            str(ENV_FILE),
            "-f",
            str(COMPOSE_FILE),
            "config",
            "--format",
            "json",
        ],
        cwd=ROOT,
        check=False,
        capture_output=True,
        text=True,
    )
    require(result.returncode == 0, result.stderr.strip() or "docker compose config failed")
    config = require_dict(json.loads(result.stdout), "compose config")
    services = require_dict(config.get("services"), "compose services")
    require(set(services) == {"postgres", "minio", "api", "worker", "web", "caddy"}, "production service set mismatch")

    for name in ["postgres", "minio", "api", "worker", "web"]:
        service = require_dict(services.get(name), f"service {name}")
        require(not service.get("ports"), f"{name} must not publish host ports")

    api = require_dict(services["api"], "api service")
    api_env = require_dict(api.get("environment"), "api environment")
    require(api_env.get("OPENEDT_AUTH_MODE") == "oidc", "production API must require OIDC")
    require(str(api_env.get("OPENEDT_CORS_ALLOWED_ORIGINS", "")).startswith("https://"), "production CORS origin must use HTTPS")
    require(api_env.get("OPENEDT_ARTIFACT_STORAGE_BACKEND") == "s3", "production API must use S3 storage")
    require(int(api_env.get("OPENEDT_RATE_LIMIT_REQUESTS", 0)) > 0, "production API rate limit must be enabled")
    require(api_env.get("OPENEDT_RATE_LIMIT_WINDOW"), "production API rate limit window is required")
    require(api_env.get("OPENEDT_TRUST_PROXY_HEADERS") == "true", "production API must trust the private Caddy proxy headers")

    worker = require_dict(services["worker"], "worker service")
    worker_env = require_dict(worker.get("environment"), "worker environment")
    require(worker_env.get("OPENEDT_WORKER_JOB_TYPES") == "webhook.deliver", "Compose worker must not claim parser jobs")

    web = require_dict(services["web"], "web service")
    web_build = require_dict(web.get("build"), "web build")
    web_args = require_dict(web_build.get("args"), "web build args")
    require(str(web_args.get("VITE_OPENEDT_API_URL", "")).startswith("https://"), "web API URL must use HTTPS")
    require(web_args.get("VITE_OPENEDT_OIDC_CLIENT_ID"), "web OIDC client ID is required")

    caddy = require_dict(services["caddy"], "caddy service")
    published = {(port.get("published"), port.get("protocol")) for port in require_list(caddy.get("ports"), "caddy ports")}
    require(("80", "tcp") in published, "Caddy must publish TCP port 80")
    require(("443", "tcp") in published, "Caddy must publish TCP port 443")
    require(("443", "udp") in published, "Caddy must publish UDP port 443")

    caddy_text = CADDYFILE.read_text(encoding="utf-8")
    for needle in ["{$OPENEDT_DOMAIN}", "Strict-Transport-Security", "reverse_proxy web:8080", "max_size 550MB"]:
        require(needle in caddy_text, f"Caddyfile missing {needle!r}")

    print("production deployment config ok")
    return 0


def require_dict(value: Any, label: str) -> dict[str, Any]:
    require(isinstance(value, dict), f"{label} must be an object")
    return value


def require_list(value: Any, label: str) -> list[dict[str, Any]]:
    require(isinstance(value, list), f"{label} must be a list")
    for item in value:
        require(isinstance(item, dict), f"{label} entries must be objects")
    return value


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    raise SystemExit(main())
