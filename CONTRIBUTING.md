# Contributing to OpenEDT

OpenEDT is being built as a production-oriented open-source project for engineering digital-thread workflows. Contributions should preserve traceability, auditability, and data portability.

## Development Workflow

1. Open an issue before large changes to schema, API contracts, plugin manifests, security controls, or deployment behavior.
2. Keep changes scoped to one module or cross-cutting concern.
3. Add tests for graph behavior, parser validation, migrations, API handlers, or frontend state changes touched by the contribution.
4. Run local checks before submitting:

```bash
go test ./...
go vet ./...
GOTOOLCHAIN=local go install golang.org/x/vuln/cmd/govulncheck@v1.3.0
GOTOOLCHAIN=local govulncheck ./...
npm --prefix apps/web ci
npm --prefix apps/web run build
npm --prefix apps/web audit --audit-level=high
docker compose -f deployments/docker-compose/docker-compose.yml config
python scripts/validate_open_source_readiness.py
```

## Engineering Standards

- Public API changes must update `packages/openapi/openedt.v1.yaml`.
- Plugin manifest changes must update `packages/manifest-schema/openedt.import_manifest.v1.schema.json` and `internal/manifest`.
- Database changes must be added as forward-only migrations.
- Evidence and baseline data should be immutable by default.
- Avoid introducing infrastructure dependencies that break the single-server deployment target.

## Commit Guidance

Use clear, descriptive commit messages. Prefer small commits that are easy to review and revert.

## License

Unless stated otherwise, contributions are accepted under Apache-2.0 for source code. Documentation and examples are accepted under CC-BY-4.0 intent.
