# Release Checklist

Use this checklist before publishing an OpenEDT release or public alpha tag.

## Repository Readiness

- `LICENSE`, `NOTICE`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `GOVERNANCE.md`, and `CODE_OF_CONDUCT.md` are present.
- Issue templates and the pull request template are present under `.github`.
- `README.md` describes current status, local development, validation commands, production auth, and license terms.
- `ROADMAP.md` accurately separates implemented, planned, and release-candidate work.
- Package metadata declares the Apache-2.0 source license.

## Validation Gate

Run the full local gate:

```bash
go test ./...
go vet ./...
GOTOOLCHAIN=local go install golang.org/x/vuln/cmd/govulncheck@v1.3.0
GOTOOLCHAIN=local govulncheck ./...
npm --prefix apps/web ci
npm --prefix apps/web run build
npm --prefix apps/web audit --audit-level=high
docker compose -f deployments/docker-compose/docker-compose.yml config
python scripts/validate_production_deployment.py
docker compose -f deployments/docker-compose/docker-compose.yml -f deployments/docker-compose/docker-compose.observability.yml config
python scripts/validate_open_source_readiness.py
python scripts/validate_contracts.py
python scripts/validate_demo_dataset.py
python scripts/validate_parsers.py
python scripts/validate_observability.py
python scripts/openedt_api_performance_drill.py self-test
python scripts/openedt_backup.py self-test
python scripts/openedt_scheduled_backup.py self-test
python scripts/validate_backup_policies.py
python scripts/openedt_restore_drill.py self-test
python scripts/validate_systemd_units.py
```

## Operational Evidence

- Publish API performance drill results for the target hardware and deployment profile.
- Publish restore-drill evidence for the target deployment profile.
- Confirm parser-runner image digests and signature verification policy.
- Confirm production deployments use OIDC or API-key auth, not development header auth.
- Confirm the OIDC public client allows only the documented HTTPS redirect and post-logout URIs.
- Confirm backups are encrypted or otherwise protected according to the selected backup policy.
- Confirm the Security workflow passes CodeQL, Trivy, dependency review, `govulncheck`, and npm audit.
- Confirm release binaries and images were built with Go 1.26.4 or a newer reviewed security patch.

## Contract Review

- Review `/api/v1` OpenAPI changes for compatibility.
- Review `openedt.import_manifest.v1`, `openedt.graph_export.v1`, `openedt.artifact_manifest.v1`, and `openedt.baseline_manifest.v1` compatibility.
- Confirm migrations are forward-only and have not modified released migration files.
