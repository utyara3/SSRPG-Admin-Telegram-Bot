// Package middleware contains cross-cutting update middleware: panic
// isolation, slog context enrichment and update-id idempotency.
package middleware

import (
	"context"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/metrics"
	"ssrpgtgbot/internal/service"
	storagesql "ssrpgtgbot/internal/storage/sql"
)

// maxLoggedArgs bounds accidentally large command arguments in logs.
const maxLoggedArgs = 200

// Recover isolates a panicking handler so one bad update cannot kill a worker.
func Recover(logger *slog.Logger) bot.Middleware {
	return func(next bot.HandlerFunc) bot.HandlerFunc {
		return func(ctx context.Context, b *bot.Bot, u *models.Update) {
			defer func() {
				if r := recover(); r != nil {
					logger.Error("panic in update handler",
						slog.Any("panic", r),
						slog.String("stack", string(debug.Stack())),
						slog.Int64("update_id", u.ID))
				}
			}()
			next(ctx, b, u)
		}
	}
}

// Slog attaches update fields to the context logger and traces each update.
func Slog(base *slog.Logger) bot.Middleware {
	return func(next bot.HandlerFunc) bot.HandlerFunc {
		return func(ctx context.Context, b *bot.Bot, u *models.Update) {
			attrs := UpdateAttrs(u)
			logger := base.With(attrs...)
			ctx = logctx.With(ctx, logger)
			logger.Debug("update received")
			next(ctx, b, u)
		}
	}
}

// CommandLog records every command and callback with the actor, chat and
// arguments. It runs after idempotency so redelivered updates are not counted
// twice. These records are diagnostics only — they never reach the Telegram
// log topic (no admin_action flag).
func CommandLog(base *slog.Logger, isAdmin func(int64) bool, m ...*metrics.Metrics) bot.Middleware {
	return func(next bot.HandlerFunc) bot.HandlerFunc {
		return func(ctx context.Context, b *bot.Bot, u *models.Update) {
			logger := logctx.From(ctx)
			if logger == slog.Default() && base != nil {
				logger = base
			}
			for _, collector := range m {
				if collector != nil {
					collector.ObserveUpdate()
				}
			}
			switch {
			case u.Message != nil:
				if name, args, ok := commandOf(u.Message.Text, u.Message.Caption); ok {
					for _, collector := range m {
						if collector != nil {
							collector.ObserveCommand(name)
						}
					}
					attrs := []any{
						slog.String("command", name),
						slog.String("args", args),
						slog.Int64("chat_id", u.Message.Chat.ID),
						slog.Int("thread_id", u.Message.MessageThreadID),
						slog.Int("message_id", u.Message.ID),
					}
					if u.Message.From != nil {
						attrs = append(attrs,
							slog.Int64("user_id", u.Message.From.ID),
							slog.String("username", u.Message.From.Username),
							slog.String("name", strings.TrimSpace(u.Message.From.FirstName+" "+u.Message.From.LastName)),
							slog.Bool("is_admin", isAdmin != nil && isAdmin(u.Message.From.ID)),
						)
					}
					logger.Info("command received", attrs...)
				}
			case u.CallbackQuery != nil:
				cq := u.CallbackQuery
				attrs := []any{
					slog.String("callback_data", cq.Data),
					slog.Int64("user_id", cq.From.ID),
					slog.String("username", cq.From.Username),
					slog.Bool("is_admin", isAdmin != nil && isAdmin(cq.From.ID)),
				}
				if msg := callbackMessageOf(cq); msg != nil {
					attrs = append(attrs,
						slog.Int64("chat_id", msg.Chat.ID),
						slog.Int("message_id", msg.ID))
				}
				logger.Info("callback received", attrs...)
			}
			next(ctx, b, u)
		}
	}
}

// CommandEvents persists one event per command so /stats and /metrics have
// real command counters. It runs after idempotency: redelivered updates must
// not inflate the numbers. Storage failures are logged, never surfaced to the
// user and never sent to the Telegram log topic.
func CommandEvents(events service.Events, logger *slog.Logger) bot.Middleware {
	return func(next bot.HandlerFunc) bot.HandlerFunc {
		return func(ctx context.Context, b *bot.Bot, u *models.Update) {
			if events != nil && u.Message != nil {
				if name, _, ok := commandOf(u.Message.Text, u.Message.Caption); ok {
					e := domain.Event{
						ChatID: u.Message.Chat.ID, ThreadID: u.Message.MessageThreadID,
						MessageID: u.Message.ID, Kind: "command", Name: name,
						CreatedAt: time.Now(),
					}
					if u.Message.From != nil {
						e.UserID = u.Message.From.ID
					}
					if err := events.Append(ctx, e); err != nil && logger != nil {
						logger.Error("command event append failed", slog.Any("err", err))
					}
				}
			}
			next(ctx, b, u)
		}
	}
}

// UserDirectory remembers users seen in updates. Moderation by @username
// needs a numeric Telegram id (getChatMember accepts only numbers, while
// getChat("@name") only resolves chats/channels, not user accounts), so the
// username -> id mapping is persisted here and reused by the use-case.
func UserDirectory(users service.Users, logger *slog.Logger) bot.Middleware {
	return func(next bot.HandlerFunc) bot.HandlerFunc {
		return func(ctx context.Context, b *bot.Bot, u *models.Update) {
			seen := make(map[int64]struct{})
			for _, user := range usersOf(u) {
				if user == nil || user.ID == 0 || user.Username == "" {
					continue
				}
				if _, dup := seen[user.ID]; dup {
					continue
				}
				seen[user.ID] = struct{}{}
				if err := users.Upsert(ctx, userFromTelegram(user)); err != nil && logger != nil {
					logger.Error("user directory upsert failed",
						slog.Any("err", err), slog.Int64("user_id", user.ID))
				}
			}
			next(ctx, b, u)
		}
	}
}

// usersOf collects every user attached to an update, including the author of
// the replied-to message (admins often target that person) and new members.
func usersOf(u *models.Update) []*models.User {
	var out []*models.User
	messageUsers := func(m *models.Message) {
		if m == nil {
			return
		}
		if m.From != nil {
			out = append(out, m.From)
		}
		if m.ReplyToMessage != nil && m.ReplyToMessage.From != nil {
			out = append(out, m.ReplyToMessage.From)
		}
		for i := range m.NewChatMembers {
			out = append(out, &m.NewChatMembers[i])
		}
		if m.LeftChatMember != nil {
			out = append(out, m.LeftChatMember)
		}
	}
	messageUsers(u.Message)
	messageUsers(u.EditedMessage)
	messageUsers(u.ChannelPost)
	if u.CallbackQuery != nil {
		out = append(out, &u.CallbackQuery.From)
	}
	if u.InlineQuery != nil {
		out = append(out, u.InlineQuery.From)
	}
	if u.MyChatMember != nil {
		out = append(out, &u.MyChatMember.From)
	}
	if u.ChatMember != nil {
		out = append(out, &u.ChatMember.From)
	}
	if u.ChatJoinRequest != nil {
		out = append(out, &u.ChatJoinRequest.From)
	}
	if u.PollAnswer != nil {
		out = append(out, u.PollAnswer.User)
	}
	return out
}

func userFromTelegram(u *models.User) domain.User {
	return domain.User{
		ID: u.ID, Username: u.Username, FirstName: u.FirstName,
		LastName: u.LastName, LanguageCode: u.LanguageCode, IsBot: u.IsBot,
	}
}

// commandOf extracts the bare command name (without the optional @bot suffix)
// and its arguments. Cyrillic aliases have no bot_command entity, so parsing
// the raw text covers both ASCII and RU commands.
func commandOf(text, caption string) (name, args string, ok bool) {
	line := strings.TrimSpace(text)
	if line == "" {
		line = strings.TrimSpace(caption)
	}
	if !strings.HasPrefix(line, "/") {
		return "", "", false
	}
	fields := strings.Fields(line)
	name = strings.TrimPrefix(fields[0], "/")
	if i := strings.IndexByte(name, '@'); i >= 0 {
		name = name[:i] // Telegram clients may append @botusername; log the bare name.
	}
	if name == "" {
		return "", "", false
	}
	if len(fields) > 1 {
		args = strings.Join(fields[1:], " ")
		if runes := []rune(args); len(runes) > maxLoggedArgs {
			args = string(runes[:maxLoggedArgs]) + "…"
		}
	}
	return name, args, true
}

func callbackMessageOf(cq *models.CallbackQuery) *models.Message {
	if cq == nil || cq.Message.Message == nil {
		return nil
	}
	return cq.Message.Message
}

// Idempotency skips updates that were already processed (e.g. redelivered
// after a restart). On storage errors it lets the update through: losing an
// update is worse than processing it twice.
func Idempotency(repo *storagesql.UpdatesRepo, logger *slog.Logger) bot.Middleware {
	return func(next bot.HandlerFunc) bot.HandlerFunc {
		return func(ctx context.Context, b *bot.Bot, u *models.Update) {
			ok, err := repo.Claim(ctx, u.ID)
			if err != nil {
				logger.Error("idempotency claim failed", slog.Any("err", err))
				next(ctx, b, u)
				return
			}
			if !ok {
				logger.Debug("duplicate update skipped")
				return
			}
			next(ctx, b, u)
		}
	}
}

// UpdateAttrs extracts the common log fields from any update kind.
func UpdateAttrs(u *models.Update) []any {
	attrs := []any{slog.Int64("update_id", u.ID)}
	var msg *models.Message
	switch {
	case u.Message != nil:
		msg = u.Message
	case u.EditedMessage != nil:
		msg = u.EditedMessage
	case u.ChannelPost != nil:
		msg = u.ChannelPost
	}
	if msg != nil {
		attrs = append(attrs,
			slog.Int64("chat_id", msg.Chat.ID),
			slog.Int("message_id", msg.ID),
			slog.Int("thread_id", msg.MessageThreadID),
		)
		if msg.From != nil {
			attrs = append(attrs,
				slog.Int64("user_id", msg.From.ID),
				slog.String("username", msg.From.Username),
				slog.String("name", strings.TrimSpace(msg.From.FirstName+" "+msg.From.LastName)),
			)
		}
	}
	if u.CallbackQuery != nil {
		attrs = append(attrs,
			slog.String("callback_id", u.CallbackQuery.ID),
			slog.Int64("user_id", u.CallbackQuery.From.ID),
			slog.String("username", u.CallbackQuery.From.Username),
		)
	}
	return attrs
}
