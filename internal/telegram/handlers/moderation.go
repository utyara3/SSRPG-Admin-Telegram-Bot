package handlers

import (
	"context"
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

// targetFromArgs finds the moderation target among the command arguments and
// returns it together with the words left for duration/reason parsing. The
// target may stand before or after the duration: both "/mute @bad 1h spam" and
// "/mute 1d 123456789 spam" are accepted. An explicit @username or numeric id
// wins over a reply: admins often reply to their own message while typing a
// target, and replying must not silently replace that target with the author
// of the replied-to message. Only leading duration words are scanned, so a
// number in the reason text is not mistaken for a user id.
//
// Resolution of the identity itself happens in the use-case: @usernames need a
// directory lookup (getChatMember only accepts numeric ids), so no Telegram
// call is made here.
func targetFromArgs(ctx context.Context, sender service.Sender, msg *models.Message,
	args []string, noTarget string) (domain.User, []string, bool) {
	targetIdx := -1
	for i, arg := range args {
		if isTargetIdentity(arg) {
			targetIdx = i
			break
		}
		if !mute.IsToken(arg) {
			break // reason text started; no target after it
		}
	}
	if targetIdx >= 0 {
		identity := args[targetIdx]
		rest := make([]string, 0, len(args)-1)
		rest = append(rest, args[:targetIdx]...)
		rest = append(rest, args[targetIdx+1:]...)
		if id, ok := numericID(identity); ok {
			return domain.User{ID: id}, rest, true
		}
		return domain.User{Username: strings.TrimPrefix(identity, "@")}, rest, true
	}
	if reply := msg.ReplyToMessage; reply != nil && reply.From != nil && !reply.From.IsBot {
		return userFromTelegram(reply.From), args, true
	}
	logctx.From(ctx).Warn("moderation: no target", "message_id", msg.ID)
	reply(ctx, sender, msg, noTarget, nil)
	return domain.User{}, nil, false
}

// numericID parses a positive Telegram id. A plain number cannot be a
// duration token (those always carry a d/h/m suffix), so it is unambiguous.
func numericID(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

func isTargetIdentity(s string) bool {
	if strings.HasPrefix(s, "@") && len(s) > 1 {
		return true
	}
	_, ok := numericID(s)
	return ok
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
			texts.NoTarget())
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
			texts.UnmuteNoTarget())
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
			texts.BanNoTarget())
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
			texts.UnbanNoTarget())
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
