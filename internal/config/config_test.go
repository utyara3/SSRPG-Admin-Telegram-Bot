package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadReadsConfigsEnvFromRepoRoot(t *testing.T) {
	for _, key := range []string{
		"BOT_TOKEN", "ADMIN_IDS", "ADMIN_CHAT_ID", "CHAT_ID",
		"LOG_THREAD_ID", "PLATEAU_THREAD_ID", "REF_THREAD_ID",
	} {
		old, existed := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if existed {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "configs"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "BOT_TOKEN=123:abc\nADMIN_IDS=1,2\nADMIN_CHAT_ID=-100\nCHAT_ID=-200\n" +
		"LOG_THREAD_ID=2\nPLATEAU_THREAD_ID=3\nREF_THREAD_ID=4\n"
	if err := os.WriteFile(filepath.Join(dir, "configs", ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BotToken != "123:abc" || cfg.ChatID != -200 || len(cfg.AdminIDs) != 2 {
		t.Fatalf("configs/.env was not loaded: %+v", cfg)
	}
}

func setRequired(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"BOT_TOKEN":         "123:abc",
		"ADMIN_IDS":         "1,2",
		"ADMIN_CHAT_ID":     "-100",
		"CHAT_ID":           "-200",
		"LOG_THREAD_ID":     "2",
		"PLATEAU_THREAD_ID": "3",
		"REF_THREAD_ID":     "4",
	} {
		t.Setenv(k, v)
	}
}

func TestLoadDefaults(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBDSN != "file:data/bot.db" || cfg.TZ != "Europe/Moscow" || cfg.ContentFile != "configs/content.yml" {
		t.Fatalf("unexpected defaults: %q %q %q", cfg.DBDSN, cfg.TZ, cfg.ContentFile)
	}
	if cfg.Location().String() != "Europe/Moscow" {
		t.Fatalf("location = %s", cfg.Location())
	}
	if cfg.RefCode().String() != `[A-Za-z0-9]{4}` {
		t.Fatalf("pattern = %s", cfg.RefCode())
	}
	if !cfg.IsAdmin(2) || cfg.IsAdmin(3) {
		t.Fatal("IsAdmin is wrong")
	}
}

func TestLoadParsesAdminIDsWithSpaces(t *testing.T) {
	setRequired(t)
	t.Setenv("ADMIN_IDS", "1, 2 ,3")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AdminIDs) != 3 || cfg.AdminIDs[0] != 1 || cfg.AdminIDs[1] != 2 || cfg.AdminIDs[2] != 3 {
		t.Fatalf("AdminIDs = %v", cfg.AdminIDs)
	}
}

func TestLoadAggregatesMissingRequired(t *testing.T) {
	for _, k := range []string{"BOT_TOKEN", "CHAT_ID", "REF_THREAD_ID"} {
		t.Setenv(k, "")
	}
	setRequiredExcept(t, "BOT_TOKEN", "CHAT_ID", "REF_THREAD_ID")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	for _, name := range []string{"BOT_TOKEN", "CHAT_ID", "REF_THREAD_ID"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not mention %s", err, name)
		}
	}
}

func setRequiredExcept(t *testing.T, except ...string) {
	t.Helper()
	skip := map[string]bool{}
	for _, k := range except {
		skip[k] = true
	}
	for k, v := range map[string]string{
		"BOT_TOKEN":         "123:abc",
		"ADMIN_IDS":         "1,2",
		"ADMIN_CHAT_ID":     "-100",
		"CHAT_ID":           "-200",
		"LOG_THREAD_ID":     "2",
		"PLATEAU_THREAD_ID": "3",
		"REF_THREAD_ID":     "4",
	} {
		if !skip[k] {
			t.Setenv(k, v)
		}
	}
}

func TestValidateCollectsAllProblems(t *testing.T) {
	setRequired(t)
	t.Setenv("TZ", "Not/AZone")
	t.Setenv("REF_CODE_PATTERN", "[")
	t.Setenv("REF_TEXT_PER_DAY", "-1")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"TZ", "REF_CODE_PATTERN", "REF_TEXT_PER_DAY"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}
