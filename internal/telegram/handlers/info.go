package handlers

import (
	"context"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/service"
)

// TextReply reuses a single adapter for the read-only reply commands.
func TextReply(sender service.Sender, text string) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		reply(ctx, sender, messageOf(u), text, nil)
	}
}
