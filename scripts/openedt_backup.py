#!/usr/bin/env python3
"""Backup and restore helper for OpenEDT Docker Compose deployments."""

from __future__ import annotations

import argparse
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
from dataclasses import dataclass
from datetime import datetime, timezone
from pathlib import Path, PurePosixPath


SCHEMA_VERSION = "openedt.backup_manifest.v1"
TOOL_VERSION = "0.1.0"
MANIFEST_NAME = "openedt-backup-manifest.json"
COMPOSE_SNAPSHOT_NAME = "compose.yaml"
POSTGRES_DUMP_NAME = "postgres.dump"
ARTIFACTS_ARCHIVE_NAME = "artifacts.tar"
MINIO_ARCHIVE_NAME = "minio.tar"
DEFAULT_COMPOSE_FILE = Path("deployments/docker-compose/docker-compose.yml")
DEFAULT_DB_SERVICE = "postgres"
DEFAULT_DB_USER = "openedt"
DEFAULT_DB_NAME = "openedt"
DEFAULT_ARTIFACT_VOLUME = ""
DEFAULT_MINIO_VOLUME = "miniodata"
DEFAULT_ALPINE_IMAGE = "alpine:3.20"


@dataclass(frozen=True)
class CommandStep:
    description: str
    command: list[str] | None = None
    stdout_path: Path | None = None
    stdin_path: Path | None = None
    note: str = ""


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.command == "backup":
        return backup(args)
    if args.command == "restore":
        return restore(args)
    if args.command == "validate":
        manifest = validate_archive(Path(args.input))
        print(f"valid backup archive: {args.input}")
        print(f"created_at: {manifest.get('created_at', 'unknown')}")
        return 0
    if args.command == "self-test":
        return self_test()
    parser.error("unknown command")
    return 2


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Create, validate, and restore OpenEDT Docker Compose backup packages."
    )
    subcommands = parser.add_subparsers(dest="command", required=True)

    backup_parser = subcommands.add_parser("backup", help="Create a backup package.")
    add_common_deployment_args(backup_parser)
    backup_parser.add_argument("--output", help="Backup archive path. Defaults to backups/openedt-backup-<UTC>.tar.gz.")
    backup_parser.add_argument("--age-recipient", help="Encrypt the backup package with age for this recipient.")
    backup_parser.add_argument("--dry-run", action="store_true", help="Print the backup plan without running Docker.")

    restore_parser = subcommands.add_parser("restore", help="Restore from a backup package.")
    add_common_deployment_args(restore_parser)
    restore_parser.add_argument("--input", required=True, help="Plain backup archive path. Decrypt .age files first.")
    restore_parser.add_argument(
        "--confirm-destroy-existing",
        action="store_true",
        help="Required for restore because existing database and volume contents are replaced.",
    )
    restore_parser.add_argument("--dry-run", action="store_true", help="Print the restore plan without changing data.")

    validate_parser = subcommands.add_parser("validate", help="Validate a backup package.")
    validate_parser.add_argument("--input", required=True, help="Plain backup archive path.")

    subcommands.add_parser("self-test", help="Run a local package validation and restore-plan self-test.")
    return parser


def add_common_deployment_args(parser: argparse.ArgumentParser) -> None:
    parser.add_argument("--compose-file", default=str(DEFAULT_COMPOSE_FILE), help="Docker Compose file path.")
    parser.add_argument(
        "--project-name",
        help="Docker Compose project name. Defaults to COMPOSE_PROJECT_NAME or the compose file directory name.",
    )
    parser.add_argument("--db-service", default=DEFAULT_DB_SERVICE, help="Compose service running PostgreSQL.")
    parser.add_argument("--db-user", default=DEFAULT_DB_USER, help="PostgreSQL user for pg_dump/pg_restore.")
    parser.add_argument("--db-name", default=DEFAULT_DB_NAME, help="PostgreSQL database name.")
    parser.add_argument(
        "--artifact-volume",
        default=DEFAULT_ARTIFACT_VOLUME,
        help="Optional Compose volume key for deployments using the local artifact backend.",
    )
    parser.add_argument("--minio-volume", default=DEFAULT_MINIO_VOLUME, help="Compose MinIO volume key.")
    parser.add_argument("--skip-minio", action="store_true", help="Do not back up or restore the MinIO volume.")
    parser.add_argument("--alpine-image", default=DEFAULT_ALPINE_IMAGE, help="Container image used for volume tar operations.")


def backup(args: argparse.Namespace) -> int:
    compose_file = Path(args.compose_file)
    project_name = effective_project_name(compose_file, args.project_name)
    output = Path(args.output) if args.output else default_backup_output()

    with tempfile.TemporaryDirectory(prefix="openedt-backup-") as temp_name:
        staging_dir = Path(temp_name)
        plan = build_backup_plan(args, compose_file, project_name, staging_dir)
        if args.dry_run:
            print_plan("Backup dry run", plan)
            print(f"package: {output}")
            if args.age_recipient:
                print("encryption: age")
            return 0

        staging_dir.mkdir(parents=True, exist_ok=True)
        for step in plan:
            run_step(step)
        copy_compose_snapshot(compose_file, staging_dir)

        manifest = build_manifest(args, compose_file, project_name, staging_dir)
        if args.age_recipient:
            output.parent.mkdir(parents=True, exist_ok=True)
            plaintext_output = staging_dir / "openedt-backup.tar.gz"
            manifest["encryption"] = {"mode": "age", "recipient": args.age_recipient}
            package_staging_dir(staging_dir, manifest, plaintext_output)
            validate_archive(plaintext_output)
            run_step(CommandStep(
                description="Encrypt backup package",
                command=["age", "-r", args.age_recipient, "-o", str(output), str(plaintext_output)],
            ))
            plaintext_output.unlink(missing_ok=True)
        else:
            manifest["encryption"] = {"mode": "none"}
            package_staging_dir(staging_dir, manifest, output)
            validate_archive(output)

    print(f"created backup package: {output}")
    if not args.age_recipient:
        print("warning: backup package is not encrypted")
    return 0


def restore(args: argparse.Namespace) -> int:
    input_path = Path(args.input)
    manifest = validate_archive(input_path)
    compose_file = Path(args.compose_file)
    project_name = effective_project_name(compose_file, args.project_name)

    with tempfile.TemporaryDirectory(prefix="openedt-restore-") as temp_name:
        staging_dir = Path(temp_name)
        extract_and_validate_archive(input_path, staging_dir)
        plan = build_restore_plan(args, manifest, compose_file, project_name, staging_dir)
        if args.dry_run:
            print_plan("Restore dry run", plan)
            return 0

        if not args.confirm_destroy_existing:
            print(
                "restore refused: pass --confirm-destroy-existing to replace the current database and volumes",
                file=sys.stderr,
            )
            return 2

        for step in plan:
            run_step(step)

    print(f"restored OpenEDT deployment from: {input_path}")
    return 0


def build_backup_plan(
    args: argparse.Namespace,
    compose_file: Path,
    project_name: str,
    staging_dir: Path,
) -> list[CommandStep]:
    minio_volume = compose_volume_name(project_name, args.minio_volume)
    steps = [
        CommandStep(
            description="Dump PostgreSQL database",
            command=compose_cmd(
                compose_file,
                project_name,
                "exec",
                "-T",
                args.db_service,
                "pg_dump",
                "-U",
                args.db_user,
                "-d",
                args.db_name,
                "--format=custom",
                "--no-owner",
                "--no-privileges",
            ),
            stdout_path=staging_dir / POSTGRES_DUMP_NAME,
        ),
    ]
    if args.artifact_volume:
        steps.append(archive_volume_step(
            "Archive artifact blob volume",
            compose_volume_name(project_name, args.artifact_volume),
            ARTIFACTS_ARCHIVE_NAME,
            staging_dir,
            args.alpine_image,
            read_only=True,
        ))
    if not args.skip_minio:
        steps.append(archive_volume_step(
            "Archive MinIO data volume",
            minio_volume,
            MINIO_ARCHIVE_NAME,
            staging_dir,
            args.alpine_image,
            read_only=True,
        ))
    steps.append(CommandStep(description="Snapshot compose file", note=str(compose_file)))
    return steps


def build_restore_plan(
    args: argparse.Namespace,
    manifest: dict,
    compose_file: Path,
    project_name: str,
    staging_dir: Path,
) -> list[CommandStep]:
    volumes = {item.get("role"): item for item in manifest.get("volumes", [])}
    minio_archive = volumes.get("minio", {}).get("archive", MINIO_ARCHIVE_NAME)
    minio_volume = compose_volume_name(project_name, args.minio_volume)

    steps = [
        CommandStep(
            description="Ensure PostgreSQL service is running",
            command=compose_cmd(compose_file, project_name, "up", "-d", args.db_service),
        ),
        CommandStep(
            description="Stop services that read mutable state",
            command=compose_cmd(compose_file, project_name, "stop", "api", "worker", "web", "minio"),
        ),
        CommandStep(
            description="Drop existing database",
            command=compose_cmd(
                compose_file,
                project_name,
                "exec",
                "-T",
                args.db_service,
                "dropdb",
                "-U",
                args.db_user,
                "--if-exists",
                "--force",
                args.db_name,
            ),
        ),
        CommandStep(
            description="Create empty database",
            command=compose_cmd(
                compose_file,
                project_name,
                "exec",
                "-T",
                args.db_service,
                "createdb",
                "-U",
                args.db_user,
                args.db_name,
            ),
        ),
        CommandStep(
            description="Restore PostgreSQL database",
            command=compose_cmd(
                compose_file,
                project_name,
                "exec",
                "-T",
                args.db_service,
                "pg_restore",
                "-U",
                args.db_user,
                "-d",
                args.db_name,
                "--no-owner",
                "--no-privileges",
                "--exit-on-error",
            ),
            stdin_path=staging_dir / POSTGRES_DUMP_NAME,
        ),
    ]
    artifact_volume_metadata = volumes.get("artifacts")
    if artifact_volume_metadata:
        artifact_volume_key = args.artifact_volume or artifact_volume_metadata.get("compose_volume", "")
        if not artifact_volume_key:
            raise SystemExit("backup includes local artifacts but no artifact volume key is available")
        steps.append(restore_volume_step(
            "Restore artifact blob volume",
            compose_volume_name(project_name, artifact_volume_key),
            artifact_volume_metadata.get("archive", ARTIFACTS_ARCHIVE_NAME),
            staging_dir,
            args.alpine_image,
        ))
    if "minio" in volumes and not args.skip_minio:
        steps.append(restore_volume_step(
            "Restore MinIO data volume",
            minio_volume,
            minio_archive,
            staging_dir,
            args.alpine_image,
        ))
    steps.append(CommandStep(
        description="Start OpenEDT services",
        command=compose_cmd(compose_file, project_name, "up", "-d", "postgres", "minio", "api", "worker", "web"),
    ))
    return steps


def archive_volume_step(
    description: str,
    volume_name: str,
    archive_name: str,
    staging_dir: Path,
    alpine_image: str,
    read_only: bool,
) -> CommandStep:
    source_mount = f"{volume_name}:/source"
    if read_only:
        source_mount += ":ro"
    return CommandStep(
        description=description,
        command=[
            "docker",
            "run",
            "--rm",
            "-v",
            source_mount,
            "-v",
            f"{docker_mount_path(staging_dir)}:/backup",
            alpine_image,
            "tar",
            "-C",
            "/source",
            "-cf",
            f"/backup/{archive_name}",
            ".",
        ],
    )


def restore_volume_step(
    description: str,
    volume_name: str,
    archive_name: str,
    staging_dir: Path,
    alpine_image: str,
) -> CommandStep:
    restore_script = (
        f"find /target -mindepth 1 -maxdepth 1 -exec rm -rf {{}} \\; "
        f"&& tar -C /target -xf /backup/{archive_name}"
    )
    return CommandStep(
        description=description,
        command=[
            "docker",
            "run",
            "--rm",
            "-v",
            f"{volume_name}:/target",
            "-v",
            f"{docker_mount_path(staging_dir)}:/backup",
            alpine_image,
            "sh",
            "-c",
            restore_script,
        ],
    )


def build_manifest(
    args: argparse.Namespace,
    compose_file: Path,
    project_name: str,
    staging_dir: Path,
) -> dict:
    volume_entries = []
    if args.artifact_volume:
        volume_entries.append({
            "role": "artifacts",
            "compose_volume": args.artifact_volume,
            "docker_volume": compose_volume_name(project_name, args.artifact_volume),
            "archive": ARTIFACTS_ARCHIVE_NAME,
        })
    if not args.skip_minio:
        volume_entries.append({
            "role": "minio",
            "compose_volume": args.minio_volume,
            "docker_volume": compose_volume_name(project_name, args.minio_volume),
            "archive": MINIO_ARCHIVE_NAME,
        })

    file_names = [POSTGRES_DUMP_NAME, COMPOSE_SNAPSHOT_NAME]
    if args.artifact_volume:
        file_names.append(ARTIFACTS_ARCHIVE_NAME)
    if not args.skip_minio:
        file_names.append(MINIO_ARCHIVE_NAME)

    return {
        "schema_version": SCHEMA_VERSION,
        "created_at": now_utc(),
        "tool": {"name": "scripts/openedt_backup.py", "version": TOOL_VERSION},
        "deployment": {
            "type": "docker_compose",
            "compose_project": project_name,
            "compose_file": str(compose_file),
        },
        "database": {
            "service": args.db_service,
            "name": args.db_name,
            "user": args.db_user,
            "dump": POSTGRES_DUMP_NAME,
            "dump_format": "pg_dump custom",
        },
        "volumes": volume_entries,
        "files": {name: file_info(staging_dir / name) for name in sorted(file_names)},
        "restore": {
            "destructive": True,
            "requires_flag": "--confirm-destroy-existing",
        },
    }


def package_staging_dir(staging_dir: Path, manifest: dict, output: Path) -> None:
    output.parent.mkdir(parents=True, exist_ok=True)
    manifest_path = staging_dir / MANIFEST_NAME
    manifest_path.write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    mode = "w:gz" if is_gzip_tar(output) else "w"
    with tarfile.open(output, mode) as archive:
        for name in [MANIFEST_NAME] + sorted(manifest["files"]):
            archive.add(staging_dir / name, arcname=name)


def validate_archive(input_path: Path) -> dict:
    if not input_path.exists():
        raise SystemExit(f"backup archive does not exist: {input_path}")
    try:
        with tarfile.open(input_path, "r:*") as archive:
            members = archive.getmembers()
            by_name = {member.name: member for member in members}
            for member in members:
                assert_safe_tar_member(member, input_path)
            if MANIFEST_NAME not in by_name:
                raise ValueError(f"missing {MANIFEST_NAME}")
            manifest = read_json_member(archive, by_name[MANIFEST_NAME])
            validate_manifest_shape(manifest)
            for name, expected in manifest["files"].items():
                if name not in by_name:
                    raise ValueError(f"missing packaged file: {name}")
                member = by_name[name]
                if member.size != expected["bytes"]:
                    raise ValueError(f"size mismatch for {name}")
                digest = sha256_tar_member(archive, member)
                if digest != expected["sha256"]:
                    raise ValueError(f"sha256 mismatch for {name}")
            validate_nested_volume_archives(archive, by_name, manifest)
            return manifest
    except (tarfile.TarError, OSError, ValueError, json.JSONDecodeError) as exc:
        raise SystemExit(f"invalid backup archive {input_path}: {exc}") from exc


def extract_and_validate_archive(input_path: Path, destination: Path) -> dict:
    manifest = validate_archive(input_path)
    destination.mkdir(parents=True, exist_ok=True)
    with tarfile.open(input_path, "r:*") as archive:
        for member in archive.getmembers():
            assert_safe_tar_member(member, input_path)
        archive.extractall(destination)
    return manifest


def validate_manifest_shape(manifest: dict) -> None:
    if manifest.get("schema_version") != SCHEMA_VERSION:
        raise ValueError("unsupported backup manifest schema")
    if not isinstance(manifest.get("files"), dict):
        raise ValueError("manifest files must be an object")
    database = manifest.get("database")
    if not isinstance(database, dict) or database.get("dump") != POSTGRES_DUMP_NAME:
        raise ValueError("manifest database dump entry is invalid")
    volumes = manifest.get("volumes")
    if not isinstance(volumes, list):
        raise ValueError("manifest volumes must be an array")
    for name, info in manifest["files"].items():
        if not isinstance(name, str) or not isinstance(info, dict):
            raise ValueError("manifest files entries are invalid")
        if not isinstance(info.get("bytes"), int) or info["bytes"] < 0:
            raise ValueError(f"invalid byte count for {name}")
        if not re.fullmatch(r"[0-9a-f]{64}", str(info.get("sha256", ""))):
            raise ValueError(f"invalid sha256 for {name}")


def validate_nested_volume_archives(archive: tarfile.TarFile, by_name: dict[str, tarfile.TarInfo], manifest: dict) -> None:
    for volume in manifest.get("volumes", []):
        archive_name = volume.get("archive")
        if not archive_name:
            continue
        if archive_name not in by_name:
            raise ValueError(f"missing volume archive: {archive_name}")
        nested_file = archive.extractfile(by_name[archive_name])
        if nested_file is None:
            raise ValueError(f"could not read volume archive: {archive_name}")
        try:
            with tarfile.open(fileobj=nested_file, mode="r:*") as nested_archive:
                for member in nested_archive.getmembers():
                    assert_safe_tar_member(member, Path(archive_name))
        except tarfile.TarError as exc:
            raise ValueError(f"invalid nested volume archive {archive_name}: {exc}") from exc


def assert_safe_tar_member(member: tarfile.TarInfo, archive_path: Path) -> None:
    if member.issym() or member.islnk() or member.isdev():
        raise ValueError(f"unsafe tar member in {archive_path}: {member.name}")
    if "\\" in member.name:
        raise ValueError(f"unsafe tar member path in {archive_path}: {member.name}")
    path = PurePosixPath(member.name)
    if path.is_absolute() or any(part in ("", "..") for part in path.parts):
        raise ValueError(f"unsafe tar member path in {archive_path}: {member.name}")


def read_json_member(archive: tarfile.TarFile, member: tarfile.TarInfo) -> dict:
    handle = archive.extractfile(member)
    if handle is None:
        raise ValueError(f"could not read {member.name}")
    with handle:
        return json.loads(handle.read().decode("utf-8"))


def sha256_tar_member(archive: tarfile.TarFile, member: tarfile.TarInfo) -> str:
    handle = archive.extractfile(member)
    if handle is None:
        raise ValueError(f"could not read {member.name}")
    with handle:
        return sha256_stream(handle)


def file_info(path: Path) -> dict:
    return {"bytes": path.stat().st_size, "sha256": sha256_file(path)}


def sha256_file(path: Path) -> str:
    with path.open("rb") as handle:
        return sha256_stream(handle)


def sha256_stream(handle) -> str:
    digest = hashlib.sha256()
    for chunk in iter(lambda: handle.read(1024 * 1024), b""):
        digest.update(chunk)
    return digest.hexdigest()


def copy_compose_snapshot(compose_file: Path, staging_dir: Path) -> None:
    if not compose_file.exists():
        raise SystemExit(f"compose file does not exist: {compose_file}")
    shutil.copyfile(compose_file, staging_dir / COMPOSE_SNAPSHOT_NAME)


def run_step(step: CommandStep) -> None:
    if step.command is None:
        return
    print(f"{step.description}...")
    stdout_handle = None
    stdin_handle = None
    try:
        stdout_handle = step.stdout_path.open("wb") if step.stdout_path else None
        stdin_handle = step.stdin_path.open("rb") if step.stdin_path else None
        subprocess.run(
            step.command,
            check=True,
            stdout=stdout_handle if stdout_handle else None,
            stdin=stdin_handle if stdin_handle else None,
        )
    finally:
        if stdout_handle:
            stdout_handle.close()
        if stdin_handle:
            stdin_handle.close()


def print_plan(title: str, steps: list[CommandStep]) -> None:
    print(title)
    for step in steps:
        print(f"- {step.description}")
        if step.note:
            print(f"  {step.note}")
        if step.command:
            print(f"  {format_command(step.command)}")
        if step.stdout_path:
            print(f"  stdout: {step.stdout_path}")
        if step.stdin_path:
            print(f"  stdin: {step.stdin_path}")


def format_command(command: list[str]) -> str:
    return " ".join(quote_arg(part) for part in command)


def quote_arg(value: str) -> str:
    if re.fullmatch(r"[A-Za-z0-9_./:=@%+-]+", value):
        return value
    return '"' + value.replace('"', '\\"') + '"'


def compose_cmd(compose_file: Path, project_name: str, *args: str) -> list[str]:
    return ["docker", "compose", "-f", str(compose_file), "--project-name", project_name, *args]


def compose_volume_name(project_name: str, compose_volume: str) -> str:
    if compose_volume.startswith(f"{project_name}_"):
        return compose_volume
    return f"{project_name}_{compose_volume}"


def effective_project_name(compose_file: Path, explicit: str | None) -> str:
    if explicit:
        return explicit
    if os.environ.get("COMPOSE_PROJECT_NAME"):
        return os.environ["COMPOSE_PROJECT_NAME"]
    return sanitize_project_name(compose_file.parent.name)


def sanitize_project_name(name: str) -> str:
    sanitized = re.sub(r"[^a-z0-9_-]+", "", name.lower())
    return sanitized or "openedt"


def docker_mount_path(path: Path) -> str:
    return str(path.resolve())


def now_utc() -> str:
    return datetime.now(timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def default_backup_output() -> Path:
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    return Path("backups") / f"openedt-backup-{stamp}.tar.gz"


def is_gzip_tar(path: Path) -> bool:
    text = str(path).lower()
    return text.endswith(".tar.gz") or text.endswith(".tgz")


def self_test() -> int:
    with tempfile.TemporaryDirectory(prefix="openedt-backup-self-test-") as temp_name:
        root = Path(temp_name)
        staging_dir = root / "staging"
        staging_dir.mkdir()
        (staging_dir / POSTGRES_DUMP_NAME).write_bytes(b"sample postgres custom dump placeholder\n")
        write_nested_tar(staging_dir / MINIO_ARCHIVE_NAME, {"bucket/object": b"minio bytes\n"})
        (staging_dir / COMPOSE_SNAPSHOT_NAME).write_text("services:\n  postgres:\n    image: postgres:16\n", encoding="utf-8")

        args = argparse.Namespace(
            db_service=DEFAULT_DB_SERVICE,
            db_user=DEFAULT_DB_USER,
            db_name=DEFAULT_DB_NAME,
            artifact_volume=DEFAULT_ARTIFACT_VOLUME,
            minio_volume=DEFAULT_MINIO_VOLUME,
            skip_minio=False,
        )
        manifest = build_manifest(args, DEFAULT_COMPOSE_FILE, "openedt", staging_dir)
        manifest["encryption"] = {"mode": "none"}
        package_path = root / "openedt-backup.tar.gz"
        package_staging_dir(staging_dir, manifest, package_path)
        validated = validate_archive(package_path)
        if validated["schema_version"] != SCHEMA_VERSION:
            raise SystemExit("self-test failed: schema mismatch")

        restore_dir = root / "restore"
        extract_and_validate_archive(package_path, restore_dir)
        if (restore_dir / POSTGRES_DUMP_NAME).read_bytes() != (staging_dir / POSTGRES_DUMP_NAME).read_bytes():
            raise SystemExit("self-test failed: restored dump mismatch")

        restore_args = argparse.Namespace(
            db_service=DEFAULT_DB_SERVICE,
            db_user=DEFAULT_DB_USER,
            db_name=DEFAULT_DB_NAME,
            artifact_volume=DEFAULT_ARTIFACT_VOLUME,
            minio_volume=DEFAULT_MINIO_VOLUME,
            skip_minio=False,
            alpine_image=DEFAULT_ALPINE_IMAGE,
        )
        plan = build_restore_plan(restore_args, validated, DEFAULT_COMPOSE_FILE, "openedt", restore_dir)
        if not any(step.stdin_path == restore_dir / POSTGRES_DUMP_NAME for step in plan):
            raise SystemExit("self-test failed: restore plan does not consume postgres dump")
        if not any(MINIO_ARCHIVE_NAME in " ".join(step.command or []) for step in plan):
            raise SystemExit("self-test failed: restore plan does not restore object storage")

    print("backup/restore self-test passed")
    return 0


def write_nested_tar(path: Path, files: dict[str, bytes]) -> None:
    with tarfile.open(path, "w") as archive:
        for name, data in files.items():
            info = tarfile.TarInfo(name)
            info.size = len(data)
            archive.addfile(info, io.BytesIO(data))


if __name__ == "__main__":
    raise SystemExit(main())
