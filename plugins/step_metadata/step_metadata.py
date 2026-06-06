#!/usr/bin/env python3
"""Extract basic product metadata from a STEP file into an OpenEDT manifest."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--artifact-id", default="")
    args = parser.parse_args()

    input_path = Path(args.input)
    text = input_path.read_text(encoding="utf-8", errors="replace")
    metadata = parse_header_metadata(text)
    products = parse_products(text)
    formations = parse_formations(text)

    artifact_key = f"STEP-FILE-{slug(input_path.stem)}"
    nodes = [{
        "external_key": artifact_key,
        "node_type": "artifact",
        "title": metadata.get("file_name") or input_path.name,
        "status": "parsed",
        "properties": {
            "source": "step_metadata",
            "file_name": input_path.name,
            "description": metadata.get("description", ""),
            "schema": metadata.get("schema", ""),
            "authored_at": metadata.get("authored_at", ""),
            "authors": metadata.get("authors", []),
            "organizations": metadata.get("organizations", []),
        },
    }]
    edges = []
    warnings = []
    seen_nodes = {artifact_key}

    if not products:
        warnings.append({"code": "NO_PRODUCTS", "message": "No STEP PRODUCT entities were found."})

    for product_ref, product in sorted(products.items(), key=lambda item: numeric_ref(item[0])):
        formation = formations.get(product_ref, {})
        revision = clean(formation.get("revision"))
        product_id = clean(product.get("id")) or product_ref
        node_key = product_external_key(product_id, revision)
        node_type = "assembly" if is_assembly(product_id, product.get("name", "")) else "part_revision"
        if node_key not in seen_nodes:
            nodes.append({
                "external_key": node_key,
                "node_type": node_type,
                "title": product_title(product, revision),
                "status": "released" if revision else "concept",
                "properties": {
                    "product_id": product_id,
                    "revision": revision,
                    "description": clean(product.get("description")),
                    "step_product_ref": product_ref,
                    "step_formation_ref": clean(formation.get("formation_ref")),
                    "source": "step_metadata",
                },
            })
            seen_nodes.add(node_key)
        edges.append({
            "edge_type": "REFERENCES",
            "src_external_key": artifact_key,
            "dst_external_key": node_key,
            "confidence": 1.0,
            "rationale": "STEP PRODUCT metadata extracted from source file.",
        })

    manifest = {
        "schema_version": "openedt.import_manifest.v1",
        "parser": {"name": "step_metadata", "version": "0.1.0"},
        "source_artifacts": [{
            "artifact_id": args.artifact_id,
            "sha256": sha256(input_path),
            "file_name": input_path.name,
        }],
        "nodes": nodes,
        "edges": edges,
        "warnings": warnings,
    }
    Path(args.output).write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
    return 0


def parse_header_metadata(text: str) -> dict[str, object]:
    metadata: dict[str, object] = {}
    description_args = first_entity_args(text, "FILE_DESCRIPTION")
    if description_args:
        metadata["description"] = first_step_string(description_args[0])

    name_args = first_entity_args(text, "FILE_NAME")
    if name_args:
        metadata["file_name"] = step_string(name_args[0])
        metadata["authored_at"] = step_string(name_args[1]) if len(name_args) > 1 else ""
        metadata["authors"] = step_string_list(name_args[2]) if len(name_args) > 2 else []
        metadata["organizations"] = step_string_list(name_args[3]) if len(name_args) > 3 else []

    schema_args = first_entity_args(text, "FILE_SCHEMA")
    if schema_args:
        metadata["schema"] = first_step_string(schema_args[0])
    return metadata


def parse_products(text: str) -> dict[str, dict[str, str]]:
    products = {}
    for ref, args in entity_args(text, "PRODUCT"):
        if len(args) < 2:
            continue
        products[ref] = {
            "id": step_string(args[0]),
            "name": step_string(args[1]),
            "description": step_string(args[2]) if len(args) > 2 else "",
        }
    return products


def parse_formations(text: str) -> dict[str, dict[str, str]]:
    formations = {}
    for formation_ref, args in entity_args(text, "PRODUCT_DEFINITION_FORMATION"):
        if len(args) < 3:
            continue
        product_ref = clean(args[2]).lstrip("#")
        if not product_ref:
            continue
        formations[product_ref] = {
            "formation_ref": formation_ref,
            "revision": step_string(args[0]),
            "description": step_string(args[1]),
        }
    return formations


def first_entity_args(text: str, name: str) -> list[str]:
    matches = entity_args(text, name)
    return matches[0][1] if matches else []


def entity_args(text: str, name: str) -> list[tuple[str, list[str]]]:
    pattern = re.compile(rf"(?:#(\d+)\s*=\s*)?{re.escape(name)}\s*\((.*?)\)\s*;", re.IGNORECASE | re.DOTALL)
    out: list[tuple[str, list[str]]] = []
    for match in pattern.finditer(text):
        ref = match.group(1) or ""
        out.append((ref, split_step_args(match.group(2))))
    return out


def split_step_args(value: str) -> list[str]:
    args: list[str] = []
    current: list[str] = []
    depth = 0
    in_string = False
    index = 0
    while index < len(value):
        char = value[index]
        current.append(char)
        if char == "'":
            if in_string and index + 1 < len(value) and value[index + 1] == "'":
                current.append(value[index + 1])
                index += 1
            else:
                in_string = not in_string
        elif not in_string:
            if char == "(":
                depth += 1
            elif char == ")":
                depth -= 1
            elif char == "," and depth == 0:
                current.pop()
                args.append("".join(current).strip())
                current = []
        index += 1
    tail = "".join(current).strip()
    if tail:
        args.append(tail)
    return args


def step_string(value: str) -> str:
    token = clean(value)
    while token.startswith("(") and token.endswith(")"):
        token = token[1:-1].strip()
    if token.startswith("'") and token.endswith("'") and len(token) >= 2:
        return token[1:-1].replace("''", "'")
    if token == "$":
        return ""
    return token


def first_step_string(value: str) -> str:
    strings = step_string_list(value)
    if strings:
        return strings[0]
    return step_string(value)


def step_string_list(value: str) -> list[str]:
    return [match.replace("''", "'") for match in re.findall(r"'((?:[^']|'')*)'", value)]


def product_external_key(product_id: str, revision: str) -> str:
    if revision:
        return f"{slug(product_id)}-{slug(revision)}"
    return slug(product_id)


def product_title(product: dict[str, str], revision: str) -> str:
    name = clean(product.get("name")) or clean(product.get("id")) or "STEP product"
    if revision:
        return f"{name} revision {revision}"
    return name


def is_assembly(product_id: str, name: str) -> bool:
    combined = f"{product_id} {name}".lower()
    return "assembly" in combined or product_id.upper().startswith("ASM")


def numeric_ref(ref: str) -> int:
    try:
        return int(ref)
    except ValueError:
        return 0


def clean(value: object) -> str:
    if value is None:
        return ""
    return str(value).strip()


def slug(value: str) -> str:
    out = re.sub(r"[^A-Za-z0-9]+", "-", value.strip()).strip("-").upper()
    return out or "UNKNOWN"


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


if __name__ == "__main__":
    raise SystemExit(main())
