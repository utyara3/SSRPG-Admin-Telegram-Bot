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
func (f *fakeModStore) ActiveMutes(context.Context, int64) ([]domain.Mute, error) {
	return f.mutes, nil
}
func (f *fakeModStore) ExpireMutes(context.Context, time.Time) (int64, error) { return 0, nil }

type fakeModSender struct {
	restrictedUntil []time.Time
	lifted          int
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
func (f *fakeModSender) Restrict(_ context.Context, _, _ int64, until time.Time) error {
	f.restrictedUntil = append(f.restrictedUntil, until)
	return nil
}
func (f *fakeModSender) LiftRestrictions(context.Context, int64, int64) error {
	f.lifted++
	return nil
}
func (f *fakeModSender) AnswerCallback(context.Context, string, string) error { return nil }

func moderationFixture() (*Moderation, *fakeModStore, *fakeModSender) {
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		panic(err)
	}
	store, sender := &fakeModStore{}, &fakeModSender{}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	mod := NewModeration(store, sender, fakeClock{now: now}, NewTexts(c), time.UTC, func(id int64) bool { return id == 1 })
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
	if len(store.muteActions) != 1 || store.muteActions[0].DurationRaw != "2h" || store.muteActions[0].Reason != "spam" {
		t.Fatalf("audit = %+v", store.muteActions)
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

func TestUnmuteAndList(t *testing.T) {
	mod, store, sender := moderationFixture()
	r := modReq()
	mod.Mute(context.Background(), r)
	mod.Unmute(context.Background(), r)
	if sender.lifted != 1 || len(store.unmuteActions) != 1 || len(store.mutes) != 0 {
		t.Fatalf("unmute state: lifted=%d actions=%d mutes=%d", sender.lifted, len(store.unmuteActions), len(store.mutes))
	}

	store.mutes = []domain.Mute{{ChatID: r.ChatID, UserID: 2, Until: nil}}
	mod.Mutes(context.Background(), r)
	last := sender.sent[len(sender.sent)-1].Text
	if last != "Активные муты:\n• <a href=\"tg://user?id=2\">2</a> — навсегда" {
		t.Fatalf("mutes reply = %q", last)
	}
}
