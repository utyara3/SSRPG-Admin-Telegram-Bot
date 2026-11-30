package telegram

import (
	"context"
	"log/slog"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/service"
	"ssrpgtgbot/internal/telegram/handlers"
)

// Deps is everything the router needs to wire handlers.
type Deps struct {
	Config *config.Config
	Logger *slog.Logger
	Sender service.Sender
	Health service.HealthChecker
}

// Register wires handlers and publishes the command list to Telegram.
func Register(ctx context.Context, b *bot.Bot, d Deps) error {
	b.RegisterHandler(bot.HandlerTypeMessageText, "ping", bot.MatchTypeCommand,
		handlers.Ping(d.Sender, d.Health))

	_, err := b.SetMyCommands(ctx, &bot.SetMyCommandsParams{
		Commands: []models.BotCommand{
			{Command: "ping", Description: "Проверка работоспособности бота"},
		},
	})
	return err
}

// DefaultHandler replaces the library's noisy default (which logs whole
// updates) with a debug-level trace. Automoderation handlers land here in
// later stages.
func DefaultHandler(logger *slog.Logger) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		logger.Debug("unhandled update", slog.Int64("update_id", u.ID))
	}
}

// ErrorsHandler routes library-internal errors (polling, decoding) to slog.
func ErrorsHandler(logger *slog.Logger) bot.ErrorsHandler {
	return func(err error) {
		logger.Error("telegram runtime error", slog.Any("err", err))
	}
}
