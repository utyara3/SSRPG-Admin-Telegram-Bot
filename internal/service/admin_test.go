package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
)

type fakeStatsStore struct {
	overview domain.Overview
	ref      domain.RefStats
	snapshot domain.Snapshot
	err      error
	calls    int
}

func (f *fakeStatsStore) Overview(context.Context, time.Time) (domain.Overview, error) {
	f.calls++
	return f.overview, f.err
}

func (f *fakeStatsStore) RefStats(context.Context, time.Time, *time.Location, int) (domain.RefStats, error) {
	f.calls++
	return f.ref, f.err
}

func (f *fakeStatsStore) Snapshot(context.Context) (domain.Snapshot, error) {
	f.calls++
	return f.snapshot, f.err
}

type fakeSettings struct{ values map[string]any }

func (f *fakeSettings) GetBool(_ context.Context, key string, fallback bool) (bool, error) {
	v, ok := f.values[key]
	if !ok {
		return fallback, nil
	}
	b, ok := v.(bool)
	if !ok {
		return fallback, nil
	}
	return b, nil
}

func (f *fakeSettings) Set(_ context.Context, key string, v any) error {
	if f.values == nil {
		f.values = make(map[string]any)
	}
	f.values[key] = v
	return nil
}

type fakeDocs struct {
	filename string
	caption  string
	data     []byte
	calls    int
}

func (f *fakeDocs) SendDocument(_ context.Context, _ int64, _ int, filename, caption string, data []byte) (int, error) {
	f.calls++
	f.filename, f.caption, f.data = filename, caption, data
	return 1, nil
}

func adminFixture(t *testing.T, isAdmin func(int64) bool) (*Admin, *fakeStatsStore, *fakeAutoSender, *fakeDocs, *fakeSettings, *Texts) {
	t.Helper()
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		t.Fatal(err)
	}
	stats := &fakeStatsStore{}
	sender := &fakeAutoSender{}
	docs := &fakeDocs{}
	settings := &fakeSettings{}
	texts := NewTexts(c)
	admin := NewAdmin(stats, NewFeatures(settings, true, true), sender, docs, texts,
		fakeClock{time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}, time.UTC, isAdmin)
	return admin, stats, sender, docs, settings, texts
}

func adminRequest(id int64) domain.AdminRequest {
	return domain.AdminRequest{ChatID: -100, MessageID: 7, Actor: domain.User{ID: id, Username: "boss"}}
}

func TestAdminStatsDeniesNonAdmin(t *testing.T) {
	admin, stats, sender, _, _, texts := adminFixture(t, func(id int64) bool { return id == 1 })
	admin.Stats(context.Background(), adminRequest(2))
	if stats.calls != 0 {
		t.Fatalf("store must not be queried by a non-admin: %d", stats.calls)
	}
	if len(sender.sent) != 1 || sender.sent[0].Text != texts.AdminNoRights() {
		t.Fatalf("reply = %+v", sender.sent)
	}
}

func TestAdminStatsRendersData(t *testing.T) {
	admin, stats, sender, _, _, _ := adminFixture(t, func(id int64) bool { return id == 1 })
	stats.overview = domain.Overview{
		UsersTotal: 12, UsersHumans: 10, UsersNew: 3, Updates: 40, Commands: 9,
		TopCommands: []domain.Count{{Name: "ping", Value: 4}},
		Moderation:  []domain.Count{{Name: "mute", Value: 2}},
		MutesActive: 1, Welcomes: 2, Translates: 3,
		Deleted:    []domain.Count{{Name: "deleted_bad_code", Value: 5}},
		RefAllowed: 7, RefDeleted: 5,
	}
	admin.Stats(context.Background(), adminRequest(1))
	if len(sender.sent) != 1 {
		t.Fatalf("sent = %+v", sender.sent)
	}
	text := sender.sent[0].Text
	for _, want := range []string{"Статистика бота", "Пользователей: 12", "команд: 9",
		"ping (4)", "mute (2)", "переводов: 3", "разрешено 7, удалено 5"} {
		if !strings.Contains(text, want) {
			t.Errorf("stats text %q missing %q", text, want)
		}
	}
	if stats.calls != 1 {
		t.Fatalf("store calls = %d", stats.calls)
	}
}

func TestAdminRefStatsRendersDays(t *testing.T) {
	admin, stats, sender, _, _, _ := adminFixture(t, func(id int64) bool { return id == 1 })
	stats.ref = domain.RefStats{
		AllowedTotal: 2, DeletedTotal: 1,
		Days:     []domain.RefDay{{Day: "2026-11-30", Text: 2, BadCode: 1}},
		TopUsers: []domain.RefUser{{User: domain.User{ID: 5, Username: "alice"}, Count: 2}},
	}
	admin.RefStats(context.Background(), adminRequest(1))
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "2026-11-30") ||
		!strings.Contains(sender.sent[0].Text, "@alice (2)") {
		t.Fatalf("sent = %+v", sender.sent)
	}
}

func TestAdminExportUploadsJSON(t *testing.T) {
	admin, stats, _, docs, _, _ := adminFixture(t, func(id int64) bool { return id == 1 })
	stats.snapshot = domain.Snapshot{Users: []domain.User{{ID: 1, Username: "boss"}}}
	admin.Export(context.Background(), adminRequest(1))
	if docs.calls != 1 || !strings.HasPrefix(docs.filename, "ssrpgtgbot-") ||
		!strings.HasSuffix(docs.filename, ".json") {
		t.Fatalf("docs = %+v", docs)
	}
	if !strings.Contains(string(docs.data), `"username": "boss"`) {
		t.Fatalf("snapshot = %s", docs.data)
	}
}

func TestAdminExportDeniesNonAdmin(t *testing.T) {
	admin, _, _, docs, _, _ := adminFixture(t, func(id int64) bool { return id == 1 })
	admin.Export(context.Background(), adminRequest(3))
	if docs.calls != 0 {
		t.Fatalf("non-admin must not receive an export: %d", docs.calls)
	}
}

func TestAdminSettingsListAndToggle(t *testing.T) {
	admin, _, sender, _, settings, _ := adminFixture(t, func(id int64) bool { return id == 1 })
	admin.SettingsCmd(context.Background(), adminRequest(1), nil)
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "welcome") ||
		!strings.Contains(sender.sent[0].Text, "ref") {
		t.Fatalf("settings list = %+v", sender.sent)
	}

	sender.sent = nil
	admin.SettingsCmd(context.Background(), adminRequest(1), []string{"welcome", "OFF"})
	if settings.values[FeatureWelcome] != false {
		t.Fatalf("welcome toggle = %v", settings.values[FeatureWelcome])
	}
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "welcome") {
		t.Fatalf("toggle reply = %+v", sender.sent)
	}

	enabled, err := NewFeatures(settings, true, true).Enabled(context.Background(), FeatureWelcome)
	if err != nil || enabled {
		t.Fatalf("persisted toggle = %v, %v", enabled, err)
	}
}

func TestAdminSettingsRejectsUnknownFlag(t *testing.T) {
	admin, _, sender, _, _, _ := adminFixture(t, func(id int64) bool { return id == 1 })
	admin.SettingsCmd(context.Background(), adminRequest(1), []string{"secret", "on"})
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "secret") ||
		!strings.Contains(sender.sent[0].Text, "Доступно") {
		t.Fatalf("reply = %+v", sender.sent)
	}
}

func TestAdminReturnsFailTextOnStorageError(t *testing.T) {
	admin, stats, sender, _, _, texts := adminFixture(t, func(id int64) bool { return id == 1 })
	stats.err = context.DeadlineExceeded
	admin.Stats(context.Background(), adminRequest(1))
	if len(sender.sent) != 1 || sender.sent[0].Text != texts.AdminFail() {
		t.Fatalf("reply = %+v", sender.sent)
	}
}
