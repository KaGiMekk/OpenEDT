#!/usr/bin/env python3
"""Scheduled backup wrapper for OpenEDT deployments."""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
BACKUP_HELPER = ROOT / "scripts/openedt_backup.py"
DEFAULT_OUTPUT_DIR = ROOT / "backups"
DEFAULT_COMPOSE_FILE = ROOT / "deployments/docker-compose/docker-compose.yml"


@dataclass(frozen=True)
class ScheduleConfig:
    compose_file: Path
    output_dir: Path
    retention_days: int
    project_name: str
    db_service: str
    db_user: str
    db_name: str
    artifact_volume: str
    minio_volume: str
    alpine_image: str
    age_recipient: str
    skip_minio: bool
    dry_run: bool


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Run scheduled OpenEDT backups from environment configuration.")
    subcommands = parser.add_subparsers(dest="command", required=True)
    subcommands.add_parser("run", help="Create one scheduled backup and prune old scheduled backup files.")
    subcommands.add_parser("self-test", help="Run a local retention and command-construction self-test.")
    args = parser.parse_args(argv)
    if args.command == "run":
        return run(read_config(os.environ), datetime.now(timezone.utc))
    if args.command == "self-test":
        return self_test()
    parser.error("unknown command")
    return 2


def read_config(env: os._Environ[str] | dict[str, str]) -> ScheduleConfig:
    retention_days = parse_int(env.get("OPENEDT_BACKUP_RETENTION_DAYS", "14"), "OPENEDT_BACKUP_RETENTION_DAYS")
    if retention_days < 0:
        raise SystemExit("OPENEDT_BACKUP_RETENTION_DAYS must be non-negative")
    return ScheduleConfig(
        compose_file=Path(env.get("OPENEDT_BACKUP_COMPOSE_FILE", str(DEFAULT_COMPOSE_FILE))),
        output_dir=Path(env.get("OPENEDT_BACKUP_OUTPUT_DIR", str(DEFAULT_OUTPUT_DIR))),
        retention_days=retention_days,
        project_name=env.get("OPENEDT_BACKUP_PROJECT_NAME", ""),
        db_service=env.get("OPENEDT_BACKUP_DB_SERVICE", ""),
        db_user=env.get("OPENEDT_BACKUP_DB_USER", ""),
        db_name=env.get("OPENEDT_BACKUP_DB_NAME", ""),
        artifact_volume=env.get("OPENEDT_BACKUP_ARTIFACT_VOLUME", ""),
        minio_volume=env.get("OPENEDT_BACKUP_MINIO_VOLUME", ""),
        alpine_image=env.get("OPENEDT_BACKUP_ALPINE_IMAGE", ""),
        age_recipient=env.get("OPENEDT_BACKUP_AGE_RECIPIENT", ""),
        skip_minio=parse_bool(env.get("OPENEDT_BACKUP_SKIP_MINIO", "")),
        dry_run=parse_bool(env.get("OPENEDT_BACKUP_DRY_RUN", "")),
    )


def run(config: ScheduleConfig, now: datetime) -> int:
    config.output_dir.mkdir(parents=True, exist_ok=True)
    output = backup_output_path(config, now)
    command = build_backup_command(config, output)
    print("running scheduled backup:")
    print(" ".join(command))
    completed = subprocess.run(command, cwd=ROOT, check=False)
    if completed.returncode != 0:
        return completed.returncode
    if not config.dry_run:
        deleted = prune_backups(config.output_dir, config.retention_days, now)
        print(f"scheduled backup complete: {output}")
        if deleted:
            print("pruned old backups:")
            for path in deleted:
                print(f"- {path}")
    return 0


def build_backup_command(config: ScheduleConfig, output: Path) -> list[str]:
    command = [
        sys.executable,
        str(BACKUP_HELPER),
        "backup",
        "--compose-file",
        str(config.compose_file),
        "--output",
        str(output),
    ]
    optional_args = {
        "--project-name": config.project_name,
        "--db-service": config.db_service,
        "--db-user": config.db_user,
        "--db-name": config.db_name,
        "--artifact-volume": config.artifact_volume,
        "--minio-volume": config.minio_volume,
        "--alpine-image": config.alpine_image,
        "--age-recipient": config.age_recipient,
    }
    for flag, value in optional_args.items():
        if value:
            command.extend([flag, value])
    if config.skip_minio:
        command.append("--skip-minio")
    if config.dry_run:
        command.append("--dry-run")
    return command


def backup_output_path(config: ScheduleConfig, now: datetime) -> Path:
    stamp = now.astimezone(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    suffix = ".tar.gz.age" if config.age_recipient else ".tar.gz"
    return config.output_dir / f"openedt-backup-{stamp}{suffix}"


def prune_backups(output_dir: Path, retention_days: int, now: datetime) -> list[Path]:
    if retention_days == 0:
        return []
    cutoff = now - timedelta(days=retention_days)
    deleted: list[Path] = []
    for path in sorted(output_dir.glob("openedt-backup-*.tar.gz*")):
        if not path.is_file():
            continue
        modified = datetime.fromtimestamp(path.stat().st_mtime, timezone.utc)
        if modified < cutoff:
            path.unlink()
            deleted.append(path)
    return deleted


def parse_bool(value: str) -> bool:
    return value.strip().lower() in {"1", "true", "yes", "y", "on"}


def parse_int(value: str, label: str) -> int:
    try:
        return int(value)
    except ValueError as exc:
        raise SystemExit(f"{label} must be an integer") from exc


def self_test() -> int:
    fixed_now = datetime(2026, 6, 3, 12, 0, 0, tzinfo=timezone.utc)
    with tempfile.TemporaryDirectory(prefix="openedt-scheduled-backup-") as temp_name:
        temp_dir = Path(temp_name)
        old_backup = temp_dir / "openedt-backup-20260501T000000Z.tar.gz"
        new_backup = temp_dir / "openedt-backup-20260603T000000Z.tar.gz"
        unrelated = temp_dir / "other-backup.tar.gz"
        old_backup.write_text("old", encoding="utf-8")
        new_backup.write_text("new", encoding="utf-8")
        unrelated.write_text("other", encoding="utf-8")
        old_time = (fixed_now - timedelta(days=30)).timestamp()
        new_time = (fixed_now - timedelta(days=1)).timestamp()
        os.utime(old_backup, (old_time, old_time))
        os.utime(new_backup, (new_time, new_time))
        os.utime(unrelated, (old_time, old_time))
        deleted = prune_backups(temp_dir, 14, fixed_now)
        require(deleted == [old_backup], f"deleted set mismatch: {deleted}")
        require(not old_backup.exists(), "old backup was not pruned")
        require(new_backup.exists(), "new backup was pruned")
        require(unrelated.exists(), "unrelated file was pruned")

        config = read_config({
            "OPENEDT_BACKUP_COMPOSE_FILE": "deployments/docker-compose/docker-compose.yml",
            "OPENEDT_BACKUP_OUTPUT_DIR": str(temp_dir),
            "OPENEDT_BACKUP_RETENTION_DAYS": "14",
            "OPENEDT_BACKUP_PROJECT_NAME": "openedt-prod",
            "OPENEDT_BACKUP_AGE_RECIPIENT": "age1example",
            "OPENEDT_BACKUP_SKIP_MINIO": "true",
            "OPENEDT_BACKUP_DRY_RUN": "true",
        })
        output = backup_output_path(config, fixed_now)
        command = build_backup_command(config, output)
        require(str(output).endswith("openedt-backup-20260603T120000Z.tar.gz.age"), "encrypted output suffix mismatch")
        for expected in ["--project-name", "openedt-prod", "--age-recipient", "age1example", "--skip-minio", "--dry-run"]:
            require(expected in command, f"missing command argument {expected}")
    print("scheduled backup self-test passed")
    return 0


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    raise SystemExit(main())
