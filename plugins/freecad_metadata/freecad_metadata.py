#!/usr/bin/env python3
"""Extract FreeCAD document metadata into an OpenEDT import manifest."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import zipfile
from pathlib import Path
from xml.etree import ElementTree


FEATURE_NAME_PREFIXES = ("pad", "pocket", "hole", "fillet", "chamfer", "revolution", "groove", "loft", "pipe")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--artifact-id", default="")
    args = parser.parse_args()

    input_path = Path(args.input)
    xml_text = read_document_xml(input_path)
    root = ElementTree.fromstring(xml_text)
    objects = parse_objects(root)

    document_key = f"FREECAD-DOC-{slug(input_path.stem)}"
    document_node = {
        "external_key": document_key,
        "node_type": "artifact",
        "title": input_path.name,
        "status": "parsed",
        "properties": {
            "source": "freecad_metadata",
            "file_name": input_path.name,
            "schema_version": root.attrib.get("SchemaVersion", ""),
            "program_version": root.attrib.get("ProgramVersion", ""),
        },
    }
    nodes = [document_node]
    edges = []
    warnings = []
    seen_nodes = {document_key}

    if not objects:
        warnings.append({"code": "NO_OBJECTS", "message": "No FreeCAD objects were found in Document.xml."})

    primary = find_primary_object(objects)
    part_key = ""
    if primary:
        part_number = primary.properties.get("PartNumber") or primary.properties.get("Part Number") or ""
        revision = primary.properties.get("Revision") or ""
        part_key = part_external_key(part_number, revision, input_path.stem)
        nodes.append({
            "external_key": part_key,
            "node_type": "part_revision",
            "title": part_title(primary, part_number, revision),
            "status": "concept",
            "properties": {
                "part_number": part_number,
                "revision": revision,
                "freecad_object_name": primary.name,
                "freecad_object_type": primary.object_type,
                "label": primary.label,
                "source": "freecad_metadata",
            },
        })
        seen_nodes.add(part_key)
        edges.append({
            "edge_type": "REFERENCES",
            "src_external_key": document_key,
            "dst_external_key": part_key,
            "confidence": 1.0,
            "rationale": "FreeCAD document contains this primary part object.",
        })

        material = primary.properties.get("Material") or primary.properties.get("MaterialName") or ""
        if material:
            material_key = f"MAT-{slug(material)}"
            if material_key not in seen_nodes:
                nodes.append({
                    "external_key": material_key,
                    "node_type": "material",
                    "title": material,
                    "status": "approved",
                    "properties": {"source": "freecad_metadata"},
                })
                seen_nodes.add(material_key)
            edges.append({
                "edge_type": "USES_MATERIAL",
                "src_external_key": part_key,
                "dst_external_key": material_key,
                "confidence": 0.9,
                "properties": {"source": "freecad_metadata"},
            })

    if part_key:
        for obj in objects:
            if obj is primary or not is_feature_object(obj):
                continue
            feature_key = f"{part_key}-FEATURE-{slug(obj.name or obj.label)}"
            if feature_key not in seen_nodes:
                nodes.append({
                    "external_key": feature_key,
                    "node_type": "feature",
                    "title": obj.label or obj.name,
                    "status": "draft",
                    "properties": {
                        "freecad_object_name": obj.name,
                        "freecad_object_type": obj.object_type,
                        "label": obj.label,
                        "source": "freecad_metadata",
                    },
                })
                seen_nodes.add(feature_key)
            edges.append({
                "edge_type": "HAS_FEATURE",
                "src_external_key": part_key,
                "dst_external_key": feature_key,
                "confidence": 0.8,
                "properties": {"source": "freecad_metadata"},
            })

    manifest = {
        "schema_version": "openedt.import_manifest.v1",
        "parser": {"name": "freecad_metadata", "version": "0.1.0"},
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


class FreeCADObject:
    def __init__(self, name: str, object_type: str, label: str, properties: dict[str, str]) -> None:
        self.name = name
        self.object_type = object_type
        self.label = label or name
        self.properties = properties


def read_document_xml(path: Path) -> str:
    if zipfile.is_zipfile(path):
        with zipfile.ZipFile(path) as archive:
            try:
                with archive.open("Document.xml") as handle:
                    return handle.read().decode("utf-8", errors="replace")
            except KeyError as exc:
                raise SystemExit("FreeCAD archive does not contain Document.xml") from exc
    return path.read_text(encoding="utf-8", errors="replace")


def parse_objects(root: ElementTree.Element) -> list[FreeCADObject]:
    objects: list[FreeCADObject] = []
    for element in root.iter():
        if local_name(element.tag) != "Object":
            continue
        name = element.attrib.get("name") or element.attrib.get("Name") or ""
        object_type = element.attrib.get("type") or element.attrib.get("Type") or ""
        properties = parse_properties(element)
        label = properties.get("Label") or name
        objects.append(FreeCADObject(name=name, object_type=object_type, label=label, properties=properties))
    return objects


def parse_properties(object_element: ElementTree.Element) -> dict[str, str]:
    properties: dict[str, str] = {}
    for child in object_element:
        if local_name(child.tag) != "Properties":
            continue
        for prop in child:
            if local_name(prop.tag) != "Property":
                continue
            name = prop.attrib.get("name") or prop.attrib.get("Name") or ""
            value = property_value(prop)
            if name and value:
                properties[name] = value
    return properties


def property_value(prop: ElementTree.Element) -> str:
    for child in prop:
        if "value" in child.attrib:
            return clean(child.attrib.get("value"))
        if child.text and child.text.strip():
            return clean(child.text)
    if "value" in prop.attrib:
        return clean(prop.attrib.get("value"))
    return clean(prop.text)


def find_primary_object(objects: list[FreeCADObject]) -> FreeCADObject | None:
    for obj in objects:
        if obj.properties.get("PartNumber") or obj.properties.get("Part Number"):
            return obj
    for obj in objects:
        lowered = f"{obj.name} {obj.object_type}".lower()
        if "body" in lowered or "part" in lowered:
            return obj
    return objects[0] if objects else None


def is_feature_object(obj: FreeCADObject) -> bool:
    lowered = f"{obj.name} {obj.object_type}".lower()
    return any(prefix in lowered for prefix in FEATURE_NAME_PREFIXES)


def part_external_key(part_number: str, revision: str, fallback: str) -> str:
    if part_number and revision:
        return f"{slug(part_number)}-{slug(revision)}"
    if part_number:
        return slug(part_number)
    return f"FREECAD-PART-{slug(fallback)}"


def part_title(obj: FreeCADObject, part_number: str, revision: str) -> str:
    base = obj.label or obj.name or part_number or "FreeCAD part"
    if revision:
        return f"{base} revision {revision}"
    return base


def local_name(tag: str) -> str:
    if "}" in tag:
        return tag.rsplit("}", 1)[1]
    return tag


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
