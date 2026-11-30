package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ssrpgtgbot/internal/domain"
)

func statsFixture(t *testing.T) (*Store, *StatsStore, time.Time) {
	t.Helper()
	ctx := context.Background()
	s, err := Open(ctx, "file:"+filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	now := time.Now().UTC().Truncate(time.Second)
	user := domain.User{ID: 1, Username: "alice", FirstName: "Alice",
		FirstSeenAt: now, LastSeenAt: now}
	bot := domain.User{ID: 2, Username: "helper", IsBot: true,
		FirstSeenAt: now, LastSeenAt: now}
	err = s.InTx(ctx, func(r Repositories) error {
		for _, u := range []domain.User{user, bot} {
			if err := r.Users.Upsert(ctx, u); err != nil {
				return err
			}
		}
		for _, e := range []domain.Event{
			{ChatID: -100, UserID: 1, MessageID: 1, Kind: "command", Name: "ping", CreatedAt: now},
			{ChatID: -100, UserID: 1, MessageID: 2, Kind: "translate", CreatedAt: now},
			{ChatID: -100, UserID: 1, MessageID: 3, Kind: "welcome", CreatedAt: now},
			{ChatID: -100, UserID: 1, MessageID: 4, Kind: "deleted", Name: "deleted_bad_code", CreatedAt: now},
		} {
			if err := r.Events.Append(ctx, e); err != nil {
				return err
			}
		}
		if err := r.Moderation.RecordAction(ctx, domain.ModAction{
			ChatID: -100, UserID: 2, ActorID: 1, Action: "mute", CreatedAt: now,
		}); err != nil {
			return err
		}
		if err := r.Moderation.UpsertMute(ctx, domain.Mute{
			ChatID: -100, UserID: 2, CreatedBy: 1, CreatedAt: now,
		}); err != nil {
			return err
		}
		if _, err := r.Ref.Claim(ctx, domain.RefPost{
			ChatID: -100, ThreadID: 9, UserID: 1, MessageID: 5,
			Kind: "text", Code: "abcd", Status: "allowed", Day: now, CreatedAt: now,
		}, 1); err != nil {
			return err
		}
		if err := r.Settings.Set(ctx, "feature_welcome", true); err != nil {
			return err
		}
		_, err := r.Updates.Claim(ctx, 55)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, NewStatsStore(s), now
}

func TestStatsOverview(t *testing.T) {
	ctx := context.Background()
	_, stats, now := statsFixture(t)

	o, err := stats.Overview(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if o.UsersTotal != 2 || o.UsersHumans != 1 || o.UsersNew != 2 {
		t.Errorf("users = total %d humans %d new %d", o.UsersTotal, o.UsersHumans, o.UsersNew)
	}
	if o.Updates != 1 || o.Commands != 1 || o.Welcomes != 1 || o.Translates != 1 {
		t.Errorf("counts = +%+v", o)
	}
	if len(o.TopCommands) != 1 || o.TopCommands[0].Name != "ping" || o.TopCommands[0].Value != 1 {
		t.Errorf("top commands = %+v", o.TopCommands)
	}
	if len(o.Moderation) != 1 || o.Moderation[0].Name != "mute" || o.MutesActive != 1 {
		t.Errorf("moderation = %+v, active = %d", o.Moderation, o.MutesActive)
	}
	if o.RefAllowed != 1 || o.RefDeleted != 1 {
		t.Errorf("ref counts = %+v", o)
	}
}

func TestStatsRefStatsGroupsByLocalDay(t *testing.T) {
	ctx := context.Background()
	_, stats, now := statsFixture(t)

	start := time.Date(now.Year(), now.Month(), now.Day()-6, 0, 0, 0, 0, time.UTC)
	r, err := stats.RefStats(ctx, start, time.UTC, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Days) != 7 || r.AllowedTotal != 1 || r.DeletedTotal != 1 {
		t.Fatalf("ref stats = %+v", r)
	}
	last := r.Days[len(r.Days)-1]
	if last.Day != now.Format("2006-01-02") || last.Text != 1 || last.BadCode != 1 {
		t.Fatalf("today = %+v (now %s)", last, now)
	}
	if len(r.TopUsers) != 1 || r.TopUsers[0].User.ID != 1 ||
		r.TopUsers[0].User.Username != "alice" || r.TopUsers[0].Count != 1 {
		t.Fatalf("top users = %+v", r.TopUsers)
	}
}

func TestStatsSnapshotIncludesAllTables(t *testing.T) {
	ctx := context.Background()
	_, stats, _ := statsFixture(t)

	s, err := stats.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Users) != 2 || len(s.ModerationActions) != 1 || len(s.Mutes) != 1 ||
		len(s.RefPosts) != 1 || len(s.Events) != 4 || len(s.Settings) != 1 ||
		s.ProcessedUpdates != 1 {
		t.Fatalf("snapshot = users:%d mod:%d mutes:%d refs:%d events:%d settings:%d updates:%d",
			len(s.Users), len(s.ModerationActions), len(s.Mutes), len(s.RefPosts),
			len(s.Events), len(s.Settings), s.ProcessedUpdates)
	}
	if s.Settings["feature_welcome"] != "true" {
		t.Fatalf("settings = %+v", s.Settings)
	}
}
