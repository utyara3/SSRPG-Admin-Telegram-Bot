package handlers

import (
	"context"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/frames"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/service"
)

// Frames answers /frames. Album captions are buffered: all photos of a media
// group are joined and answered once, after the group goes quiet.
func Frames(sender service.Sender, buffer *frames.AlbumBuffer, texts *service.Texts) bot.HandlerFunc {
	return func(ctx context.Context, _ *bot.Bot, u *models.Update) {
		msg := messageOf(u)
		if msg == nil {
			return
		}
		if msg.MediaGroupID != "" {
			buffer.Add(ctx, msg.MediaGroupID, frames.Item{
				ChatID:    msg.Chat.ID,
				ThreadID:  msg.MessageThreadID,
				MessageID: msg.ID,
				Text:      framesInput(msg),
			})
			return
		}
		reply(ctx, sender, msg, texts.Frames(framesInput(msg)), nil)
	}
}

// FramesAlbumReady is the callback given to AlbumBuffer at wiring time.
func FramesAlbumReady(sender service.Sender, texts *service.Texts) frames.ReadyFunc {
	return func(ctx context.Context, items []frames.Item) {
		if len(items) == 0 {
			return
		}
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if text := strings.TrimSpace(item.Text); text != "" {
				parts = append(parts, text)
			}
		}
		first := items[0]
		if _, err := sender.Send(ctx, domain.OutMessage{
			ChatID:           first.ChatID,
			ThreadID:         first.ThreadID,
			Text:             texts.Frames(strings.Join(parts, " ")),
			ReplyToMessageID: first.MessageID,
		}); err != nil {
			logctx.From(ctx).Error("frames album: failed to send reply", "err", err)
		}
	}
}

// framesInput prefers the command text/caption with arguments; a bare
// "/frames" falls back to the replied message's text or caption.
func framesInput(msg *models.Message) string {
	own := strings.TrimSpace(msg.Text)
	if own == "" {
		own = strings.TrimSpace(msg.Caption)
	}
	if msg.ReplyToMessage != nil {
		replied := strings.TrimSpace(msg.ReplyToMessage.Text)
		if replied == "" {
			replied = strings.TrimSpace(msg.ReplyToMessage.Caption)
		}
		if replied != "" && !hasDigit(own) {
			return replied
		}
	}
	return own
}

func hasDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}
