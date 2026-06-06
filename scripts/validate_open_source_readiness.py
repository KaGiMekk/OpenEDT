#!/usr/bin/env python3
"""Validate OpenEDT open-source release readiness metadata."""

from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]

REQUIRED_FILES = {
    "README.md": ["OpenEDT", "Local Development", "License", "Apache-2.0"],
    "LICENSE": ["Apache License", "Version 2.0"],
    "NOTICE": ["OpenEDT", "OpenEDT contributors", "Apache License"],
    "CONTRIBUTING.md": ["Development Workflow", "Engineering Standards", "Apache-2.0"],
    "SECURITY.md": ["Reporting a Vulnerability", "Security Scope", "Supported Versions"],
    "GOVERNANCE.md": ["Decision Process", "Maintainer Responsibilities"],
    "CODE_OF_CONDUCT.md": ["Our Pledge", "Expected Behavior", "Enforcement"],
    "ROADMAP.md": ["v0.1 Developer Preview", "v1.0 Production MVP"],
    "docs/RELEASE_CHECKLIST.md": ["Validation Gate", "Operational Evidence", "Contract Review"],
    ".github/PULL_REQUEST_TEMPLATE.md": ["Summary", "Verification", "Contract and Security Review"],
    ".github/ISSUE_TEMPLATE/bug_report.md": ["Bug report", "Reproduction steps", "Environment"],
    ".github/ISSUE_TEMPLATE/feature_request.md": ["Feature request", "Problem", "Proposed solution"],
    ".github/workflows/ci.yml": ["Go tests", "Go vet", "Web build", "Open source readiness"],
    ".github/workflows/security.yml": ["govulncheck", "npm audit", "trivy-action", "codeql-action"],
    ".github/dependabot.yml": ["gomod", "npm", "github-actions", "docker", "docker-compose"],
    "deployments/docker-compose/docker-compose.production.yml": ["OPENEDT_AUTH_MODE: oidc", "caddy", "webhook.deliver"],
    "deployments/docker-compose/Caddyfile": ["Strict-Transport-Security", "reverse_proxy web:8080"],
    "deployments/docker-compose/production.env.example": ["OPENEDT_DOMAIN", "OPENEDT_OIDC_CLIENT_ID"],
    "scripts/validate_production_deployment.py": ["production deployment config ok", "OPENEDT_WORKER_JOB_TYPES"],
}

REQUIRED_README_LINKS = [
    "docs/admin-guide/backup-restore.md",
    "docs/admin-guide/parser-sandbox.md",
    "docs/admin-guide/performance.md",
    "docs/admin-guide/observability.md",
    "docs/architecture/contract-policy.md",
]


def main() -> int:
    validate_required_files()
    validate_readme_links()
    validate_go_module()
    validate_web_package()
    validate_ci_wiring()
    validate_security_automation()
    print("open-source readiness ok")
    return 0


def validate_required_files() -> None:
    for relative, needles in REQUIRED_FILES.items():
        path = ROOT / relative
        require(path.exists(), f"missing {relative}")
        text = path.read_text(encoding="utf-8")
        require(text.strip(), f"{relative} is empty")
        for needle in needles:
            require(needle in text, f"{relative} missing {needle!r}")


def validate_readme_links() -> None:
    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    for relative in REQUIRED_README_LINKS:
        require(relative in readme, f"README.md should link {relative}")
        require((ROOT / relative).exists(), f"README.md links missing file {relative}")


def validate_go_module() -> None:
    go_mod = (ROOT / "go.mod").read_text(encoding="utf-8")
    require(go_mod.startswith("module github.com/openedt/openedt\n"), "go.mod module path should be github.com/openedt/openedt")
    require("\ngo 1.26.0\n" in go_mod, "go.mod should declare Go 1.26.0")
    require("\ntoolchain go1.26.4\n" in go_mod, "go.mod should pin the Go 1.26.4 toolchain")


def validate_web_package() -> None:
    package = read_json(ROOT / "apps/web/package.json")
    lock = read_json(ROOT / "apps/web/package-lock.json")
    require(package.get("name") == "@openedt/web", "apps/web package name mismatch")
    require(package.get("license") == "Apache-2.0", "apps/web package must declare Apache-2.0 license")
    repository = require_dict(package.get("repository"), "apps/web package repository")
    require(repository.get("type") == "git", "apps/web repository.type must be git")
    require("github.com/openedt/openedt" in str(repository.get("url", "")), "apps/web repository URL mismatch")
    require(repository.get("directory") == "apps/web", "apps/web repository.directory mismatch")
    lock_root = require_dict(require_dict(lock.get("packages"), "package-lock packages").get(""), "package-lock root package")
    require(lock_root.get("license") == "Apache-2.0", "package-lock root must mirror Apache-2.0 license")


def validate_ci_wiring() -> None:
    ci = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
    required_commands = [
        "go test ./...",
        "go vet ./...",
        "npm run build",
        "python scripts/validate_open_source_readiness.py",
        "python scripts/validate_contracts.py",
        "python scripts/validate_demo_dataset.py",
        "python scripts/validate_parsers.py",
        "python scripts/validate_observability.py",
        "python scripts/openedt_api_performance_drill.py self-test",
        "python scripts/openedt_backup.py self-test",
        "python scripts/openedt_scheduled_backup.py self-test",
        "python scripts/validate_backup_policies.py",
        "python scripts/openedt_restore_drill.py self-test",
        "python scripts/validate_systemd_units.py",
        "python scripts/validate_production_deployment.py",
    ]
    for command in required_commands:
        require(command in ci, f"CI missing {command!r}")
    validate_pinned_actions(ci, ".github/workflows/ci.yml")


def validate_security_automation() -> None:
    security = (ROOT / ".github/workflows/security.yml").read_text(encoding="utf-8")
    required_security = [
        "go-version: \"1.26.4\"",
        "GOTOOLCHAIN: local",
        "govulncheck@v1.3.0",
        "govulncheck\" ./...",
        "npm audit --audit-level=high",
        "scanners: vuln,secret",
        "scan-type: config",
        "fail-on-severity: high",
        "queries: security-extended",
    ]
    for needle in required_security:
        require(needle in security, f"security workflow missing {needle!r}")
    validate_pinned_actions(security, ".github/workflows/security.yml")

    dependabot = (ROOT / ".github/dependabot.yml").read_text(encoding="utf-8")
    for ecosystem in ["gomod", "npm", "github-actions", "docker", "docker-compose"]:
        require(f"package-ecosystem: {ecosystem}" in dependabot, f"Dependabot missing {ecosystem!r} updates")
    for directory in [
        "/apps/api",
        "/apps/worker",
        "/apps/cli",
        "/apps/web",
        "/deployments/minio",
        "/deployments/docker-compose",
    ]:
        require(f"directory: {directory}" in dependabot, f"Dependabot missing directory {directory!r}")


def validate_pinned_actions(workflow: str, label: str) -> None:
    references = re.findall(r"^\s*-\s*uses:\s*[^@\s]+@([^\s#]+)", workflow, flags=re.MULTILINE)
    require(references, f"{label} should use at least one action")
    for reference in references:
        require(re.fullmatch(r"[0-9a-f]{40}", reference) is not None, f"{label} action is not pinned to a full commit SHA: {reference}")


def read_json(path: Path) -> dict[str, Any]:
    try:
        loaded = json.loads(path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        raise SystemExit(f"{path}: invalid JSON: {exc}") from exc
    return require_dict(loaded, str(path))


def require_dict(value: Any, label: str) -> dict[str, Any]:
    require(isinstance(value, dict), f"{label} must be an object")
    return value


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    raise SystemExit(main())
