package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ssrpgtgbot/internal/domain"
)

func TestBuildDSN(t *testing.T) {
	write, err := buildDSN("file:data/bot.db?cache=shared", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"_txlock=immediate", "journal_mode%28WAL%29", "busy_timeout%285000%29", "cache=shared"} {
		if !contains(write, want) {
			t.Errorf("write DSN %q missing %q", write, want)
		}
	}
	read, err := buildDSN("file:data/bot.db", false)
	if err != nil {
		t.Fatal(err)
	}
	if contains(read, "_txlock") {
		t.Errorf("read DSN must not set _txlock: %q", read)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestOpenMigratesAndAppliesPRAGMA(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.Join(t.TempDir(), "bot.db")
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	// PRAGMAs must apply to every pooled connection, not just the first.
	for i := 0; i < 2; i++ {
		conn, err := s.read.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var mode string
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		if mode != "wal" {
			t.Fatalf("connection %d: journal_mode = %q, want wal", i, mode)
		}
	}

	// Migrations created the schema.
	if _, err := s.Read().Users.Get(ctx, 1); err == nil {
		t.Fatal("expected no rows for missing user")
	} else if err != sql.ErrNoRows {
		t.Fatalf("unexpected Get error: %v", err)
	}
}

func TestUserByUsername(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "file:"+filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	users := NewUserStore(s)
	if err := users.Upsert(ctx, domain.User{ID: 42, Username: "Bad_Guy", FirstName: "Bob"}); err != nil {
		t.Fatal(err)
	}
	// An update without a username must not erase the known one.
	if err := users.Upsert(ctx, domain.User{ID: 42, FirstName: "Bob"}); err != nil {
		t.Fatal(err)
	}
	got, err := users.ByUsername(ctx, "@bad_guy")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 42 || got.Username != "Bad_Guy" {
		t.Fatalf("ByUsername = %+v", got)
	}
	if _, err := users.ByUsername(ctx, "@ghost"); err != sql.ErrNoRows {
		t.Fatalf("unknown username error = %v, want sql.ErrNoRows", err)
	}
}

func TestInTxUsesBeginImmediate(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.Join(t.TempDir(), "bot.db")
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	err = s.InTx(ctx, func(Repositories) error {
		// A write transaction must already hold the write lock before it
		// touches any row; a second writer with a short timeout must busy out.
		other, err := sql.Open("sqlite", dsn+"?_pragma=busy_timeout(100)")
		if err != nil {
			return err
		}
		defer func() { _ = other.Close() }()
		_, err = other.ExecContext(ctx, `INSERT INTO users (id) VALUES (1)`)
		if err == nil {
			t.Error("second writer succeeded: _txlock=immediate was not applied")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestClaimRaceAllowsExactlyOne(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.Join(t.TempDir(), "bot.db")
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	if err := s.Write().Users.Upsert(ctx, domain.User{ID: 42, FirstName: "A"}); err != nil {
		t.Fatal(err)
	}

	const goroutines = 4
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners int
		errs    []error
	)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.InTx(ctx, func(r Repositories) error {
				ok, err := r.Ref.Claim(ctx, domain.RefPost{
					ChatID:    -100,
					ThreadID:  7,
					UserID:    42,
					MessageID: 1,
					Kind:      "text",
					Day:       time.Now(),
					Status:    "allowed",
				}, 1)
				if err == nil && ok {
					mu.Lock()
					winners++
					mu.Unlock()
				}
				return err
			})
			if err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("claim errors: %v", errs)
	}
	if winners != 1 {
		t.Fatalf("winners = %d, want exactly 1", winners)
	}
}

func TestRefQuotaLimitFromConfig(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "file:"+filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Write().Users.Upsert(ctx, domain.User{ID: 42, FirstName: "A"}); err != nil {
		t.Fatal(err)
	}

	post := func(id int) bool {
		var ok bool
		err := s.InTx(ctx, func(r Repositories) error {
			var err error
			ok, err = r.Ref.Claim(ctx, domain.RefPost{
				ChatID: -100, ThreadID: 7, UserID: 42, MessageID: id,
				Kind: "photo", Day: time.Now(), Status: "allowed",
			}, 2)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !post(1) || !post(2) || post(3) {
		t.Fatal("limit=2 must allow two posts and reject the third")
	}
}
