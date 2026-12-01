package service

import (
	"context"
	"testing"
	"time"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
)

type fakeClock struct{ now time.Time }

func (f fakeClock) Now() time.Time { return f.now }

type fakeModStore struct {
	muteActions   []domain.ModAction
	mutes         []domain.Mute
	unmuteActions []domain.ModAction
	banActions    []domain.ModAction
	unbanActions  []domain.ModAction
	banStates     []domain.Ban
	listed        int
}

func (f *fakeModStore) ApplyMute(_ context.Context, a domain.ModAction, m domain.Mute, _, _ domain.User) error {
	f.muteActions = append(f.muteActions, a)
	f.mutes = append(f.mutes, m)
	return nil
}
func (f *fakeModStore) ApplyUnmute(_ context.Context, a domain.ModAction, _, _ domain.User) error {
	f.unmuteActions = append(f.unmuteActions, a)
	f.mutes = nil
	return nil
}
func (f *fakeModStore) ApplyBan(_ context.Context, a domain.ModAction, b domain.Ban, _, _ domain.User) error {
	f.banActions = append(f.banActions, a)
	f.banStates = append(f.banStates, b)
	return nil
}
func (f *fakeModStore) ApplyUnban(_ context.Context, a domain.ModAction, _, _ domain.User) error {
	f.unbanActions = append(f.unbanActions, a)
	return nil
}
func (f *fakeModStore) GetMute(_ context.Context, chatID, userID int64) (domain.Mute, error) {
	for _, m := range f.mutes {
		if m.ChatID == chatID && m.UserID == userID {
			return m, nil
		}
	}
	return domain.Mute{}, nil
}
func (f *fakeModStore) GetBan(_ context.Context, chatID, userID int64) (domain.Ban, error) {
	for _, b := range f.banStates {
		if b.ChatID == chatID && b.UserID == userID {
			return b, nil
		}
	}
	return domain.Ban{}, nil
}
func (f *fakeModStore) ActiveMutes(context.Context, int64) ([]domain.Mute, error) {
	return f.mutes, nil
}
func (f *fakeModStore) ExpireMutes(context.Context, time.Time) (int64, error) { return 0, nil }

var originalPermissions = domain.ChatPermissions{
	CanSendMessages: true, CanSendPhotos: true, CanInviteUsers: true,
	CanManageTopics: false, CanPinMessages: false,
}

type fakeModSender struct {
	restrictedUntil []time.Time
	applied         []domain.ChatPermissions
	banned          []int64
	unbanned        []int64
	sent            []domain.OutMessage
}

func (f *fakeModSender) Send(_ context.Context, m domain.OutMessage) (int, error) {
	f.sent = append(f.sent, m)
	return 1, nil
}
func (f *fakeModSender) Edit(context.Context, int64, int, string, *domain.InlineKeyboard) error {
	return nil
}
func (f *fakeModSender) Delete(context.Context, int64, int) error { return nil }
func (f *fakeModSender) Member(_ context.Context, _ int64, _ string) (domain.ChatMember, error) {
	return domain.ChatMember{
		User: domain.User{ID: 2, Username: "bad"}, Status: domain.ChatMemberTypeMember,
		Permissions: originalPermissions,
	}, nil
}
func (f *fakeModSender) Restrict(_ context.Context, _, _ int64, perms domain.ChatPermissions, until time.Time) error {
	f.applied = append(f.applied, perms)
	f.restrictedUntil = append(f.restrictedUntil, until)
	return nil
}
func (f *fakeModSender) Ban(_ context.Context, _, userID int64) error {
	f.banned = append(f.banned, userID)
	return nil
}
func (f *fakeModSender) Unban(_ context.Context, _, userID int64) error {
	f.unbanned = append(f.unbanned, userID)
	return nil
}
func (f *fakeModSender) AnswerCallback(context.Context, string, string) error { return nil }

func moderationFixture() (*Moderation, *fakeModStore, *fakeModSender) {
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		panic(err)
	}
	store, sender := &fakeModStore{}, &fakeModSender{}
	users := &fakeUsers{users: map[int64]domain.User{2: {ID: 2, Username: "bad"}}}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	mod := NewModeration(store, users, sender, fakeClock{now: now}, NewTexts(c), time.UTC, func(id int64) bool { return id == 1 })
	return mod, store, sender
}

func modReq() domain.ModRequest {
	return domain.ModRequest{
		ChatID: -100, Actor: domain.User{ID: 1, Username: "admin"},
		Target: domain.User{ID: 2, Username: "bad"}, MessageID: 7,
	}
}

func TestMuteSuccess(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	r.DurationRaw, r.Reason = "2h", "spam"
	mod.Mute(context.Background(), r)

	if len(sender.restrictedUntil) != 1 {
		t.Fatalf("restrict calls = %d", len(sender.restrictedUntil))
	}
	want := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	if !sender.restrictedUntil[0].Equal(want) {
		t.Fatalf("until = %v, want %v", sender.restrictedUntil[0], want)
	}
	if sender.applied[0] != (domain.ChatPermissions{}) {
		t.Fatalf("mute must remove every right: %+v", sender.applied[0])
	}
	if len(store.muteActions) != 1 || store.muteActions[0].DurationRaw != "2h" || store.muteActions[0].Reason != "spam" {
		t.Fatalf("audit = %+v", store.muteActions)
	}
	if store.mutes[0].Permissions == nil || *store.mutes[0].Permissions != originalPermissions {
		t.Fatalf("permissions snapshot = %+v", store.mutes[0].Permissions)
	}
	if len(sender.sent) != 1 || sender.sent[0].Text != "✅ <a href=\"tg://user?id=2\">@bad</a> замьючен." {
		t.Fatalf("reply = %+v", sender.sent)
	}
}

func TestMuteWithoutRights(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	r.Actor.ID = 999
	mod.Mute(context.Background(), r)
	if len(store.muteActions) != 0 || len(sender.restrictedUntil) != 0 {
		t.Fatal("non-admin must not restrict or persist anything")
	}
	if len(sender.sent) != 1 || sender.sent[0].Text != "❌ Недостаточно прав" {
		t.Fatalf("reply = %+v", sender.sent)
	}
}

func TestMuteInvalidDurationIsForever(t *testing.T) {
	mod, _, sender := moderationFixture()
	r := modReq()
	r.DurationRaw = "abc"
	mod.Mute(context.Background(), r)
	if len(sender.restrictedUntil) != 1 || !sender.restrictedUntil[0].IsZero() {
		t.Fatalf("invalid duration must produce a zero (forever) until: %v", sender.restrictedUntil)
	}
}

func TestUnmuteRestoresOnlyOriginalPermissions(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	r.Reason = "spam"
	mod.Mute(context.Background(), r)
	mod.Unmute(context.Background(), r)

	if len(sender.applied) != 2 {
		t.Fatalf("restrict calls = %d", len(sender.applied))
	}
	if got := sender.applied[1]; got != originalPermissions {
		t.Fatalf("restored permissions = %+v, want %+v", got, originalPermissions)
	}
	if !sender.restrictedUntil[1].IsZero() {
		t.Fatalf("unmute must not set a new until: %v", sender.restrictedUntil[1])
	}
	if len(store.unmuteActions) != 1 || len(store.mutes) != 0 {
		t.Fatalf("unmute state: actions=%d mutes=%d", len(store.unmuteActions), len(store.mutes))
	}
}

func TestUnmuteWithoutSnapshotDoesNotGrantRights(t *testing.T) {
	mod, _, sender := moderationFixture()
	mod.Unmute(context.Background(), modReq())
	if len(sender.applied) != 0 {
		t.Fatalf("no API call expected without a snapshot: %+v", sender.applied)
	}
	if len(sender.sent) != 1 || sender.sent[0].Text != "❌ Не удалось восстановить исходные права (нет сохранённого снимка)" {
		t.Fatalf("reply = %+v", sender.sent)
	}
}

func TestBanAndUnban(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	r.Reason = "raid"
	mod.Ban(context.Background(), r)
	mod.Unban(context.Background(), r)

	if len(sender.banned) != 1 || sender.banned[0] != 2 {
		t.Fatalf("ban calls = %v", sender.banned)
	}
	if len(sender.unbanned) != 1 || sender.unbanned[0] != 2 {
		t.Fatalf("unban calls = %v", sender.unbanned)
	}
	if len(store.banActions) != 1 || store.banActions[0].Reason != "raid" {
		t.Fatalf("ban audit = %+v", store.banActions)
	}
	if len(store.unbanActions) != 1 {
		t.Fatalf("unban audit = %+v", store.unbanActions)
	}
}

func TestBanSnapshotsPermissionsAndUnbanRestoresThem(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	r.Reason = "raid"
	mod.Ban(context.Background(), r)

	if len(store.banStates) != 1 || store.banStates[0].Permissions == nil ||
		*store.banStates[0].Permissions != originalPermissions {
		t.Fatalf("ban snapshot = %+v", store.banStates)
	}

	// Telegram may drop the old restrictions when unbanning; the use-case must
	// apply the saved snapshot right after the unban API call.
	sender.applied = nil
	sender.restrictedUntil = nil
	mod.Unban(context.Background(), r)

	if len(sender.unbanned) != 1 || sender.unbanned[0] != 2 {
		t.Fatalf("unban calls = %v", sender.unbanned)
	}
	if len(sender.applied) != 1 || sender.applied[0] != originalPermissions {
		t.Fatalf("restored permissions = %+v", sender.applied)
	}
	if len(sender.restrictedUntil) != 1 || !sender.restrictedUntil[0].IsZero() {
		t.Fatalf("restore must not set a deadline: %v", sender.restrictedUntil)
	}
}

func TestUnbanWithoutSnapshotDoesNotGuessRights(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	// A ban from an older version: audit exists, no saved permissions.
	store.banActions = append(store.banActions, domain.ModAction{ChatID: -100, UserID: 2, Action: "ban"})

	mod.Unban(context.Background(), r)

	if len(sender.unbanned) != 1 {
		t.Fatalf("unban calls = %v", sender.unbanned)
	}
	if len(sender.applied) != 0 {
		t.Fatalf("no snapshot must not turn into all-rights=true: %+v", sender.applied)
	}
}

func TestBanWithoutRights(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	r.Actor.ID = 999
	mod.Ban(context.Background(), r)
	mod.Unban(context.Background(), r)
	if len(sender.banned) != 0 || len(sender.unbanned) != 0 || len(store.banActions) != 0 || len(store.unbanActions) != 0 {
		t.Fatal("non-admin must not ban or unban")
	}
}

func TestMutesList(t *testing.T) {
	mod, store, sender := moderationFixture()
	store.mutes = []domain.Mute{{ChatID: -100, UserID: 2, Until: nil}}
	mod.Mutes(context.Background(), modReq())
	last := sender.sent[len(sender.sent)-1].Text
	if last != "Активные муты:\n• <a href=\"tg://user?id=2\">2</a> — навсегда" {
		t.Fatalf("mutes reply = %q", last)
	}
}

// A target given as @username is resolved through the user directory before
// getChatMember, which only accepts numeric ids.
func TestMuteByUsername(t *testing.T) {
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		t.Fatal(err)
	}
	store, sender := &fakeModStore{}, &fakeModSender{}
	users := &fakeUsers{users: map[int64]domain.User{2: {ID: 2, Username: "bad"}}}
	mod := NewModeration(store, users, sender, fakeClock{now: time.Now()}, NewTexts(c), time.UTC,
		func(id int64) bool { return id == 1 })

	r := modReq()
	r.Target = domain.User{Username: "@bad"} // no numeric id from the handler
	r.DurationRaw = "1d"
	mod.Mute(context.Background(), r)

	if len(sender.restrictedUntil) != 1 {
		t.Fatalf("restrict calls = %d", len(sender.restrictedUntil))
	}
	if len(store.mutes) != 1 || store.mutes[0].UserID != 2 {
		t.Fatalf("mute state = %+v", store.mutes)
	}
}

func TestMuteByUnknownUsername(t *testing.T) {
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeModSender{}
	mod := NewModeration(&fakeModStore{}, &fakeUsers{}, sender, fakeClock{now: time.Now()},
		NewTexts(c), time.UTC, func(id int64) bool { return id == 1 })

	r := modReq()
	r.Target = domain.User{Username: "ghost"}
	mod.Mute(context.Background(), r)

	if len(sender.restrictedUntil) != 0 {
		t.Fatal("unknown username must not be restricted")
	}
	if len(sender.sent) != 1 || sender.sent[0].Text != NewTexts(c).TargetNotFound() {
		t.Fatalf("reply = %+v", sender.sent)
	}
}
