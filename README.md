# OpenEDT

OpenEDT is an open-source engineering digital-thread platform for small teams building physical products. It links requirements, CAD/BOM data, simulation evidence, manufacturing process plans, inspection data, and maintenance logs into one traceable engineering graph.

The project is designed for hardware startups, small-to-medium manufacturers, university labs, and open-source hardware communities that need PLM-like traceability without enterprise PLM complexity.

## Current Status

OpenEDT is in early implementation. The repository is being built toward the production MVP described in [`.agents/OpenEDT_Technical_System_Design.md`](.agents/OpenEDT_Technical_System_Design.md).

Implemented foundation:

- Go API server with REST endpoints for organizations, projects, graph nodes and graph edges with immutable revision updates and soft archival, search, graph neighborhoods, and impact analysis.
- Go 1.26.4 production toolchain baseline with reachable-vulnerability scanning.
- Development header authentication with organization/project membership and project RBAC checks.
- OIDC bearer-token authentication for production identity providers.
- Organization-level and project-level member administration APIs.
- Project-scoped service-account API keys with permission scopes and bearer-token authentication.
- Dedicated requirement approval and evidence acceptance/rejection APIs with reviewer RBAC and audit coverage.
- Immutable baseline approval/rejection signatures with reviewer RBAC, manifest export inclusion, and audit coverage.
- Project webhooks for import commit, baseline creation, and impact completion events with signed worker delivery jobs.
- Requirement coverage report API for allocation, verification, and evidence gaps.
- Manufacturing route API that creates route, operation, and inspection-plan graph links.
- Inspection-result API with pass/fail calculation and nonconformity links.
- Quality summary API for inspection failures, feature coverage, failed requirements, and open nonconformities.
- Artifact upload/link/archive with SHA-256 content addressing, local or S3-compatible blob storage, immutable blob metadata, size limits, and configurable extension allowlist.
- Import preview and commit flow for parser manifests with graph-shape validation and rollback tests for failed commits.
- Project graph, traceability matrix, impact report, artifact manifest, and baseline manifest exports through API and CLI.
- Versioned graph JSONL export records using `openedt.graph_export.v1`.
- Runtime PostgreSQL migrations with embedded SQL files, advisory locking, schema version tracking, and checksum drift detection.
- Contract stability policy and validator for OpenAPI, migrations, export schema versions, and import manifest v1.
- Audit event recording, project audit-event listing, authorized artifact content downloads, and regression-tested coverage for the current critical mutation API surface, including review decisions, baseline signatures, webhook management, and artifact metadata link/archive.
- Prometheus-compatible API metrics endpoint with optional Grafana dashboard and alert rules for API availability, error rate, impact latency, and baseline latency.
- Deployment-level API performance drill helper for seeding representative graph data and checking p95 endpoint latency.
- Docker Compose backup/restore runbook with a manifest-validated backup package helper and self-test.
- Backup policy examples plus an isolated restore-drill helper for validating recovery workflows without targeting the production Compose project.
- Worker `parser.run` handler with Docker sandbox command hardening, parser image allowlist checks, optional digest-pin enforcement, and optional cosign signature verification.
- Permissioned parser-job enqueue/status API for trusted parser operators and scoped automation, with completed-job import-preview handoff metadata.
- Dedicated parser-worker systemd template with production image-policy defaults.
- In-memory development store for fast local testing.
- Worker using a PostgreSQL `FOR UPDATE SKIP LOCKED` job queue.
- Go CLI skeleton for health checks and basic project operations.
- Immutable baseline snapshot and comparison APIs with regression tests for locked snapshot behavior and changed graph revisions.
- React + TypeScript web workbench with API-backed graph authoring and search, requirement coverage, evidence artifact upload/link/download, manufacturing route and inspection-plan authoring, inspection recording and quality reporting, bounded change-impact analysis, immutable baseline creation/comparison/review, demo/manifest import, parser-job status/diagnostics and preview commit controls, plus project export controls.
- Plugin manifest schema plus fixture-validated CSV BOM, inspection CSV, KiCad BOM, STEP metadata, and FreeCAD metadata parsers.
- Public design-to-inspection demo dataset with a validated import manifest for traceability, quality, impact, baseline, and export workflows.
- Docker Compose, CI, and open-source governance documents.
- Pinned CodeQL, Trivy, dependency-review, Go vulnerability, and npm audit workflows plus weekly Dependabot updates.
- Production Docker Compose profile with required OIDC PKCE browser auth, Caddy automatic TLS, private service ports, resource limits, and job-type-isolated workers.
- Configurable per-client API rate limiting with retry/reset headers and production Compose defaults.
- Optional fail-closed streaming HTTP malware-scan hook before artifact metadata creation.

## Core Capabilities

- Requirement-to-design traceability
- CAD/BOM import path through neutral manifests
- Simulation evidence linking model
- Manufacturing route and inspection traceability model
- Quality dashboard report model
- Change-impact analysis over typed graph links
- Immutable baseline data model
- Open import/export formats

## Repository Layout

```text
apps/
  api/       Go REST API server
  worker/    Go worker process for import/parser jobs
  cli/       Go CLI client
  web/       React + TypeScript frontend
plugins/     Parser plugins that emit OpenEDT import manifests
packages/    OpenAPI, manifest schema, and shared test fixtures
docs/        User, admin, architecture, and plugin documentation
migrations/  PostgreSQL schema migrations
deployments/ Docker Compose and future deployment assets
examples/    Public demo datasets
```

## Local Development

Prerequisites:

- Go 1.26.4+
- Node.js 22+
- Docker with Docker Compose

Run backend tests:

```bash
go test ./...
go vet ./...
```

Run the web build:

```bash
cd apps/web
npm install
npm run build
```

Start the full development stack:

```bash
docker compose -f deployments/docker-compose/docker-compose.yml up --build
```

The hardened single-server profile and required environment variables are documented in [docs/admin-guide/deployment.md](docs/admin-guide/deployment.md). Its rendered contract is checked without starting containers:

```bash
python scripts/validate_production_deployment.py
```

By default, the API listens on `http://localhost:8080` and the web app listens on `http://localhost:5173`.

The web app bundles the public demo import manifest at `/demo/import_manifest.json`. In the Product Structure view, set the target Project ID and use `Import demo project` to create and commit an import preview through the API. The same panel can import a local CSV BOM by generating a `csv_bom` OpenEDT import manifest in the browser, import any local OpenEDT `openedt.import_manifest.v1` JSON file, or upload a parser source artifact and queue a sandboxed parser job through the API. Use `Refresh parser jobs` to replace completed queue rows with the import previews created by the worker. Parser errors and manifest warning messages remain visible in the queue, and API-backed ready previews have an explicit `Commit` action. The frontend defaults to `VITE_OPENEDT_API_URL=http://localhost:8080` and the development actor headers shown below; set `VITE_OPENEDT_PROJECT_ID`, `VITE_OPENEDT_API_KEY`, or the `VITE_OPENEDT_ACTOR_*` variables when running against a different project or auth mode.

The Dashboard can refresh active project graph nodes, create persisted requirements, parts, evidence records, and other supported node types, and create typed trace links between node UUIDs with rationale and confidence.

The Requirements view can load the same project's coverage matrix from `GET /api/v1/projects/{project_id}/requirements/coverage`, replacing the fixture rows with API-backed allocation, verification, evidence, and gap counts.

The Exports view can call the project graph, traceability, impact, artifact manifest, and baseline manifest export endpoints, display returned filename/type/size metadata, preview the response text, and provide a browser download link.

The Evidence view can refresh the project artifact registry, upload CAD, simulation, test, inspection, and document evidence, optionally attach each upload to a graph node with a typed rationale, and download stored content through the authorized API.

The Change Impact view runs the bounded project graph analysis API with direction, depth, relationship filters, path inclusion, and risk weighting, then shows scored impacts, verification gaps, manufacturing/inspection exposure, and a downloadable Markdown report.

The Manufacturing view creates persisted routes with ordered operations, machines, tooling, fixtures, setup notes, material, tolerances, cycle time, process capability, expected scrap rate, optional feature and work-instruction links, and inspection methods that create linked inspection plans. Its registry refreshes route, operation, and inspection-plan nodes directly from the project graph API.

The Baselines view creates locked graph snapshots, refreshes the baseline manifest registry, compares any two snapshots with added/removed/changed revision details, and records reviewer approval or rejection signatures when the current user has `review.approve`.

The Quality view records individual inspection results with explicit or tolerance-computed outcomes, refreshes the project quality summary, and shows failure concentration, feature inspection coverage, open nonconformities, and requirements affected by failed inspections. Inspection CSV remains available for bulk import through Product Structure.

The Search view queries persisted active project graph records through the authorized search API and returns resource UUIDs with matching identifiers, node types, titles, and statuses.

Backup and restore for the Compose deployment are documented in [docs/admin-guide/backup-restore.md](docs/admin-guide/backup-restore.md). The helper can be self-tested without Docker:

```bash
python scripts/openedt_backup.py self-test
python scripts/openedt_scheduled_backup.py self-test
python scripts/validate_backup_policies.py
python scripts/openedt_restore_drill.py self-test
python scripts/validate_systemd_units.py
```

Database migrations run automatically at API and worker startup when `DATABASE_URL` is set. The migration policy is documented in [docs/admin-guide/migrations.md](docs/admin-guide/migrations.md), and migration metadata is checked by:

```bash
go test ./internal/dbmigrate
```

Public API, import manifest, export schema, and migration contract policy is documented in [docs/architecture/contract-policy.md](docs/architecture/contract-policy.md). Validate checked-in contract artifacts with:

```bash
python scripts/validate_contracts.py
```

Parser sandbox execution is documented in [docs/admin-guide/parser-sandbox.md](docs/admin-guide/parser-sandbox.md). The sandbox command contract is covered by:

```bash
go test ./internal/pluginsandbox
```

Checked-in parser fixtures are validated with:

```bash
python scripts/validate_parsers.py
```

The public design-to-inspection demo dataset and its source-artifact hashes are validated with:

```bash
python scripts/validate_demo_dataset.py
```

Audit logging coverage is documented in [docs/admin-guide/audit-logging.md](docs/admin-guide/audit-logging.md). The critical mutation coverage regression is:

```bash
go test ./internal/httpapi -run TestAuditEventsAreWrittenForProjectMutations
```

Large-project graph-engine performance smoke testing is documented in [docs/admin-guide/performance.md](docs/admin-guide/performance.md). The 50k-node/250k-edge impact traversal smoke is:

```bash
go test ./internal/graph -run TestImpactTraversalLargeProjectSmoke -v
```

The deployment-level API performance drill can be self-tested without a running API:

```bash
python scripts/openedt_api_performance_drill.py self-test
```

The optional Prometheus/Grafana dashboard stack is documented in [docs/admin-guide/observability.md](docs/admin-guide/observability.md) and can be validated with:

```bash
python scripts/validate_observability.py
```

Open-source release metadata and governance files are validated with:

```bash
python scripts/validate_open_source_readiness.py
```

Security checks run on pull requests, pushes to `main`, and a weekly schedule. The equivalent local dependency checks are:

```bash
GOTOOLCHAIN=local go install golang.org/x/vuln/cmd/govulncheck@v1.3.0
GOTOOLCHAIN=local govulncheck ./...
cd apps/web && npm audit --audit-level=high
```

The API currently runs in `OPENEDT_AUTH_MODE=dev`. Mutating and project-scoped requests must include:

```bash
X-OpenEDT-Actor-ID: 00000000-0000-0000-0000-000000000001
X-OpenEDT-User-Email: dev@openedt.local
X-OpenEDT-User-Name: OpenEDT Dev
```

The CLI sends those development headers by default and can be overridden with `OPENEDT_ACTOR_ID`, `OPENEDT_ACTOR_EMAIL`, and `OPENEDT_ACTOR_NAME`. For integrations, project owners/admins can create scoped API keys with `openedt create-api-key`; set `OPENEDT_API_KEY` to use bearer-token authentication.

Production APIs can run with OIDC bearer-token auth:

```bash
OPENEDT_AUTH_MODE=oidc
OPENEDT_OIDC_ISSUER=https://issuer.example.com
OPENEDT_OIDC_AUDIENCE=openedt-api
```

See [docs/admin-guide/deployment.md](docs/admin-guide/deployment.md) for JWKS discovery and service-account API key behavior in OIDC mode.

## License

Source code is licensed under Apache-2.0. Documentation and example content are intended for CC-BY-4.0 unless otherwise noted.
