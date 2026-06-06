# Database Migrations

OpenEDT applies PostgreSQL migrations at API and worker startup when `DATABASE_URL` is configured. Migrations are embedded into the Go binaries from `migrations/*.sql`, so production containers do not depend on a mounted migrations directory.

## Runtime Behavior

On startup, the API and worker:

1. Connect to PostgreSQL.
2. Acquire a PostgreSQL advisory transaction lock.
3. Ensure `schema_migrations` exists.
4. Compare applied migration names and SHA-256 checksums against the embedded migration files.
5. Apply unapplied migrations in version order inside one transaction.
6. Refuse startup if the database has an unknown migration, a renamed migration, or checksum drift.

This lets API and worker replicas start concurrently without racing the schema upgrade.

The startup migration timeout defaults to `2m` and can be changed with:

```bash
OPENEDT_MIGRATION_TIMEOUT=5m
```

## File Policy

Migration files must be named:

```text
NNNNNN_short_name.sql
```

Examples:

```text
000001_initial.sql
000002_artifact_links.sql
000003_baseline_signatures.sql
000004_webhooks.sql
```

Rules:

- Add new migration files; do not edit a migration that may have been applied outside local development.
- Keep versions strictly increasing.
- Make migrations transactional and deterministic.
- Prefer explicit constraints and indexes over application-only invariants.
- Include a Go test or store/API test for behavior introduced by the migration.
- Run a backup before applying migrations in production.

The first migration is idempotent enough to mark early development databases that were initialized before `schema_migrations` existed. Future production migrations should be append-only.

## Upgrade Procedure

1. Read release notes for migration-specific warnings.
2. Create and validate a backup with the [backup and restore runbook](backup-restore.md).
3. Deploy the new API and worker binaries/images.
4. Let the first starting process apply migrations.
5. Confirm `/healthz` is healthy and check logs for `database_migrations_applied`.
6. Run a representative smoke test for project read, import preview, artifact upload, and baseline read paths.

If startup fails because of an unknown migration or checksum drift, stop the deployment and inspect the database before retrying. Do not manually edit `schema_migrations` unless you are deliberately recovering a known development database state.

## Validation

Migration metadata and embedded ordering are covered by:

```bash
go test ./internal/dbmigrate
```

Migration filename and version policy is also checked by:

```bash
python scripts/validate_contracts.py
```

The full repository test gate also runs this package through `go test ./...`.
