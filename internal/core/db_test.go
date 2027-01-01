package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyDBWithWAL(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, "traffic.db")
	newPath := filepath.Join(dir, "localmonitor.db")

	db, err := OpenDB(legacyPath)
	if err != nil {
		t.Fatalf("OpenDB legacy: %v", err)
	}
	if _, err := db.SQL.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY, val TEXT); INSERT INTO items (val) VALUES ('hello'), ('world');`); err != nil {
		t.Fatalf("seed legacy: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	migrated, err := MigrateLegacyDB(legacyPath, newPath)
	if err != nil {
		t.Fatalf("MigrateLegacyDB: %v", err)
	}
	if !migrated {
		t.Fatalf("expected migrated=true")
	}

	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("expected legacyPath removed, err=%v", err)
	}

	db2, err := OpenDB(newPath)
	if err != nil {
		t.Fatalf("OpenDB new: %v", err)
	}
	defer db2.Close()

	var count int
	if err := db2.SQL.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&count); err != nil {
		t.Fatalf("query migrated: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 rows after migration, got %d", count)
	}

	// Second call must be a no-op.
	migrated2, err := MigrateLegacyDB(legacyPath, newPath)
	if err != nil || migrated2 {
		t.Fatalf("expected idempotent no-op, migrated=%v err=%v", migrated2, err)
	}
}
