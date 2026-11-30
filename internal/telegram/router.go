package telegram

import (
	"context"
	"log/slog"
	"regexp"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/content"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/service"
	"ssrpgtgbot/internal/telegram/handlers"
)

// Deps is everything the router needs to wire handlers.
type Deps struct {
	Config       *config.Config
	Content      *content.Content
	Logger       *slog.Logger
	Sender       service.Sender
	Health       service.HealthChecker
	FramesBuffer *frames.AlbumBuffer
	Moderation   *service.Moderation
	Admin        *service.Admin
	Features     *service.Features
	Events       service.Events
}

// Register wires handlers and publishes the ASCII command list to Telegram.
// Command names are always bare (no "@botusername"): Telegram itself adds the
// username to autocomplete in groups, and BotCommand.command does not allow
// '@' (see Bot API). Handlers still accept both /cmd and /cmd@bot.
func Register(ctx context.Context, b *bot.Bot, d Deps) error {
	texts := service.NewTexts(d.Content)
	h := func(pattern string, typ bot.HandlerType, handler bot.HandlerFunc) {
		b.RegisterHandler(typ, pattern, bot.MatchTypeCommand, handler)
	}
	// Commands with Cyrillic names are not reported as bot_command entities by
	// Telegram, so they are matched by a regexp on the message text/caption.
	alias := func(command string, typ bot.HandlerType, handler bot.HandlerFunc) {
		re := regexp.MustCompile(`^/` + regexp.QuoteMeta(command) + `(?:@[^\s]+)?(?:\s|$)`)
		b.RegisterHandlerRegexp(typ, re, handler)
	}

	h("start", bot.HandlerTypeMessageText, handlers.Start(d.Sender, texts))
	h("help", bot.HandlerTypeMessageText, handlers.TextReply(d.Sender, texts.Help()))
	h("ping", bot.HandlerTypeMessageText, handlers.Ping(d.Sender, d.Health))

	rules := handlers.Rules(d.Sender, texts)
	h("rules", bot.HandlerTypeMessageText, rules)
	alias("правила", bot.HandlerTypeMessageText, rules)

	aac := handlers.TextReply(d.Sender, texts.AAC())
	h("aac", bot.HandlerTypeMessageText, aac)
	alias("паа", bot.HandlerTypeMessageText, aac)

	manual := handlers.TextReply(d.Sender, texts.Manual())
	h("manual", bot.HandlerTypeMessageText, manual)
	alias("мануал", bot.HandlerTypeMessageText, manual)

	dysan := handlers.TextReply(d.Sender, texts.Dysan())
	h("dysan", bot.HandlerTypeMessageText, dysan)
	alias("дися", bot.HandlerTypeMessageText, dysan)

	lb := handlers.TextReply(d.Sender, texts.LB())
	h("lb", bot.HandlerTypeMessageText, lb)
	alias("лб", bot.HandlerTypeMessageText, lb)

	framesHandler := handlers.Frames(d.Sender, d.FramesBuffer, texts)
	h("frames", bot.HandlerTypeMessageText, framesHandler)
	h("frames", bot.HandlerTypePhotoCaption, framesHandler)
	alias("кадры", bot.HandlerTypeMessageText, framesHandler)
	alias("кадры", bot.HandlerTypePhotoCaption, framesHandler)

	translate := handlers.Translate(d.Sender, d.Events)
	h("translate", bot.HandlerTypeMessageText, translate)
	alias("перевод", bot.HandlerTypeMessageText, translate)

	mute := handlers.Mute(d.Sender, d.Moderation, d.Config, texts)
	h("mute", bot.HandlerTypeMessageText, mute)
	alias("мут", bot.HandlerTypeMessageText, mute)

	unmute := handlers.Unmute(d.Sender, d.Moderation, d.Config, texts)
	h("unmute", bot.HandlerTypeMessageText, unmute)
	alias("размут", bot.HandlerTypeMessageText, unmute)

	mutes := handlers.Mutes(d.Sender, d.Moderation, d.Config, texts)
	h("mutes", bot.HandlerTypeMessageText, mutes)
	alias("муты", bot.HandlerTypeMessageText, mutes)

	ban := handlers.Ban(d.Sender, d.Moderation, d.Config, texts)
	h("ban", bot.HandlerTypeMessageText, ban)
	alias("бан", bot.HandlerTypeMessageText, ban)

	unban := handlers.Unban(d.Sender, d.Moderation, d.Config, texts)
	h("unban", bot.HandlerTypeMessageText, unban)
	alias("разбан", bot.HandlerTypeMessageText, unban)

	// Hidden admin commands: handlers exist, but the names are deliberately
	// absent from content.yml `commands` and from /help. Only admins can use
	// them; non-admins get a denial and no statistics are leaked.
	if d.Admin != nil {
		h("stats", bot.HandlerTypeMessageText, handlers.Stats(d.Admin, d.Sender, d.Config, texts))
		h("refstats", bot.HandlerTypeMessageText, handlers.RefStats(d.Admin, d.Sender, d.Config, texts))
		h("export", bot.HandlerTypeMessageText, handlers.Export(d.Admin, d.Sender, d.Config, texts))
		h("settings", bot.HandlerTypeMessageText, handlers.Settings(d.Admin, d.Sender, d.Config, texts))
	}

	commands := make([]models.BotCommand, 0, len(d.Content.Commands))
	for _, cmd := range d.Content.Commands {
		commands = append(commands, models.BotCommand{Command: cmd.Name, Description: cmd.Description})
	}
	_, err := b.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: commands})
	return err
}

// DefaultHandler runs the automoderation filters (welcome, ref topic) and
// replaces the library's noisy default with a debug-level trace.
func DefaultHandler(logger *slog.Logger, extra ...bot.HandlerFunc) bot.HandlerFunc {
	return func(ctx context.Context, b *bot.Bot, u *models.Update) {
		for _, h := range extra {
			if h != nil {
				h(ctx, b, u)
			}
		}
		logger.Debug("unhandled update", slog.Int64("update_id", u.ID))
	}
}

// ErrorsHandler routes library-internal errors (polling, decoding) to slog.
func ErrorsHandler(logger *slog.Logger) bot.ErrorsHandler {
	return func(err error) {
		logger.Error("telegram runtime error", slog.Any("err", err))
	}
}
