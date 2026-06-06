#!/usr/bin/env python3
"""Validate OpenEDT public contract artifacts."""

from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any

try:
    import yaml
except ImportError as exc:  # pragma: no cover - exercised only on missing dependency
    raise SystemExit("PyYAML is required: python -m pip install PyYAML") from exc


ROOT = Path(__file__).resolve().parents[1]
OPENAPI = ROOT / "packages/openapi/openedt.v1.yaml"
MANIFEST_SCHEMA = ROOT / "packages/manifest-schema/openedt.import_manifest.v1.schema.json"
MANIFEST_GO = ROOT / "internal/manifest/manifest.go"
MANIFEST_DOC = ROOT / "docs/plugin-sdk/manifest-v1.md"
MIGRATIONS = ROOT / "migrations"

API_MAJOR_PREFIX = "/api/v1/"
OPENAPI_VERSION = "0.1.0"
IMPORT_MANIFEST_VERSION = "openedt.import_manifest.v1"
ARTIFACT_MANIFEST_VERSION = "openedt.artifact_manifest.v1"
BASELINE_MANIFEST_VERSION = "openedt.baseline_manifest.v1"
GRAPH_EXPORT_VERSION = "openedt.graph_export.v1"
MIGRATION_PATTERN = re.compile(r"^(\d{6})_[a-z0-9_]+\.sql$")


def main() -> int:
    openapi = load_openapi()
    manifest_schema = json.loads(MANIFEST_SCHEMA.read_text(encoding="utf-8"))
    manifest_go = MANIFEST_GO.read_text(encoding="utf-8")
    manifest_doc = MANIFEST_DOC.read_text(encoding="utf-8")

    validate_openapi(openapi)
    validate_manifest_contracts(openapi, manifest_schema, manifest_go, manifest_doc)
    validate_export_contracts(openapi)
    validate_migrations()

    print("contract artifacts ok")
    return 0


def load_openapi() -> dict[str, Any]:
    with OPENAPI.open("r", encoding="utf-8") as handle:
        loaded = yaml.safe_load(handle)
    if not isinstance(loaded, dict):
        raise SystemExit(f"{OPENAPI} did not parse as an object")
    return loaded


def validate_openapi(openapi: dict[str, Any]) -> None:
    require(openapi.get("openapi") == "3.1.0", "OpenAPI version must be 3.1.0")
    info = require_dict(openapi.get("info"), "OpenAPI info")
    require(info.get("version") == OPENAPI_VERSION, f"OpenAPI info.version must be {OPENAPI_VERSION}")
    paths = require_dict(openapi.get("paths"), "OpenAPI paths")
    for path, path_item in paths.items():
        require(isinstance(path, str) and path.startswith(("/",)), f"invalid path key {path!r}")
        if path not in {"/healthz", "/metrics"}:
            require(path.startswith(API_MAJOR_PREFIX), f"path {path} must use {API_MAJOR_PREFIX}")
        for method, operation in require_dict(path_item, f"path item {path}").items():
            if method.lower() not in {"get", "post", "put", "patch", "delete", "head", "options", "trace"}:
                continue
            op = require_dict(operation, f"operation {method.upper()} {path}")
            require("summary" in op, f"operation {method.upper()} {path} missing summary")
            responses = require_dict(op.get("responses"), f"responses for {method.upper()} {path}")
            require(bool(responses), f"operation {method.upper()} {path} has no responses")
    for ref in collect_refs(openapi):
        require(ref.startswith("#/"), f"external OpenAPI ref is not allowed in checked-in schema: {ref}")
        require(resolve_json_pointer(openapi, ref[1:]) is not None, f"OpenAPI ref does not resolve: {ref}")
    artifact_content = require_dict(
        paths.get("/api/v1/projects/{project_id}/artifacts/{artifact_id}/content"),
        "artifact content path",
    )
    artifact_download = require_dict(artifact_content.get("get"), "artifact content GET")
    artifact_responses = require_dict(artifact_download.get("responses"), "artifact content responses")
    require({"200", "206", "304"} <= set(artifact_responses), "artifact content GET must document complete, range, and ETag responses")


def validate_manifest_contracts(
    openapi: dict[str, Any],
    schema: dict[str, Any],
    manifest_go: str,
    manifest_doc: str,
) -> None:
    schema_const = schema["properties"]["schema_version"]["const"]
    openapi_const = openapi["components"]["schemas"]["ImportManifest"]["properties"]["schema_version"]["const"]
    go_match = re.search(r'const\s+SchemaVersion\s*=\s*"([^"]+)"', manifest_go)
    require(go_match is not None, "internal/manifest SchemaVersion constant missing")
    go_const = go_match.group(1)
    for source, value in {
        "manifest JSON schema": schema_const,
        "OpenAPI ImportManifest schema": openapi_const,
        "Go manifest constant": go_const,
    }.items():
        require(value == IMPORT_MANIFEST_VERSION, f"{source} uses {value!r}, expected {IMPORT_MANIFEST_VERSION!r}")
    require(IMPORT_MANIFEST_VERSION in manifest_doc, "manifest v1 doc must mention the schema version")
    require(schema.get("additionalProperties") is False, "manifest schema must reject unknown top-level fields")
    require(schema.get("required") == ["schema_version", "parser", "source_artifacts", "nodes", "edges"], "manifest required fields changed unexpectedly")
    require(MANIFEST_SCHEMA.name in manifest_doc, "manifest v1 doc must link the JSON schema file")


def validate_export_contracts(openapi: dict[str, Any]) -> None:
    schemas = openapi["components"]["schemas"]
    artifact = schemas["ArtifactManifestExport"]["properties"]["schema_version"].get("example")
    baseline = schemas["BaselineManifestExport"]["properties"]["schema_version"].get("example")
    require(artifact == ARTIFACT_MANIFEST_VERSION, "artifact manifest schema version mismatch")
    require(baseline == BASELINE_MANIFEST_VERSION, "baseline manifest schema version mismatch")
    export_go = (ROOT / "internal/graph/export.go").read_text(encoding="utf-8")
    contract_doc = (ROOT / "docs/architecture/contract-policy.md").read_text(encoding="utf-8")
    graph_export_operation = openapi["paths"]["/api/v1/projects/{project_id}/exports/graph"]["get"]
    graph_export_text = json.dumps(graph_export_operation)
    require(GRAPH_EXPORT_VERSION in export_go, "graph export schema version missing from internal/graph/export.go")
    require(GRAPH_EXPORT_VERSION in contract_doc, "graph export schema version missing from contract policy")
    require(GRAPH_EXPORT_VERSION in graph_export_text, "graph export schema version missing from OpenAPI graph export operation")


def validate_migrations() -> None:
    versions: list[int] = []
    names: set[str] = set()
    for path in sorted(MIGRATIONS.glob("*.sql")):
        match = MIGRATION_PATTERN.match(path.name)
        require(match is not None, f"migration file {path.name} must match NNNNNN_short_name.sql")
        version = int(match.group(1))
        require(version not in versions, f"duplicate migration version {version:06d}")
        require(path.name not in names, f"duplicate migration file {path.name}")
        require(path.stat().st_size > 0, f"migration file {path.name} is empty")
        versions.append(version)
        names.add(path.name)
    require(versions, "at least one SQL migration is required")
    require(versions == sorted(versions), "migration versions must be sorted")
    require(versions[0] == 1, "first migration version must be 000001")
    for previous, current in zip(versions, versions[1:]):
        require(current > previous, "migration versions must be strictly increasing")


def collect_refs(value: Any) -> list[str]:
    refs: list[str] = []
    if isinstance(value, dict):
        ref = value.get("$ref")
        if isinstance(ref, str):
            refs.append(ref)
        for child in value.values():
            refs.extend(collect_refs(child))
    elif isinstance(value, list):
        for child in value:
            refs.extend(collect_refs(child))
    return refs


def resolve_json_pointer(root: Any, pointer: str) -> Any:
    current = root
    parts = pointer.strip("/").split("/") if pointer else []
    for raw_part in parts:
        part = raw_part.replace("~1", "/").replace("~0", "~")
        if isinstance(current, dict) and part in current:
            current = current[part]
        else:
            return None
    return current


def require_dict(value: Any, label: str) -> dict[str, Any]:
    require(isinstance(value, dict), f"{label} must be an object")
    return value


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


if __name__ == "__main__":
    raise SystemExit(main())
