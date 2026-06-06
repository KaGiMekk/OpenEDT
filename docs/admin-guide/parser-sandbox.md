# Parser Sandbox

OpenEDT parser jobs run outside the API process. The worker handles `parser.run` jobs by launching the parser in a Docker container, reading the emitted import manifest, and creating an import preview.

The sandbox runner applies these controls:

- `--network none`
- `--read-only`
- `--tmpfs /tmp:rw,noexec,nosuid,nodev,size=<size>`
- `--cap-drop ALL`
- `--security-opt no-new-privileges`
- `--pids-limit <n>`
- `--cpus <value>`
- `--memory <value>` and matching `--memory-swap`
- non-root container user by default
- `--pull never` so parser jobs do not pull images implicitly
- exact parser image allowlist checks before Docker is invoked
- optional sha256 digest-pin requirement for parser images
- optional cosign signature verification for digest-pinned parser images
- host plugin and input paths mounted read-only
- manifest output directory mounted read/write
- worker-side timeout with cleanup attempt for timed-out containers

## Worker Configuration

Parser sandbox settings are controlled by environment variables:

```bash
OPENEDT_WORKER_JOB_TYPES=parser.run
OPENEDT_ARTIFACT_STORAGE_BACKEND=s3
OPENEDT_S3_ENDPOINT=objects.example.com
OPENEDT_S3_ACCESS_KEY=openedt-parser
OPENEDT_S3_SECRET_KEY=change-me
OPENEDT_S3_BUCKET=openedt-artifacts
OPENEDT_S3_REGION=us-east-1
OPENEDT_S3_USE_SSL=true
OPENEDT_S3_BUCKET_LOOKUP=auto
OPENEDT_PARSER_DOCKER_BINARY=docker
OPENEDT_PARSER_IMAGE=python:3.12-alpine
OPENEDT_PARSER_ALLOWED_IMAGES=python:3.12-alpine
OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=false
OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE=false
OPENEDT_PARSER_COSIGN_BINARY=cosign
OPENEDT_PARSER_TIMEOUT=5m
OPENEDT_PARSER_CPUS=1
OPENEDT_PARSER_MEMORY=1g
OPENEDT_PARSER_PIDS_LIMIT=128
OPENEDT_PARSER_TMPFS_SIZE=256m
OPENEDT_PARSER_CONTAINER_USER=65532:65532
OPENEDT_PARSER_PLUGIN_ROOTS=plugins
```

`OPENEDT_PARSER_ALLOWED_IMAGES` is a comma-separated exact-match allowlist. When it is set, `OPENEDT_PARSER_IMAGE` must exactly match one of the listed references or the worker rejects the job before building Docker arguments.

For production, pull and scan parser images outside the job path, pin `OPENEDT_PARSER_IMAGE` to a digest instead of a mutable tag, list only approved digest-pinned references in `OPENEDT_PARSER_ALLOWED_IMAGES`, and enable digest enforcement:

```bash
OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=true
```

Example:

```bash
OPENEDT_PARSER_IMAGE=registry.example.com/openedt/csv-parser@sha256:...
OPENEDT_PARSER_ALLOWED_IMAGES=registry.example.com/openedt/csv-parser@sha256:...,registry.example.com/openedt/step-parser@sha256:...
OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=true
```

### Image Signature Verification

OpenEDT can run `cosign verify` before launching the parser container. Signature verification is disabled by default so development deployments can use local images, but production parser workers should enable it for approved digest-pinned images.

Key-based verification:

```bash
OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE=true
OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=true
OPENEDT_PARSER_COSIGN_BINARY=cosign
OPENEDT_PARSER_COSIGN_KEY=/etc/openedt/parser-cosign.pub
```

Keyless certificate identity verification:

```bash
OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE=true
OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=true
OPENEDT_PARSER_COSIGN_CERT_IDENTITY=https://github.com/openedt/parser/.github/workflows/release.yml@refs/tags/v0.1.0
OPENEDT_PARSER_COSIGN_CERT_OIDC_ISSUER=https://token.actions.githubusercontent.com
```

When `OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE=true`, the worker rejects mutable image tags and requires either `OPENEDT_PARSER_COSIGN_KEY` or both certificate identity variables. Do not configure key-based and keyless verification at the same time. The worker invokes the configured cosign binary directly without a shell.

## Parser Job Payload

Project owners/admins, and service-account API keys explicitly scoped with `parser.enqueue`, can enqueue parser jobs through:

```bash
POST /api/v1/projects/{project_id}/parser-jobs
GET /api/v1/projects/{project_id}/parser-jobs
```

The API creates queued jobs with `job_type` set to `parser.run` and a project-scoped payload:

```json
{
  "plugin_script_path": "plugins/csv_bom/csv_bom.py",
  "input_path": "examples/drone-bracket/bom.csv",
  "interpreter": "python"
}
```

For uploaded files, provide `artifact_id` instead of `input_path`:

```json
{
  "plugin_script_path": "plugins/csv_bom/csv_bom.py",
  "artifact_id": "uploaded-artifact-uuid",
  "interpreter": "python"
}
```

The worker resolves uploaded artifact IDs through the configured local or S3-compatible blob store. S3 objects are downloaded to a temporary host file and verified against the SHA-256 digest in the content-addressed object key. The resolved file is mounted read-only into the parser container, and the worker still passes `--artifact-id` so the emitted manifest can record provenance. Temporary S3 downloads are removed after the parser run.

When the parser succeeds, the worker validates `manifest.json` with the import manifest validator and creates an import preview for the job project. It then completes the job with the original request payload plus handoff metadata:

```json
{
  "artifact_id": "uploaded-artifact-uuid",
  "import_preview_id": "created-import-preview-uuid",
  "import_preview_status": "preview_ready",
  "parser_name": "csv_bom",
  "parser_version": "1.0.0",
  "preview_nodes": 5,
  "preview_edges": 4,
  "preview_warnings": 1,
  "source_file_name": "bom.csv"
}
```

Clients can read this payload through `GET /api/v1/projects/{project_id}/parser-jobs`, fetch the preview through `GET /api/v1/projects/{project_id}/imports/{import_preview_id}`, and commit it explicitly through the import commit API.

## Deployment Notes

The default Docker Compose worker image is suitable for the database queue, but parser jobs need Docker access and host-visible file paths. Run parser workers on a dedicated host or runner where:

- The worker process can execute Docker.
- The configured parser image has already been pulled.
- The configured parser image is in `OPENEDT_PARSER_ALLOWED_IMAGES`.
- Production parser images are pinned by digest and `OPENEDT_PARSER_REQUIRE_IMAGE_DIGEST=true` is enabled.
- Production parser images are signed and `OPENEDT_PARSER_VERIFY_IMAGE_SIGNATURE=true` is enabled with a key or keyless certificate policy.
- `plugin_script_path` and any explicit `input_path` are real paths visible to the Docker daemon.
- Artifact storage settings point to the same S3 bucket or local blob path used by the API.
- `plugin_script_path` is under one of the configured `OPENEDT_PARSER_PLUGIN_ROOTS`.
- Only trusted operators can enqueue parser jobs or configure plugin paths. Do not grant `parser.enqueue` to broad automation tokens.

Set `OPENEDT_WORKER_JOB_TYPES=parser.run` on the dedicated parser worker. The bundled development and production Compose workers use `webhook.deliver`, so they leave parser jobs queued rather than claiming jobs they cannot execute.

Avoid mounting the host Docker socket into an internet-exposed service. If you deploy a containerized parser worker with Docker socket access, keep it on a trusted host, restrict who can enqueue jobs, and use allowlisted digest-pinned parser images.

### Dedicated Systemd Parser Worker

Systemd templates for a dedicated parser worker are checked in under `deployments/systemd`:

- `openedt-parser-worker.service`
- `openedt-parser-worker.env.example`

Install them on the parser-runner host after creating a dedicated `openedt-worker` user and granting only that user the Docker access required to run parser containers:

```bash
sudo install -d -m 0750 -o openedt-worker -g openedt-worker /var/lib/openedt/parser-worker/tmp
sudo cp deployments/systemd/openedt-parser-worker.env.example /etc/openedt/openedt-parser-worker.env
sudo cp deployments/systemd/openedt-parser-worker.service /etc/systemd/system/openedt-parser-worker.service
sudo systemctl daemon-reload
sudo systemctl enable --now openedt-parser-worker.service
```

Review `/etc/openedt/openedt-parser-worker.env` before starting the service. Production deployments should replace the example parser image with digest-pinned, allowlisted, signed parser images. The service intentionally avoids `PrivateTmp=true` because the Docker daemon must be able to mount the worker's parser output directory.

## Smoke Test

The sandbox command contract is covered by Go tests:

```bash
go test ./internal/pluginsandbox
```

This test verifies the hardening flags without requiring Docker to run in CI. Parser fixture behavior is covered separately:

```bash
python scripts/validate_parsers.py
```

Systemd parser-worker and backup unit templates are validated with:

```bash
python scripts/validate_systemd_units.py
```
