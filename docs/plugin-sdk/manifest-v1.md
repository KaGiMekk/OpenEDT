# Import Manifest v1

Parser plugins must emit a JSON document with `schema_version` set to `openedt.import_manifest.v1`.

Required top-level fields:

- `parser`: parser name and version.
- `source_artifacts`: source artifact IDs, hashes, or filenames.
- `nodes`: graph nodes to preview and commit.
- `edges`: graph edges to preview and commit.

Plugins should write only the manifest to the requested output path and must not require network access.

The worker runs `parser.run` jobs through the Docker sandbox described in [../admin-guide/parser-sandbox.md](../admin-guide/parser-sandbox.md). Parser scripts should accept:

```bash
--input <input-file>
--output <manifest-file>
--artifact-id <optional-artifact-id>
```

Plugins must treat the input path as read-only, use `/tmp` only for temporary files, and complete within the configured timeout.

Validate manifests against:

- `packages/manifest-schema/openedt.import_manifest.v1.schema.json`
- `internal/manifest.Validate`
- checked-in parser fixtures through `scripts/validate_parsers.py`

OpenEDT also validates imported node and edge types against the graph model before creating a preview. Commit re-validates the stored manifest before graph mutation, so a failed commit must not leave partial nodes or edges behind.

## Stability

`openedt.import_manifest.v1` is treated as a public plugin contract. Breaking changes require a new schema version. Additive optional fields may be introduced when the JSON Schema, Go validator, OpenAPI schema, docs, and parser fixtures are updated together.

Contract policy and validation are documented in [../architecture/contract-policy.md](../architecture/contract-policy.md). Validate the checked-in contract set with:

```bash
python scripts/validate_contracts.py
```

Validate the checked-in parser fixtures with:

```bash
python scripts/validate_parsers.py
```

## Checked-In Parsers

The repository includes standalone Python parser plugins for:

- `plugins/csv_bom/csv_bom.py`: simple mechanical BOM CSV imports.
- `plugins/inspection_csv/inspection_csv.py`: dimensional inspection CSV imports.
- `plugins/kicad_bom_csv/kicad_bom_csv.py`: KiCad BOM CSV imports with component references and supplier links.
- `plugins/step_metadata/step_metadata.py`: STEP header and `PRODUCT` metadata extraction.
- `plugins/freecad_metadata/freecad_metadata.py`: FreeCAD `Document.xml` or `.FCStd` metadata extraction.

The fixture validator executes each parser against example files and checks schema shape, source artifact hashes, duplicate node keys, edge endpoints, and graph node/edge type compatibility.

Create and commit an import preview through the API:

```bash
openedt import-manifest --project-id <project-id> --file manifest.json
openedt commit-import --project-id <project-id> --import-id <import-preview-id>
```

Example:

```json
{
  "schema_version": "openedt.import_manifest.v1",
  "parser": { "name": "csv_bom", "version": "0.1.0" },
  "source_artifacts": [{ "file_name": "bom.csv", "sha256": "..." }],
  "nodes": [
    {
      "external_key": "PRT-0008-B",
      "node_type": "part_revision",
      "title": "Bracket revision B",
      "status": "concept",
      "properties": { "material": "Al 6061-T6" }
    }
  ],
  "edges": []
}
```
