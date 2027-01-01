package core

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

// DB wraps a shared SQLite connection pool with WAL mode and write serialization.
type DB struct {
	Path    string
	SQL     *sql.DB
	WriteMu sync.Mutex
}

func OpenDB(dbPath string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(4)
	sqlDB.SetMaxIdleConns(2)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return &DB{Path: dbPath, SQL: sqlDB}, nil
}

// MigrateLegacyDB safely migrates an existing SQLite database (including WAL frames)
// from legacyPath to newPath when newPath does not exist yet.
func MigrateLegacyDB(legacyPath, newPath string) (bool, error) {
	if _, err := os.Stat(newPath); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if _, err := os.Stat(legacyPath); os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
		return false, err
	}

	// Flush WAL frames into the main DB file before renaming.
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)", legacyPath)
	if sqlDB, err := sql.Open("sqlite", dsn); err == nil {
		_, _ = sqlDB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
		_ = sqlDB.Close()
	}

	if err := os.Rename(legacyPath, newPath); err != nil {
		return false, err
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		oldSidecar := legacyPath + suffix
		info, err := os.Stat(oldSidecar)
		if err != nil {
			continue
		}
		if info.Size() == 0 {
			_ = os.Remove(oldSidecar)
		} else {
			_ = os.Rename(oldSidecar, newPath+suffix)
		}
	}
	return true, nil
}

func (d *DB) SizeBytes() int64 {
	var total int64
	for _, p := range []string{d.Path, d.Path + "-wal"} {
		if info, err := os.Stat(p); err == nil {
			total += info.Size()
		}
	}
	return total
}

func (d *DB) FreelistBytes() int64 {
	var freelistPages, pageSize int64
	_ = d.SQL.QueryRow(`PRAGMA freelist_count`).Scan(&freelistPages)
	_ = d.SQL.QueryRow(`PRAGMA page_size`).Scan(&pageSize)
	return freelistPages * pageSize
}

// Vacuum rewrites the SQLite database file to reclaim free pages and truncates the WAL.
func (d *DB) Vacuum() (beforeBytes, afterBytes int64, err error) {
	d.WriteMu.Lock()
	defer d.WriteMu.Unlock()

	beforeBytes = d.SizeBytes()
	if _, err = d.SQL.Exec(`VACUUM`); err != nil {
		return beforeBytes, d.SizeBytes(), err
	}
	_, _ = d.SQL.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	afterBytes = d.SizeBytes()
	return beforeBytes, afterBytes, nil
}

func (d *DB) Close() error {
	return d.SQL.Close()
}
