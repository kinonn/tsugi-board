package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Store struct {
	db   *sql.DB
	path string

	mu         sync.Mutex
	notifier   func()
	txHasEvent map[*sql.Tx]bool
}

// SetEventNotifier registers a callback invoked after a transaction that
// appended at least one event commits successfully. It is used by the HTTP
// layer to wake long-poll waiters.
func (s *Store) SetEventNotifier(fn func()) {
	s.mu.Lock()
	s.notifier = fn
	s.mu.Unlock()
}

func (s *Store) trackTx(tx *sql.Tx) {
	s.mu.Lock()
	if s.txHasEvent == nil {
		s.txHasEvent = make(map[*sql.Tx]bool)
	}
	s.txHasEvent[tx] = false
	s.mu.Unlock()
}

func (s *Store) markTxEvent(tx *sql.Tx) {
	s.mu.Lock()
	if s.txHasEvent != nil {
		if _, ok := s.txHasEvent[tx]; ok {
			s.txHasEvent[tx] = true
		}
	}
	s.mu.Unlock()
}

func (s *Store) finishTx(tx *sql.Tx) {
	s.mu.Lock()
	had := s.txHasEvent[tx]
	delete(s.txHasEvent, tx)
	notify := s.notifier
	s.mu.Unlock()
	if had && notify != nil {
		notify()
	}
}

func (s *Store) dropTx(tx *sql.Tx) {
	s.mu.Lock()
	delete(s.txHasEvent, tx)
	s.mu.Unlock()
}

// Open opens (creating if needed) the SQLite database at path, applies
// pending embedded migrations in order, and enables WAL + busy timeout.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("store: empty database path")
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: create data dir: %w", err)
			}
		}
	}
	dsn := path
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	dsn += sep + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite: %w", err)
	}
	// One process-local connection serialises writes cleanly; cross-process
	// safety is provided by SQLite locking and the busy timeout above.
	db.SetMaxOpenConns(1)

	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping sqlite: %w", err)
	}
	for _, pragma := range []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
		"PRAGMA journal_mode = WAL",
	} {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("store: %s: %w", pragma, err)
		}
	}

	s := &Store{db: db, path: path}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// WithTx runs fn inside a transaction, committing on nil and rolling back on error.
func (s *Store) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	s.trackTx(tx)
	defer func() {
		if p := recover(); p != nil {
			s.dropTx(tx)
			_ = tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		s.dropTx(tx)
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		s.dropTx(tx)
		return err
	}
	s.finishTx(tx)
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("store: create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("store: read migrations: %w", err)
	}
	type migration struct {
		version int
		name    string
	}
	var migrations []migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(entry.Name(), "_")
		if !ok {
			return fmt.Errorf("store: migration %q missing numeric prefix", entry.Name())
		}
		v, err := strconv.Atoi(prefix)
		if err != nil {
			return fmt.Errorf("store: migration %q invalid prefix: %w", entry.Name(), err)
		}
		migrations = append(migrations, migration{version: v, name: entry.Name()})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })

	for _, m := range migrations {
		if err := s.applyMigration(ctx, m.version, m.name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(ctx context.Context, version int, name string) error {
	var already int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, version).Scan(&already); err != nil {
		return fmt.Errorf("store: check migration %d: %w", version, err)
	}
	if already > 0 {
		return nil
	}
	body, err := migrationsFS.ReadFile("migrations/" + name)
	if err != nil {
		return fmt.Errorf("store: read migration %s: %w", name, err)
	}
	return s.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			return fmt.Errorf("store: apply migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations(version, applied_at) VALUES(?, ?)`,
			version, dbTime(time.Now().UTC()),
		); err != nil {
			return fmt.Errorf("store: record migration %s: %w", name, err)
		}
		return nil
	})
}

func dbTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseDBTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, s)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func intToBool(i int64) bool {
	return i != 0
}
