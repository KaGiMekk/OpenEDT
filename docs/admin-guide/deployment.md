# Deployment

The first-class development deployment uses Docker Compose:

```bash
docker compose -f deployments/docker-compose/docker-compose.yml up --build
```

Services:

- `postgres`: PostgreSQL 16 persistent database. API and worker processes apply embedded migrations at startup.
- `minio`: S3-compatible object storage for content-addressed artifact blobs.
- `api`: Go REST API.
- `worker`: Go background worker.
- `web`: React app served by Nginx with `/api` proxied to the API service.

Production deployments must replace development passwords, configure TLS at a reverse proxy, follow the [backup and restore runbook](backup-restore.md), and avoid development header auth on public networks. Project-scoped API keys are available for integrations, and OIDC bearer-token authentication is available for production identity providers.

## Production Docker Compose

The production profile is a standalone Compose file with required secrets, OIDC authentication, browser Authorization Code + PKCE, private data-service networks, container resource limits, and Caddy automatic HTTPS. Only Caddy publishes host ports.

1. Point the deployment hostname at the server and allow inbound TCP 80/443 and UDP 443.
2. Create a private environment file outside the repository from `deployments/docker-compose/production.env.example`.
3. Replace every placeholder with random credentials. URL-encode the PostgreSQL password inside `OPENEDT_DATABASE_URL`.
4. Register `https://<OPENEDT_DOMAIN>/auth/callback` as the OIDC public-client redirect URI and `https://<OPENEDT_DOMAIN>` as the post-logout URI and allowed web origin.
5. Start the stack:

```bash
docker compose \
  --env-file /etc/openedt/openedt.env \
  -f deployments/docker-compose/docker-compose.production.yml \
  up -d --build
```

Caddy obtains and renews the public certificate automatically. PostgreSQL, MinIO, the API, the worker, and Nginx are not bound to host ports. Validate the rendered security contract without starting containers:

```bash
python scripts/validate_production_deployment.py
```

The bundled Compose worker claims only `webhook.deliver` jobs. Parser jobs remain queued for the dedicated parser worker described below instead of being consumed by a container that lacks Docker access.

Parser execution is documented in the [parser sandbox runbook](parser-sandbox.md). Parser jobs run outside the API process with Docker sandbox controls, digest-pinned image policy, optional cosign signature verification, and require a dedicated worker environment with Docker access. Parser workers that consume uploaded artifact IDs must use the same S3 bucket or local blob path as the API. Systemd templates for a dedicated parser worker are available in `deployments/systemd/openedt-parser-worker.service` and `deployments/systemd/openedt-parser-worker.env.example`.

Database upgrades are documented in the [migration policy](migrations.md). API and worker containers include embedded SQL migrations and coordinate startup with a PostgreSQL advisory lock.

Audit-event coverage is documented in the [audit logging runbook](audit-logging.md). Large-project graph-engine smoke testing is documented in the [performance runbook](performance.md). The optional Prometheus and Grafana stack is documented in the [observability runbook](observability.md).

## Artifact Storage

The bundled Compose stack uses the S3 backend and stores blobs in the `openedt-artifacts` bucket:

```bash
OPENEDT_ARTIFACT_STORAGE_BACKEND=s3
OPENEDT_S3_ENDPOINT=minio:9000
OPENEDT_S3_ACCESS_KEY=openedt
OPENEDT_S3_SECRET_KEY=change-me
OPENEDT_S3_BUCKET=openedt-artifacts
OPENEDT_S3_REGION=us-east-1
OPENEDT_S3_USE_SSL=false
OPENEDT_S3_BUCKET_LOOKUP=path
```

`OPENEDT_S3_ENDPOINT` accepts `host:port`, `http://host:port`, or `https://host:port`. A URL scheme overrides `OPENEDT_S3_USE_SSL`. Bucket lookup can be `auto`, `path`, or `dns`; path mode is used by the bundled single-host MinIO deployment. The API creates the bucket on the first upload when its credentials permit bucket creation.

For a local filesystem backend:

```bash
OPENEDT_ARTIFACT_STORAGE_BACKEND=local
OPENEDT_ARTIFACT_STORAGE_PATH=/var/lib/openedt/artifacts
```

API and parser-worker processes must use the same backend configuration. S3 downloads are written to a temporary file, checked against the SHA-256 content-addressed object key, passed to the parser sandbox, and removed after the job.

The Compose MinIO image is built from the upstream `RELEASE.2025-10-15T17-29-55Z` source tag because upstream binary image publication stopped after that security-fix release. MinIO is a separate AGPLv3 service. Production operators may replace it with a maintained S3-compatible service without changing OpenEDT metadata or APIs.

## Artifact Upload Policy

Uploads are content-addressed and checked against a maximum size and extension allowlist before metadata is created. The default single-file limit is 500 MB and can be changed with:

```bash
OPENEDT_MAX_UPLOAD_BYTES=524288000
OPENEDT_RATE_LIMIT_REQUESTS=600
OPENEDT_RATE_LIMIT_WINDOW=1m
OPENEDT_TRUST_PROXY_HEADERS=false
```

The API applies this fixed-window limit per client address to `/api/` routes and returns `429`, `Retry-After`, and `X-RateLimit-*` headers when exceeded. `/healthz`, `/metrics`, and CORS preflight requests are exempt. Leave `OPENEDT_TRUST_PROXY_HEADERS=false` when the API is directly reachable. The production Compose profile sets it to `true` because only the private Caddy service can reach the API. When running multiple API replicas, enforce a shared global limit at the reverse proxy or ingress in addition to the per-process safeguard.

For upload malware scanning, set `OPENEDT_MALWARE_SCAN_URL` to an HTTP service that accepts the raw artifact body via `POST`. OpenEDT sends `Content-Type: application/octet-stream`, `X-OpenEDT-File-Name`, `X-OpenEDT-SHA256`, and an optional bearer token from `OPENEDT_MALWARE_SCAN_TOKEN`. Return `204`, or JSON `{"clean": true}`. A JSON response with `{"clean": false, "threat": "..."}` rejects the upload with `422`; scanner errors fail closed with `503`. Scanning happens before artifact metadata is created. If the URL is blank, the artifact metadata records `malware_scan: not_configured`, so production operators must provide an external trusted scanning layer or configure this hook.

The default extension allowlist is:

```text
.FCStd, .step, .stp, .iges, .igs, .csv, .tsv, .xlsx, .zip, .tar.gz,
.json, .vtk, .vtu, .foam, .inp, .frd, .pdf, .png, .jpg, .jpeg, .md, .txt
```

Deployments can override the list with a comma-separated value:

```bash
OPENEDT_ALLOWED_UPLOAD_EXTENSIONS=.csv,.tsv,.pdf,.zip
```

Use the narrowest list that matches the deployment's workflow.

## Development Authentication

The API currently supports `OPENEDT_AUTH_MODE=dev`. Requests identify the actor with:

```bash
X-OpenEDT-Actor-ID: 00000000-0000-0000-0000-000000000001
X-OpenEDT-User-Email: dev@openedt.local
X-OpenEDT-User-Name: OpenEDT Dev
```

This mode is only for local development and trusted demos. Do not expose a dev-auth deployment to the public internet.

## OIDC Authentication

Production deployments can require OIDC bearer JWTs:

```bash
OPENEDT_AUTH_MODE=oidc
OPENEDT_OIDC_ISSUER=https://issuer.example.com
OPENEDT_OIDC_AUDIENCE=openedt-api
```

The API validates RS256 JWTs with matching `iss`, `aud`, `sub`, `exp`, and signature. By default it discovers JWKS from:

```text
{OPENEDT_OIDC_ISSUER}/.well-known/openid-configuration
```

Set `OPENEDT_OIDC_JWKS_URL` to bypass discovery, or `OPENEDT_OIDC_DISCOVERY_URL` for providers with a nonstandard discovery URL. JWKS cache TTL defaults to `5m` and can be changed with `OPENEDT_OIDC_JWKS_CACHE_TTL`; clock skew defaults to `2m` and can be changed with `OPENEDT_OIDC_CLOCK_SKEW`.

OIDC users are mapped to deterministic internal user IDs from issuer and subject. The first authenticated user can create an organization and becomes that organization's owner; subsequent access is controlled by organization and project membership. Service-account API keys remain valid in `oidc` mode for integrations.

Organization and project RBAC are enforced for scoped endpoints. Supported roles are `owner`, `admin`, `engineer`, `reviewer`, `viewer`, and `service_account`. Organization owners and admins can list or update organization members with:

```bash
GET /api/v1/orgs/{org_id}/members
POST /api/v1/orgs/{org_id}/members
```

Project owners and admins can list or update project members with:

```bash
GET /api/v1/projects/{project_id}/members
POST /api/v1/projects/{project_id}/members
```

## API Keys

Project owners and admins can create service-account API keys for integrations:

```bash
POST /api/v1/projects/{project_id}/api-keys
GET /api/v1/projects/{project_id}/api-keys
DELETE /api/v1/projects/{project_id}/api-keys/{api_key_id}
```

The create response returns the plaintext token once. Tokens are stored as SHA-256 hashes and can be used with `Authorization: Bearer ...`. Set `OPENEDT_AUTH_MODE=api_key` to require bearer API keys for authenticated requests, or `OPENEDT_AUTH_MODE=oidc` to accept both OIDC users and project-scoped service-account keys. Review automation requires the explicit `review.approve` scope, webhook automation requires the explicit `webhook.manage` scope, and parser automation requires the explicit `parser.enqueue` scope.

Project webhook subscriptions enqueue `webhook.deliver` worker jobs for import commit, baseline creation, and impact completion events. Delivery POSTs are sent by the worker, not the API process. If webhooks are enabled, allow outbound worker traffic only to approved destinations at the network layer and use per-subscription signing secrets for receivers that verify payload authenticity.

Organization and project audit events are available from:

```bash
GET /api/v1/orgs/{org_id}/audit-events
GET /api/v1/projects/{project_id}/audit-events
```

The current API records audit events for organization creation, organization member changes, project creation, project member changes, API key creation/revocation, parser job enqueue, webhook subscription create/archive, graph node creation/revision/archive, graph edge creation/revision/archive, requirement approval, evidence acceptance/rejection, manufacturing route creation, inspection result recording, artifact upload/link/archive, import preview/commit, baseline creation, and baseline approval/rejection signatures. See [audit logging](audit-logging.md) for the coverage matrix and validation command.

## Observability

Prometheus-compatible API metrics are available from:

```bash
GET /metrics
```

The endpoint exposes HTTP request counts, request duration sums/counts, error counts, accepted artifact upload bytes, impact-analysis timing, and baseline-creation timing. A Grafana dashboard and Prometheus scrape config are available in `deployments/observability`. In production, expose `/metrics` only to trusted monitoring infrastructure through the reverse proxy or private network.
