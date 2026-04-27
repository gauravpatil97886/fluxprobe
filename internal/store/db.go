// Package store persists test runs and named profiles to SQLite.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gauravpatil97886/fluxprobe/internal/logging"

	_ "modernc.org/sqlite"
)

// DB wraps *sql.DB with a small migration helper.
type DB struct {
	db   *sql.DB
	path string
}

// Open returns a connected DB at path, creating tables if needed.
// If path is empty, defaults to ~/.fluxprobe/fluxprobe.db (or $FLUXPROBE_DB).
func Open(path string) (*DB, error) {
	if path == "" {
		path = defaultPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir %q: %w", filepath.Dir(path), err)
	}
	logging.L().Debug("opening sqlite", "path", path)
	d, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	d.SetMaxOpenConns(1) // sqlite single-writer; keep it simple
	if err := d.Ping(); err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", path, err)
	}
	store := &DB{db: d, path: path}
	if err := store.migrate(context.Background()); err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("migrate db: %w", err)
	}
	logging.L().Info("sqlite ready", "path", path)
	return store, nil
}

// Close releases the underlying connection.
func (s *DB) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Path returns the resolved file path.
func (s *DB) Path() string { return s.path }

func (s *DB) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS runs (
			id            TEXT PRIMARY KEY,
			name          TEXT NOT NULL,
			url           TEXT NOT NULL,
			method        TEXT NOT NULL,
			mode          TEXT NOT NULL,
			started_at    INTEGER NOT NULL,
			ended_at      INTEGER NOT NULL,
			duration_sec  REAL    NOT NULL,
			concurrency   INTEGER NOT NULL,
			total         INTEGER NOT NULL,
			ok            INTEGER NOT NULL,
			failed        INTEGER NOT NULL,
			error_rate    REAL    NOT NULL,
			rps           REAL    NOT NULL,
			p50_ms        REAL    NOT NULL,
			p95_ms        REAL    NOT NULL,
			p99_ms        REAL    NOT NULL,
			slo_passed    INTEGER NOT NULL,
			result_json   TEXT    NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS runs_started_at_idx ON runs(started_at DESC)`,
		`CREATE TABLE IF NOT EXISTS profiles (
			name        TEXT PRIMARY KEY,
			config_json TEXT NOT NULL,
			updated_at  INTEGER NOT NULL
		)`,
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("exec migration: %w", err)
		}
	}
	return nil
}

func defaultPath() string {
	if p := os.Getenv("FLUXPROBE_DB"); p != "" {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".fluxprobe", "fluxprobe.db")
	}
	return filepath.Join(os.TempDir(), "fluxprobe.db")
}
