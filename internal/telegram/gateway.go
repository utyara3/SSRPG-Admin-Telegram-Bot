// Package telegram adapts go-telegram/bot to the transport-agnostic contracts
// declared in internal/service.
package telegram

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/domain"
)

// Gateway implements service.Sender on top of go-telegram/bot.
type Gateway struct {
	bot    *bot.Bot
	logger *slog.Logger
}

func NewGateway(b *bot.Bot, logger *slog.Logger) *Gateway {
	return &Gateway{bot: b, logger: logger}
}

// Send delivers a domain.OutMessage and returns the created message id.
func (g *Gateway) Send(ctx context.Context, m domain.OutMessage) (int, error) {
	params := &bot.SendMessageParams{
		ChatID:              m.ChatID,
		MessageThreadID:     m.ThreadID,
		Text:                m.Text,
		ParseMode:           models.ParseModeHTML,
		DisableNotification: m.DisableNotification,
	}
	if m.ParseMode != "" {
		params.ParseMode = models.ParseMode(m.ParseMode)
	}
	if m.ReplyToMessageID != 0 {
		params.ReplyParameters = &models.ReplyParameters{
			MessageID:                m.ReplyToMessageID,
			AllowSendingWithoutReply: m.AllowSendingWithoutReply,
		}
	}
	if m.Keyboard != nil {
		params.ReplyMarkup = toKeyboardMarkup(m.Keyboard)
	}

	msg, err := g.bot.SendMessage(ctx, params)
	if err != nil {
		return 0, err
	}
	return msg.ID, nil
}

// Edit replaces the text and inline keyboard of a bot message (rule navigation).
func (g *Gateway) Edit(ctx context.Context, chatID int64, messageID int, text string, keyboard *domain.InlineKeyboard) error {
	params := &bot.EditMessageTextParams{
		ChatID:    chatID,
		MessageID: messageID,
		Text:      text,
		ParseMode: models.ParseModeHTML,
	}
	if keyboard != nil {
		params.ReplyMarkup = toKeyboardMarkup(keyboard)
	}
	_, err := g.bot.EditMessageText(ctx, params)
	return err
}

// Delete removes a message. "Message not found" is treated as success.
func (g *Gateway) Delete(ctx context.Context, chatID int64, messageID int) error {
	_, err := g.bot.DeleteMessage(ctx, &bot.DeleteMessageParams{
		ChatID:    chatID,
		MessageID: messageID,
	})
	// Already-deleted messages are not an error for our purposes.
	if errors.Is(err, bot.ErrorForbidden) || errors.Is(err, bot.ErrorBadRequest) {
		return nil
	}
	return err
}

// Restrict mutes a user. All can_* permissions are false. A zero until means
// "forever"; Telegram expects now+366d (or more) for that case.
func (g *Gateway) Restrict(ctx context.Context, chatID, userID int64, until time.Time) error {
	now := time.Now()
	if until.IsZero() || until.Before(now.Add(30*time.Second)) || until.After(now.Add(366*24*time.Hour)) {
		until = now.Add(366 * 24 * time.Hour)
	}
	_, err := g.bot.RestrictChatMember(ctx, &bot.RestrictChatMemberParams{
		ChatID:    chatID,
		UserID:    userID,
		UntilDate: int(until.Unix()),
		Permissions: &models.ChatPermissions{
			CanSendMessages: false,
			// Every other can_* field stays false as well.
		},
	})
	return err
}

// LiftRestrictions restores all permissions (used by /unmute). Telegram
// requires an explicit restrictChatMember call with every can_* = true.
func (g *Gateway) LiftRestrictions(ctx context.Context, chatID, userID int64) error {
	_, err := g.bot.RestrictChatMember(ctx, &bot.RestrictChatMemberParams{
		ChatID: chatID,
		UserID: userID,
		Permissions: &models.ChatPermissions{
			CanSendMessages:       true,
			CanSendAudios:         true,
			CanSendDocuments:      true,
			CanSendPhotos:         true,
			CanSendVideos:         true,
			CanSendVideoNotes:     true,
			CanSendVoiceNotes:     true,
			CanSendPolls:          true,
			CanSendOtherMessages:  true,
			CanAddWebPagePreviews: true,
			CanChangeInfo:         true,
			CanInviteUsers:        true,
			CanPinMessages:        true,
			CanManageTopics:       true,
			CanEditTag:            true,
			CanReactToMessages:    true,
		},
	})
	return err
}

// AnswerCallback acknowledges an inline keyboard press.
func (g *Gateway) AnswerCallback(ctx context.Context, callbackID, text string) error {
	_, err := g.bot.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{
		CallbackQueryID: callbackID,
		Text:            text,
	})
	return err
}

// SendLog is the log.LogSender implementation. Admin-action records contain
// HTML user mentions, so HTML is tried first; a parse error falls back to
// plain text so the audit line is never lost.
func (g *Gateway) SendLog(ctx context.Context, chatID int64, threadID int, text string) error {
	params := &bot.SendMessageParams{
		ChatID:          chatID,
		MessageThreadID: threadID,
		Text:            text,
		ParseMode:       models.ParseModeHTML,
	}
	_, err := g.bot.SendMessage(ctx, params)
	if errors.Is(err, bot.ErrorBadRequest) {
		params.ParseMode = ""
		_, err = g.bot.SendMessage(ctx, params)
	}
	return err
}

func toKeyboardMarkup(k *domain.InlineKeyboard) *models.InlineKeyboardMarkup {
	rows := make([][]models.InlineKeyboardButton, 0, len(k.Rows))
	for _, row := range k.Rows {
		buttons := make([]models.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			buttons = append(buttons, models.InlineKeyboardButton{
				Text:         b.Text,
				URL:          b.URL,
				CallbackData: b.CallbackData,
			})
		}
		rows = append(rows, buttons)
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}
