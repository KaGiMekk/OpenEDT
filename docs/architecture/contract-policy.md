# Contract Stability Policy

OpenEDT treats these artifacts as public contracts:

- REST API paths, request bodies, and response bodies described by `packages/openapi/openedt.v1.yaml`.
- Parser import manifest schema `openedt.import_manifest.v1`.
- Export schema versions such as `openedt.artifact_manifest.v1` and `openedt.baseline_manifest.v1`.
- PostgreSQL migration filenames, versions, names, and checksums.

Run the contract validator before changing any of those artifacts:

```bash
python scripts/validate_contracts.py
```

CI runs the same validator.

## REST API

The `/api/v1` API is allowed to evolve additively before the production v1.0 release:

- New endpoints may be added under `/api/v1`.
- New optional request fields may be added.
- New response fields may be added.
- Enum additions are allowed when callers can safely ignore unknown values.

Breaking changes require a documented compatibility decision and should normally wait for a new API version:

- Removing or renaming endpoints.
- Removing or renaming fields.
- Changing field types.
- Changing required request fields.
- Narrowing enum values.
- Changing authorization semantics for an existing endpoint without a migration plan.

`/healthz` and `/metrics` are operational endpoints and are intentionally outside `/api/v1`.

## Import Manifest v1

Parser plugins must emit `schema_version: openedt.import_manifest.v1`.

The v1 manifest is frozen against breaking changes:

- Do not remove required fields.
- Do not rename fields.
- Do not change field meanings.
- Do not weaken graph validation or commit re-validation.

Compatible changes are allowed:

- Add optional fields to the schema and Go type.
- Add new supported graph node or edge types through the graph model.
- Add parser-specific data inside existing `properties` maps.

Any manifest schema change must update all of these in the same change:

- `packages/manifest-schema/openedt.import_manifest.v1.schema.json`
- `internal/manifest/manifest.go`
- `packages/openapi/openedt.v1.yaml`
- `docs/plugin-sdk/manifest-v1.md`
- tests or parser fixtures that exercise the changed shape

## Export Schemas

Export schema versions are part of the portability contract. Additive fields may be introduced under the existing version. Breaking export changes require a new schema version string and updated docs.

Current checked-in export schema versions:

- `openedt.graph_export.v1`
- `openedt.artifact_manifest.v1`
- `openedt.baseline_manifest.v1`

Project graph JSONL records must include `schema_version`, `project_id`, `record_type`, and either `node` or `edge`. Artifact manifest exports include active artifact records, deduplicated blob records, and active artifact-to-node links. Additive fields are allowed under `openedt.graph_export.v1` and `openedt.artifact_manifest.v1`; removing or renaming those fields requires a new export schema version.

## Migrations

Migration filenames must match:

```text
NNNNNN_short_name.sql
```

Migration rules:

- Add a new migration file for schema changes.
- Do not edit migrations that may have been applied outside local development.
- Keep versions strictly increasing.
- Keep migrations deterministic and transactional where PostgreSQL allows it.
- Add store/API tests for behavior introduced by the migration.

Runtime migration checks refuse unknown migrations, renamed migrations, and checksum drift.

## Validation

`scripts/validate_contracts.py` checks:

- OpenAPI version and `/api/v1` path policy.
- Local OpenAPI `$ref` resolution.
- Import manifest schema version alignment across OpenAPI, JSON Schema, Go, and docs.
- Graph, artifact, and baseline export schema version references.
- Migration filename and version ordering.

The full repository gate also includes Go tests, Docker Compose config validation, open-source readiness validation, observability validation, backup self-tests, backup policy validation, parser smoke tests, public demo dataset validation, and frontend type checking.

Run checked-in parser fixture validation with:

```bash
python scripts/validate_parsers.py
```
