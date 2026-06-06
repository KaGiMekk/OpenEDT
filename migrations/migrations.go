package migrations

import "embed"

// Files contains ordered PostgreSQL schema migrations.
//
//go:embed *.sql
var Files embed.FS
