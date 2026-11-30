package handlers

import (
	"context"
	"log/slog"
	"strings"

	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/service"
)

// commandArg strips the leading "/command[@bot]" and returns the rest.
func commandArg(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	if at := strings.IndexByte(fields[0], '@'); at > 0 {
		fields[0] = fields[0][:at]
	}
	if !strings.HasPrefix(fields[0], "/") {
		return ""
	}
	return strings.Join(fields[1:], " ")
}

// reply sends a plain reply with an optional keyboard.
func reply(ctx context.Context, sender service.Sender, msg *models.Message, text string, keyboard *domain.InlineKeyboard) {
	if msg == nil {
		return
	}
	if _, err := sender.Send(ctx, domain.OutMessage{
		ChatID:           msg.Chat.ID,
		ThreadID:         msg.MessageThreadID,
		Text:             text,
		ReplyToMessageID: msg.ID,
		Keyboard:         keyboard,
	}); err != nil {
		logctx.From(ctx).Error("failed to send reply", slog.Any("err", err))
	}
}

// messageOf extracts the message for command updates.
func messageOf(u *models.Update) *models.Message {
	if u == nil {
		return nil
	}
	return u.Message
}

// callbackMessage unwraps the (possibly inaccessible) message of a callback.
func callbackMessage(cq *models.CallbackQuery) *models.Message {
	if cq == nil {
		return nil
	}
	return cq.Message.Message
}
