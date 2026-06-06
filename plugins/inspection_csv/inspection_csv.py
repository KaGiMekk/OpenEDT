#!/usr/bin/env python3
"""Convert inspection CSV measurements into an OpenEDT import manifest."""

from __future__ import annotations

import argparse
import csv
import hashlib
import json
from contextlib import suppress
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--artifact-id", default="")
    args = parser.parse_args()

    input_path = Path(args.input)
    rows = read_rows(input_path)
    nodes = []
    edges = []
    warnings = []

    for index, row in enumerate(rows, start=1):
        part_number = clean(row.get("part_number"))
        revision = clean(row.get("revision"))
        feature_id = clean(row.get("feature_id")) or f"FEATURE-{index:04d}"
        result_key = f"INS-{index:04d}-{feature_id}"
        feature_key = feature_id if not part_number else f"{part_number}-{revision}-{feature_id}".strip("-")
        result = clean(row.get("result")) or compute_result(row)
        nodes.append({
            "external_key": feature_key,
            "node_type": "feature",
            "title": feature_id,
            "status": "released",
            "properties": {
                "part_number": part_number,
                "revision": revision,
            },
        })
        nodes.append({
            "external_key": result_key,
            "node_type": "inspection_result",
            "title": f"{feature_id} measured {clean(row.get('measured'))} {clean(row.get('unit'))}",
            "status": result,
            "properties": {
                "nominal": clean(row.get("nominal")),
                "lower_tol": clean(row.get("lower_tol")),
                "upper_tol": clean(row.get("upper_tol")),
                "measured": clean(row.get("measured")),
                "unit": clean(row.get("unit")),
                "machine": clean(row.get("machine")),
                "operator": clean(row.get("operator")),
                "timestamp": clean(row.get("timestamp")),
            },
        })
        edges.append({
            "edge_type": "EVIDENCED_BY",
            "src_external_key": feature_key,
            "dst_external_key": result_key,
            "confidence": 1.0,
        })
        if result == "fail":
            nc_key = f"NC-{index:04d}-{feature_id}"
            nodes.append({
                "external_key": nc_key,
                "node_type": "nonconformity",
                "title": f"{feature_id} out of tolerance",
                "status": "open",
                "properties": {"source": "inspection_csv"},
            })
            edges.append({
                "edge_type": "NONCONFORMITY_AGAINST",
                "src_external_key": nc_key,
                "dst_external_key": feature_key,
                "confidence": 1.0,
            })
        if not clean(row.get("measured")):
            warnings.append({"code": "MISSING_MEASURED_VALUE", "message": f"Row {index} has no measured value."})

    manifest = {
        "schema_version": "openedt.import_manifest.v1",
        "parser": {"name": "inspection_csv", "version": "0.1.0"},
        "source_artifacts": [{
            "artifact_id": args.artifact_id,
            "sha256": sha256(input_path),
            "file_name": input_path.name,
        }],
        "units": {"length": "mm"},
        "nodes": dedupe_nodes(nodes),
        "edges": edges,
        "warnings": warnings,
    }
    Path(args.output).write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    return 0


def read_rows(path: Path) -> list[dict[str, str]]:
    with path.open("r", encoding="utf-8-sig", newline="") as handle:
        sample = handle.read(4096)
        handle.seek(0)
        dialect = csv.excel
        with suppress(csv.Error):
            dialect = csv.Sniffer().sniff(sample, delimiters=",\t;")
        reader = csv.DictReader(handle, dialect=dialect)
        return [dict(row) for row in reader]


def clean(value: object) -> str:
    if value is None:
        return ""
    return str(value).strip()


def compute_result(row: dict[str, str]) -> str:
    try:
        nominal = float(clean(row.get("nominal")))
        lower = float(clean(row.get("lower_tol")))
        upper = float(clean(row.get("upper_tol")))
        measured = float(clean(row.get("measured")))
    except ValueError:
        return "pending"
    return "pass" if nominal + lower <= measured <= nominal + upper else "fail"


def dedupe_nodes(nodes: list[dict]) -> list[dict]:
    out = {}
    for node in nodes:
        out[node["external_key"]] = node
    return list(out.values())


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


if __name__ == "__main__":
    raise SystemExit(main())
