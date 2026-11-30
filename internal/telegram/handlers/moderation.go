package handlers

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/mute"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/service"
)

// targetFromArgs returns the moderation target and the words left after it.
// A reply to the offender takes precedence; otherwise the first argument must
// be an @username or a numeric Telegram id.
func targetFromArgs(ctx context.Context, sender service.Sender, msg *models.Message,
	args []string, noTarget string, texts *service.Texts) (domain.User, []string, bool) {
	if reply := msg.ReplyToMessage; reply != nil && reply.From != nil && !reply.From.IsBot {
		return userFromTelegram(reply.From), args, true
	}
	if len(args) == 0 {
		logctx.From(ctx).Warn("moderation: no target", "message_id", msg.ID)
		reply(ctx, sender, msg, noTarget, nil)
		return domain.User{}, nil, false
	}
	identity := args[0]
	isID := false
	if n, err := strconv.ParseInt(identity, 10, 64); err == nil && n > 0 {
		isID = true
	}
	if !strings.HasPrefix(identity, "@") && !isID {
		logctx.From(ctx).Warn("moderation: invalid target argument", "arg", identity)
		reply(ctx, sender, msg, noTarget, nil)
		return domain.User{}, nil, false
	}
	member, err := sender.Member(ctx, msg.Chat.ID, identity)
	if err != nil || member.User.ID == 0 {
		logctx.From(ctx).Warn("moderation: target lookup failed", "arg", identity, slog.Any("err", err))
		reply(ctx, sender, msg, texts.TargetNotFound(), nil)
		return domain.User{}, nil, false
	}
	return member.User, args[1:], true
}

// Mute handles /mute [время] [причина]. Time is made of leading duration
// words ("4h 40m", "2д 3h 47м"); everything after them is the reason.
func Mute(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil || !cfg.IsAdmin(msg.From.ID) {
			deny(ctx, sender, msg, texts)
			return
		}
		target, rest, ok := targetFromArgs(ctx, sender, msg, strings.Fields(commandArg(msg.Text)),
			texts.NoTarget(), texts)
		if !ok {
			return
		}
		duration, reason := mute.TakeLeft(rest)
		mod.Mute(ctx, modRequest(msg, target, duration, reason))
	}
}

// Unmute handles /unmute by reply, @username or numeric id.
func Unmute(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil || !cfg.IsAdmin(msg.From.ID) {
			deny(ctx, sender, msg, texts)
			return
		}
		target, rest, ok := targetFromArgs(ctx, sender, msg, strings.Fields(commandArg(msg.Text)),
			texts.UnmuteNoTarget(), texts)
		if !ok {
			return
		}
		mod.Unmute(ctx, modRequest(msg, target, "", strings.Join(rest, " ")))
	}
}

// Ban handles /ban [причина] by reply, @username or numeric id.
func Ban(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil || !cfg.IsAdmin(msg.From.ID) {
			deny(ctx, sender, msg, texts)
			return
		}
		target, rest, ok := targetFromArgs(ctx, sender, msg, strings.Fields(commandArg(msg.Text)),
			texts.BanNoTarget(), texts)
		if !ok {
			return
		}
		mod.Ban(ctx, modRequest(msg, target, "", strings.Join(rest, " ")))
	}
}

// Unban handles /unban by reply, @username or numeric id.
func Unban(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil || !cfg.IsAdmin(msg.From.ID) {
			deny(ctx, sender, msg, texts)
			return
		}
		target, rest, ok := targetFromArgs(ctx, sender, msg, strings.Fields(commandArg(msg.Text)),
			texts.UnbanNoTarget(), texts)
		if !ok {
			return
		}
		mod.Unban(ctx, modRequest(msg, target, "", strings.Join(rest, " ")))
	}
}

// Mutes handles /mutes (admin only).
func Mutes(sender service.Sender, mod *service.Moderation, cfg *config.Config, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil || !cfg.IsAdmin(msg.From.ID) {
			deny(ctx, sender, msg, texts)
			return
		}
		mod.Mutes(ctx, modRequest(msg, domain.User{}, "", ""))
	}
}

// deny is the first (handler-level) rights check; the use-case checks again.
func deny(ctx context.Context, sender service.Sender, msg *models.Message, texts *service.Texts) {
	if msg == nil {
		return
	}
	if msg.From != nil {
		logctx.From(ctx).Warn("attempt to call admin command without rights",
			"user_id", msg.From.ID, "chat_id", msg.Chat.ID)
	}
	reply(ctx, sender, msg, texts.NoRights(), nil)
}

func modRequest(msg *models.Message, target domain.User, duration, reason string) domain.ModRequest {
	return domain.ModRequest{
		ChatID: msg.Chat.ID, ThreadID: msg.MessageThreadID,
		Actor: userFromTelegram(msg.From), Target: target, MessageID: msg.ID,
		DurationRaw: duration, Reason: reason,
	}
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
