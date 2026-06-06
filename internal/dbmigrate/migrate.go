package dbmigrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	rootmigrations "github.com/openedt/openedt/migrations"
)

const advisoryLockKey int64 = 0x6f70656e656474

var migrationFilePattern = regexp.MustCompile(`^([0-9]{6})_([a-z0-9_]+)\.sql$`)

type Migration struct {
	Version  int
	Name     string
	FileName string
	SQL      string
	Checksum string
}

type Result struct {
	Applied        []Migration
	CurrentVersion int
}

type appliedMigration struct {
	Name     string
	Checksum string
}

func ApplyURL(ctx context.Context, databaseURL string) (*Result, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return nil, err
	}
	return Apply(ctx, db)
}

func Apply(ctx context.Context, db *sql.DB) (*Result, error) {
	migrations, err := LoadEmbedded()
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, advisoryLockKey); err != nil {
		return nil, fmt.Errorf("acquire migration lock: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INT PRIMARY KEY,
			name TEXT NOT NULL,
			checksum_sha256 TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return nil, fmt.Errorf("ensure schema_migrations: %w", err)
	}

	applied, err := loadApplied(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := validateApplied(applied, migrations); err != nil {
		return nil, err
	}

	result := &Result{}
	for _, migration := range migrations {
		if _, ok := applied[migration.Version]; ok {
			continue
		}
		started := time.Now()
		if _, err := tx.ExecContext(ctx, migration.SQL); err != nil {
			return nil, fmt.Errorf("apply migration %s: %w", migration.FileName, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO schema_migrations (version, name, checksum_sha256, applied_at)
			VALUES ($1, $2, $3, $4)
		`, migration.Version, migration.Name, migration.Checksum, started.UTC()); err != nil {
			return nil, fmt.Errorf("record migration %s: %w", migration.FileName, err)
		}
		result.Applied = append(result.Applied, migration)
	}
	if len(migrations) > 0 {
		result.CurrentVersion = migrations[len(migrations)-1].Version
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func LoadEmbedded() ([]Migration, error) {
	return Load(rootmigrations.Files)
}

func Load(files fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	out := []Migration{}
	seen := map[int]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		matches := migrationFilePattern.FindStringSubmatch(name)
		if matches == nil {
			if strings.HasSuffix(name, ".sql") {
				return nil, fmt.Errorf("migration file %q must match NNNNNN_name.sql", name)
			}
			continue
		}
		version, err := strconv.Atoi(matches[1])
		if err != nil {
			return nil, fmt.Errorf("parse migration version %q: %w", name, err)
		}
		if previous := seen[version]; previous != "" {
			return nil, fmt.Errorf("migration version %06d is duplicated by %s and %s", version, previous, name)
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		checksum := sha256.Sum256(body)
		out = append(out, Migration{
			Version:  version,
			Name:     matches[2],
			FileName: name,
			SQL:      string(body),
			Checksum: hex.EncodeToString(checksum[:]),
		})
		seen[version] = name
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Version < out[j].Version
	})
	if len(out) == 0 {
		return nil, fmt.Errorf("no SQL migrations found")
	}
	for i, migration := range out {
		if i > 0 && migration.Version <= out[i-1].Version {
			return nil, fmt.Errorf("migration versions must be strictly increasing")
		}
		if strings.TrimSpace(migration.SQL) == "" {
			return nil, fmt.Errorf("migration %s is empty", migration.FileName)
		}
	}
	return out, nil
}

func loadApplied(ctx context.Context, tx *sql.Tx) (map[int]appliedMigration, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT version, name, checksum_sha256
		FROM schema_migrations
		ORDER BY version
	`)
	if err != nil {
		return nil, fmt.Errorf("load applied migrations: %w", err)
	}
	defer rows.Close()

	out := map[int]appliedMigration{}
	for rows.Next() {
		var version int
		var applied appliedMigration
		if err := rows.Scan(&version, &applied.Name, &applied.Checksum); err != nil {
			return nil, err
		}
		out[version] = applied
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func validateApplied(applied map[int]appliedMigration, available []Migration) error {
	availableByVersion := map[int]Migration{}
	for _, migration := range available {
		availableByVersion[migration.Version] = migration
	}
	for version, existing := range applied {
		migration, ok := availableByVersion[version]
		if !ok {
			return fmt.Errorf("database has migration %06d but this binary does not", version)
		}
		if existing.Name != migration.Name {
			return fmt.Errorf("database migration %06d name is %q, expected %q", version, existing.Name, migration.Name)
		}
		if existing.Checksum != migration.Checksum {
			return fmt.Errorf("database migration %06d checksum differs from embedded migration", version)
		}
	}
	return nil
}

func rollback(tx *sql.Tx) {
	_ = tx.Rollback()
}
