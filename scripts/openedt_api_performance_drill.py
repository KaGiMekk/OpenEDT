#!/usr/bin/env python3
"""Run a deployment-level OpenEDT API performance drill."""

from __future__ import annotations

import argparse
import json
import math
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor, as_completed
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Callable


SCHEMA_VERSION = "openedt.import_manifest.v1"
DEFAULT_ACTOR_ID = "00000000-0000-0000-0000-000000000001"
DEFAULT_ACTOR_EMAIL = "dev@openedt.local"
DEFAULT_ACTOR_NAME = "OpenEDT Dev"

GROUP_NODE_TYPES = [
    "requirement",
    "part_revision",
    "feature",
    "simulation_run",
    "artifact",
    "manufacturing_route",
    "operation",
    "inspection_plan",
    "inspection_result",
    "nonconformity",
    "supplier",
    "risk",
]

ACCEPTED_STATUSES = {"accepted", "approved", "released", "complete", "completed", "pass", "passed"}


@dataclass(frozen=True)
class DrillOperation:
    name: str
    method: str
    path: str
    payload: dict[str, Any] | None
    threshold_ms: float


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    subcommands = parser.add_subparsers(dest="command", required=True)

    subcommands.add_parser("self-test", help="Validate synthetic fixture generation and percentile math without network access")

    run_parser = subcommands.add_parser("run", help="Run the drill against a live OpenEDT API")
    run_parser.add_argument("--base-url", default=os.getenv("OPENEDT_API_URL", "http://localhost:8080"))
    run_parser.add_argument("--api-key", default=os.getenv("OPENEDT_API_KEY", ""))
    run_parser.add_argument("--actor-id", default=os.getenv("OPENEDT_ACTOR_ID", DEFAULT_ACTOR_ID))
    run_parser.add_argument("--actor-email", default=os.getenv("OPENEDT_ACTOR_EMAIL", DEFAULT_ACTOR_EMAIL))
    run_parser.add_argument("--actor-name", default=os.getenv("OPENEDT_ACTOR_NAME", DEFAULT_ACTOR_NAME))
    run_parser.add_argument("--project-id", default="", help="Existing project ID. If omitted, the drill creates an org and project.")
    run_parser.add_argument("--start-node-id", default="", help="Node ID to use for neighborhood and impact measurements.")
    run_parser.add_argument("--skip-seed", action="store_true", help="Do not import synthetic data; requires --project-id and --start-node-id.")
    run_parser.add_argument("--nodes", type=int, default=1000, help="Synthetic node count for import seeding.")
    run_parser.add_argument("--edges", type=int, default=5000, help="Synthetic edge count for import seeding.")
    run_parser.add_argument("--samples", type=int, default=10, help="Measured samples per endpoint.")
    run_parser.add_argument("--warmup", type=int, default=2, help="Warmup samples per endpoint before measurement.")
    run_parser.add_argument("--concurrency", type=int, default=1, help="Concurrent requests per measured endpoint.")
    run_parser.add_argument("--timeout-seconds", type=float, default=120.0)
    run_parser.add_argument("--read-p95-ms", type=float, default=500.0)
    run_parser.add_argument("--impact-p95-ms", type=float, default=2500.0)
    run_parser.add_argument("--warn-only", action="store_true", help="Report threshold failures without exiting non-zero.")
    run_parser.add_argument("--include-exports", action="store_true", help="Also measure traceability and graph CSV exports.")
    run_parser.add_argument("--json-output", default="", help="Optional path for a JSON drill report.")
    run_parser.add_argument("--dataset-prefix", default="", help="External-key prefix for synthetic import data.")

    args = parser.parse_args()
    if args.command == "self-test":
        return self_test()
    if args.command == "run":
        return run_drill(args)
    raise SystemExit(f"unsupported command {args.command!r}")


def self_test() -> int:
    manifest = build_synthetic_manifest(node_count=61, edge_count=250, prefix="SELFTEST")
    nodes = manifest["nodes"]
    edges = manifest["edges"]
    require(len(nodes) == 61, f"self-test generated {len(nodes)} nodes")
    require(len(edges) == 250, f"self-test generated {len(edges)} edges")
    validate_synthetic_manifest(manifest)
    require(percentile([1, 2, 3, 4, 5], 95) == 5, "nearest-rank percentile failed")
    require(percentile([10], 95) == 10, "single-sample percentile failed")
    print("api performance drill self-test ok")
    return 0


def run_drill(args: argparse.Namespace) -> int:
    validate_run_args(args)
    client = APIClient(
        base_url=args.base_url,
        timeout_seconds=args.timeout_seconds,
        api_key=args.api_key,
        actor_id=args.actor_id,
        actor_email=args.actor_email,
        actor_name=args.actor_name,
    )
    health = client.get("/healthz")
    require(isinstance(health, dict) and health.get("status") == "ok", "API health check did not return status ok")

    project_id = args.project_id.strip()
    setup_metrics: dict[str, float] = {}
    if not project_id:
        project_id = create_drill_project(client, setup_metrics)

    if not args.skip_seed:
        prefix = args.dataset_prefix.strip() or "PERF-" + str(int(time.time()))
        seed_synthetic_project(client, project_id, args.nodes, args.edges, prefix, setup_metrics)

    start_node_id = args.start_node_id.strip() or first_requirement_id(client, project_id)
    operations = drill_operations(project_id, start_node_id, args)
    results = [measure_operation(client, operation, args.samples, args.warmup, args.concurrency) for operation in operations]
    report = {
        "project_id": project_id,
        "start_node_id": start_node_id,
        "seed": {
            "skipped": bool(args.skip_seed),
            "nodes": 0 if args.skip_seed else args.nodes,
            "edges": 0 if args.skip_seed else args.edges,
            "setup_ms": setup_metrics,
        },
        "samples": args.samples,
        "warmup": args.warmup,
        "concurrency": args.concurrency,
        "results": results,
    }
    print_report(report)
    if args.json_output:
        output_path = Path(args.json_output)
        output_path.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
        print(f"wrote {output_path}")

    failures = [result for result in results if result["p95_ms"] > result["threshold_ms"]]
    if failures and not args.warn_only:
        names = ", ".join(result["name"] for result in failures)
        raise SystemExit(f"p95 threshold failed for: {names}")
    return 0


def validate_run_args(args: argparse.Namespace) -> None:
    require(args.nodes >= 13, "--nodes must be at least 13")
    require(args.edges > 0, "--edges must be positive")
    require(args.samples > 0, "--samples must be positive")
    require(args.warmup >= 0, "--warmup must be non-negative")
    require(args.concurrency > 0, "--concurrency must be positive")
    if args.skip_seed:
        require(args.project_id.strip() != "", "--skip-seed requires --project-id")
        require(args.start_node_id.strip() != "", "--skip-seed requires --start-node-id")


def create_drill_project(client: "APIClient", setup_metrics: dict[str, float]) -> str:
    stamp = str(int(time.time()))
    org_slug = "perf-" + stamp[-10:]
    project_key = "PERF" + stamp[-8:]
    org, org_ms = timed(lambda: client.post("/api/v1/orgs", {"slug": org_slug, "name": "OpenEDT Performance Drill"}))
    setup_metrics["create_org_ms"] = org_ms
    org_id = require_string(require_dict(org, "create org response").get("id"), "organization id")
    project, project_ms = timed(lambda: client.post("/api/v1/projects", {
        "org_id": org_id,
        "key": project_key,
        "name": "OpenEDT API Performance Drill",
        "description": "Synthetic project created by scripts/openedt_api_performance_drill.py",
        "unit_system": "SI",
    }))
    setup_metrics["create_project_ms"] = project_ms
    return require_string(require_dict(project, "create project response").get("id"), "project id")


def seed_synthetic_project(
    client: "APIClient",
    project_id: str,
    node_count: int,
    edge_count: int,
    prefix: str,
    setup_metrics: dict[str, float],
) -> None:
    manifest = build_synthetic_manifest(node_count=node_count, edge_count=edge_count, prefix=prefix)
    validate_synthetic_manifest(manifest)
    preview, preview_ms = timed(lambda: client.post(f"/api/v1/projects/{project_id}/imports", manifest))
    setup_metrics["import_preview_ms"] = preview_ms
    preview_id = require_string(require_dict(preview, "import preview response").get("id"), "import preview id")
    commit, commit_ms = timed(lambda: client.post(f"/api/v1/projects/{project_id}/imports/{preview_id}/commit", {}))
    setup_metrics["import_commit_ms"] = commit_ms
    commit_obj = require_dict(commit, "import commit response")
    created_nodes = int(commit_obj.get("created_nodes", 0))
    created_edges = int(commit_obj.get("created_edges", 0))
    require(created_nodes > 0, "synthetic import did not create nodes")
    require(created_edges > 0, "synthetic import did not create edges")


def first_requirement_id(client: "APIClient", project_id: str) -> str:
    response = client.get(f"/api/v1/projects/{project_id}/nodes?node_type=requirement&limit=1")
    nodes = require_list(require_dict(response, "list nodes response").get("nodes"), "nodes")
    require(nodes, "project has no requirement nodes; provide --start-node-id or seed the project")
    return require_string(require_dict(nodes[0], "first requirement").get("id"), "first requirement id")


def drill_operations(project_id: str, start_node_id: str, args: argparse.Namespace) -> list[DrillOperation]:
    operations = [
        DrillOperation(
            name="requirements_coverage",
            method="GET",
            path=f"/api/v1/projects/{project_id}/requirements/coverage",
            payload=None,
            threshold_ms=args.read_p95_ms,
        ),
        DrillOperation(
            name="quality_summary",
            method="GET",
            path=f"/api/v1/projects/{project_id}/quality/summary",
            payload=None,
            threshold_ms=args.read_p95_ms,
        ),
        DrillOperation(
            name="search",
            method="GET",
            path=f"/api/v1/projects/{project_id}/search?" + urllib.parse.urlencode({"q": "critical", "limit": "25"}),
            payload=None,
            threshold_ms=args.read_p95_ms,
        ),
        DrillOperation(
            name="neighborhood_depth_2",
            method="GET",
            path=f"/api/v1/projects/{project_id}/graph/neighborhood?" + urllib.parse.urlencode({
                "start_node_id": start_node_id,
                "max_depth": "2",
                "direction": "both",
            }),
            payload=None,
            threshold_ms=args.read_p95_ms,
        ),
        DrillOperation(
            name="impact_depth_4",
            method="POST",
            path=f"/api/v1/projects/{project_id}/impact",
            payload={
                "start_node_id": start_node_id,
                "max_depth": 4,
                "direction": "both",
                "include_paths": False,
                "risk_weighting": True,
            },
            threshold_ms=args.impact_p95_ms,
        ),
    ]
    if args.include_exports:
        operations.extend([
            DrillOperation(
                name="export_traceability_csv",
                method="GET",
                path=f"/api/v1/projects/{project_id}/exports/traceability?format=csv",
                payload=None,
                threshold_ms=args.impact_p95_ms,
            ),
            DrillOperation(
                name="export_graph_nodes_csv",
                method="GET",
                path=f"/api/v1/projects/{project_id}/exports/graph?format=nodes_csv",
                payload=None,
                threshold_ms=args.impact_p95_ms,
            ),
        ])
    return operations


def measure_operation(
    client: "APIClient",
    operation: DrillOperation,
    samples: int,
    warmup: int,
    concurrency: int,
) -> dict[str, Any]:
    for _ in range(warmup):
        request_once(client, operation)

    durations: list[float] = []
    with ThreadPoolExecutor(max_workers=concurrency) as executor:
        futures = [executor.submit(request_once, client, operation) for _ in range(samples)]
        for future in as_completed(futures):
            durations.append(future.result())
    durations.sort()
    return {
        "name": operation.name,
        "samples": samples,
        "min_ms": round(durations[0], 3),
        "p50_ms": round(percentile(durations, 50), 3),
        "p95_ms": round(percentile(durations, 95), 3),
        "max_ms": round(durations[-1], 3),
        "threshold_ms": operation.threshold_ms,
        "passed": percentile(durations, 95) <= operation.threshold_ms,
    }


def request_once(client: "APIClient", operation: DrillOperation) -> float:
    _, elapsed_ms = timed(lambda: client.request(operation.method, operation.path, operation.payload))
    return elapsed_ms


def print_report(report: dict[str, Any]) -> None:
    print(f"project_id: {report['project_id']}")
    print(f"start_node_id: {report['start_node_id']}")
    setup = report["seed"]["setup_ms"]
    if setup:
        print("setup:")
        for key in sorted(setup):
            print(f"  {key}: {setup[key]:.3f} ms")
    print("results:")
    print("  name                         p50 ms    p95 ms    max ms   threshold   status")
    for result in report["results"]:
        status = "ok" if result["passed"] else "fail"
        print(
            "  "
            + f"{result['name']:<27}"
            + f"{result['p50_ms']:>8.3f}"
            + f"{result['p95_ms']:>10.3f}"
            + f"{result['max_ms']:>10.3f}"
            + f"{result['threshold_ms']:>12.3f}"
            + f"   {status}"
        )


def build_synthetic_manifest(node_count: int, edge_count: int, prefix: str) -> dict[str, Any]:
    require(node_count >= 13, "synthetic manifest requires at least 13 nodes")
    normalized_prefix = normalize_external_key(prefix)
    groups = max(1, (node_count - 1) // len(GROUP_NODE_TYPES))
    nodes: list[dict[str, Any]] = [{
        "external_key": f"{normalized_prefix}-ASM-ROOT",
        "node_type": "assembly",
        "title": f"{normalized_prefix} synthetic root assembly",
        "status": "released",
        "properties": {"source": "openedt_api_performance_drill", "criticality": "high"},
    }]
    edges: list[dict[str, Any]] = []

    for index in range(groups):
        keys = synthetic_group_keys(normalized_prefix, index)
        failed = index % 10 == 0
        nodes.extend(synthetic_group_nodes(keys, index, failed))
        edges.extend(synthetic_group_edges(normalized_prefix, keys, failed))

    extra_index = 0
    while len(nodes) < node_count:
        nodes.append({
            "external_key": f"{normalized_prefix}-EXTRA-{extra_index:06d}",
            "node_type": "risk",
            "title": f"Synthetic extra risk {extra_index}",
            "status": "mitigated",
            "properties": {"source": "openedt_api_performance_drill"},
        })
        extra_index += 1

    if len(edges) > edge_count:
        raise SystemExit(f"--edges must be at least {len(edges)} for {node_count} nodes to preserve complete traceability")

    node_keys = [node["external_key"] for node in nodes]
    edge_keys = {(edge["edge_type"], edge["src_external_key"], edge["dst_external_key"]) for edge in edges}
    cursor = 0
    offsets = [7, 13, 29, 53, 97, 193, 389, 769]
    while len(edges) < edge_count:
        src = node_keys[cursor % len(node_keys)]
        offset = offsets[(cursor // len(node_keys)) % len(offsets)]
        dst = node_keys[(cursor + offset) % len(node_keys)]
        cursor += 1
        if src == dst:
            continue
        edge_key = ("REFERENCES", src, dst)
        if edge_key in edge_keys:
            continue
        edge_keys.add(edge_key)
        edges.append({
            "edge_type": "REFERENCES",
            "src_external_key": src,
            "dst_external_key": dst,
            "confidence": 0.75,
            "properties": {"relation": "synthetic_density"},
        })

    return {
        "schema_version": SCHEMA_VERSION,
        "parser": {"name": "api_performance_drill", "version": "0.1.0"},
        "source_artifacts": [],
        "units": {"length": "mm", "force": "N", "duration": "ms"},
        "nodes": nodes[:node_count],
        "edges": edges,
        "warnings": [],
    }


def synthetic_group_keys(prefix: str, index: int) -> dict[str, str]:
    suffix = f"{index:06d}"
    return {
        "requirement": f"{prefix}-REQ-{suffix}",
        "part": f"{prefix}-PART-{suffix}",
        "feature": f"{prefix}-FEAT-{suffix}",
        "simulation": f"{prefix}-SIM-{suffix}",
        "artifact": f"{prefix}-ART-{suffix}",
        "route": f"{prefix}-ROUTE-{suffix}",
        "operation": f"{prefix}-OP-{suffix}",
        "plan": f"{prefix}-PLAN-{suffix}",
        "inspection": f"{prefix}-INS-{suffix}",
        "nonconformity": f"{prefix}-NC-{suffix}",
        "supplier": f"{prefix}-SUP-{suffix}",
        "risk": f"{prefix}-RISK-{suffix}",
    }


def synthetic_group_nodes(keys: dict[str, str], index: int, failed: bool) -> list[dict[str, Any]]:
    suffix = f"{index:06d}"
    inspection_status = "fail" if failed else "pass"
    nc_status = "open" if failed else "closed"
    return [
        node(keys["requirement"], "requirement", f"Synthetic requirement {suffix}", "approved", {"criticality": "high", "priority": "must"}),
        node(keys["part"], "part_revision", f"Synthetic part revision {suffix}", "released", {"part_number": f"PERF-PART-{suffix}", "revision": "A"}),
        node(keys["feature"], "feature", f"Synthetic critical feature {suffix}", "released", {"feature_id": f"FEAT-{suffix}", "criticality": "high"}),
        node(keys["simulation"], "simulation_run", f"Synthetic simulation {suffix}", "pass", {"solver": "synthetic", "metric": "stress_margin"}),
        node(keys["artifact"], "artifact", f"Synthetic simulation report {suffix}", "accepted", {"artifact_type": "simulation_report"}),
        node(keys["route"], "manufacturing_route", f"Synthetic route {suffix}", "released", {"route_key": f"ROUTE-{suffix}"}),
        node(keys["operation"], "operation", f"Synthetic operation {suffix}", "released", {"sequence": index + 1, "operation_type": "cnc_milling"}),
        node(keys["plan"], "inspection_plan", f"Synthetic inspection plan {suffix}", "released", {"method": "CMM"}),
        node(keys["inspection"], "inspection_result", f"Synthetic inspection result {suffix}", inspection_status, {"feature_id": f"FEAT-{suffix}"}),
        node(keys["nonconformity"], "nonconformity", f"Synthetic nonconformity {suffix}", nc_status, {"severity": "major" if failed else "none"}),
        node(keys["supplier"], "supplier", f"Synthetic supplier {suffix}", "approved", {"supplier_type": "synthetic"}),
        node(keys["risk"], "risk", f"Synthetic risk {suffix}", "mitigated", {"severity": "medium"}),
    ]


def synthetic_group_edges(prefix: str, keys: dict[str, str], failed: bool) -> list[dict[str, Any]]:
    edges = [
        edge("CONTAINS", f"{prefix}-ASM-ROOT", keys["part"], 1.0, {"quantity": 1}),
        edge("HAS_FEATURE", keys["part"], keys["feature"], 1.0),
        edge("MANUFACTURED_BY", keys["part"], keys["route"], 1.0),
        edge("HAS_OPERATION", keys["route"], keys["operation"], 1.0),
        edge("REFERENCES", keys["operation"], keys["feature"], 1.0, {"relation": "operation_feature"}),
        edge("INSPECTED_BY", keys["feature"], keys["plan"], 1.0),
        edge("INSPECTED_BY", keys["operation"], keys["plan"], 1.0),
        edge("RESULT_OF", keys["inspection"], keys["plan"], 1.0),
        edge("EVIDENCED_BY", keys["feature"], keys["inspection"], 1.0),
        edge("EVIDENCED_BY", keys["operation"], keys["inspection"], 1.0),
        edge("ALLOCATED_TO", keys["requirement"], keys["part"], 1.0),
        edge("VERIFIED_BY", keys["requirement"], keys["simulation"], 1.0),
        edge("EVIDENCED_BY", keys["simulation"], keys["artifact"], 1.0),
        edge("SOURCED_FROM", keys["part"], keys["supplier"], 1.0),
        edge("AFFECTS", keys["risk"], keys["requirement"], 0.9),
    ]
    if failed:
        edges.extend([
            edge("NONCONFORMITY_AGAINST", keys["nonconformity"], keys["feature"], 1.0),
            edge("REFERENCES", keys["nonconformity"], keys["inspection"], 1.0, {"relation": "inspection_result"}),
        ])
    return edges


def node(external_key: str, node_type: str, title: str, status: str, properties: dict[str, Any]) -> dict[str, Any]:
    return {
        "external_key": external_key,
        "node_type": node_type,
        "title": title,
        "status": status,
        "properties": properties,
    }


def edge(
    edge_type: str,
    src: str,
    dst: str,
    confidence: float,
    properties: dict[str, Any] | None = None,
) -> dict[str, Any]:
    value: dict[str, Any] = {
        "edge_type": edge_type,
        "src_external_key": src,
        "dst_external_key": dst,
        "confidence": confidence,
    }
    if properties is not None:
        value["properties"] = properties
    return value


def validate_synthetic_manifest(manifest: dict[str, Any]) -> None:
    require(manifest.get("schema_version") == SCHEMA_VERSION, "synthetic schema_version mismatch")
    nodes = require_list(manifest.get("nodes"), "nodes")
    edges = require_list(manifest.get("edges"), "edges")
    by_key: dict[str, dict[str, Any]] = {}
    for node_value in nodes:
        node_obj = require_dict(node_value, "node")
        key = require_string(node_obj.get("external_key"), "node.external_key")
        require(key not in by_key, f"duplicate synthetic node key {key}")
        by_key[key] = node_obj
    for edge_value in edges:
        edge_obj = require_dict(edge_value, "edge")
        src = require_string(edge_obj.get("src_external_key"), "edge.src_external_key")
        dst = require_string(edge_obj.get("dst_external_key"), "edge.dst_external_key")
        require(src in by_key, f"synthetic edge references missing source {src}")
        require(dst in by_key, f"synthetic edge references missing destination {dst}")
        require(src != dst, "synthetic edge links a node to itself")
    incomplete = [
        key for key, node_obj in by_key.items()
        if node_obj.get("node_type") == "requirement" and not requirement_complete(key, by_key, edges)
    ]
    require(not incomplete, f"synthetic requirements are incomplete: {', '.join(incomplete[:5])}")


def requirement_complete(requirement_key: str, nodes: dict[str, dict[str, Any]], edges: list[Any]) -> bool:
    allocated = set()
    verifiers = set()
    for edge_value in edges:
        edge_obj = require_dict(edge_value, "edge")
        if edge_obj["edge_type"] == "ALLOCATED_TO" and edge_obj["src_external_key"] == requirement_key:
            allocated.add(edge_obj["dst_external_key"])
        if edge_obj["edge_type"] == "SATISFIES" and edge_obj["dst_external_key"] == requirement_key:
            allocated.add(edge_obj["src_external_key"])
        if edge_obj["edge_type"] == "VERIFIED_BY" and edge_obj["src_external_key"] == requirement_key:
            verifiers.add(edge_obj["dst_external_key"])
    if not allocated or not verifiers:
        return False
    evidence_sources = {requirement_key, *verifiers}
    for edge_value in edges:
        edge_obj = require_dict(edge_value, "edge")
        if edge_obj["edge_type"] == "EVIDENCED_BY" and edge_obj["src_external_key"] in evidence_sources:
            if accepted(nodes[edge_obj["dst_external_key"]]):
                return True
        if edge_obj["edge_type"] == "RESULT_OF" and edge_obj["dst_external_key"] in verifiers:
            if accepted(nodes[edge_obj["src_external_key"]]):
                return True
    return False


class APIClient:
    def __init__(
        self,
        base_url: str,
        timeout_seconds: float,
        api_key: str,
        actor_id: str,
        actor_email: str,
        actor_name: str,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        self.timeout_seconds = timeout_seconds
        self.api_key = api_key.strip()
        self.actor_id = actor_id
        self.actor_email = actor_email
        self.actor_name = actor_name

    def get(self, path: str) -> Any:
        return self.request("GET", path, None)

    def post(self, path: str, payload: dict[str, Any]) -> Any:
        return self.request("POST", path, payload)

    def request(self, method: str, path: str, payload: dict[str, Any] | None) -> Any:
        body = None if payload is None else json.dumps(payload).encode("utf-8")
        request = urllib.request.Request(self.base_url + path, data=body, method=method)
        if payload is not None:
            request.add_header("Content-Type", "application/json")
        if self.api_key:
            request.add_header("Authorization", "Bearer " + self.api_key)
        else:
            request.add_header("X-OpenEDT-Actor-ID", self.actor_id)
            request.add_header("X-OpenEDT-User-Email", self.actor_email)
            request.add_header("X-OpenEDT-User-Name", self.actor_name)
        try:
            with urllib.request.urlopen(request, timeout=self.timeout_seconds) as response:
                data = response.read()
                content_type = response.headers.get("Content-Type", "")
        except urllib.error.HTTPError as exc:
            message = exc.read().decode("utf-8", errors="replace").strip()
            raise RuntimeError(f"{method} {path} failed with {exc.code}: {message}") from exc
        except urllib.error.URLError as exc:
            raise RuntimeError(f"{method} {path} failed: {exc}") from exc
        if "application/json" in content_type:
            return json.loads(data.decode("utf-8"))
        return data


def timed(callback: Callable[[], Any]) -> tuple[Any, float]:
    started = time.perf_counter()
    value = callback()
    return value, (time.perf_counter() - started) * 1000.0


def percentile(values: list[float] | list[int], percent: float) -> float:
    require(values, "percentile requires at least one value")
    ordered = sorted(values)
    rank = max(1, math.ceil((percent / 100.0) * len(ordered)))
    return float(ordered[rank - 1])


def normalize_external_key(value: str) -> str:
    cleaned = "".join(ch if ch.isalnum() else "-" for ch in value.upper()).strip("-")
    return cleaned or "PERF"


def accepted(node_obj: dict[str, Any]) -> bool:
    return str(node_obj.get("status", "")).strip().lower() in ACCEPTED_STATUSES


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
