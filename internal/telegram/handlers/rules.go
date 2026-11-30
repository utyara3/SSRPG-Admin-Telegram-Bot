package handlers

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/service"
)

// Rules answers /rules with the plain "Ссылка на правила" text. There is no
// inline pagination: the link itself is the only answer.
func Rules(sender service.Sender, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		reply(ctx, sender, messageOf(u), texts.RulesLink(), nil)
	}
}

// Start handles /start and the legacy deep link /start rule_<key>. It answers
// with plain text only — no inline keyboard.
func Start(sender service.Sender, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil {
			return
		}
		text, _ := texts.Start(commandArg(msg.Text))
		reply(ctx, sender, msg, text, nil)
	}
}
