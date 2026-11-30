package handlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/service"
)

type fakeSender struct {
	sent     []domain.OutMessage
	edited   []string
	deleted  []int
	resolved []string
}

func (f *fakeSender) Send(_ context.Context, m domain.OutMessage) (int, error) {
	f.sent = append(f.sent, m)
	return 1, nil
}
func (f *fakeSender) Edit(_ context.Context, _ int64, _ int, text string, _ *domain.InlineKeyboard) error {
	f.edited = append(f.edited, text)
	return nil
}
func (f *fakeSender) Delete(_ context.Context, _ int64, id int) error {
	f.deleted = append(f.deleted, id)
	return nil
}
func (f *fakeSender) Member(_ context.Context, _ int64, identity string) (domain.ChatMember, error) {
	f.resolved = append(f.resolved, identity)
	return domain.ChatMember{
		User:   domain.User{ID: 42, Username: strings.TrimPrefix(identity, "@")},
		Status: domain.ChatMemberTypeMember,
	}, nil
}
func (f *fakeSender) Restrict(context.Context, int64, int64, domain.ChatPermissions, time.Time) error {
	return nil
}
func (f *fakeSender) Ban(context.Context, int64, int64) error              { return nil }
func (f *fakeSender) Unban(context.Context, int64, int64) error            { return nil }
func (f *fakeSender) AnswerCallback(context.Context, string, string) error { return nil }

func testDeps(t *testing.T) (*service.Texts, *content.Content) {
	t.Helper()
	c, err := content.Load("../../../configs/content.yml")
	if err != nil {
		t.Fatalf("load content: %v", err)
	}
	return service.NewTexts(c), c
}

func textUpdate(text string) *models.Update {
	return &models.Update{Message: &models.Message{
		ID: 7, Chat: models.Chat{ID: -100}, Text: text,
		From: &models.User{ID: 1, Username: "admin"},
	}}
}

func TestRulesHandlerHasNoKeyboard(t *testing.T) {
	s := &fakeSender{}
	texts, _ := testDeps(t)
	Rules(s, texts)(context.Background(), nil, textUpdate("/rules"))
	if len(s.sent) != 1 || s.sent[0].Text != texts.RulesLink() {
		t.Fatalf("sent = %+v", s.sent)
	}
	if s.sent[0].Keyboard != nil {
		t.Fatal("rules answer must not contain an inline keyboard")
	}
}

func TestStartDeepLinkHasNoKeyboard(t *testing.T) {
	s := &fakeSender{}
	texts, _ := testDeps(t)
	Start(s, texts)(context.Background(), nil, textUpdate("/start rule_2.1"))
	if len(s.sent) != 1 || !strings.Contains(s.sent[0].Text, "NSFW") {
		t.Fatalf("sent = %+v", s.sent)
	}
	if s.sent[0].Keyboard != nil {
		t.Fatal("rule deep link must be plain text")
	}
}

func TestBanRequiresAdminAtHandlerLevel(t *testing.T) {
	s := &fakeSender{}
	texts, _ := testDeps(t)
	cfg := &config.Config{AdminIDs: []int64{1}}
	u := textUpdate("/ban @bad spam")
	u.Message.From.ID = 999
	Ban(s, nil, cfg, texts)(context.Background(), nil, u)
	if len(s.sent) != 1 || s.sent[0].Text != texts.NoRights() {
		t.Fatalf("reply = %+v", s.sent)
	}
	if len(s.resolved) != 0 {
		t.Fatalf("target must not be resolved for a non-admin: %v", s.resolved)
	}
}

func TestTargetFromArgsByUsername(t *testing.T) {
	s := &fakeSender{}
	u := textUpdate("/ban @bad spam")
	user, rest, ok := targetFromArgs(context.Background(), s, u.Message,
		strings.Fields(commandArg(u.Message.Text)), "no target")
	if !ok || user.ID != 0 || user.Username != "bad" || strings.Join(rest, " ") != "spam" {
		t.Fatalf("target=%+v rest=%v ok=%v", user, rest, ok)
	}
	// Resolution happens in the use-case: getChatMember needs a numeric id.
	if len(s.resolved) != 0 {
		t.Fatalf("unexpected member lookup: %v", s.resolved)
	}
}

func TestTargetFromArgsByID(t *testing.T) {
	s := &fakeSender{}
	u := textUpdate("/unban 123456")
	user, rest, ok := targetFromArgs(context.Background(), s, u.Message,
		strings.Fields(commandArg(u.Message.Text)), "no target")
	if !ok || user.ID != 123456 || user.Username != "" || len(rest) != 0 {
		t.Fatalf("target=%+v rest=%v ok=%v", user, rest, ok)
	}
}

func TestTargetFromArgsDurationBeforeTarget(t *testing.T) {
	s := &fakeSender{}
	for _, tc := range []struct {
		text     string
		wantID   int64
		wantName string
		wantRest string
	}{
		{"/mute 1d 9038393948 тест", 9038393948, "", "1d тест"},
		{"/mute 1d @bad реклама", 0, "bad", "1d реклама"},
		{"/mute @bad 4h 40m реклама", 0, "bad", "4h 40m реклама"},
	} {
		u := textUpdate(tc.text)
		user, rest, ok := targetFromArgs(context.Background(), s, u.Message,
			strings.Fields(commandArg(u.Message.Text)), "no target")
		if !ok || user.ID != tc.wantID || user.Username != tc.wantName || strings.Join(rest, " ") != tc.wantRest {
			t.Errorf("%q: target=%+v rest=%v ok=%v", tc.text, user, rest, ok)
		}
	}
}

func TestTargetFromArgsExplicitWinsOverReply(t *testing.T) {
	s := &fakeSender{}
	u := textUpdate("/mute 1d 9038393948")
	// The admin replied to their own message while typing the target.
	u.Message.ReplyToMessage = &models.Message{From: &models.User{ID: 1, Username: "admin"}}
	user, _, ok := targetFromArgs(context.Background(), s, u.Message,
		strings.Fields(commandArg(u.Message.Text)), "no target")
	if !ok || user.ID != 9038393948 {
		t.Fatalf("target=%+v ok=%v; explicit argument must win over reply", user, ok)
	}
}

func TestTargetFromArgsIgnoresNumberInReason(t *testing.T) {
	s := &fakeSender{}
	u := textUpdate("/mute 1h реклама 123")
	_, _, ok := targetFromArgs(context.Background(), s, u.Message,
		strings.Fields(commandArg(u.Message.Text)), "no target")
	if ok {
		t.Fatal("a number after the reason must not be treated as a target")
	}
}

func TestTranslateHandler(t *testing.T) {
	s := &fakeSender{}
	u := textUpdate("/translate")
	u.Message.ReplyToMessage = &models.Message{
		ID: 5, Text: "Ghbdtn", From: &models.User{ID: 2, Username: "friend"},
	}
	Translate(s)(context.Background(), nil, u)
	if len(s.sent) != 1 || s.sent[0].Text != "привет" || s.sent[0].ReplyToMessageID != 5 {
		t.Fatalf("sent = %+v", s.sent)
	}
	if len(s.deleted) != 0 {
		t.Fatalf("command message must stay: %v", s.deleted)
	}
}

type recordingEvents struct{ events []domain.Event }

func (r *recordingEvents) Append(_ context.Context, e domain.Event) error {
	r.events = append(r.events, e)
	return nil
}

func TestTranslateRecordsEventForStats(t *testing.T) {
	s := &fakeSender{}
	events := &recordingEvents{}
	u := textUpdate("/translate")
	u.Message.ReplyToMessage = &models.Message{
		ID: 5, Text: "Ghbdtn", From: &models.User{ID: 2, Username: "friend"},
	}
	Translate(s, events)(context.Background(), nil, u)
	if len(events.events) != 1 || events.events[0].Kind != "translate" ||
		events.events[0].UserID != 1 {
		t.Fatalf("events = %+v", events.events)
	}
}

func TestTranslateWithoutReplyIsDeleted(t *testing.T) {
	s := &fakeSender{}
	Translate(s)(context.Background(), nil, textUpdate("/translate"))
	if len(s.sent) != 0 || len(s.deleted) != 1 || s.deleted[0] != 7 {
		t.Fatalf("sent=%+v deleted=%v", s.sent, s.deleted)
	}
}

func TestFramesHandlerWithReply(t *testing.T) {
	s := &fakeSender{}
	texts, _ := testDeps(t)
	u := textUpdate("/frames")
	u.Message.ReplyToMessage = &models.Message{Text: "1m 15s"}
	Frames(s, frames.NewAlbumBuffer(time.Hour, time.Hour, func(context.Context, []frames.Item) {}), texts)(context.Background(), nil, u)
	if len(s.sent) != 1 || s.sent[0].Text != "2250 кадров" {
		t.Fatalf("sent = %+v", s.sent)
	}
}

func TestCommandArg(t *testing.T) {
	for text, want := range map[string]string{
		"/start":                 "",
		"/start rule_1.1":        "rule_1.1",
		"/start@MyBot  rule_1.1": "rule_1.1",
		"":                       "",
	} {
		if got := commandArg(text); got != want {
			t.Errorf("commandArg(%q) = %q, want %q", text, got, want)
		}
	}
}
