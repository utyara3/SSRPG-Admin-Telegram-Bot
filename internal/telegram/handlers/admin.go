package handlers

import (
	"context"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/service"
)

// requireAdmin is the handler-level rights check. The use-case checks again.
func requireAdmin(ctx context.Context, sender service.Sender, msg *models.Message,
	cfg *config.Config, texts *service.Texts) bool {
	if msg == nil || msg.From == nil || cfg == nil || !cfg.IsAdmin(msg.From.ID) {
		if msg != nil && msg.From != nil {
			logctx.From(ctx).Warn("attempt to call hidden admin command without rights",
				"user_id", msg.From.ID, "chat_id", msg.Chat.ID)
		}
		if msg != nil {
			reply(ctx, sender, msg, texts.AdminNoRights(), nil)
		}
		return false
	}
	return true
}

func adminRequest(msg *models.Message) domain.AdminRequest {
	return domain.AdminRequest{
		ChatID: msg.Chat.ID, ThreadID: msg.MessageThreadID,
		MessageID: msg.ID, Actor: userFromTelegram(msg.From),
	}
}

// The four commands below are registered as handlers on purpose, but their
// names are absent from configs/content.yml `commands` and from /help: they
// stay invisible in Telegram's command menu and can only be typed by hand.

func Stats(admin *service.Admin, sender service.Sender, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if !requireAdmin(ctx, sender, msg, cfg, texts) {
			return
		}
		admin.Stats(ctx, adminRequest(msg))
	}
}

func RefStats(admin *service.Admin, sender service.Sender, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if !requireAdmin(ctx, sender, msg, cfg, texts) {
			return
		}
		admin.RefStats(ctx, adminRequest(msg))
	}
}

func Export(admin *service.Admin, sender service.Sender, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if !requireAdmin(ctx, sender, msg, cfg, texts) {
			return
		}
		admin.Export(ctx, adminRequest(msg))
	}
}

func Settings(admin *service.Admin, sender service.Sender, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if !requireAdmin(ctx, sender, msg, cfg, texts) {
			return
		}
		admin.SettingsCmd(ctx, adminRequest(msg), strings.Fields(commandArg(msg.Text)))
	}
}
