package handlers

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/config"
	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/layout"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/render"
	"ssrpgtgbot/internal/service"
)

// Translate converts the quoted or replied-to text between keyboard layouts.
// Without a usable source message the command itself is silently deleted.
// An optional event store records successful translations for /stats.
func Translate(sender service.Sender, events ...service.Events) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil {
			return
		}
		var source *models.Message
		text := ""
		if msg.Quote != nil && msg.Quote.Text != "" && msg.ReplyToMessage != nil {
			text, source = msg.Quote.Text, msg.ReplyToMessage
		} else if msg.ReplyToMessage != nil {
			text, source = msg.ReplyToMessage.Text, msg.ReplyToMessage
		}
		if source == nil || source.From == nil || source.From.IsBot || strings.TrimSpace(text) == "" {
			deleteQuietly(ctx, sender, msg)
			return
		}
		if _, err := sender.Send(ctx, domainOutMessage(msg, render.Escape(layout.Convert(text)), source.ID)); err != nil {
			logctx.From(ctx).Error("translate: send failed", slog.Any("err", err))
			return
		}
		var userID int64
		if msg.From != nil {
			userID = msg.From.ID
		}
		for _, store := range events {
			if store == nil {
				continue
			}
			if err := store.Append(ctx, domain.Event{
				ChatID: msg.Chat.ID, ThreadID: msg.MessageThreadID, UserID: userID,
				MessageID: msg.ID, Kind: "translate", CreatedAt: time.Now(),
			}); err != nil {
				logctx.From(ctx).Error("translate: event append failed", slog.Any("err", err))
			}
		}
		logctx.From(ctx).Info("layout translated", slog.Int("source_message_id", source.ID),
			slog.Int64("user_id", userID))
	}
}

func domainOutMessage(msg *models.Message, text string, replyTo int) domain.OutMessage {
	return domain.OutMessage{
		ChatID: msg.Chat.ID, ThreadID: msg.MessageThreadID,
		Text: text, ReplyToMessageID: replyTo,
	}
}

// featureEnabled reads the runtime toggle; the env value is only a fallback.
func featureEnabled(ctx context.Context, features *service.Features, cfg *config.Config,
	key string, fallback bool) bool {
	if features == nil {
		return fallback
	}
	enabled, err := features.Enabled(ctx, key)
	if err != nil {
		logctx.From(ctx).Warn("feature lookup failed, using config default",
			"key", key, slog.Any("err", err))
		return fallback
	}
	return enabled
}

// NewMembers deletes the service message and greets every new human member
// in the plateau topic. Only the configured main chat is handled.
func NewMembers(sender service.Sender, auto *service.Automoderation, cfg *config.Config,
	features *service.Features) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || len(msg.NewChatMembers) == 0 || cfg == nil || msg.Chat.ID != cfg.ChatID ||
			!featureEnabled(ctx, features, cfg, service.FeatureWelcome, cfg.FeatureWelcome) {
			return
		}
		if err := sender.Delete(ctx, msg.Chat.ID, msg.ID); err != nil {
			logctx.From(ctx).Warn("welcome: delete service message failed", slog.Any("err", err))
		}
		for _, member := range msg.NewChatMembers {
			if member.IsBot {
				continue
			}
			if err := auto.Welcome(ctx, msg.Chat.ID, cfg.PlateauThreadID, userFromTelegram(&member)); err != nil {
				logctx.From(ctx).Error("welcome: greet failed",
					slog.Int64("user_id", member.ID), slog.Any("err", err))
			}
		}
	}
}

// RefFilter runs the referral-topic filter. Commands, admins and bots are
// skipped; all decisions are delegated to the use-case.
func RefFilter(auto *service.Automoderation, cfg *config.Config, features *service.Features) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil || msg.From == nil || cfg == nil || msg.Chat.ID != cfg.ChatID ||
			msg.MessageThreadID != cfg.RefThreadID ||
			!featureEnabled(ctx, features, cfg, service.FeatureRefFilter, cfg.FeatureRefFilter) {
			return
		}
		if cfg.IsAdmin(msg.From.ID) || msg.From.IsBot {
			return
		}
		if strings.HasPrefix(strings.TrimSpace(msg.Text), "/") ||
			strings.HasPrefix(strings.TrimSpace(msg.Caption), "/") {
			return
		}
		if msg.Text == "" && len(msg.Photo) == 0 {
			return
		}
		photo := ""
		if len(msg.Photo) > 0 {
			photo = msg.Photo[len(msg.Photo)-1].FileUniqueID
		}
		auto.Ref(ctx, service.RefMessage{
			ChatID: msg.Chat.ID, ThreadID: msg.MessageThreadID,
			User: userFromTelegram(msg.From), MessageID: msg.ID,
			Text: msg.Text, Caption: msg.Caption,
			MediaGroupID: msg.MediaGroupID, PhotoFileID: photo,
		})
	}
}

func deleteQuietly(ctx context.Context, sender service.Sender, msg *models.Message) {
	if err := sender.Delete(ctx, msg.Chat.ID, msg.ID); err != nil {
		logctx.From(ctx).Warn("translate: delete failed", slog.Any("err", err))
	}
}
