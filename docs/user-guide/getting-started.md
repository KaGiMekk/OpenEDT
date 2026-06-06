# Getting Started

OpenEDT models engineering work as a versioned graph.

The minimum useful workflow is:

1. Create an organization and project.
2. Create requirements.
3. Import or create part revisions and assembly links.
4. Link requirements to parts, simulations, tests, and inspection plans.
5. Run change-impact analysis from a changed requirement or part.
6. Freeze a baseline before a review or release.

The current implementation supports the first graph operations, versioned graph revision and archive APIs, requirement approval, evidence acceptance/rejection, requirement coverage reports, manufacturing route creation, inspection-result recording, quality summaries, project graph/traceability/impact/artifact/baseline exports, artifact upload to local or S3-compatible content-addressed storage with size and extension policy checks, parser-manifest import preview/commit, checked-in CSV BOM, inspection CSV, KiCad BOM, STEP metadata, and FreeCAD metadata parsers, a validated public design-to-inspection demo dataset, sandboxed worker parser jobs, runtime database migrations, impact analysis, immutable baseline snapshot/compare APIs with reviewer signatures, project webhooks for import commit, baseline creation, and impact completion, organization and project membership, service-account API keys, OIDC bearer-token auth, RBAC checks, organization and project audit-event listing, Prometheus-compatible API metrics, and an optional Grafana operations dashboard.

For local development, the API uses development identity headers:

```bash
X-OpenEDT-Actor-ID: 00000000-0000-0000-0000-000000000001
X-OpenEDT-User-Email: dev@openedt.local
X-OpenEDT-User-Name: OpenEDT Dev
```

Creating an organization grants the actor the organization owner role. Organization owners and admins can add or update organization members through `POST /api/v1/orgs/{org_id}/members` and list them through `GET /api/v1/orgs/{org_id}/members`. Creating a project grants the actor the project owner role. Project owners and admins can add or update project members through `POST /api/v1/projects/{project_id}/members`.

Project owners and admins can create scoped service-account API keys:

```bash
POST /api/v1/projects/{project_id}/api-keys
```

The response returns a bearer token once. Store it immediately, then send it as:

```bash
Authorization: Bearer oedt_...
```

API key scopes use permission names such as `project.read`, `graph.write`, `artifact.upload`, `baseline.compare`, `review.approve`, `webhook.manage`, and the trusted-operator `parser.enqueue` scope. Revoke unused keys with `DELETE /api/v1/projects/{project_id}/api-keys/{api_key_id}`.

For production OIDC deployments, operators set `OPENEDT_AUTH_MODE=oidc`, `OPENEDT_OIDC_ISSUER`, and `OPENEDT_OIDC_AUDIENCE`. API clients then send the provider-issued JWT as `Authorization: Bearer ...`. Service-account API keys still work in OIDC mode for automation.

Artifact metadata is available from:

```bash
POST /api/v1/projects/{project_id}/artifacts
GET /api/v1/projects/{project_id}/artifacts/{artifact_id}
GET /api/v1/projects/{project_id}/artifacts/{artifact_id}/content
POST /api/v1/projects/{project_id}/artifacts/{artifact_id}/links
GET /api/v1/projects/{project_id}/artifacts/{artifact_id}/links
GET /api/v1/projects/{project_id}/nodes/{node_id}/artifacts
DELETE /api/v1/projects/{project_id}/artifacts/{artifact_id}
```

Artifact content downloads require `project.read`, stream from either the local or S3-compatible backend, support byte ranges and ETag revalidation, and use attachment disposition with the original filename. Artifact links attach uploaded evidence to graph nodes with a link type such as `evidence`, `reference`, `work_instruction`, `source`, `simulation_result`, or `inspection_record`. Artifact manifest exports include active artifact links so file-to-graph traceability is portable. `DELETE` archives the artifact metadata by setting `archived_at`. Archived artifacts no longer resolve through metadata or content `GET`, artifact manifest exports, search, or node attachment lists; content-addressed blob metadata and stored content are retained for the deployment's retention policy.

Graph node and traceability-link authoring is available from:

```bash
GET /api/v1/projects/{project_id}/nodes
POST /api/v1/projects/{project_id}/nodes
POST /api/v1/projects/{project_id}/edges
```

The web Dashboard can refresh the active project graph, create requirements, parts, evidence records, and other supported graph nodes, and create typed links between node UUIDs with rationale and confidence. This supports requirement-to-part and requirement-to-evidence trace authoring without constructing API payloads manually.

Graph node and traceability-link updates create new immutable revisions rather than rewriting the existing revision:

```bash
PATCH /api/v1/projects/{project_id}/nodes/{node_id}
DELETE /api/v1/projects/{project_id}/nodes/{node_id}
PATCH /api/v1/projects/{project_id}/edges/{edge_id}
DELETE /api/v1/projects/{project_id}/edges/{edge_id}
```

For nodes, send the new `title`, `status`, optional `properties`, and optional `change_reason`. For edges, send updated `rationale`, `confidence`, and optional `properties`. The returned resource points at the new current revision. `DELETE` archives a node or traceability link by setting `archived_at`. Archiving a node also archives its incident edges and artifact-node links so active graph surfaces do not contain dangling links. Archived nodes and edges are omitted from active reads, search, traversal, exports, and later baseline snapshots.

Requirement coverage is available from:

```bash
GET /api/v1/projects/{project_id}/requirements/coverage
```

The report classifies each requirement as `complete`, `unallocated`, `unverified`, or `evidence_missing` based on `SATISFIES`/`ALLOCATED_TO`, `VERIFIED_BY`, and accepted `EVIDENCED_BY`/`RESULT_OF` links.
The web Requirements view can load this report for the selected API URL and Project ID, replacing the starter fixture matrix with API-backed allocation, verification, evidence, and gap counts.

Reviewers can approve requirements and accept or reject evidence through dedicated review endpoints:

```bash
POST /api/v1/projects/{project_id}/requirements/{node_id}/approve
POST /api/v1/projects/{project_id}/evidence/{node_id}/review
```

Both endpoints require `review.approve` and create immutable node revisions. Evidence review accepts `decision: accepted` or `decision: rejected`; accepted evidence closes requirement coverage evidence gaps.

Import previews validate node and edge types before staging. Commit re-validates the stored manifest before mutating the graph so failed commits do not leave partial import data behind.

Trusted parser operators can queue sandboxed parser jobs and inspect their status:

```bash
POST /api/v1/projects/{project_id}/parser-jobs
GET /api/v1/projects/{project_id}/parser-jobs
```

Parser jobs run as `parser.run` worker jobs. The worker validates plugin roots, parser image policy, uploaded artifact or input paths, and the parser output manifest before creating an import preview. Completed parser jobs include the created `import_preview_id`, preview counts, parser metadata, and source filename in their payload. The web Product Structure view can upload a parser source file as an artifact, queue the selected parser against that artifact ID, refresh parser-job status, replace completed job rows with the worker-created import previews, display retry/failure details and manifest warning messages, and explicitly commit ready previews.

Project webhooks are available for automation:

```bash
POST /api/v1/projects/{project_id}/webhooks
GET /api/v1/projects/{project_id}/webhooks
DELETE /api/v1/projects/{project_id}/webhooks/{webhook_id}
```

Webhook management requires `webhook.manage`. Supported events are `import.committed`, `baseline.created`, and `impact.completed`. Delivery jobs POST `openedt.webhook_delivery.v1` JSON to the target URL with `X-OpenEDT-Event`, `X-OpenEDT-Delivery-ID`, and `X-OpenEDT-Subscription-ID` headers; if a secret is configured, the worker also sends `X-OpenEDT-Signature-SHA256`.

The public demo project lives in `examples/design-to-inspection-demo`. Its `import_manifest.json` links requirements, BOM, simulation reports, manufacturing operations, inspection plans, inspection results, and one open nonconformity. Validate it before using it as a fixture:

```bash
python scripts/validate_demo_dataset.py
```

The web app serves the same manifest at `/demo/import_manifest.json`. In the Product Structure view, enter the API URL and Project ID, then use `Import demo project` to create and commit the API import preview. The same view can import a local CSV BOM by generating a `csv_bom` OpenEDT import manifest in the browser, import any local OpenEDT `openedt.import_manifest.v1` JSON file through the API preview/commit flow, or upload a parser source artifact and queue a sandboxed parser job. Use `Refresh parser jobs` after the worker runs to load job status and the created import preview, review any warning or failure details, then use `Commit` on a ready API preview. `VITE_OPENEDT_PROJECT_ID` can prefill the project field for local demo environments.

In the Evidence view, use `Refresh` to load active artifact records and graph-link counts from the artifact manifest. Uploads can be stored without a graph link or attached immediately by supplying a target node UUID, link type, and rationale. Download actions fetch the authorized content endpoint with the current OIDC or API-key bearer token.

In the Change Impact view, enter a graph node UUID and select traversal depth, direction, relationship types, and risk weighting. The browser calls the project impact API, displays scored affected records with paths and verification-gap counts, and can prepare the same Markdown impact report exposed by the export API.

Manufacturing routes are available from:

```bash
POST /api/v1/projects/{project_id}/manufacturing-routes
```

The route workflow creates a `manufacturing_route` node, `operation` nodes, optional `inspection_plan` nodes, and the `MANUFACTURED_BY`, `HAS_OPERATION`, `INSPECTED_BY`, and reference links needed for change-impact analysis.

The web Manufacturing view exposes this workflow without constructing JSON manually. Enter the target part or part-revision UUID, add ordered operations, and provide the applicable process fields. Supplying an inspection method creates and links an inspection plan for that operation. `Refresh` loads persisted route, operation, and inspection-plan nodes from the project graph.

Inspection results are available from:

```bash
POST /api/v1/projects/{project_id}/inspection-results
```

When `result` is omitted, the API computes `pass` or `fail` from `nominal + lower_tol <= measured <= nominal + upper_tol`. Failed results create an open `nonconformity` node and `NONCONFORMITY_AGAINST` links to the supplied feature and/or operation.

Quality summaries are available from:

```bash
GET /api/v1/projects/{project_id}/quality/summary
```

The report groups failed inspection results by part revision, feature, and operation; reports inspection coverage by feature; lists requirements linked to failed inspections; and lists open nonconformities with their affected nodes.

The web Quality view can record a single inspection result and refresh this report. Choose `Computed` to have the API determine pass/fail from nominal, lower tolerance, upper tolerance, and measured value; an explicit pass, fail, or pending result can also be supplied. Failed results create an open nonconformity. Use the Product Structure inspection CSV parser for bulk measurements.

The web Search view calls `GET /api/v1/projects/{project_id}/search`, returning active persisted graph nodes with their UUID, title, and matching identifier/type context. An empty query lists the first active records up to the API limit.

Baselines are locked snapshots of the current graph revision IDs at creation time. Later graph changes appear in new baselines and comparisons, but they do not mutate existing baseline item lists. When a node or edge revision changes between two baselines, baseline comparison reports the graph item in the `changed` list with the old and new revision IDs. When a node or edge is archived after a baseline, comparison against a later baseline reports the archived graph item in the `removed` list. Reviewers can add immutable baseline signatures with `POST /api/v1/projects/{project_id}/baselines/{baseline_id}/sign` using `decision: approved` or `decision: rejected`; this requires `review.approve` and records `baseline.approve` or `baseline.reject` audit events.

The web Baselines view creates snapshots, refreshes the baseline manifest, compares two selected snapshots, and displays item-level revision changes. The same view records immutable approval or rejection signatures for users with reviewer permission.

Exports are available from:

```bash
GET /api/v1/projects/{project_id}/exports/graph?format=jsonl
GET /api/v1/projects/{project_id}/exports/graph?format=nodes_csv
GET /api/v1/projects/{project_id}/exports/graph?format=edges_csv
GET /api/v1/projects/{project_id}/exports/traceability?format=csv
GET /api/v1/projects/{project_id}/exports/impact?start_node_id={node_id}&format=markdown
GET /api/v1/projects/{project_id}/exports/artifacts
GET /api/v1/projects/{project_id}/exports/baselines
```

The CLI mirrors those endpoints with `export-graph`, `export-traceability`, `export-impact`, `export-artifacts`, and `export-baselines`; baseline review signatures can be recorded with `sign-baseline`.
The web Exports view can prepare the same export documents for a selected API URL and Project ID. Impact exports additionally require a graph node UUID as the start node. After a successful export, the web app shows filename, content type, byte size, a short text preview, and a download link.

Graph JSONL export records include `schema_version: openedt.graph_export.v1`, `project_id`, `record_type`, and the exported `node` or `edge` payload.
