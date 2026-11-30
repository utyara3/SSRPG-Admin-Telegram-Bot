package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestBackupCreatesVerifiedSnapshot(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "bot.db")
	db, err := sql.Open("sqlite", "file:"+source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE probe (value TEXT); INSERT INTO probe VALUES ('ok');`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, "backups", "snapshot.db")
	oldArgs := os.Args
	os.Args = []string{"backup", "-dsn", "file:" + source, "-out", out}
	defer func() { os.Args = oldArgs }()
	if err := run(); err != nil {
		t.Fatal(err)
	}

	backup, err := sql.Open("sqlite", "file:"+out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = backup.Close() }()
	var value string
	if err := backup.QueryRow(`SELECT value FROM probe`).Scan(&value); err != nil || value != "ok" {
		t.Fatalf("snapshot value = %q, %v", value, err)
	}
}

func TestWithBusyTimeout(t *testing.T) {
	dsn, err := withBusyTimeout("file:data/bot.db?cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "cache=shared") || !strings.Contains(dsn, "busy_timeout%2810000%29") {
		t.Fatalf("dsn = %q", dsn)
	}
}
