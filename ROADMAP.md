# Roadmap

## v0.1 Developer Preview

- Core PostgreSQL graph schema.
- Go API with node, edge, search, neighborhood, and impact endpoints.
- Versioned node and edge revision APIs with baseline changed-item comparison coverage.
- React web dashboard shell.
- Docker Compose developer stack.
- Plugin manifest v1 draft.
- CSV BOM, inspection CSV, KiCad BOM, STEP metadata, and FreeCAD metadata parser prototypes with fixture validation.
- Development auth, membership storage, and project RBAC checks.
- OIDC bearer-token authentication for API access.
- Organization-level member administration and organization audit-event listing APIs.
- Project-scoped service-account API keys with permission scopes.
- Dedicated requirement approval and evidence acceptance/rejection APIs with reviewer RBAC and audit coverage.
- Immutable baseline approval/rejection signatures with reviewer RBAC, manifest export inclusion, and audit coverage.
- Project webhooks for import commit, baseline creation, and impact completion events with signed worker delivery jobs.
- Requirement coverage report API.
- Manufacturing route and operation creation API.
- Inspection result recording API with nonconformity links.
- Quality summary API for inspection failures, feature coverage, failed requirements, and open nonconformities.
- Project graph, traceability matrix, impact report, artifact manifest, and baseline manifest export APIs and CLI commands.
- Versioned project graph JSONL export records using `openedt.graph_export.v1`.
- Prometheus-compatible API metrics endpoint.
- Prometheus and Grafana observability stack with checked-in API operations dashboard.
- Prometheus alert rules for API availability, API error rate, impact latency, and baseline latency.
- Docker Compose backup/restore runbook and manifest-validated backup package self-test.
- Systemd scheduled-backup timer templates with retention wrapper and validation.
- Backup policy examples and isolated restore-drill helper with non-production project-name safeguards.
- Worker parser job handler with Docker sandbox command hardening, parser image allowlist checks, optional digest-pin enforcement, and optional cosign signature verification.
- Permissioned parser-job enqueue API with project job-status listing and audit coverage.
- Dedicated parser-worker systemd template with digest-pinned and signature-verification defaults.
- Runtime database migrations with schema version and checksum validation.
- Contract stability policy and validator for OpenAPI, migrations, export schema versions, and import manifest v1.
- Open-source readiness validator for governance files, GitHub templates, release checklist, package metadata, and CI wiring.
- Go 1.26.4 security baseline with pinned CodeQL, Trivy, dependency-review, `govulncheck`, npm audit, and weekly Dependabot automation.
- Production Compose profile with Caddy automatic TLS, OIDC Authorization Code + PKCE browser login, private service ports, resource limits, and worker job-type isolation.
- Per-client API rate limiting with configurable fixed windows, standard retry/reset headers, and production deployment validation.
- Backend-neutral, fail-closed HTTP malware-scan hook for local and S3 artifact uploads.
- Audit log coverage matrix and regression test for the current critical mutation API surface.
- Graph node and edge archive APIs with audit coverage, incident-link cascading, and active graph/baseline filtering.
- Artifact metadata link and archive APIs with audit coverage and export/read filtering.
- SHA-256 content-addressed artifact upload with local and S3-compatible backends, configurable extension policy, parser-worker S3 materialization, and MinIO-backed Compose deployment.
- Import preview/commit validation with transaction rollback coverage for failed graph commits.
- 50k-node/250k-edge graph-engine performance smoke test for impact traversal.
- API-backed dashboard graph authoring and search, requirement coverage, parser import previews, evidence, manufacturing route and inspection-plan authoring, quality, change impact, baselines, and exports.
- API-backed requirement coverage loading in the web UI.
- API-backed Dashboard graph refresh, node creation, and typed trace-link authoring with rationale and confidence.
- API-backed web import controls for creating and committing a local CSV BOM, the public demo project, or a local OpenEDT manifest file, plus uploading parser source artifacts, queueing sandboxed parser jobs, refreshing job status, loading worker-created import previews, retaining parser warning/error diagnostics, and explicitly committing ready previews from the Product Structure view.
- API-backed web export controls with response metadata, previews, and download links.
- API-backed Evidence view for artifact registry refresh, upload, typed graph attachment, authorized content download, hashes, sizes, and link counts.
- API-backed Change Impact view with bounded direction/depth/relationship filters, risk weighting, scored paths, verification-gap summaries, and Markdown report download.
- API-backed Manufacturing view with dynamic ordered operations, complete process-planning fields, optional feature/work-instruction links, linked inspection-plan creation, and persisted registry refresh.
- API-backed Baselines view with immutable snapshot creation, manifest registry, reviewer signatures, and added/removed/changed comparison details.
- API-backed Quality view with manual inspection recording, computed pass/fail, failure concentration, feature coverage, nonconformities, and affected requirements.
- API-backed Search view for authorized persisted graph lookup with resource UUIDs and matching node context.
- End-to-end public design-to-inspection demo dataset with source-hash validation.
- Deployment-level API performance drill helper with synthetic import seeding and p95 endpoint checks.

## v0.2 MVP Alpha

- Full import-preview diff, existing-node match, duplicate-candidate, and resolution-override UI.

## v0.3 MVP Beta

- Configurable project storage quotas enforced transactionally across concurrent API replicas.
- Mandatory ETag/`If-Match` preconditions for mutable graph and metadata resources.
- OpenTelemetry spans for HTTP, authorization, database, object storage, jobs, parser execution, imports, and impact traversal.
- Direct signed object-storage upload/download flows for large artifacts while retaining authorized streaming fallback.
- Dedicated audit actions for future approval, physical artifact purge, and browser login/session workflows as those endpoints are added.
- Richer structured observability admin views.

## v0.4 Production Candidate

- Publish parser-runner deployment evidence for release hardware and signed parser images.
- Publish restore-drill evidence for release hardware and deployment profile.
- Publish representative PostgreSQL/API p95 drill results for release hardware.
- OpenAPI v1 release freeze and final export compatibility review.

## v1.0 Production MVP

- Docker Compose self-hosted release.
- Production demo walkthrough and release-ready sample artifacts.
- Final stable manifest v1 compatibility review.
- RBAC, audit, backup/restore, and parser isolation implemented.
- Performance targets validated on a modest server.
