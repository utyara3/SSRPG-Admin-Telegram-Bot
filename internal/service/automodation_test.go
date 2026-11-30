package service

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"testing"
	"time"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
)

type fakeUsers struct{ users map[int64]domain.User }

func (f *fakeUsers) Upsert(_ context.Context, u domain.User) error {
	if f.users == nil {
		f.users = make(map[int64]domain.User)
	}
	f.users[u.ID] = u
	return nil
}
func (f *fakeUsers) Get(_ context.Context, id int64) (domain.User, error) {
	return f.users[id], nil
}
func (f *fakeUsers) ByUsername(_ context.Context, username string) (domain.User, error) {
	for _, u := range f.users {
		if strings.EqualFold(strings.TrimPrefix(u.Username, "@"), strings.TrimPrefix(username, "@")) {
			return u, nil
		}
	}
	return domain.User{}, sql.ErrNoRows
}

type fakeEvents struct{ events []domain.Event }

func (f *fakeEvents) Append(_ context.Context, e domain.Event) error {
	f.events = append(f.events, e)
	return nil
}

type fakeRefStore struct {
	claimed []domain.RefPost
	recent  []domain.RefPost
}

func (f *fakeRefStore) Claim(_ context.Context, p domain.RefPost, _ domain.User, limit int) (bool, error) {
	if len(f.claimed) >= limit {
		return false, nil
	}
	f.claimed = append(f.claimed, p)
	return true, nil
}
func (f *fakeRefStore) RecentByHash(context.Context, string, time.Time) ([]domain.RefPost, error) {
	return f.recent, nil
}
func (f *fakeRefStore) ByUserDay(context.Context, int64, time.Time) ([]domain.RefPost, error) {
	return f.claimed, nil
}

type fakeAutoSender struct {
	sent    []domain.OutMessage
	deleted []int
}

func (f *fakeAutoSender) Send(_ context.Context, m domain.OutMessage) (int, error) {
	f.sent = append(f.sent, m)
	return len(f.sent), nil
}
func (f *fakeAutoSender) Edit(context.Context, int64, int, string, *domain.InlineKeyboard) error {
	return nil
}
func (f *fakeAutoSender) Delete(_ context.Context, _ int64, id int) error {
	f.deleted = append(f.deleted, id)
	return nil
}
func (f *fakeAutoSender) Member(context.Context, int64, string) (domain.ChatMember, error) {
	return domain.ChatMember{}, nil
}
func (f *fakeAutoSender) Restrict(context.Context, int64, int64, domain.ChatPermissions, time.Time) error {
	return nil
}
func (f *fakeAutoSender) Ban(context.Context, int64, int64) error   { return nil }
func (f *fakeAutoSender) Unban(context.Context, int64, int64) error { return nil }
func (f *fakeAutoSender) AnswerCallback(context.Context, string, string) error {
	return nil
}

func automodFixture(t *testing.T) (*Automoderation, *fakeUsers, *fakeEvents, *fakeRefStore, *fakeAutoSender) {
	t.Helper()
	c, err := content.Load("../../configs/content.yml")
	if err != nil {
		t.Fatal(err)
	}
	users, events, refs, sender := &fakeUsers{}, &fakeEvents{}, &fakeRefStore{}, &fakeAutoSender{}
	kb := &domain.InlineKeyboard{Rows: [][]domain.InlineButton{{{
		Text: c.Keyboard.Rules, URL: c.Links.Rules,
	}, {Text: c.Keyboard.Pin, URL: c.Links.Pin}}}}
	auto := NewAutomoderation(users, events, refs, sender, fakeClock{time.Now()}, NewTexts(c),
		regexp.MustCompile(`[A-Za-z0-9]{4}`), time.UTC, 1, 1, false, 24*time.Hour, kb)
	return auto, users, events, refs, sender
}

func refMsg(id int, text string) RefMessage {
	return RefMessage{
		ChatID: -100, ThreadID: 9, User: domain.User{ID: 7, Username: "user"},
		MessageID: id, Text: text,
	}
}

func TestWelcomeGreetsWithButtons(t *testing.T) {
	auto, users, events, _, sender := automodFixture(t)
	member := domain.User{ID: 7, Username: "new", FirstName: "New"}
	if err := auto.Welcome(context.Background(), -100, 5, member); err != nil {
		t.Fatal(err)
	}
	if users.users[7].ID != 7 {
		t.Fatalf("user not stored: %+v", users.users)
	}
	if len(events.events) != 1 || events.events[0].Kind != "welcome" {
		t.Fatalf("events = %+v", events.events)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent = %+v", sender.sent)
	}
	msg := sender.sent[0]
	if msg.ThreadID != 5 || msg.Keyboard == nil || len(msg.Keyboard.Rows[0]) != 2 {
		t.Fatalf("greeting = %+v", msg)
	}
	if !strings.Contains(msg.Text, "@new") || !strings.Contains(msg.Text, "Ознакомьтесь") {
		t.Fatalf("greeting text = %q", msg.Text)
	}
}

func TestRefAllowsValidCode(t *testing.T) {
	auto, _, events, refs, sender := automodFixture(t)
	auto.Ref(context.Background(), refMsg(1, "мой код abcd"))
	if len(refs.claimed) != 1 || refs.claimed[0].Code != "abcd" {
		t.Fatalf("claims = %+v", refs.claimed)
	}
	if len(sender.deleted) != 0 || len(events.events) != 1 || events.events[0].Kind != "ref" {
		t.Fatalf("deleted=%v events=%+v", sender.deleted, events.events)
	}
}

func TestRefDeletesBadCode(t *testing.T) {
	auto, _, events, refs, sender := automodFixture(t)
	auto.Ref(context.Background(), refMsg(2, "нет кода"))
	if len(refs.claimed) != 0 || len(sender.deleted) != 1 {
		t.Fatalf("claims=%+v deleted=%v", refs.claimed, sender.deleted)
	}
	if len(events.events) != 1 || events.events[0].Name != "deleted_bad_code" {
		t.Fatalf("events = %+v", events.events)
	}
}

func TestRefQuotaAndReply(t *testing.T) {
	auto, _, _, refs, sender := automodFixture(t)
	auto.Ref(context.Background(), refMsg(3, "abcd"))
	auto.Ref(context.Background(), refMsg(4, "efgh"))
	if len(refs.claimed) != 1 || len(sender.deleted) != 1 || len(sender.sent) != 1 {
		t.Fatalf("claims=%d deleted=%v sent=%d", len(refs.claimed), sender.deleted, len(sender.sent))
	}
	if sender.sent[0].Text != "Лимит отправок реф-кодов на сегодня исчерпан. Сообщение удалено." {
		t.Fatalf("reply = %q", sender.sent[0].Text)
	}
}

func TestRefDedup(t *testing.T) {
	auto, _, events, refs, sender := automodFixture(t)
	auto.dedup = true
	refs.recent = []domain.RefPost{{ContentHash: "x"}}
	auto.Ref(context.Background(), refMsg(5, "abcd"))
	if len(sender.deleted) != 1 || len(events.events) != 1 || events.events[0].Name != "deleted_duplicate" {
		t.Fatalf("deleted=%v events=%+v", sender.deleted, events.events)
	}
}
