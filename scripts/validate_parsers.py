#!/usr/bin/env python3
"""Run checked-in parser fixtures and validate emitted import manifests."""

from __future__ import annotations

import hashlib
import json
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
SCHEMA_VERSION = "openedt.import_manifest.v1"

VALID_NODE_TYPES = {
    "requirement", "part", "part_revision", "assembly", "feature", "bom_item",
    "design_decision", "simulation_run", "test_case", "test_result",
    "manufacturing_route", "operation", "inspection_plan", "inspection_result",
    "nonconformity", "supplier", "material", "maintenance_log", "risk",
    "artifact", "baseline",
}

VALID_EDGE_TYPES = {
    "DERIVES_FROM", "SATISFIES", "ALLOCATED_TO", "VERIFIED_BY",
    "EVIDENCED_BY", "CONTAINS", "HAS_FEATURE", "USES_MATERIAL",
    "SOURCED_FROM", "MANUFACTURED_BY", "HAS_OPERATION", "INSPECTED_BY",
    "RESULT_OF", "NONCONFORMITY_AGAINST", "JUSTIFIES", "AFFECTS",
    "SUPERSEDES", "REFERENCES",
}

TOP_LEVEL_KEYS = {"schema_version", "parser", "source_artifacts", "units", "nodes", "edges", "warnings"}
NODE_KEYS = {"external_key", "node_type", "title", "status", "properties"}
EDGE_KEYS = {
    "edge_type", "src_external_key", "dst_external_key", "properties",
    "rationale", "confidence",
}
SOURCE_ARTIFACT_KEYS = {"artifact_id", "sha256", "file_name"}
WARNING_KEYS = {"code", "message"}


@dataclass(frozen=True)
class ParserCase:
    name: str
    script: Path
    input_file: Path
    expected_nodes: int
    expected_edges: int
    expected_warnings: int


CASES = [
    ParserCase("csv_bom", ROOT / "plugins/csv_bom/csv_bom.py", ROOT / "examples/drone-bracket/bom.csv", 5, 4, 1),
    ParserCase(
        "inspection_csv",
        ROOT / "plugins/inspection_csv/inspection_csv.py",
        ROOT / "examples/drone-bracket/inspection.csv",
        5,
        3,
        0,
    ),
    ParserCase(
        "kicad_bom_csv",
        ROOT / "plugins/kicad_bom_csv/kicad_bom_csv.py",
        ROOT / "examples/kicad-controller-board/kicad_bom.csv",
        8,
        8,
        3,
    ),
    ParserCase(
        "step_metadata",
        ROOT / "plugins/step_metadata/step_metadata.py",
        ROOT / "examples/drone-bracket/bracket.step",
        3,
        2,
        0,
    ),
    ParserCase(
        "freecad_metadata",
        ROOT / "plugins/freecad_metadata/freecad_metadata.py",
        ROOT / "examples/drone-bracket/freecad_document.xml",
        5,
        4,
        0,
    ),
]


def main() -> int:
    with tempfile.TemporaryDirectory(prefix="openedt-parser-fixtures-") as tmp:
        out_dir = Path(tmp)
        for case in CASES:
            output = out_dir / f"{case.name}.json"
            run_parser(case, output)
            manifest = json.loads(output.read_text(encoding="utf-8"))
            validate_manifest(case, manifest)
    print("parser fixtures ok")
    return 0


def run_parser(case: ParserCase, output: Path) -> None:
    require(case.script.exists(), f"{case.name}: missing parser script {case.script}")
    require(case.input_file.exists(), f"{case.name}: missing input fixture {case.input_file}")
    command = [
        sys.executable,
        str(case.script),
        "--input",
        str(case.input_file),
        "--output",
        str(output),
        "--artifact-id",
        f"fixture-{case.name}",
    ]
    completed = subprocess.run(command, cwd=ROOT, text=True, capture_output=True, check=False)
    if completed.returncode != 0:
        raise SystemExit(
            f"{case.name}: parser failed with exit {completed.returncode}\n"
            f"stdout:\n{completed.stdout}\nstderr:\n{completed.stderr}"
        )
    require(output.exists(), f"{case.name}: parser did not write output manifest")


def validate_manifest(case: ParserCase, manifest: Any) -> None:
    require(isinstance(manifest, dict), f"{case.name}: manifest must be an object")
    require(set(manifest) <= TOP_LEVEL_KEYS, f"{case.name}: manifest has unknown top-level keys {sorted(set(manifest) - TOP_LEVEL_KEYS)}")
    for key in ["schema_version", "parser", "source_artifacts", "nodes", "edges"]:
        require(key in manifest, f"{case.name}: manifest missing {key}")
    require(manifest["schema_version"] == SCHEMA_VERSION, f"{case.name}: schema_version mismatch")

    parser = require_dict(manifest["parser"], f"{case.name}: parser")
    require(parser.get("name") == case.name, f"{case.name}: parser.name mismatch")
    require(bool(parser.get("version")), f"{case.name}: parser.version is required")

    source_artifacts = require_list(manifest["source_artifacts"], f"{case.name}: source_artifacts")
    require(source_artifacts, f"{case.name}: source_artifacts must not be empty")
    validate_source_artifact(case, source_artifacts[0])

    nodes = require_list(manifest["nodes"], f"{case.name}: nodes")
    edges = require_list(manifest["edges"], f"{case.name}: edges")
    warnings = require_list(manifest.get("warnings", []), f"{case.name}: warnings")

    require(len(nodes) == case.expected_nodes, f"{case.name}: node count {len(nodes)}, expected {case.expected_nodes}")
    require(len(edges) == case.expected_edges, f"{case.name}: edge count {len(edges)}, expected {case.expected_edges}")
    require(len(warnings) == case.expected_warnings, f"{case.name}: warning count {len(warnings)}, expected {case.expected_warnings}")

    node_keys: set[str] = set()
    for index, node_value in enumerate(nodes):
        node = require_dict(node_value, f"{case.name}: nodes[{index}]")
        require(set(node) <= NODE_KEYS, f"{case.name}: nodes[{index}] has unknown keys {sorted(set(node) - NODE_KEYS)}")
        external_key = require_string(node.get("external_key"), f"{case.name}: nodes[{index}].external_key")
        require(external_key not in node_keys, f"{case.name}: duplicate node external_key {external_key!r}")
        node_keys.add(external_key)
        node_type = require_string(node.get("node_type"), f"{case.name}: nodes[{index}].node_type")
        require(node_type in VALID_NODE_TYPES, f"{case.name}: unsupported node_type {node_type!r}")
        require_string(node.get("title"), f"{case.name}: nodes[{index}].title")
        if "status" in node:
            require_string(node.get("status"), f"{case.name}: nodes[{index}].status")
        if "properties" in node:
            require(isinstance(node["properties"], dict), f"{case.name}: nodes[{index}].properties must be an object")

    for index, edge_value in enumerate(edges):
        edge = require_dict(edge_value, f"{case.name}: edges[{index}]")
        require(set(edge) <= EDGE_KEYS, f"{case.name}: edges[{index}] has unknown keys {sorted(set(edge) - EDGE_KEYS)}")
        edge_type = require_string(edge.get("edge_type"), f"{case.name}: edges[{index}].edge_type")
        require(edge_type in VALID_EDGE_TYPES, f"{case.name}: unsupported edge_type {edge_type!r}")
        src = require_string(edge.get("src_external_key"), f"{case.name}: edges[{index}].src_external_key")
        dst = require_string(edge.get("dst_external_key"), f"{case.name}: edges[{index}].dst_external_key")
        require(src in node_keys, f"{case.name}: edges[{index}] src references unknown node {src!r}")
        require(dst in node_keys, f"{case.name}: edges[{index}] dst references unknown node {dst!r}")
        require(src != dst, f"{case.name}: edges[{index}] links a node to itself")
        confidence = edge.get("confidence", 1.0)
        require(isinstance(confidence, (int, float)) and 0 <= confidence <= 1, f"{case.name}: edges[{index}].confidence out of range")
        if "properties" in edge:
            require(isinstance(edge["properties"], dict), f"{case.name}: edges[{index}].properties must be an object")

    for index, warning_value in enumerate(warnings):
        warning = require_dict(warning_value, f"{case.name}: warnings[{index}]")
        require(set(warning) <= WARNING_KEYS, f"{case.name}: warnings[{index}] has unknown keys {sorted(set(warning) - WARNING_KEYS)}")
        require_string(warning.get("code"), f"{case.name}: warnings[{index}].code")
        require_string(warning.get("message"), f"{case.name}: warnings[{index}].message")


def validate_source_artifact(case: ParserCase, value: Any) -> None:
    artifact = require_dict(value, f"{case.name}: source_artifacts[0]")
    require(set(artifact) <= SOURCE_ARTIFACT_KEYS, f"{case.name}: source_artifacts[0] has unknown keys")
    require(artifact.get("file_name") == case.input_file.name, f"{case.name}: source file_name mismatch")
    require(artifact.get("sha256") == sha256(case.input_file), f"{case.name}: source sha256 mismatch")


def require_dict(value: Any, label: str) -> dict[str, Any]:
    require(isinstance(value, dict), f"{label} must be an object")
    return value


def require_list(value: Any, label: str) -> list[Any]:
    require(isinstance(value, list), f"{label} must be an array")
    return value


def require_string(value: Any, label: str) -> str:
    require(isinstance(value, str) and value.strip() != "", f"{label} must be a non-empty string")
    return value


def require(condition: bool, message: str) -> None:
    if not condition:
        raise SystemExit(message)


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


if __name__ == "__main__":
    raise SystemExit(main())
