# Audit Logging

OpenEDT writes audit events for project-scoped mutations that affect traceability, evidence, access control, imports, and release snapshots.

Organization owners and admins can list organization audit events with:

```bash
GET /api/v1/orgs/{org_id}/audit-events
```

Project owners and admins can list project audit events with:

```bash
GET /api/v1/projects/{project_id}/audit-events
```

Events include:

- `org_id` and `project_id`
- `actor_id`
- `action`
- `resource_type` and `resource_id`
- `request_id` when `X-Request-ID` is supplied
- `ip_hash`
- `before` and `after` payload snapshots
- `created_at`

The audit API is read-only. Application code appends events and does not expose update or delete endpoints for audit records. Database administrators can still alter database rows directly, so production deployments must restrict database access and include audit tables in backup and restore drills.

## Coverage Matrix

| Mutation | Audit action | Notes |
|---|---|---|
| Organization creation | `organization.create` | Organization-scoped event returned by the organization audit-event endpoint. |
| Organization member add or role update | `organization.member.add` | The organization member endpoint is an upsert, so role changes use the same action. |
| Project creation | `project.create` | Recorded after the creator is granted the project owner role. |
| Project member add or role update | `project.member.add` | The member endpoint is an upsert, so role changes use the same action. |
| API key creation | `api_key.create` | The plaintext token is returned once in the API response and is not written to audit payloads. The public key prefix is retained for operator identification. |
| API key revocation | `api_key.revoke` | Recorded with the revoked key metadata. |
| Parser job enqueue | `parser.job.enqueue` | Covers trusted operator requests to queue sandboxed parser jobs. |
| Webhook subscription creation | `webhook.create` | Covers project webhook configuration for import commit, baseline creation, and impact completion events. Signing secrets are not returned or written to audit payloads. |
| Webhook subscription archive | `webhook.archive` | Covers disabling future deliveries for a project webhook subscription. |
| Graph node creation | `graph.node.create` | Covers requirements, parts, features, evidence nodes, and status-bearing graph entities created through the node API. |
| Graph node revision | `graph.node.revise` | Covers immutable revision updates that change a node's current revision. |
| Graph node archive | `graph.node.archive` | Covers soft deletion of graph nodes from active reads, search, traversal, exports, and new baselines. Incident graph edges and artifact-node links are archived with the node. |
| Graph edge creation | `graph.edge.create` | Covers traceability link creation through the edge API. |
| Graph edge revision | `graph.edge.revise` | Covers immutable revision updates that change traceability link rationale, confidence, or metadata. |
| Graph edge archive | `graph.edge.archive` | Covers soft deletion of traceability links from active traversal, exports, and new baselines. |
| Requirement approval | `requirement.approve` | Covers reviewer approval of a requirement through a dedicated review endpoint. |
| Evidence acceptance | `evidence.accept` | Covers reviewer acceptance of simulation, test, inspection, or artifact evidence nodes. |
| Evidence rejection | `evidence.reject` | Covers reviewer rejection of simulation, test, inspection, or artifact evidence nodes. |
| Manufacturing route creation | `manufacturing_route.create` | Covers the route workflow response, including generated route, operation, inspection-plan, and link data. |
| Inspection result recording | `inspection_result.create` | Covers inspection result creation and any generated nonconformity payload in the response. |
| Artifact upload | `artifact.upload` | Covers immutable blob metadata and artifact record creation. |
| Artifact link creation | `artifact.link` | Covers attaching uploaded artifact metadata to graph nodes as evidence, references, source files, simulation results, inspection records, or work instructions. |
| Artifact metadata archive | `artifact.archive` | Covers soft deletion of artifact metadata from read/export/search surfaces; content-addressed blob records are retained. |
| Import preview creation | `import.preview.create` | Covers parser manifest staging before graph mutation. |
| Import commit | `import.commit` | Covers approved import mutation summary and final preview state. |
| Baseline creation | `baseline.create` | Covers immutable baseline snapshot creation. |
| Baseline approval signature | `baseline.approve` | Covers immutable reviewer approval signatures on locked baselines. |
| Baseline rejection signature | `baseline.reject` | Covers immutable reviewer rejection signatures on locked baselines. |

## Not Yet Exposed By The API

The technical design also calls for audit events for login success/failure, physical blob purge workflows, and explicit role-change workflows. The current API does not yet expose browser login/session endpoints or physical artifact purge endpoints. When those workflows are added, each must add a specific audit action and regression coverage.

## Verification

Audit coverage for the current mutation surface is enforced by:

```bash
go test ./internal/httpapi -run TestAuditEventsAreWrittenForProjectMutations
```

The full Go suite also runs this regression:

```bash
go test ./...
```
