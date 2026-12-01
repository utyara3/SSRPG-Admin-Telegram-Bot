package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ssrpgtgbot/internal/domain"
)

func TestModerationStoreAppliesAndExpiresMutes(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "file:"+filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	mod := NewModerationStore(s)
	actor := domain.User{ID: 1, Username: "admin"}
	target := domain.User{ID: 2, Username: "bad"}
	until := time.Now().Add(time.Hour)
	action := domain.ModAction{
		ChatID: -100, UserID: 2, ActorID: 1, Action: "mute", DurationRaw: "1h", Until: &until,
	}
	permissions := domain.ChatPermissions{CanSendMessages: true, CanInviteUsers: true}
	state := domain.Mute{ChatID: -100, UserID: 2, Until: &until, CreatedBy: 1, Permissions: &permissions}
	if err := mod.ApplyMute(ctx, action, state, actor, target); err != nil {
		t.Fatal(err)
	}
	stored, err := mod.GetMute(ctx, -100, 2)
	if err != nil || stored.Permissions == nil || *stored.Permissions != permissions {
		t.Fatalf("stored permissions = %+v, err = %v", stored.Permissions, err)
	}

	// Both users were upserted by the same transaction (FKs are ON).
	if _, err := s.Read().Users.Get(ctx, 1); err != nil {
		t.Fatalf("actor missing: %v", err)
	}
	if _, err := s.Read().Users.Get(ctx, 2); err != nil {
		t.Fatalf("target missing: %v", err)
	}
	mutes, err := mod.ActiveMutes(ctx, -100)
	if err != nil || len(mutes) != 1 || mutes[0].UserID != 2 {
		t.Fatalf("active mutes = %+v, err = %v", mutes, err)
	}

	// ExpireMutes only touches deadlines in the past.
	n, err := mod.ExpireMutes(ctx, time.Now().Add(-time.Hour))
	if err != nil || n != 0 {
		t.Fatalf("early expire: n=%d err=%v", n, err)
	}
	n, err = mod.ExpireMutes(ctx, time.Now().Add(2*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("expire: n=%d err=%v", n, err)
	}

	unmute := domain.ModAction{ChatID: -100, UserID: 2, ActorID: 1, Action: "unmute"}
	if err := mod.ApplyUnmute(ctx, unmute, actor, target); err != nil {
		t.Fatal(err)
	}
	mutes, err = mod.ActiveMutes(ctx, -100)
	if err != nil || len(mutes) != 0 {
		t.Fatalf("after unmute: %+v, err = %v", mutes, err)
	}
	var actions int
	if err := s.read.QueryRowContext(ctx, `SELECT COUNT(*) FROM moderation_actions`).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if actions != 2 {
		t.Fatalf("audit rows = %d, want 2", actions)
	}
}

func TestModerationStoreStoresBanSnapshot(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, "file:"+filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	mod := NewModerationStore(s)
	actor := domain.User{ID: 1, Username: "admin"}
	target := domain.User{ID: 2, Username: "bad"}
	perms := domain.ChatPermissions{CanSendMessages: true, CanInviteUsers: true}
	state := domain.Ban{ChatID: -100, UserID: 2, CreatedBy: 1, Reason: "raid", Permissions: &perms}
	action := domain.ModAction{ChatID: -100, UserID: 2, ActorID: 1, Action: "ban", Reason: "raid"}

	if err := mod.ApplyBan(ctx, action, state, actor, target); err != nil {
		t.Fatal(err)
	}
	stored, err := mod.GetBan(ctx, -100, 2)
	if err != nil || stored.Permissions == nil || *stored.Permissions != perms {
		t.Fatalf("stored ban = %+v, err = %v", stored, err)
	}

	// Re-banning a banned user has no fresh snapshot; the old one must survive.
	if err := mod.ApplyBan(ctx, action, domain.Ban{ChatID: -100, UserID: 2, CreatedBy: 1}, actor, target); err != nil {
		t.Fatal(err)
	}
	stored, err = mod.GetBan(ctx, -100, 2)
	if err != nil || stored.Permissions == nil || *stored.Permissions != perms {
		t.Fatalf("snapshot lost after re-ban: %+v, err = %v", stored, err)
	}

	if err := mod.ApplyUnban(ctx, domain.ModAction{ChatID: -100, UserID: 2, ActorID: 1, Action: "unban"}, actor, target); err != nil {
		t.Fatal(err)
	}
	stored, err = mod.GetBan(ctx, -100, 2)
	if err != nil || stored.Permissions != nil {
		t.Fatalf("ban state after unban = %+v, err = %v", stored, err)
	}
}
