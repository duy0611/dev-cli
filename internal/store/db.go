// Package store is the persistence layer, backed by SQLite.
package store

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	// Pure-Go SQLite, so the build needs no C toolchain.
	_ "modernc.org/sqlite"
)

// Store owns the database handle. One per process.
type Store struct {
	db *sql.DB
}

// StateDir returns the directory dev keeps its state in, honouring DEV_STATE.
func StateDir() (string, error) {
	if dir := os.Getenv("DEV_STATE"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locating the home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "dev"), nil
}

// DefaultPath returns the database location, under StateDir.
func DefaultPath() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "dev.db"), nil
}

// Open connects to the database at path, creating it and applying pending
// migrations. The directory is 0700 and the file 0600, since the settings table
// names secrets.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating the state directory: %w", err)
	}

	// Takes the write lock at transaction start, so concurrent invocations wait
	// instead of failing with SQLITE_BUSY partway through.
	db, err := sql.Open("sqlite", dsn(path, "_txlock=immediate&_pragma=busy_timeout(5000)"))
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}

	// SQLite takes one writer at a time; a pool only turns contention into
	// errors.
	db.SetMaxOpenConns(1)

	// Off by default in SQLite, and ON DELETE CASCADE depends on it.
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("enabling foreign keys: %w", err)
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}

	// Only takes effect on creation; the file must exist first, hence after
	// migrate.
	if err := os.Chmod(path, 0o600); err != nil {
		db.Close()
		return nil, fmt.Errorf("tightening permissions on %s: %w", path, err)
	}
	return s, nil
}

// OpenDefault opens the database at DefaultPath.
func OpenDefault() (*Store, error) {
	path, err := DefaultPath()
	if err != nil {
		return nil, err
	}
	return Open(path)
}

// OpenExisting opens the database at DefaultPath only when the file is already
// there, read-only and without migrating. Completion runs on every TAB, where
// creating the state directory or rewriting the schema would be a side effect
// of pressing tab.
func OpenExisting() (*Store, error) {
	path, err := DefaultPath()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}

	// Read-only, so a missing table (an older schema than this binary) fails
	// the query instead of being migrated from a completion. The lock wait is
	// short on purpose: a TAB is best-effort, and a running command's write
	// lock must not freeze the shell for seconds.
	db, err := sql.Open("sqlite", dsn(path, "mode=ro&_pragma=busy_timeout(200)"))
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	return &Store{db: db}, nil
}

// dsn renders a SQLite URI for path. Escaping it keeps a state directory that
// holds '?' or '#' a path rather than a query or fragment.
func dsn(path, query string) string {
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + query
}

func (s *Store) Close() error { return s.db.Close() }
