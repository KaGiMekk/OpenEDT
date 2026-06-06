package dbmigrate

import (
	"testing"
	"testing/fstest"
)

func TestLoadEmbeddedMigrations(t *testing.T) {
	migrations, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded: %v", err)
	}
	if len(migrations) == 0 {
		t.Fatal("expected at least one migration")
	}
	first := migrations[0]
	if first.Version != 1 || first.Name != "initial" || first.FileName != "000001_initial.sql" {
		t.Fatalf("first migration = %#v", first)
	}
	if first.Checksum == "" || len(first.Checksum) != 64 {
		t.Fatalf("checksum = %q", first.Checksum)
	}
}

func TestLoadRejectsInvalidMigrationNamesAndDuplicates(t *testing.T) {
	_, err := Load(fstest.MapFS{
		"001_bad.sql": {Data: []byte("SELECT 1;")},
	})
	if err == nil {
		t.Fatal("expected invalid filename error")
	}
	_, err = Load(fstest.MapFS{
		"000001_first.sql": {Data: []byte("SELECT 1;")},
		"000001_again.sql": {Data: []byte("SELECT 2;")},
	})
	if err == nil {
		t.Fatal("expected duplicate version error")
	}
}

func TestValidateAppliedRejectsChecksumDrift(t *testing.T) {
	migrations := []Migration{{
		Version:  1,
		Name:     "initial",
		FileName: "000001_initial.sql",
		Checksum: "abc",
	}}
	err := validateApplied(map[int]appliedMigration{
		1: {Name: "initial", Checksum: "def"},
	}, migrations)
	if err == nil {
		t.Fatal("expected checksum drift error")
	}
}
