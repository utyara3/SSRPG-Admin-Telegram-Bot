// Command backup makes a consistent SQLite snapshot with VACUUM INTO. It is
// safe to run while the bot is alive (WAL readers do not block the writer).
// The result is verified with PRAGMA integrity_check before printing its path.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	_ "modernc.org/sqlite"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "backup:", err)
		os.Exit(1)
	}
}

func run() error {
	_ = godotenv.Load()
	_ = godotenv.Load("configs/.env")

	dsn := flag.String("dsn", envOr("DB_DSN", "file:data/bot.db"), "source SQLite DSN")
	out := flag.String("out", "", "destination .db path (default backups/bot-<UTC timestamp>.db)")
	flag.Parse()

	destination := *out
	if destination == "" {
		destination = filepath.Join("backups", "bot-"+time.Now().UTC().Format("20060102-150405")+".db")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	if _, err := os.Stat(destination); err == nil {
		return fmt.Errorf("destination already exists: %s", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	source, err := withBusyTimeout(*dsn)
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", source)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", destination); err != nil {
		_ = os.Remove(destination) // a half-written snapshot is worse than none
		return fmt.Errorf("vacuum into: %w", err)
	}

	checkDSN := "file:" + destination + "?_pragma=query_only(1)"
	check, err := sql.Open("sqlite", checkDSN)
	if err != nil {
		return err
	}
	defer func() { _ = check.Close() }()
	var result string
	if err := check.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("verify backup: %w", err)
	}
	if !strings.EqualFold(result, "ok") {
		return fmt.Errorf("backup integrity check: %s", result)
	}
	fmt.Println(destination)
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func withBusyTimeout(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(10000)")
	u.RawQuery = q.Encode()
	return u.String(), nil
}
