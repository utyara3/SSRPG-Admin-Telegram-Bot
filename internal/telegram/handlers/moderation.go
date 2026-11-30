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

// Mute handles /mute [время] [причина]. Only the second word is the duration,
// everything after it is the reason. A reply to the offender is mandatory.
func Mute(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil {
			return
		}
		if !cfg.IsAdmin(msg.From.ID) {
			logctx.From(ctx).Warn("attempt to call /mute without rights",
				"user_id", msg.From.ID, "chat_id", msg.Chat.ID)
			reply(ctx, sender, msg, texts.NoRights(), nil)
			return
		}
		target := msg.ReplyToMessage
		if target == nil || target.From == nil || target.From.IsBot {
			logctx.From(ctx).Warn("mute: no target", "message_id", msg.ID)
			reply(ctx, sender, msg, texts.NoTarget(), nil)
			return
		}
		fields := strings.Fields(msg.Text)
		duration, reason := "", ""
		if len(fields) > 1 {
			duration = fields[1]
		}
		if len(fields) > 2 {
			reason = strings.Join(fields[2:], " ")
		}
		mod.Mute(ctx, modRequest(msg, target, duration, reason))
	}
}

// Unmute handles /unmute as a reply to the offender's message.
func Unmute(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil {
			return
		}
		if !cfg.IsAdmin(msg.From.ID) {
			logctx.From(ctx).Warn("attempt to call /unmute without rights",
				"user_id", msg.From.ID, "chat_id", msg.Chat.ID)
			reply(ctx, sender, msg, texts.NoRights(), nil)
			return
		}
		target := msg.ReplyToMessage
		if target == nil || target.From == nil || target.From.IsBot {
			logctx.From(ctx).Warn("unmute: no target", "message_id", msg.ID)
			reply(ctx, sender, msg, texts.UnmuteNoTarget(), nil)
			return
		}
		mod.Unmute(ctx, modRequest(msg, target, "", ""))
	}
}

// Mutes handles /mutes (admin only).
func Mutes(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil {
			return
		}
		if !cfg.IsAdmin(msg.From.ID) {
			logctx.From(ctx).Warn("attempt to call /mutes without rights",
				"user_id", msg.From.ID, "chat_id", msg.Chat.ID)
			reply(ctx, sender, msg, texts.NoRights(), nil)
			return
		}
		mod.Mutes(ctx, modRequest(msg, msg, "", ""))
	}
}

func modRequest(msg, target *models.Message, duration, reason string) domain.ModRequest {
	req := domain.ModRequest{
		ChatID: msg.Chat.ID, ThreadID: msg.MessageThreadID,
		Actor: userFromTelegram(msg.From), MessageID: msg.ID,
		DurationRaw: duration, Reason: reason,
	}
	if target != nil && target.From != nil {
		req.Target = userFromTelegram(target.From)
	}
	return req
}

func userFromTelegram(u *models.User) domain.User {
	if u == nil {
		return domain.User{}
	}
	return domain.User{
		ID: u.ID, Username: u.Username, FirstName: u.FirstName,
		LastName: u.LastName, LanguageCode: u.LanguageCode, IsBot: u.IsBot,
	}
}
