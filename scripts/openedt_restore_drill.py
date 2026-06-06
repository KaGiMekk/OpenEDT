#!/usr/bin/env python3
"""Plan and run isolated OpenEDT restore drills."""

from __future__ import annotations

import argparse
import json
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import validate_backup_policies


ROOT = Path(__file__).resolve().parents[1]
BACKUP_HELPER = ROOT / "scripts/openedt_backup.py"
DEFAULT_POLICY = ROOT / "deployments/backup-policies/sme-single-server.json"


@dataclass(frozen=True)
class DrillConfig:
    policy_path: Path
    backup_path: Path
    compose_file: Path
    production_project_name: str
    drill_project_name: str
    api_url: str
    output_report: Path | None
    run_restore: bool
    skip_health_check: bool


@dataclass(frozen=True)
class DrillStep:
    name: str
    command: list[str] | None = None
    note: str = ""
    destructive: bool = False


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="command", required=True)

    plan_parser = subcommands.add_parser("plan", help="Print an isolated restore-drill plan.")
    add_drill_args(plan_parser)

    run_parser = subcommands.add_parser("run", help="Run validation, dry-run restore, and optionally the isolated restore.")
    add_drill_args(run_parser)
    run_parser.add_argument(
        "--confirm-isolated-restore",
        action="store_true",
        help="Actually restore into the drill Compose project. Without this, run stops after validation and dry-run planning.",
    )

    subcommands.add_parser("self-test", help="Validate policy loading and restore-drill command construction without Docker.")

    args = parser.parse_args(argv)
    if args.command == "self-test":
        return self_test()
    config = read_config(args, run_restore=getattr(args, "confirm_isolated_restore", False))
    plan = build_plan(config)
    if args.command == "plan":
        print_plan(config, plan)
        return 0
    if args.command == "run":
        return run_drill(config, plan)
    parser.error("unknown command")
    return 2


def add_drill_args(parser: argparse.ArgumentParser) -> None:
    parser.add_argument("--policy", default=str(DEFAULT_POLICY), help="Backup policy JSON file.")
    parser.add_argument("--backup", required=True, help="Plain backup archive to validate and restore. Decrypt .age files first.")
    parser.add_argument("--compose-file", default="", help="Override policy compose file.")
    parser.add_argument("--production-project-name", default="", help="Override policy production Compose project name.")
    parser.add_argument("--drill-project-name", default="", help="Override policy drill Compose project name.")
    parser.add_argument("--api-url", default="http://localhost:8080", help="API URL for post-restore health check.")
    parser.add_argument("--output-report", default="", help="Optional JSON report path.")
    parser.add_argument("--skip-health-check", action="store_true", help="Do not call /healthz after an executed restore.")


def read_config(args: argparse.Namespace, run_restore: bool) -> DrillConfig:
    policy_path = Path(args.policy)
    policy = validate_backup_policies.load_policy(policy_path)
    validate_backup_policies.validate_policy(policy_path, policy)
    deployment = policy["deployment"]

    compose_file = Path(args.compose_file or deployment["compose_file"])
    production_project_name = args.production_project_name or deployment["production_project_name"]
    drill_project_name = args.drill_project_name or deployment["drill_project_name"]
    require(production_project_name != drill_project_name, "drill project name must differ from production project name")
    require("drill" in drill_project_name.lower(), "drill project name must clearly identify the restore target")

    return DrillConfig(
        policy_path=policy_path,
        backup_path=Path(args.backup),
        compose_file=compose_file,
        production_project_name=production_project_name,
        drill_project_name=drill_project_name,
        api_url=args.api_url.rstrip("/"),
        output_report=Path(args.output_report) if args.output_report else None,
        run_restore=run_restore,
        skip_health_check=args.skip_health_check,
    )


def build_plan(config: DrillConfig) -> list[DrillStep]:
    return [
        DrillStep(
            name="Validate backup policy",
            command=[sys.executable, str(ROOT / "scripts/validate_backup_policies.py"), str(config.policy_path)],
        ),
        DrillStep(
            name="Validate backup archive",
            command=[sys.executable, str(BACKUP_HELPER), "validate", "--input", str(config.backup_path)],
        ),
        DrillStep(
            name="Review isolated restore plan",
            command=restore_command(config, dry_run=True),
        ),
        DrillStep(
            name="Restore into isolated drill project",
            command=restore_command(config, dry_run=False),
            destructive=True,
            note="Only runs with --confirm-isolated-restore.",
        ),
        DrillStep(
            name="Check restored API health",
            command=None,
            note=f"GET {config.api_url}/healthz after the drill stack is serving the restored project.",
        ),
        DrillStep(
            name="Record drill evidence",
            command=None,
            note="Record duration, backup timestamp, operator, manual checks, and any recovery notes.",
        ),
    ]


def restore_command(config: DrillConfig, dry_run: bool) -> list[str]:
    command = [
        sys.executable,
        str(BACKUP_HELPER),
        "restore",
        "--compose-file",
        str(config.compose_file),
        "--project-name",
        config.drill_project_name,
        "--input",
        str(config.backup_path),
    ]
    if dry_run:
        command.append("--dry-run")
    else:
        command.append("--confirm-destroy-existing")
    return command


def run_drill(config: DrillConfig, plan: list[DrillStep]) -> int:
    started = time.perf_counter()
    executed: list[dict[str, Any]] = []
    for step in plan:
        if step.command is None:
            continue
        if step.destructive and not config.run_restore:
            executed.append({"name": step.name, "status": "skipped", "reason": "missing --confirm-isolated-restore"})
            continue
        step_started = time.perf_counter()
        print(f"{step.name}...")
        completed = subprocess.run(step.command, cwd=ROOT, check=False)
        elapsed_ms = round((time.perf_counter() - step_started) * 1000, 3)
        executed.append({
            "name": step.name,
            "status": "ok" if completed.returncode == 0 else "failed",
            "returncode": completed.returncode,
            "elapsed_ms": elapsed_ms,
            "command": step.command,
        })
        if completed.returncode != 0:
            write_report(config, started, executed, health=None)
            return completed.returncode

    health: dict[str, Any] | None = None
    if config.run_restore and not config.skip_health_check:
        health = check_health(config.api_url)
        executed.append({"name": "Check restored API health", "status": "ok", "health": health})
    elif config.skip_health_check:
        executed.append({"name": "Check restored API health", "status": "skipped", "reason": "--skip-health-check"})

    write_report(config, started, executed, health=health)
    print("restore drill run complete")
    return 0


def check_health(api_url: str) -> dict[str, Any]:
    url = api_url.rstrip("/") + "/healthz"
    with urllib.request.urlopen(url, timeout=15) as response:
        body = response.read()
    try:
        decoded = json.loads(body.decode("utf-8"))
    except json.JSONDecodeError as exc:
        raise SystemExit(f"health check did not return JSON: {exc}") from exc
    require(decoded.get("status") == "ok", f"health check did not return ok: {decoded}")
    return decoded


def write_report(
    config: DrillConfig,
    started: float,
    executed: list[dict[str, Any]],
    health: dict[str, Any] | None,
) -> None:
    if config.output_report is None:
        return
    report = {
        "schema_version": "openedt.restore_drill_report.v1",
        "created_at": datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z"),
        "policy": str(config.policy_path),
        "backup": str(config.backup_path),
        "compose_file": str(config.compose_file),
        "production_project_name": config.production_project_name,
        "drill_project_name": config.drill_project_name,
        "run_restore": config.run_restore,
        "duration_ms": round((time.perf_counter() - started) * 1000, 3),
        "steps": executed,
        "health": health,
    }
    config.output_report.parent.mkdir(parents=True, exist_ok=True)
    config.output_report.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
    print(f"wrote restore drill report: {config.output_report}")


def print_plan(config: DrillConfig, plan: list[DrillStep]) -> None:
    print("OpenEDT restore drill plan")
    print(f"policy: {config.policy_path}")
    print(f"backup: {config.backup_path}")
    print(f"production project: {config.production_project_name}")
    print(f"drill project: {config.drill_project_name}")
    for step in plan:
        print(f"- {step.name}")
        if step.note:
            print(f"  {step.note}")
        if step.command:
            print("  " + " ".join(quote_arg(part) for part in step.command))


def self_test() -> int:
    with tempfile.TemporaryDirectory(prefix="openedt-restore-drill-self-test-") as temp_name:
        root = Path(temp_name)
        backup = root / "sample.tar.gz"
        backup.write_bytes(b"placeholder")
        args = argparse.Namespace(
            policy=str(ROOT / "deployments/backup-policies/lab-development.json"),
            backup=str(backup),
            compose_file="",
            production_project_name="",
            drill_project_name="",
            api_url="http://localhost:18080",
            output_report=str(root / "report.json"),
            skip_health_check=True,
        )
        config = read_config(args, run_restore=False)
        plan = build_plan(config)
        require(config.production_project_name == "docker-compose", "policy production project mismatch")
        require(config.drill_project_name == "openedt-lab-drill", "policy drill project mismatch")
        require(any(step.destructive for step in plan), "plan must include isolated restore step")
        dry_run_commands = [step.command for step in plan if step.command and "--dry-run" in step.command]
        require(dry_run_commands, "plan must include restore dry-run")
        restore_commands = [step.command for step in plan if step.command and "--confirm-destroy-existing" in step.command]
        require(restore_commands, "plan must include confirmed isolated restore command")
        for command in dry_run_commands + restore_commands:
            require("--project-name" in command, "restore command missing --project-name")
            require("openedt-lab-drill" in command, "restore command does not target drill project")
            require("docker-compose" not in command[command.index("--project-name") + 1:command.index("--project-name") + 2], "restore command targets production project")
    print("restore drill self-test passed")
    return 0


def quote_arg(value: str) -> str:
    safe = all(ch.isalnum() or ch in "._/-:=@" for ch in value)
    if safe:
        return value
    return '"' + value.replace('"', '\\"') + '"'


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except urllib.error.URLError as exc:
        raise SystemExit(f"health check failed: {exc}") from exc
