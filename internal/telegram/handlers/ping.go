// Package handlers contains thin adapters from Telegram updates to services.
package handlers

import (
	"context"
	"log/slog"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/service"
)

// Ping handles /ping: it checks the storage pool and replies "pong".
func Ping(sender service.Sender, health service.HealthChecker) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := u.Message
		if msg == nil {
			return
		}
		logger := logctx.From(ctx)

		text, err := service.PingText(ctx, health)
		if err != nil {
			logger.Warn("ping: storage unhealthy", slog.Any("err", err))
		}
		if _, err := sender.Send(ctx, domain.OutMessage{
			ChatID:           msg.Chat.ID,
			ThreadID:         msg.MessageThreadID,
			Text:             text,
			ReplyToMessageID: msg.ID,
		}); err != nil {
			logger.Error("ping: failed to send reply", slog.Any("err", err))
		}
	}
}
