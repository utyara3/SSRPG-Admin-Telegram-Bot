package middleware

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"testing"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
)

type fakeEvents struct{ events []domain.Event }

func (f *fakeEvents) Append(_ context.Context, e domain.Event) error {
	f.events = append(f.events, e)
	return nil
}

func TestCommandEventsPersistsBareCommandName(t *testing.T) {
	events := &fakeEvents{}
	wrapped := CommandEvents(events, slog.Default())(func(context.Context, *bot.Bot, *models.Update) {})
	u := &models.Update{Message: &models.Message{
		ID: 8, Chat: models.Chat{ID: -100}, Text: "/mute@MyBot 1h reason",
		From: &models.User{ID: 3},
	}}
	wrapped(context.Background(), nil, u)
	if len(events.events) != 1 {
		t.Fatalf("events = %+v", events.events)
	}
	e := events.events[0]
	if e.Kind != "command" || e.Name != "mute" || e.UserID != 3 || e.MessageID != 8 {
		t.Fatalf("event = %+v", e)
	}
	if e.CreatedAt.IsZero() {
		t.Fatal("event timestamp is empty")
	}
}

func TestCommandEventsIgnoresPlainMessages(t *testing.T) {
	events := &fakeEvents{}
	wrapped := CommandEvents(events, nil)(func(context.Context, *bot.Bot, *models.Update) {})
	wrapped(context.Background(), nil, &models.Update{Message: &models.Message{Text: "hello"}})
	if len(events.events) != 0 {
		t.Fatalf("events = %+v", events.events)
	}
}

type captured struct {
	msg   string
	attrs map[string]any
}

type captureHandler struct {
	mu      sync.Mutex
	records []captured
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	c := captured{msg: r.Message, attrs: map[string]any{}}
	r.Attrs(func(a slog.Attr) bool {
		c.attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, c)
	h.mu.Unlock()
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func TestCommandLogBareCommandAndAdminFlag(t *testing.T) {
	h := &captureHandler{}
	logger := slog.New(h)
	wrapped := CommandLog(logger, func(id int64) bool { return id == 1 })(
		func(context.Context, *bot.Bot, *models.Update) {})
	u := &models.Update{Message: &models.Message{
		ID: 7, Chat: models.Chat{ID: -100}, MessageThreadID: 4,
		Text: "/mute@MyBot 2h spam",
		From: &models.User{ID: 1, Username: "admin", FirstName: "A"},
	}}
	wrapped(logctx.With(context.Background(), logger), nil, u)

	if len(h.records) != 1 {
		t.Fatalf("records = %+v", h.records)
	}
	got := h.records[0]
	if got.msg != "command received" || got.attrs["command"] != "mute" || got.attrs["args"] != "2h spam" {
		t.Fatalf("record = %+v", got)
	}
	if got.attrs["chat_id"] != int64(-100) || got.attrs["thread_id"] != int64(4) || got.attrs["user_id"] != int64(1) {
		t.Fatalf("missing context fields: %+v", got.attrs)
	}
	if got.attrs["is_admin"] != true {
		t.Fatalf("is_admin = %v", got.attrs["is_admin"])
	}
	if _, marked := got.attrs["admin_action"]; marked {
		t.Fatal("command logs must not reach the Telegram log topic")
	}
}

func TestCommandLogSkipsPlainMessages(t *testing.T) {
	h := &captureHandler{}
	logger := slog.New(h)
	wrapped := CommandLog(logger, nil)(func(context.Context, *bot.Bot, *models.Update) {})
	wrapped(logctx.With(context.Background(), logger), nil, &models.Update{
		Message: &models.Message{Text: "just a message"},
	})
	if len(h.records) != 0 {
		t.Fatalf("plain messages must not be logged as commands: %+v", h.records)
	}
}

type recordingUsers struct {
	seen map[int64]domain.User
}

func (r *recordingUsers) Upsert(_ context.Context, u domain.User) error {
	if r.seen == nil {
		r.seen = make(map[int64]domain.User)
	}
	r.seen[u.ID] = u
	return nil
}
func (r *recordingUsers) Get(_ context.Context, id int64) (domain.User, error) {
	return r.seen[id], nil
}
func (r *recordingUsers) ByUsername(_ context.Context, username string) (domain.User, error) {
	for _, u := range r.seen {
		if u.Username == username {
			return u, nil
		}
	}
	return domain.User{}, sql.ErrNoRows
}

func TestUserDirectoryRecordsMessageAndReplyAuthors(t *testing.T) {
	users := &recordingUsers{}
	nextCalled := false
	wrapped := UserDirectory(users, nil)(func(context.Context, *bot.Bot, *models.Update) { nextCalled = true })
	u := &models.Update{Message: &models.Message{
		ID: 7, Chat: models.Chat{ID: -100},
		From:           &models.User{ID: 1, Username: "admin"},
		ReplyToMessage: &models.Message{From: &models.User{ID: 2, Username: "bad"}},
	}}
	wrapped(context.Background(), nil, u)

	if !nextCalled {
		t.Fatal("middleware must call next")
	}
	if len(users.seen) != 2 || users.seen[1].Username != "admin" || users.seen[2].Username != "bad" {
		t.Fatalf("directory = %+v", users.seen)
	}
	got, err := users.ByUsername(context.Background(), "bad")
	if err != nil || got.ID != 2 {
		t.Fatalf("ByUsername(bad) = %+v, %v", got, err)
	}
}

func TestCommandLogCallback(t *testing.T) {
	h := &captureHandler{}
	logger := slog.New(h)
	wrapped := CommandLog(logger, nil)(func(context.Context, *bot.Bot, *models.Update) {})
	wrapped(logctx.With(context.Background(), logger), nil, &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID: "cb", Data: "rule:1.1", From: models.User{ID: 5, Username: "u"},
			Message: models.MaybeInaccessibleMessage{Message: &models.Message{
				ID: 9, Chat: models.Chat{ID: -100},
			}},
		},
	})
	if len(h.records) != 1 || h.records[0].msg != "callback received" {
		t.Fatalf("records = %+v", h.records)
	}
	if h.records[0].attrs["callback_data"] != "rule:1.1" {
		t.Fatalf("record = %+v", h.records[0])
	}
}
