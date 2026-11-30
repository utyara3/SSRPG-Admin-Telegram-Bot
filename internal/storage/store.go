// Package storage owns the two SQLite pools (write/read), migrations and
// transaction management. All PRAGMAs are applied through the DSN so they
// affect every connection in the pool, not just the first one.
package storage

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"ssrpgtgbot/internal/storage/migrations"
	storagesql "ssrpgtgbot/internal/storage/sql"
)

// Querier is satisfied by both *sql.DB and *sql.Tx.
type Querier interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// Repositories are built either on a pool or on a transaction.
type Repositories struct {
	Users      *storagesql.UserRepo
	Moderation *storagesql.ModRepo
	Ref        *storagesql.RefRepo
	Events     *storagesql.EventRepo
	Settings   *storagesql.SettingsRepo
	Updates    *storagesql.UpdatesRepo
	Stats      *storagesql.StatsRepo
}

func newRepositories(q Querier) Repositories {
	return Repositories{
		Users:      storagesql.NewUserRepo(q),
		Moderation: storagesql.NewModRepo(q),
		Ref:        storagesql.NewRefRepo(q),
		Events:     storagesql.NewEventRepo(q),
		Settings:   storagesql.NewSettingsRepo(q),
		Updates:    storagesql.NewUpdatesRepo(q),
		Stats:      storagesql.NewStatsRepo(q),
	}
}

// Store holds a single-writer pool and a multi-reader pool on the same file.
type Store struct {
	write *sql.DB
	read  *sql.DB
}

// Open creates both pools and applies all pending goose migrations.
func Open(ctx context.Context, dsn string) (*Store, error) {
	if p := dsnPath(dsn); p != "" {
		if dir := filepath.Dir(p); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("storage: create db dir: %w", err)
			}
		}
	}

	writeDSN, err := buildDSN(dsn, true)
	if err != nil {
		return nil, fmt.Errorf("storage: write DSN: %w", err)
	}
	readDSN, err := buildDSN(dsn, false)
	if err != nil {
		return nil, fmt.Errorf("storage: read DSN: %w", err)
	}

	write, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("storage: open write db: %w", err)
	}
	write.SetMaxOpenConns(1)
	write.SetMaxIdleConns(1)

	read, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = write.Close()
		return nil, fmt.Errorf("storage: open read db: %w", err)
	}
	read.SetMaxOpenConns(4)
	read.SetMaxIdleConns(4)

	s := &Store{write: write, read: read}
	if err := s.ping(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) ping(ctx context.Context) error {
	if err := s.write.PingContext(ctx); err != nil {
		return fmt.Errorf("storage: ping write db: %w", err)
	}
	if err := s.read.PingContext(ctx); err != nil {
		return fmt.Errorf("storage: ping read db: %w", err)
	}
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, s.write, migrations.FS,
		goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return fmt.Errorf("storage: goose provider: %w", err)
	}
	// Provider.Close() would close the underlying *sql.DB; the Store owns it.
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("storage: migrate: %w", err)
	}
	return nil
}

// buildDSN appends the required PRAGMAs to the user-supplied DSN and, for the
// write pool, sets _txlock=immediate so BeginTx issues BEGIN IMMEDIATE.
func buildDSN(base string, write bool) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	q := u.Query()
	for _, p := range []string{
		"journal_mode(WAL)",
		"busy_timeout(5000)",
		"synchronous(NORMAL)",
		"foreign_keys(ON)",
	} {
		q.Add("_pragma", p)
	}
	if write {
		q.Set("_txlock", "immediate")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func dsnPath(dsn string) string {
	s := dsn
	if i := strings.IndexByte(s, '?'); i >= 0 {
		s = s[:i]
	}
	if strings.HasPrefix(s, "file:") {
		s = strings.TrimPrefix(s, "file:")
	}
	if s == ":memory:" || s == "file::memory:" {
		return ""
	}
	return s
}

// Read returns repositories bound to the read pool.
func (s *Store) Read() Repositories { return newRepositories(s.read) }

// Write returns repositories bound to the write pool (autocommit).
func (s *Store) Write() Repositories { return newRepositories(s.write) }

// InTx runs fn inside a write transaction on the single-writer pool.
// The DSN's _txlock=immediate makes BeginTx start BEGIN IMMEDIATE.
func (s *Store) InTx(ctx context.Context, fn func(r Repositories) error) (err error) {
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(newRepositories(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

// Ping verifies both pools are alive.
func (s *Store) Ping(ctx context.Context) error { return s.ping(ctx) }

// Close must be called only after polling workers have stopped (§11).
func (s *Store) Close() error {
	errRead := s.read.Close()
	errWrite := s.write.Close()
	if errRead != nil {
		return errRead
	}
	return errWrite
}
