// Package middleware contains cross-cutting update middleware: panic
// isolation, slog context enrichment and update-id idempotency.
package middleware

import (
	"context"
	"log/slog"
	"runtime/debug"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/logctx"
	storagesql "ssrpgtgbot/internal/storage/sql"
)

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
			attrs = append(attrs, slog.Int64("user_id", msg.From.ID))
		}
	}
	if u.CallbackQuery != nil {
		attrs = append(attrs,
			slog.String("callback_id", u.CallbackQuery.ID),
			slog.Int64("user_id", u.CallbackQuery.From.ID),
		)
	}
	return attrs
}
