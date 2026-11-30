package handlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/service"
)

type fakeSender struct {
	sent   []domain.OutMessage
	edited []string
}

func (f *fakeSender) Send(_ context.Context, m domain.OutMessage) (int, error) {
	f.sent = append(f.sent, m)
	return 1, nil
}
func (f *fakeSender) Edit(_ context.Context, _ int64, _ int, text string, _ *domain.InlineKeyboard) error {
	f.edited = append(f.edited, text)
	return nil
}
func (f *fakeSender) Delete(context.Context, int64, int) error                { return nil }
func (f *fakeSender) Restrict(context.Context, int64, int64, time.Time) error { return nil }
func (f *fakeSender) LiftRestrictions(context.Context, int64, int64) error    { return nil }
func (f *fakeSender) AnswerCallback(context.Context, string, string) error    { return nil }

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
	}}
}

func TestRulesHandler(t *testing.T) {
	s := &fakeSender{}
	texts, c := testDeps(t)
	Rules(s, texts, c)(context.Background(), nil, textUpdate("/rules"))
	if len(s.sent) != 1 || s.sent[0].Text != texts.RulesLink() {
		t.Fatalf("sent = %+v", s.sent)
	}
	if got := s.sent[0].Keyboard.Rows[0][0].URL; got == "" {
		t.Fatal("rules keyboard has no URL button")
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

func TestStartDeepLinkHandler(t *testing.T) {
	s := &fakeSender{}
	texts, c := testDeps(t)
	Start(s, texts, c)(context.Background(), nil, textUpdate("/start rule_2.1"))
	if len(s.sent) != 1 || !strings.Contains(s.sent[0].Text, "NSFW") {
		t.Fatalf("sent = %+v", s.sent)
	}
	if s.sent[0].Keyboard == nil {
		t.Fatal("rule deep link must include navigation keyboard")
	}
}

func TestRuleCallbackEditsMessage(t *testing.T) {
	s := &fakeSender{}
	texts, c := testDeps(t)
	u := &models.Update{CallbackQuery: &models.CallbackQuery{
		ID:   "cb",
		Data: "rule:1.2",
		Message: models.MaybeInaccessibleMessage{
			Message: &models.Message{ID: 9, Chat: models.Chat{ID: -100}},
		},
	}}
	RuleCallback(s, texts, c)(context.Background(), &bot.Bot{}, u)
	if len(s.edited) != 1 || s.edited[0] != "Без конфликтов!" {
		t.Fatalf("edited = %v", s.edited)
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
