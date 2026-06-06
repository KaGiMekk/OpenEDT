#!/usr/bin/env python3
"""Validate checked-in OpenEDT backup policy examples."""

from __future__ import annotations

import argparse
import json
import re
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
POLICY_DIR = ROOT / "deployments/backup-policies"
POLICY_VERSION = "openedt.backup_policy.v1"

VALID_FREQUENCIES = {"daily", "weekly", "monthly", "quarterly"}
REQUIRED_RESTORE_CHECKS = {"backup_validate", "restore_dry_run", "isolated_restore", "healthz", "record_duration"}
REQUIRED_DATA_INCLUDES = {"postgres_database", "object_storage", "compose_snapshot"}
TOP_LEVEL_KEYS = {
    "policy_version", "name", "description", "deployment", "objectives", "schedule",
    "encryption", "offsite", "restore_drill", "data_scope",
}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", nargs="*", help="Policy JSON files. Defaults to deployments/backup-policies/*.json.")
    args = parser.parse_args(argv)
    paths = [Path(path) for path in args.paths] if args.paths else sorted(POLICY_DIR.glob("*.json"))
    require(paths, "no backup policy files found")
    seen_names: set[str] = set()
    for path in paths:
        policy = load_policy(path)
        validate_policy(path, policy)
        name = policy["name"]
        require(name not in seen_names, f"{path}: duplicate policy name {name!r}")
        seen_names.add(name)
    print(f"backup policies ok: {len(paths)}")
    return 0


def load_policy(path: Path) -> dict[str, Any]:
    require(path.exists(), f"missing policy file {path}")
    try:
        loaded = json.loads(path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        raise SystemExit(f"{path}: invalid JSON: {exc}") from exc
    require(isinstance(loaded, dict), f"{path}: policy must be an object")
    return loaded


def validate_policy(path: Path, policy: dict[str, Any]) -> None:
    unknown = sorted(set(policy) - TOP_LEVEL_KEYS)
    require(not unknown, f"{path}: unknown top-level keys {unknown}")
    for key in TOP_LEVEL_KEYS:
        require(key in policy, f"{path}: missing {key}")
    require(policy["policy_version"] == POLICY_VERSION, f"{path}: policy_version must be {POLICY_VERSION}")
    require_string(policy["name"], f"{path}: name")
    require_string(policy["description"], f"{path}: description")
    validate_deployment(path, require_dict(policy["deployment"], f"{path}: deployment"))
    validate_objectives(path, require_dict(policy["objectives"], f"{path}: objectives"))
    validate_schedule(path, require_dict(policy["schedule"], f"{path}: schedule"), policy["objectives"])
    validate_encryption(path, require_dict(policy["encryption"], f"{path}: encryption"))
    validate_offsite(path, require_dict(policy["offsite"], f"{path}: offsite"))
    validate_restore_drill(path, require_dict(policy["restore_drill"], f"{path}: restore_drill"))
    validate_data_scope(path, require_dict(policy["data_scope"], f"{path}: data_scope"))


def validate_deployment(path: Path, deployment: dict[str, Any]) -> None:
    require(deployment.get("type") == "docker_compose", f"{path}: deployment.type must be docker_compose")
    compose_file = require_string(deployment.get("compose_file"), f"{path}: deployment.compose_file")
    require(compose_file.endswith(".yml") or compose_file.endswith(".yaml"), f"{path}: compose_file must reference a Compose YAML file")
    production = require_project_name(deployment.get("production_project_name"), f"{path}: deployment.production_project_name")
    drill = require_project_name(deployment.get("drill_project_name"), f"{path}: deployment.drill_project_name")
    require(production != drill, f"{path}: drill_project_name must differ from production_project_name")
    require("drill" in drill.lower(), f"{path}: drill_project_name should make the restore target obvious")


def validate_objectives(path: Path, objectives: dict[str, Any]) -> None:
    rpo = require_positive_int(objectives.get("rpo_hours"), f"{path}: objectives.rpo_hours")
    rto = require_positive_int(objectives.get("rto_hours"), f"{path}: objectives.rto_hours")
    require(rpo <= 72, f"{path}: rpo_hours should be 72 or less for useful engineering recovery")
    require(rto <= 24, f"{path}: rto_hours should be 24 or less for useful engineering recovery")


def validate_schedule(path: Path, schedule: dict[str, Any], objectives: dict[str, Any]) -> None:
    frequency = require_string(schedule.get("frequency"), f"{path}: schedule.frequency")
    require(frequency in VALID_FREQUENCIES, f"{path}: unsupported backup frequency {frequency!r}")
    retention_days = require_positive_int(schedule.get("retention_days"), f"{path}: schedule.retention_days")
    rpo_hours = require_positive_int(objectives.get("rpo_hours"), f"{path}: objectives.rpo_hours")
    require(retention_days * 24 >= rpo_hours, f"{path}: retention must cover at least one RPO window")
    window = require_string(schedule.get("backup_window_local"), f"{path}: schedule.backup_window_local")
    require(re.fullmatch(r"[0-2][0-9]:[0-5][0-9]", window), f"{path}: backup_window_local must look like HH:MM")
    require(isinstance(schedule.get("run_before_migrations"), bool), f"{path}: schedule.run_before_migrations must be boolean")


def validate_encryption(path: Path, encryption: dict[str, Any]) -> None:
    required = encryption.get("required")
    require(isinstance(required, bool), f"{path}: encryption.required must be boolean")
    method = require_string(encryption.get("method"), f"{path}: encryption.method")
    require(method in {"age", "operator_managed"}, f"{path}: unsupported encryption.method {method!r}")
    if required:
        require_string(encryption.get("recipient_env"), f"{path}: encryption.recipient_env")


def validate_offsite(path: Path, offsite: dict[str, Any]) -> None:
    required = offsite.get("required")
    require(isinstance(required, bool), f"{path}: offsite.required must be boolean")
    copies = require_positive_int(offsite.get("minimum_copies"), f"{path}: offsite.minimum_copies")
    if required:
        require(copies >= 1, f"{path}: required offsite policy must keep at least one copy")
    require_string(offsite.get("target"), f"{path}: offsite.target")


def validate_restore_drill(path: Path, restore_drill: dict[str, Any]) -> None:
    frequency = require_string(restore_drill.get("frequency"), f"{path}: restore_drill.frequency")
    require(frequency in {"monthly", "quarterly"}, f"{path}: restore drills must be monthly or quarterly")
    checks = set(require_string_list(restore_drill.get("minimum_checks"), f"{path}: restore_drill.minimum_checks"))
    missing = sorted(REQUIRED_RESTORE_CHECKS - checks)
    require(not missing, f"{path}: restore_drill.minimum_checks missing {missing}")


def validate_data_scope(path: Path, data_scope: dict[str, Any]) -> None:
    includes = set(require_string_list(data_scope.get("includes"), f"{path}: data_scope.includes"))
    missing = sorted(REQUIRED_DATA_INCLUDES - includes)
    require(not missing, f"{path}: data_scope.includes missing {missing}")
    require_string_list(data_scope.get("excludes"), f"{path}: data_scope.excludes")


def require_dict(value: Any, label: str) -> dict[str, Any]:
    require(isinstance(value, dict), f"{label} must be an object")
    return value


def require_string(value: Any, label: str) -> str:
    require(isinstance(value, str) and value.strip() != "", f"{label} must be a non-empty string")
    return value.strip()


def require_project_name(value: Any, label: str) -> str:
    name = require_string(value, label)
    require(re.fullmatch(r"[a-z0-9][a-z0-9_-]{1,62}", name), f"{label} must be a Docker Compose project name")
    return name


def require_positive_int(value: Any, label: str) -> int:
    require(isinstance(value, int) and value > 0, f"{label} must be a positive integer")
    return value


def require_string_list(value: Any, label: str) -> list[str]:
    require(isinstance(value, list) and value, f"{label} must be a non-empty array")
    out: list[str] = []
    for index, item in enumerate(value):
        out.append(require_string(item, f"{label}[{index}]"))
    require(len(out) == len(set(out)), f"{label} must not contain duplicates")
    return out


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    raise SystemExit(main())
