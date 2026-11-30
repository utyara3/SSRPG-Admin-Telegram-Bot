package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/go-telegram/bot"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/service"
)

func TestHiddenAdminCommandsDenyNonAdmins(t *testing.T) {
	s := &fakeSender{}
	texts, _ := testDeps(t)
	cfg := &config.Config{AdminIDs: []int64{1}}
	admin := service.NewAdmin(nil, nil, s, nil, texts, service.NewRealClock(), time.UTC, cfg.IsAdmin)

	handlers := map[string]bot.HandlerFunc{
		"stats":    Stats(admin, s, cfg, texts),
		"refstats": RefStats(admin, s, cfg, texts),
		"export":   Export(admin, s, cfg, texts),
		"settings": Settings(admin, s, cfg, texts),
	}
	for name, handler := range handlers {
		s.sent = nil
		u := textUpdate("/" + name)
		u.Message.From.ID = 999
		handler(context.Background(), nil, u)
		if len(s.sent) != 1 || s.sent[0].Text != texts.AdminNoRights() {
			t.Errorf("/%s reply = %+v", name, s.sent)
		}
		if s.sent[0].ReplyToMessageID != 7 {
			t.Errorf("/%s must reply to the command message", name)
		}
	}
}
