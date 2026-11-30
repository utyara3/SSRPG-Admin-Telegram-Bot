// Package telegram adapts go-telegram/bot to the transport-agnostic contracts
// declared in internal/service.
package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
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

// SendDocument uploads a generated file as a Telegram document. It backs the
// admin-only /export command; the bytes are built in memory by the service.
func (g *Gateway) SendDocument(ctx context.Context, chatID int64, threadID int,
	filename, caption string, data []byte) (int, error) {
	msg, err := g.bot.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:          chatID,
		MessageThreadID: threadID,
		Document: &models.InputFileUpload{
			Filename: filename,
			Data:     bytes.NewReader(data),
		},
		Caption:   caption,
		ParseMode: models.ParseModeHTML,
	})
	if err != nil {
		return 0, err
	}
	return msg.ID, nil
}

// Edit replaces the text and inline keyboard of a bot message.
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

// Member resolves a user by numeric id or @username and reads their chat
// membership. Username resolution goes through getChat("@name") because
// getChatMember accepts only numeric user ids in this Bot API version.
func (g *Gateway) Member(ctx context.Context, chatID int64, identity string) (domain.ChatMember, error) {
	identity = strings.TrimSpace(identity)
	var userID int64
	if strings.HasPrefix(identity, "@") {
		if len(identity) < 2 {
			return domain.ChatMember{}, fmt.Errorf("gateway: empty username")
		}
		chat, err := g.bot.GetChat(ctx, &bot.GetChatParams{ChatID: identity})
		if err != nil {
			return domain.ChatMember{}, err
		}
		userID = chat.ID
	} else {
		var err error
		userID, err = strconv.ParseInt(identity, 10, 64)
		if err != nil || userID == 0 {
			return domain.ChatMember{}, fmt.Errorf("gateway: invalid user id %q", identity)
		}
	}

	member, err := g.bot.GetChatMember(ctx, &bot.GetChatMemberParams{
		ChatID: chatID, UserID: userID,
	})
	if err != nil {
		return domain.ChatMember{}, err
	}
	out := domain.ChatMember{}
	switch {
	case member.Owner != nil:
		out.Status, out.Privileged = string(models.ChatMemberTypeOwner), true
		out.User, _ = userFromTelegram(member.Owner.User)
	case member.Administrator != nil:
		out.Status, out.Privileged = string(models.ChatMemberTypeAdministrator), true
		out.User, _ = userFromTelegram(&member.Administrator.User)
	case member.Member != nil:
		out.Status = string(models.ChatMemberTypeMember)
		out.User, _ = userFromTelegram(member.Member.User)
		out.Permissions, err = g.defaultPermissions(ctx, chatID)
		if err != nil {
			return domain.ChatMember{}, err
		}
	case member.Restricted != nil:
		r := member.Restricted
		out.Status = string(models.ChatMemberTypeRestricted)
		out.User, _ = userFromTelegram(r.User)
		out.Permissions = permissionsFromTelegram(models.ChatPermissions{
			CanSendMessages:       r.CanSendMessages,
			CanSendAudios:         r.CanSendAudios,
			CanSendDocuments:      r.CanSendDocuments,
			CanSendPhotos:         r.CanSendPhotos,
			CanSendVideos:         r.CanSendVideos,
			CanSendVideoNotes:     r.CanSendVideoNotes,
			CanSendVoiceNotes:     r.CanSendVoiceNotes,
			CanSendPolls:          r.CanSendPolls,
			CanSendOtherMessages:  r.CanSendOtherMessages,
			CanAddWebPagePreviews: r.CanAddWebPagePreviews,
			CanChangeInfo:         r.CanChangeInfo,
			CanInviteUsers:        r.CanInviteUsers,
			CanPinMessages:        r.CanPinMessages,
			CanManageTopics:       r.CanManageTopics,
			CanEditTag:            r.CanEditTag,
			CanReactToMessages:    r.CanReactToMessages,
		})
	case member.Left != nil:
		out.Status = string(models.ChatMemberTypeLeft)
		out.User, _ = userFromTelegram(member.Left.User)
	case member.Banned != nil:
		out.Status = string(models.ChatMemberTypeBanned)
		out.User, _ = userFromTelegram(member.Banned.User)
	default:
		return domain.ChatMember{}, fmt.Errorf("gateway: unsupported chat member status %q", member.Type)
	}
	if out.User.ID == 0 {
		return domain.ChatMember{}, fmt.Errorf("gateway: chat member has no user id")
	}
	return out, nil
}

func (g *Gateway) defaultPermissions(ctx context.Context, chatID int64) (domain.ChatPermissions, error) {
	chat, err := g.bot.GetChat(ctx, &bot.GetChatParams{ChatID: chatID})
	if err != nil {
		return domain.ChatPermissions{}, err
	}
	if chat.Permissions == nil {
		// Telegram omits the field when the chat has all default rights.
		return domain.ChatPermissions{
			CanSendMessages: true, CanSendAudios: true, CanSendDocuments: true,
			CanSendPhotos: true, CanSendVideos: true, CanSendVideoNotes: true,
			CanSendVoiceNotes: true, CanSendPolls: true, CanSendOtherMessages: true,
			CanAddWebPagePreviews: true, CanChangeInfo: false, CanInviteUsers: true,
			CanPinMessages: false, CanManageTopics: false,
		}, nil
	}
	return permissionsFromTelegram(*chat.Permissions), nil
}

func userFromTelegram(u *models.User) (domain.User, bool) {
	if u == nil {
		return domain.User{}, false
	}
	return domain.User{
		ID: u.ID, Username: u.Username, FirstName: u.FirstName,
		LastName: u.LastName, LanguageCode: u.LanguageCode, IsBot: u.IsBot,
	}, true
}

func permissionsFromTelegram(p models.ChatPermissions) domain.ChatPermissions {
	return domain.ChatPermissions{
		CanSendMessages:       p.CanSendMessages,
		CanSendAudios:         p.CanSendAudios,
		CanSendDocuments:      p.CanSendDocuments,
		CanSendPhotos:         p.CanSendPhotos,
		CanSendVideos:         p.CanSendVideos,
		CanSendVideoNotes:     p.CanSendVideoNotes,
		CanSendVoiceNotes:     p.CanSendVoiceNotes,
		CanSendPolls:          p.CanSendPolls,
		CanSendOtherMessages:  p.CanSendOtherMessages,
		CanAddWebPagePreviews: p.CanAddWebPagePreviews,
		CanChangeInfo:         p.CanChangeInfo,
		CanInviteUsers:        p.CanInviteUsers,
		CanPinMessages:        p.CanPinMessages,
		CanManageTopics:       p.CanManageTopics,
		CanEditTag:            p.CanEditTag,
		CanReactToMessages:    p.CanReactToMessages,
	}
}

func permissionsToTelegram(p domain.ChatPermissions) models.ChatPermissions {
	return models.ChatPermissions{
		CanSendMessages:       p.CanSendMessages,
		CanSendAudios:         p.CanSendAudios,
		CanSendDocuments:      p.CanSendDocuments,
		CanSendPhotos:         p.CanSendPhotos,
		CanSendVideos:         p.CanSendVideos,
		CanSendVideoNotes:     p.CanSendVideoNotes,
		CanSendVoiceNotes:     p.CanSendVoiceNotes,
		CanSendPolls:          p.CanSendPolls,
		CanSendOtherMessages:  p.CanSendOtherMessages,
		CanAddWebPagePreviews: p.CanAddWebPagePreviews,
		CanChangeInfo:         p.CanChangeInfo,
		CanInviteUsers:        p.CanInviteUsers,
		CanPinMessages:        p.CanPinMessages,
		CanManageTopics:       p.CanManageTopics,
		CanEditTag:            p.CanEditTag,
		CanReactToMessages:    p.CanReactToMessages,
	}
}

// Restrict applies exactly the given permission set. A zero until means
// "forever"; Telegram expects now+366d (or more) for that case.
func (g *Gateway) Restrict(ctx context.Context, chatID, userID int64, permissions domain.ChatPermissions, until time.Time) error {
	now := time.Now()
	if until.IsZero() || until.Before(now.Add(30*time.Second)) || until.After(now.Add(366*24*time.Hour)) {
		until = now.Add(366 * 24 * time.Hour)
	}
	_, err := g.bot.RestrictChatMember(ctx, &bot.RestrictChatMemberParams{
		ChatID:      chatID,
		UserID:      userID,
		UntilDate:   int(until.Unix()),
		Permissions: ptrPermissions(permissionsToTelegram(permissions)),
	})
	return err
}

func ptrPermissions(p models.ChatPermissions) *models.ChatPermissions { return &p }

// Ban excludes a user permanently and revokes their messages.
func (g *Gateway) Ban(ctx context.Context, chatID, userID int64) error {
	_, err := g.bot.BanChatMember(ctx, &bot.BanChatMemberParams{
		ChatID: chatID, UserID: userID, RevokeMessages: true,
	})
	return err
}

// Unban lifts a chat ban without touching any other restrictions.
func (g *Gateway) Unban(ctx context.Context, chatID, userID int64) error {
	_, err := g.bot.UnbanChatMember(ctx, &bot.UnbanChatMemberParams{
		ChatID: chatID, UserID: userID, OnlyIfBanned: true,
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
