#!/usr/bin/env python3
"""Validate the checked-in design-to-inspection demo dataset."""

from __future__ import annotations

import csv
import hashlib
import json
import sys
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any


ROOT = Path(__file__).resolve().parents[1]
DEMO_DIR = ROOT / "examples/design-to-inspection-demo"
MANIFEST_PATH = DEMO_DIR / "import_manifest.json"
WEB_MANIFEST_PATH = ROOT / "apps/web/public/demo/import_manifest.json"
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

ACCEPTED_STATUSES = {"accepted", "approved", "released", "complete", "completed", "pass", "passed"}
TOP_LEVEL_KEYS = {"schema_version", "parser", "source_artifacts", "units", "nodes", "edges", "warnings"}
NODE_KEYS = {"external_key", "node_type", "title", "status", "properties"}
EDGE_KEYS = {"edge_type", "src_external_key", "dst_external_key", "properties", "rationale", "confidence"}
SOURCE_ARTIFACT_KEYS = {"artifact_id", "sha256", "file_name"}
WARNING_KEYS = {"code", "message"}


def main() -> int:
    manifest = load_manifest()
    validate_web_manifest_copy()
    nodes = validate_manifest_contract(manifest)
    edges = manifest["edges"]
    validate_source_artifacts(manifest["source_artifacts"])
    validate_requirements_csv(nodes)
    validate_bom_csv(nodes, edges)
    validate_manufacturing_route_csv(nodes, edges)
    validate_inspection_csv(nodes, edges)
    validate_simulation_csv(nodes, edges)
    validate_digital_thread(nodes, edges)
    print(f"demo dataset ok: {len(nodes)} nodes, {len(edges)} edges, {complete_requirement_count(nodes, edges)} requirements complete")
    return 0


def load_manifest() -> dict[str, Any]:
    require(MANIFEST_PATH.exists(), f"missing demo manifest {MANIFEST_PATH}")
    try:
        manifest = json.loads(MANIFEST_PATH.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        raise SystemExit(f"demo manifest is not valid JSON: {exc}") from exc
    require(isinstance(manifest, dict), "demo manifest must be a JSON object")
    return manifest


def validate_web_manifest_copy() -> None:
    require(WEB_MANIFEST_PATH.exists(), f"missing web demo manifest {WEB_MANIFEST_PATH}")
    require(
        WEB_MANIFEST_PATH.read_bytes() == MANIFEST_PATH.read_bytes(),
        "web demo manifest differs from canonical demo manifest",
    )


def validate_manifest_contract(manifest: dict[str, Any]) -> dict[str, dict[str, Any]]:
    require(set(manifest) <= TOP_LEVEL_KEYS, f"manifest has unknown top-level keys {sorted(set(manifest) - TOP_LEVEL_KEYS)}")
    for key in ["schema_version", "parser", "source_artifacts", "nodes", "edges"]:
        require(key in manifest, f"manifest missing {key}")
    require(manifest["schema_version"] == SCHEMA_VERSION, "manifest schema_version mismatch")

    parser = require_dict(manifest["parser"], "parser")
    require(parser.get("name") == "design_to_inspection_demo", "parser.name must identify the demo dataset")
    require_string(parser.get("version"), "parser.version")

    source_artifacts = require_list(manifest["source_artifacts"], "source_artifacts")
    require(len(source_artifacts) >= 5, "demo must list source artifacts")

    nodes_value = require_list(manifest["nodes"], "nodes")
    edges = require_list(manifest["edges"], "edges")
    warnings = require_list(manifest.get("warnings", []), "warnings")

    nodes: dict[str, dict[str, Any]] = {}
    for index, node_value in enumerate(nodes_value):
        node = require_dict(node_value, f"nodes[{index}]")
        require(set(node) <= NODE_KEYS, f"nodes[{index}] has unknown keys {sorted(set(node) - NODE_KEYS)}")
        external_key = require_string(node.get("external_key"), f"nodes[{index}].external_key")
        require(external_key not in nodes, f"duplicate node external_key {external_key!r}")
        node_type = require_string(node.get("node_type"), f"nodes[{index}].node_type")
        require(node_type in VALID_NODE_TYPES, f"nodes[{index}] unsupported node_type {node_type!r}")
        require_string(node.get("title"), f"nodes[{index}].title")
        if "status" in node:
            require_string(node.get("status"), f"nodes[{index}].status")
        if "properties" in node:
            require(isinstance(node["properties"], dict), f"nodes[{index}].properties must be an object")
        nodes[external_key] = node

    for index, edge_value in enumerate(edges):
        edge = require_dict(edge_value, f"edges[{index}]")
        require(set(edge) <= EDGE_KEYS, f"edges[{index}] has unknown keys {sorted(set(edge) - EDGE_KEYS)}")
        edge_type = require_string(edge.get("edge_type"), f"edges[{index}].edge_type")
        require(edge_type in VALID_EDGE_TYPES, f"edges[{index}] unsupported edge_type {edge_type!r}")
        src = require_string(edge.get("src_external_key"), f"edges[{index}].src_external_key")
        dst = require_string(edge.get("dst_external_key"), f"edges[{index}].dst_external_key")
        require(src in nodes, f"edges[{index}] references unknown src node {src!r}")
        require(dst in nodes, f"edges[{index}] references unknown dst node {dst!r}")
        require(src != dst, f"edges[{index}] links node {src!r} to itself")
        confidence = edge.get("confidence", 1.0)
        require(isinstance(confidence, (int, float)) and 0 <= confidence <= 1, f"edges[{index}].confidence out of range")
        if "properties" in edge:
            require(isinstance(edge["properties"], dict), f"edges[{index}].properties must be an object")

    for index, warning_value in enumerate(warnings):
        warning = require_dict(warning_value, f"warnings[{index}]")
        require(set(warning) <= WARNING_KEYS, f"warnings[{index}] has unknown keys {sorted(set(warning) - WARNING_KEYS)}")
        require_string(warning.get("code"), f"warnings[{index}].code")
        require_string(warning.get("message"), f"warnings[{index}].message")

    return nodes


def validate_source_artifacts(source_artifacts: list[Any]) -> None:
    seen_ids: set[str] = set()
    for index, value in enumerate(source_artifacts):
        artifact = require_dict(value, f"source_artifacts[{index}]")
        require(set(artifact) <= SOURCE_ARTIFACT_KEYS, f"source_artifacts[{index}] has unknown keys")
        artifact_id = require_string(artifact.get("artifact_id"), f"source_artifacts[{index}].artifact_id")
        require(artifact_id not in seen_ids, f"duplicate source artifact id {artifact_id!r}")
        seen_ids.add(artifact_id)
        file_name = require_string(artifact.get("file_name"), f"source_artifacts[{index}].file_name")
        expected_sha = require_string(artifact.get("sha256"), f"source_artifacts[{index}].sha256")
        require(len(expected_sha) == 64, f"source_artifacts[{index}].sha256 must be a 64-character digest")
        path = safe_demo_path(file_name)
        require(path.exists(), f"source artifact {file_name!r} does not exist")
        require(sha256(path) == expected_sha, f"source artifact {file_name!r} sha256 mismatch")


def validate_requirements_csv(nodes: dict[str, dict[str, Any]]) -> None:
    rows = read_csv("requirements.csv")
    require(len(rows) >= 5, "requirements.csv should contain a meaningful demo set")
    for row in rows:
        identifier = require_csv(row, "identifier", "requirements.csv")
        node = nodes.get(identifier)
        require(node is not None, f"requirement {identifier!r} is missing from manifest")
        require(node["node_type"] == "requirement", f"{identifier!r} must be a requirement node")
        require(node.get("title") == row["title"], f"{identifier!r} title differs from requirements.csv")
        require(properties(node).get("statement") == row["statement"], f"{identifier!r} statement differs from requirements.csv")


def validate_bom_csv(nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> None:
    rows = read_csv("bom.csv")
    assembly_key = "ASM-DRONE-MOUNT-A"
    require(nodes.get(assembly_key, {}).get("node_type") == "assembly", "demo assembly node is missing")
    contains = edge_pairs(edges, "CONTAINS")
    for row in rows:
        part_number = require_csv(row, "part_number", "bom.csv")
        revision = require_csv(row, "revision", "bom.csv")
        key = f"{part_number}-{revision}"
        require(key in nodes, f"BOM item {key!r} is missing from manifest")
        if key != assembly_key:
            require((assembly_key, key) in contains, f"assembly is missing CONTAINS edge to {key!r}")


def validate_manufacturing_route_csv(nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> None:
    rows = read_csv("manufacturing_route.csv")
    has_operation = edge_pairs(edges, "HAS_OPERATION")
    inspected_by = edge_pairs(edges, "INSPECTED_BY")
    for row in rows:
        operation_key = require_csv(row, "operation_key", "manufacturing_route.csv")
        operation = nodes.get(operation_key)
        require(operation is not None, f"operation {operation_key!r} is missing from manifest")
        require(operation["node_type"] == "operation", f"{operation_key!r} must be an operation node")
        require(any(dst == operation_key for _, dst in has_operation), f"{operation_key!r} is not linked from a route")
        require(any(src == operation_key for src, _ in inspected_by), f"{operation_key!r} has no inspection plan")
        require(properties(operation).get("sequence") == int(row["sequence"]), f"{operation_key!r} sequence differs from CSV")


def validate_inspection_csv(nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> None:
    rows = read_csv("inspection.csv")
    result_of = edge_pairs(edges, "RESULT_OF")
    evidenced_by = edge_pairs(edges, "EVIDENCED_BY")
    nc_edges = edge_pairs(edges, "NONCONFORMITY_AGAINST")
    failed_rows = 0
    for row in rows:
        result_key = require_csv(row, "result_key", "inspection.csv")
        plan_key = require_csv(row, "inspection_plan_key", "inspection.csv")
        feature_key = feature_external_key(row["part_number"], row["revision"], row["feature_id"])
        result = nodes.get(result_key)
        require(result is not None, f"inspection result {result_key!r} is missing from manifest")
        require(result["node_type"] == "inspection_result", f"{result_key!r} must be an inspection_result node")
        require((result_key, plan_key) in result_of, f"{result_key!r} is not linked to plan {plan_key!r}")
        require((feature_key, result_key) in evidenced_by, f"{feature_key!r} is not evidenced by {result_key!r}")
        require(result.get("status") == row["result"], f"{result_key!r} status differs from inspection.csv")
        if row["result"] == "fail":
            failed_rows += 1
            require(any(dst == feature_key for _, dst in nc_edges), f"failed feature {feature_key!r} has no nonconformity edge")
    require(failed_rows == 1, "demo inspection fixture should include exactly one failed result")


def validate_simulation_csv(nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> None:
    rows = read_csv("simulation_summary.csv")
    verified_by = edge_pairs(edges, "VERIFIED_BY")
    evidenced_by = edge_pairs(edges, "EVIDENCED_BY")
    for row in rows:
        simulation_key = require_csv(row, "simulation_key", "simulation_summary.csv")
        requirement_id = require_csv(row, "requirement_id", "simulation_summary.csv")
        report_file = require_csv(row, "report_file", "simulation_summary.csv")
        simulation = nodes.get(simulation_key)
        require(simulation is not None, f"simulation {simulation_key!r} is missing from manifest")
        require(simulation["node_type"] == "simulation_run", f"{simulation_key!r} must be a simulation_run node")
        require((requirement_id, simulation_key) in verified_by, f"{requirement_id!r} is not verified by {simulation_key!r}")
        artifact_keys = [dst for src, dst in evidenced_by if src == simulation_key and nodes[dst]["node_type"] == "artifact"]
        require(artifact_keys, f"{simulation_key!r} has no artifact evidence")
        for artifact_key in artifact_keys:
            require(properties(nodes[artifact_key]).get("file_name") == report_file, f"{artifact_key!r} file_name differs from simulation_summary.csv")


def validate_digital_thread(nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> None:
    node_type_counts = Counter(node["node_type"] for node in nodes.values())
    for node_type in [
        "requirement", "assembly", "part_revision", "feature", "simulation_run",
        "manufacturing_route", "operation", "inspection_plan", "inspection_result",
        "nonconformity", "artifact", "supplier", "material",
    ]:
        require(node_type_counts[node_type] > 0, f"demo missing node type {node_type}")

    edge_type_counts = Counter(edge["edge_type"] for edge in edges)
    for edge_type in [
        "ALLOCATED_TO", "VERIFIED_BY", "EVIDENCED_BY", "CONTAINS", "HAS_FEATURE",
        "MANUFACTURED_BY", "HAS_OPERATION", "INSPECTED_BY", "RESULT_OF",
        "NONCONFORMITY_AGAINST", "USES_MATERIAL", "SOURCED_FROM",
    ]:
        require(edge_type_counts[edge_type] > 0, f"demo missing edge type {edge_type}")

    incomplete = [
        key for key, node in nodes.items()
        if node["node_type"] == "requirement" and not requirement_is_complete(key, nodes, edges)
    ]
    require(not incomplete, f"requirements have incomplete traceability: {', '.join(sorted(incomplete))}")

    open_nonconformities = [
        key for key, node in nodes.items()
        if node["node_type"] == "nonconformity" and str(node.get("status", "")).lower() == "open"
    ]
    require(open_nonconformities, "demo must include an open nonconformity for quality workflows")

    impacted = reachable("REQ-CLEAR-003", edges, max_depth=4)
    require("RISK-CABLE-INTERFERENCE" in impacted, "clearance requirement impact path should reach cable interference risk")
    require("PRT-SHIM-A" in impacted, "clearance requirement impact path should reach cable standoff shim")


def requirement_is_complete(requirement_key: str, nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> bool:
    allocated = set()
    verifiers = set()
    for edge in edges:
        if edge["edge_type"] == "ALLOCATED_TO" and edge["src_external_key"] == requirement_key:
            allocated.add(edge["dst_external_key"])
        if edge["edge_type"] == "SATISFIES" and edge["dst_external_key"] == requirement_key:
            allocated.add(edge["src_external_key"])
        if edge["edge_type"] == "VERIFIED_BY" and edge["src_external_key"] == requirement_key:
            verifiers.add(edge["dst_external_key"])
    if not allocated or not verifiers:
        return False
    evidence_sources = {requirement_key, *verifiers}
    for edge in edges:
        if edge["edge_type"] == "EVIDENCED_BY" and edge["src_external_key"] in evidence_sources:
            if accepted(nodes[edge["dst_external_key"]]):
                return True
        if edge["edge_type"] == "RESULT_OF" and edge["dst_external_key"] in verifiers:
            if accepted(nodes[edge["src_external_key"]]):
                return True
    return False


def complete_requirement_count(nodes: dict[str, dict[str, Any]], edges: list[dict[str, Any]]) -> int:
    return sum(
        1
        for key, node in nodes.items()
        if node["node_type"] == "requirement" and requirement_is_complete(key, nodes, edges)
    )


def reachable(start_key: str, edges: list[dict[str, Any]], max_depth: int) -> set[str]:
    adjacency: dict[str, set[str]] = defaultdict(set)
    for edge in edges:
        src = edge["src_external_key"]
        dst = edge["dst_external_key"]
        adjacency[src].add(dst)
        adjacency[dst].add(src)
    seen = {start_key}
    frontier = {start_key}
    for _ in range(max_depth):
        next_frontier = set()
        for key in frontier:
            for neighbor in adjacency[key]:
                if neighbor not in seen:
                    seen.add(neighbor)
                    next_frontier.add(neighbor)
        frontier = next_frontier
        if not frontier:
            break
    return seen


def read_csv(file_name: str) -> list[dict[str, str]]:
    path = safe_demo_path(file_name)
    require(path.exists(), f"missing {file_name}")
    with path.open("r", encoding="utf-8-sig", newline="") as handle:
        return [dict(row) for row in csv.DictReader(handle)]


def safe_demo_path(file_name: str) -> Path:
    raw = Path(file_name)
    require(not raw.is_absolute(), f"source path {file_name!r} must be relative")
    require(".." not in raw.parts, f"source path {file_name!r} must not traverse directories")
    return DEMO_DIR / raw


def edge_pairs(edges: list[dict[str, Any]], edge_type: str) -> set[tuple[str, str]]:
    return {
        (edge["src_external_key"], edge["dst_external_key"])
        for edge in edges
        if edge["edge_type"] == edge_type
    }


def feature_external_key(part_number: str, revision: str, feature_id: str) -> str:
    if part_number == "ASM-DRONE-MOUNT":
        return f"FEAT-ASM-DRONE-MOUNT-{revision}-{feature_id}"
    return f"FEAT-{part_number}-{revision}-{feature_id}"


def properties(node: dict[str, Any]) -> dict[str, Any]:
    props = node.get("properties", {})
    require(isinstance(props, dict), f"{node.get('external_key', '<unknown>')} properties must be an object")
    return props


def accepted(node: dict[str, Any]) -> bool:
    return str(node.get("status", "")).strip().lower() in ACCEPTED_STATUSES


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def require_csv(row: dict[str, str], key: str, file_name: str) -> str:
    value = row.get(key, "").strip()
    require(value != "", f"{file_name} row missing {key}")
    return value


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


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except KeyboardInterrupt:
        sys.exit(130)
