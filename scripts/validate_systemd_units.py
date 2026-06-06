#!/usr/bin/env python3
"""Validate checked-in systemd unit templates."""

from __future__ import annotations

from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SYSTEMD_DIR = ROOT / "deployments/systemd"
SERVICE = SYSTEMD_DIR / "openedt-backup.service"
TIMER = SYSTEMD_DIR / "openedt-backup.timer"
ENV_EXAMPLE = SYSTEMD_DIR / "openedt-backup.env.example"
PARSER_SERVICE = SYSTEMD_DIR / "openedt-parser-worker.service"
PARSER_ENV_EXAMPLE = SYSTEMD_DIR / "openedt-parser-worker.env.example"


def main() -> int:
    service = read(SERVICE)
    timer = read(TIMER)
    env_example = read(ENV_EXAMPLE)
    parser_service = read(PARSER_SERVICE)
    parser_env_example = read(PARSER_ENV_EXAMPLE)

    require("[Service]" in service, "backup service missing [Service]")
    require("Type=oneshot" in service, "backup service must be oneshot")
    require("EnvironmentFile=-/etc/openedt/openedt-backup.env" in service, "backup service missing env file")
    require("scripts/openedt_scheduled_backup.py run" in service, "backup service missing scheduled wrapper")
    require("NoNewPrivileges=true" in service, "backup service missing NoNewPrivileges")

    require("[Timer]" in timer, "backup timer missing [Timer]")
    require("OnCalendar=" in timer, "backup timer missing OnCalendar")
    require("Persistent=true" in timer, "backup timer must be persistent")
    require("RandomizedDelaySec=" in timer, "backup timer missing randomized delay")
    require("WantedBy=timers.target" in timer, "backup timer missing install target")

    for key in [
        "OPENEDT_BACKUP_COMPOSE_FILE=",
        "OPENEDT_BACKUP_OUTPUT_DIR=",
        "OPENEDT_BACKUP_RETENTION_DAYS=",
    ]:
        require(key in env_example, f"env example missing {key}")

    require("[Service]" in parser_service, "parser worker service missing [Service]")
    require("EnvironmentFile=/etc/openedt/openedt-parser-worker.env" in parser_service, "parser worker missing env file")
    require("ExecStart=/opt/openedt/bin/openedt-worker" in parser_service, "parser worker missing ExecStart")
    require("User=openedt-worker" in parser_service, "parser worker must use dedicated user")
    require("SupplementaryGroups=docker" in parser_service, "parser worker must explicitly declare Docker group access")
    require("NoNewPrivileges=true" in parser_service, "parser worker missing NoNewPrivileges")
    require("ProtectSystem=full" in parser_service, "parser worker missing ProtectSystem")
    require("ReadWritePaths=/var/lib/openedt/parser-worker" in parser_service, "parser worker must write only to parser state directory")
    require("PrivateTmp=true" not in parser_service, "parser worker must not use PrivateTmp because Docker needs host-visible paths")
    require("WantedBy=multi-user.target" in parser_service, "parser worker missing install target")

    for key in [
        "DATABASE_URL=",
        "OPENEDT_WORKER_ID=",
        "TMPDIR=/var/lib/openedt/parser-worker/tmp",
        "OPENEDT_PARSER_DOCKER_BINARY=",
        "OPENEDT_PARSER_IMAGE=",
        "OPENEDT_PARSER_ALLOWED_IMAGES=",
        "OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=true",
        "OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE=true",
        "OPENEDT_PARSER_PLUGIN_ROOTS=",
    ]:
        require(key in parser_env_example, f"parser env example missing {key}")

    print("systemd units ok")
    return 0


def read(path: Path) -> str:
    require(path.exists(), f"missing {path}")
    return path.read_text(encoding="utf-8")


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    raise SystemExit(main())
