#!/usr/bin/env python3
"""Convert a simple BOM CSV into an OpenEDT import manifest."""

from __future__ import annotations

import argparse
import csv
import hashlib
import json
from contextlib import suppress
from pathlib import Path


REQUIRED_COLUMNS = {"part_number", "name", "quantity"}


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--artifact-id", default="")
    args = parser.parse_args()

    input_path = Path(args.input)
    rows = read_rows(input_path)
    headers = set(rows[0].keys()) if rows else set()
    missing = sorted(REQUIRED_COLUMNS - headers)

    warnings = []
    if missing:
        warnings.append({
            "code": "MISSING_REQUIRED_COLUMNS",
            "message": "Missing BOM columns: " + ", ".join(missing),
        })

    assembly_key = input_path.stem.upper().replace(" ", "-") + "-ASM"
    nodes = [{
        "external_key": assembly_key,
        "node_type": "assembly",
        "title": input_path.stem.replace("_", " ").title(),
        "status": "draft",
        "properties": {"source": "csv_bom"},
    }]
    edges = []

    seen_parts = set()
    for index, row in enumerate(rows, start=1):
        part_number = clean(row.get("part_number")) or f"ROW-{index:04d}"
        name = clean(row.get("name")) or part_number
        node_key = part_number
        if node_key not in seen_parts:
            nodes.append({
                "external_key": node_key,
                "node_type": "part_revision",
                "title": name,
                "status": "concept",
                "properties": {
                    "part_number": part_number,
                    "revision": clean(row.get("revision")),
                    "mpn": clean(row.get("mpn")),
                    "supplier": clean(row.get("supplier")),
                    "material": clean(row.get("material")),
                    "unit_cost": clean(row.get("cost")),
                    "currency": clean(row.get("currency")),
                    "row_hash": row_hash(row),
                },
            })
            seen_parts.add(node_key)
        edges.append({
            "edge_type": "CONTAINS",
            "src_external_key": assembly_key,
            "dst_external_key": node_key,
            "confidence": 1.0,
            "properties": {
                "quantity": parse_number(row.get("quantity")),
                "unit": clean(row.get("unit")) or "each",
                "item_number": clean(row.get("item_number")),
            },
        })
        if not clean(row.get("mpn")):
            warnings.append({
                "code": "MISSING_MPN",
                "message": f"Row {index} has no manufacturer part number.",
            })

    manifest = {
        "schema_version": "openedt.import_manifest.v1",
        "parser": {"name": "csv_bom", "version": "0.1.0"},
        "source_artifacts": [{
            "artifact_id": args.artifact_id,
            "sha256": sha256(input_path),
            "file_name": input_path.name,
        }],
        "units": {"quantity": "each"},
        "nodes": nodes,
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


def parse_number(value: object) -> float:
    try:
        return float(clean(value))
    except ValueError:
        return 0


def row_hash(row: dict[str, str]) -> str:
    encoded = json.dumps(row, sort_keys=True).encode("utf-8")
    return hashlib.sha256(encoded).hexdigest()


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


if __name__ == "__main__":
    raise SystemExit(main())
