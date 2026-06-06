#!/usr/bin/env python3
"""Convert a KiCad BOM CSV into an OpenEDT import manifest."""

from __future__ import annotations

import argparse
import csv
import hashlib
import json
import re
from contextlib import suppress
from pathlib import Path


HEADER_ALIASES = {
    "references": ("references", "reference", "refs", "ref", "designators", "designator"),
    "quantity": ("quantity", "qty", "count"),
    "value": ("value", "val", "description"),
    "footprint": ("footprint", "package", "pkg"),
    "mpn": ("mpn", "manufacturer_part_number", "manufacturerpartnumber", "part_number", "partnumber"),
    "manufacturer": ("manufacturer", "mfg", "maker"),
    "supplier": ("supplier", "vendor", "distributor"),
    "dnp": ("dnp", "do_not_populate", "donotpopulate", "not_fitted", "notfitted"),
}


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--artifact-id", default="")
    parser.add_argument("--assembly-key", default="")
    args = parser.parse_args()

    input_path = Path(args.input)
    rows = read_rows(input_path)
    assembly_key = clean(args.assembly_key) or f"{slug(input_path.stem)}-ASM"
    nodes = [{
        "external_key": assembly_key,
        "node_type": "assembly",
        "title": input_path.stem.replace("_", " ").replace("-", " ").title(),
        "status": "draft",
        "properties": {"source": "kicad_bom_csv"},
    }]
    edges = []
    warnings = []
    seen_nodes = {assembly_key}

    for index, row in enumerate(rows, start=1):
        references = split_references(row_value(row, "references"))
        if truthy(row_value(row, "dnp")):
            label = ", ".join(references) if references else f"row {index}"
            warnings.append({"code": "DNP_SKIPPED", "message": f"Skipped not-populated component {label}."})
            continue

        value = row_value(row, "value")
        footprint = row_value(row, "footprint")
        mpn = row_value(row, "mpn")
        manufacturer = row_value(row, "manufacturer")
        supplier = row_value(row, "supplier")
        quantity = parse_quantity(row_value(row, "quantity"), references)

        if not (mpn or value or footprint):
            warnings.append({"code": "EMPTY_COMPONENT", "message": f"Row {index} has no value, footprint, or MPN."})
            continue
        if not mpn:
            warnings.append({
                "code": "MISSING_MPN",
                "message": f"Row {index} has no manufacturer part number.",
            })

        part_key = part_external_key(mpn, value, footprint, index)
        if part_key not in seen_nodes:
            title = component_title(value, footprint, mpn)
            nodes.append({
                "external_key": part_key,
                "node_type": "part_revision",
                "title": title,
                "status": "concept",
                "properties": {
                    "value": value,
                    "footprint": footprint,
                    "mpn": mpn,
                    "manufacturer": manufacturer,
                    "source": "kicad_bom_csv",
                    "row_hash": row_hash(row),
                },
            })
            seen_nodes.add(part_key)

        edges.append({
            "edge_type": "CONTAINS",
            "src_external_key": assembly_key,
            "dst_external_key": part_key,
            "confidence": 1.0,
            "properties": {
                "quantity": quantity,
                "unit": "each",
                "references": references,
                "value": value,
                "footprint": footprint,
            },
        })

        if supplier:
            supplier_key = f"SUPPLIER-{slug(supplier)}"
            if supplier_key not in seen_nodes:
                nodes.append({
                    "external_key": supplier_key,
                    "node_type": "supplier",
                    "title": supplier,
                    "status": "approved",
                    "properties": {"source": "kicad_bom_csv"},
                })
                seen_nodes.add(supplier_key)
            edges.append({
                "edge_type": "SOURCED_FROM",
                "src_external_key": part_key,
                "dst_external_key": supplier_key,
                "confidence": 0.8,
                "properties": {"source": "kicad_bom_csv"},
            })

    manifest = {
        "schema_version": "openedt.import_manifest.v1",
        "parser": {"name": "kicad_bom_csv", "version": "0.1.0"},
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


def row_value(row: dict[str, str], canonical: str) -> str:
    wanted = {normalize_header(alias) for alias in HEADER_ALIASES[canonical]}
    for header, value in row.items():
        if normalize_header(header) in wanted:
            return clean(value)
    return ""


def normalize_header(value: object) -> str:
    return re.sub(r"[^a-z0-9]+", "", clean(value).lower())


def clean(value: object) -> str:
    if value is None:
        return ""
    return str(value).strip()


def split_references(value: str) -> list[str]:
    return [part for part in re.split(r"[\s,;]+", value.strip()) if part]


def truthy(value: str) -> bool:
    return value.strip().lower() in {"1", "true", "yes", "y", "dnp", "not fitted", "not_fitted"}


def parse_quantity(value: str, references: list[str]) -> float:
    try:
        quantity = float(value)
    except ValueError:
        quantity = 0
    if quantity <= 0 and references:
        return float(len(references))
    if quantity <= 0:
        return 1.0
    return quantity


def component_title(value: str, footprint: str, mpn: str) -> str:
    if value and footprint:
        return f"{value} ({footprint})"
    return value or footprint or mpn


def part_external_key(mpn: str, value: str, footprint: str, row_index: int) -> str:
    if mpn:
        return f"MPN-{slug(mpn)}"
    derived = slug(f"{value}-{footprint}")
    if not derived:
        derived = f"ROW-{row_index:04d}"
    return f"KICAD-{derived}"


def slug(value: str) -> str:
    out = re.sub(r"[^A-Za-z0-9]+", "-", value.strip()).strip("-").upper()
    return out or "UNKNOWN"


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
