# Backup and Restore

This runbook covers the Docker Compose deployment in `deployments/docker-compose/docker-compose.yml`.

The backup package contains:

- A PostgreSQL custom-format dump of the `openedt` database.
- A tar archive of the `miniodata` volume containing the bundled S3-compatible artifact store.
- A snapshot of the Compose file.
- `openedt-backup-manifest.json` with file sizes and SHA-256 checksums.

Deployments using `OPENEDT_ARTIFACT_STORAGE_BACKEND=local` can additionally pass `--artifact-volume <compose-volume-key>` to include and restore that local blob volume. Deployments using external S3 must back up that service with the provider's supported snapshot, replication, or lifecycle tooling.

## Create a Backup

Use the same Compose project name that was used to start the deployment. The commands below omit `--project-name`, which matches the default project name Docker Compose derives from `deployments/docker-compose`. If the stack was started with an explicit project name, add the same `--project-name <name>` value to backup and restore commands.

PowerShell:

```powershell
$stamp = (Get-Date).ToUniversalTime().ToString("yyyyMMddTHHmmssZ")
python scripts\openedt_backup.py backup `
  --compose-file deployments\docker-compose\docker-compose.yml `
  --output "backups\openedt-backup-$stamp.tar.gz"
```

Bash:

```bash
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
python scripts/openedt_backup.py backup \
  --compose-file deployments/docker-compose/docker-compose.yml \
  --output "backups/openedt-backup-$stamp.tar.gz"
```

Backups are plaintext unless encryption is enabled. Store plaintext packages only on trusted local storage.

## Encrypted Backups

The helper can wrap the backup package with `age`:

```bash
python scripts/openedt_backup.py backup \
  --compose-file deployments/docker-compose/docker-compose.yml \
  --output backups/openedt-backup.tar.gz.age \
  --age-recipient age1example...
```

Decrypt before validation or restore:

```bash
age -d -o backups/openedt-backup.tar.gz backups/openedt-backup.tar.gz.age
```

If your environment standardizes on another encryption tool, create a plaintext package on trusted storage, encrypt it immediately, verify the encrypted object can be decrypted, and remove the plaintext copy.

## Validate a Backup

Validation checks the manifest, packaged file sizes, SHA-256 hashes, and nested volume tar paths:

```bash
python scripts/openedt_backup.py validate --input backups/openedt-backup.tar.gz
```

The validation command does not require Docker.

## Restore

Restore is destructive. It drops and recreates the PostgreSQL database, clears the packaged MinIO and optional local artifact volumes, restores their archived contents, and starts the Compose services again.

Review the restore plan first:

```bash
python scripts/openedt_backup.py restore \
  --compose-file deployments/docker-compose/docker-compose.yml \
  --input backups/openedt-backup.tar.gz \
  --dry-run
```

Run the restore only after confirming that the target deployment is disposable or intentionally being replaced:

```bash
python scripts/openedt_backup.py restore \
  --compose-file deployments/docker-compose/docker-compose.yml \
  --input backups/openedt-backup.tar.gz \
  --confirm-destroy-existing
```

## Restore Drill

Run a restore drill before depending on backups in production and after changing database, artifact, or deployment configuration.

1. Create a backup from the source deployment.
2. Validate the backup package.
3. Start a separate Compose deployment with a different project name, such as `openedt-drill`.
4. Restore into the drill deployment using `--project-name openedt-drill`.
5. Check `GET /healthz`, sign in through the configured auth mode, open representative projects, and confirm uploaded artifacts are accessible.
6. Record the restore duration and any manual steps needed.
7. Remove the drill deployment and its volumes when the test is complete.

The repository self-test verifies the backup package format and restore plan without Docker:

```bash
python scripts/openedt_backup.py self-test
```

The checked-in restore-drill helper validates a backup policy, validates the backup archive, and builds a restore command that targets the drill Compose project instead of the production project:

```bash
python scripts/openedt_restore_drill.py plan \
  --policy deployments/backup-policies/sme-single-server.json \
  --backup backups/openedt-backup-20260603T021500Z.tar.gz
```

To run validation plus the helper's restore dry-run phase:

```bash
python scripts/openedt_restore_drill.py run \
  --policy deployments/backup-policies/sme-single-server.json \
  --backup backups/openedt-backup-20260603T021500Z.tar.gz \
  --output-report restore-drill-report.json
```

To perform the destructive restore inside the isolated drill Compose project, add `--confirm-isolated-restore`. The helper refuses a policy where the drill project name matches the production project name.

Validate the restore-drill helper without Docker:

```bash
python scripts/openedt_restore_drill.py self-test
```

## Scheduled Backups

Systemd templates are checked in under `deployments/systemd`:

- `openedt-backup.service`
- `openedt-backup.timer`
- `openedt-backup.env.example`

The timer runs `scripts/openedt_scheduled_backup.py run`, which creates a timestamped backup package through `scripts/openedt_backup.py` and prunes only files matching `openedt-backup-*.tar.gz` or `openedt-backup-*.tar.gz.age` after the configured retention window.

Install on a single-server deployment:

```bash
sudo install -d -m 0750 /etc/openedt /var/backups/openedt
sudo cp deployments/systemd/openedt-backup.env.example /etc/openedt/openedt-backup.env
sudo cp deployments/systemd/openedt-backup.service /etc/systemd/system/openedt-backup.service
sudo cp deployments/systemd/openedt-backup.timer /etc/systemd/system/openedt-backup.timer
sudo systemctl daemon-reload
sudo systemctl enable --now openedt-backup.timer
```

Review `/etc/openedt/openedt-backup.env` before enabling the timer. For encrypted backups, set `OPENEDT_BACKUP_AGE_RECIPIENT`. The default timer runs daily at 02:15 with a randomized delay.

Validate the scheduler wrapper and unit templates locally:

```bash
python scripts/openedt_scheduled_backup.py self-test
python scripts/validate_backup_policies.py
python scripts/openedt_restore_drill.py self-test
python scripts/validate_systemd_units.py
```

## Operations Policy

Recommended production defaults:

- Run backups nightly and before upgrades or database migrations.
- Keep at least one recent backup off-host and encrypted.
- Test a restore at least monthly.
- Define an RPO and RTO for each deployment before production use.
- Restrict backup files to operators because they contain database records and artifact contents.

Deployment policy examples are checked in under `deployments/backup-policies`:

- `sme-single-server.json` for a single-host production deployment.
- `lab-development.json` for a lower-stakes lab or development deployment.

Validate policy examples with:

```bash
python scripts/validate_backup_policies.py
```

Each policy defines the production Compose project name, the isolated drill project name, RPO/RTO targets, retention window, encryption/offsite expectations, restore-drill frequency, required drill checks, and the data scope covered by the backup package.
