package telegram

import (
	"context"
	"log/slog"
	"regexp"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/service"
	"ssrpgtgbot/internal/telegram/handlers"
)

// Deps is everything the router needs to wire handlers.
type Deps struct {
	Config       *config.Config
	Logger       *slog.Logger
	Sender       service.Sender
	Health       service.HealthChecker
	FramesBuffer *frames.AlbumBuffer
}

// Register wires handlers and publishes the ASCII command list to Telegram.
func Register(ctx context.Context, b *bot.Bot, d Deps) error {
	h := func(pattern string, typ bot.HandlerType, handler bot.HandlerFunc) {
		b.RegisterHandler(typ, pattern, bot.MatchTypeCommand, handler)
	}
	// Commands with Cyrillic names are not reported as bot_command entities by
	// Telegram, so they are matched by a regexp on the message text/caption.
	alias := func(command string, typ bot.HandlerType, handler bot.HandlerFunc) {
		re := regexp.MustCompile(`^/` + regexp.QuoteMeta(command) + `(?:@[^\s]+)?(?:\s|$)`)
		b.RegisterHandlerRegexp(typ, re, handler)
	}

	h("start", bot.HandlerTypeMessageText, handlers.Start(d.Sender))
	h("help", bot.HandlerTypeMessageText, handlers.TextReply(d.Sender, service.HelpText()))
	h("ping", bot.HandlerTypeMessageText, handlers.Ping(d.Sender, d.Health))

	rules := handlers.Rules(d.Sender)
	h("rules", bot.HandlerTypeMessageText, rules)
	alias("правила", bot.HandlerTypeMessageText, rules)

	aac := handlers.TextReply(d.Sender, service.AACText())
	h("aac", bot.HandlerTypeMessageText, aac)
	alias("паа", bot.HandlerTypeMessageText, aac)

	manual := handlers.TextReply(d.Sender, service.ManualText())
	h("manual", bot.HandlerTypeMessageText, manual)
	alias("мануал", bot.HandlerTypeMessageText, manual)

	dysan := handlers.TextReply(d.Sender, service.DysanText())
	h("dysan", bot.HandlerTypeMessageText, dysan)
	alias("дися", bot.HandlerTypeMessageText, dysan)

	lb := handlers.TextReply(d.Sender, service.LBText())
	h("lb", bot.HandlerTypeMessageText, lb)
	alias("лб", bot.HandlerTypeMessageText, lb)

	framesHandler := handlers.Frames(d.Sender, d.FramesBuffer)
	h("frames", bot.HandlerTypeMessageText, framesHandler)
	h("frames", bot.HandlerTypePhotoCaption, framesHandler)
	alias("кадры", bot.HandlerTypeMessageText, framesHandler)
	alias("кадры", bot.HandlerTypePhotoCaption, framesHandler)

	b.RegisterHandler(bot.HandlerTypeCallbackQueryData, "rule:", bot.MatchTypePrefix,
		handlers.RuleCallback(d.Sender))
	b.RegisterHandler(bot.HandlerTypeCallbackQueryData, "rules:list", bot.MatchTypeExact,
		handlers.RulesListCallback(d.Sender))

	_, err := b.SetMyCommands(ctx, &bot.SetMyCommandsParams{
		Commands: []models.BotCommand{
			{Command: "start", Description: "Начать работу / открыть правило по ссылке"},
			{Command: "help", Description: "Список команд"},
			{Command: "rules", Description: "Ссылка на правила и навигация"},
			{Command: "frames", Description: "Перевести время в кадры"},
			{Command: "aac", Description: "Скрипт AAC"},
			{Command: "manual", Description: "Мануал по Stonescript"},
			{Command: "dysan", Description: "Гайд и видео Дисангелоса"},
			{Command: "lb", Description: "Лидерборд"},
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
