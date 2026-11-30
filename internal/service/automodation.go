package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"regexp"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/render"
)

// RefMessage is the transport-agnostic input for the referral-topic filter.
type RefMessage struct {
	ChatID       int64
	ThreadID     int
	User         domain.User
	MessageID    int
	Text         string
	Caption      string
	MediaGroupID string
	PhotoFileID  string
}

// Automoderation implements welcome and referral-topic use-cases. The layout
// translation itself is a pure function in internal/domain/layout.
type Automoderation struct {
	users       Users
	events      Events
	refs        RefStore
	sender      Sender
	clock       Clock
	texts       *Texts
	pattern     *regexp.Regexp
	loc         *time.Location
	textQuota   int
	photoQuota  int
	dedup       bool
	dedupWindow time.Duration
	keyboard    *domain.InlineKeyboard
}

// NewAutomoderation wires the stage-4 services. All policies come from config
// so this package stays independent of env parsing and the Telegram SDK.
func NewAutomoderation(users Users, events Events, refs RefStore, sender Sender, clock Clock,
	texts *Texts, pattern *regexp.Regexp, loc *time.Location, textQuota, photoQuota int,
	dedup bool, dedupWindow time.Duration, keyboard *domain.InlineKeyboard) *Automoderation {
	if loc == nil {
		loc = time.UTC
	}
	if pattern == nil {
		pattern = regexp.MustCompile(`[A-Za-z0-9]{4}`)
	}
	return &Automoderation{
		users: users, events: events, refs: refs, sender: sender, clock: clock,
		texts: texts, pattern: pattern, loc: loc,
		textQuota: textQuota, photoQuota: photoQuota,
		dedup: dedup, dedupWindow: dedupWindow, keyboard: keyboard,
	}
}

func (a *Automoderation) logger(ctx context.Context, module string) *slog.Logger {
	return logctx.From(ctx).With(slog.String("logger", "ChatLogger."+module))
}

// Welcome greets a new member in the plateau topic. The service message with
// the "new chat member" notice is deleted by the caller.
func (a *Automoderation) Welcome(ctx context.Context, chatID int64, threadID int, member domain.User) error {
	logger := a.logger(ctx, "welcome")
	if err := a.users.Upsert(ctx, member); err != nil {
		return err
	}
	if err := a.events.Append(ctx, domain.Event{
		ChatID: chatID, ThreadID: threadID, UserID: member.ID,
		Kind: "welcome", Name: render.PlainName(member), CreatedAt: a.clock.Now(),
	}); err != nil {
		return err
	}
	_, err := a.sender.Send(ctx, domain.OutMessage{
		ChatID: chatID, ThreadID: threadID,
		Text: a.texts.Welcome(render.Mention(member)), Keyboard: a.keyboard,
	})
	if err != nil {
		return err
	}
	logger.Info(a.texts.WelcomeLog(render.PlainName(member)),
		slog.Int64("user_id", member.ID), slog.String("username", member.Username))
	return nil
}

// Ref applies the referral-topic rules: optional hash dedup, the 4-character
// pattern for text and the per-user/per-day quota. Rejected messages are
// deleted and recorded as events; only allowed posts occupy the quota.
func (a *Automoderation) Ref(ctx context.Context, msg RefMessage) {
	logger := a.logger(ctx, "ref")
	now := a.clock.Now()
	kind, content := "text", msg.Text
	if msg.PhotoFileID != "" {
		kind, content = "photo", msg.Caption
	}
	hash := sha256.Sum256([]byte(msg.MediaGroupID + "\x00" + msg.PhotoFileID + "\x00" + content))
	hashHex := hex.EncodeToString(hash[:])

	if a.dedup {
		recent, err := a.refs.RecentByHash(ctx, hashHex, now.Add(-a.dedupWindow))
		if err != nil {
			logger.Error("ref: dedup lookup failed", slog.Any("err", err))
			return
		}
		if len(recent) > 0 {
			a.drop(ctx, msg, "deleted_duplicate", "duplicate ref post")
			return
		}
	}

	if kind == "text" && !a.pattern.MatchString(content) {
		a.drop(ctx, msg, "deleted_bad_code", a.texts.RefDeletedBadCode(content))
		return
	}
	code := ""
	if kind == "text" {
		code = a.pattern.FindString(content)
	}
	limit := a.textQuota
	if kind == "photo" {
		limit = a.photoQuota
	}
	allowed, err := a.refs.Claim(ctx, domain.RefPost{
		ChatID: msg.ChatID, ThreadID: int64(msg.ThreadID), UserID: msg.User.ID,
		MessageID: msg.MessageID, MediaGroupID: msg.MediaGroupID, Kind: kind,
		Code: code, ContentHash: hashHex, Day: now.In(a.loc), Status: "allowed",
		CreatedAt: now,
	}, msg.User, limit)
	if err != nil {
		logger.Error("ref: quota claim failed", slog.Any("err", err))
		return
	}
	if !allowed {
		a.drop(ctx, msg, "deleted_quota", "ref quota exceeded")
		a.temporaryReply(ctx, msg, a.texts.RefQuotaExceeded())
		return
	}
	if err := a.events.Append(ctx, domain.Event{
		ChatID: msg.ChatID, ThreadID: msg.ThreadID, UserID: msg.User.ID,
		MessageID: msg.MessageID, Kind: "ref", Name: code, CreatedAt: now,
	}); err != nil {
		logger.Error("ref: event append failed", slog.Any("err", err))
	}
}

func (a *Automoderation) drop(ctx context.Context, msg RefMessage, status, logMessage string) {
	if err := a.sender.Delete(ctx, msg.ChatID, msg.MessageID); err != nil {
		a.logger(ctx, "ref").Error("ref: delete failed", slog.Any("err", err))
		return
	}
	a.logger(ctx, "ref").Info(logMessage,
		slog.Int64("user_id", msg.User.ID), slog.Int("message_id", msg.MessageID),
		slog.String("status", status))
	if err := a.events.Append(ctx, domain.Event{
		ChatID: msg.ChatID, ThreadID: msg.ThreadID, UserID: msg.User.ID,
		MessageID: msg.MessageID, Kind: "deleted", Name: status, CreatedAt: a.clock.Now(),
	}); err != nil {
		a.logger(ctx, "ref").Error("ref: event append failed", slog.Any("err", err))
	}
}

// temporaryReply answers in the same topic and deletes the answer shortly
// after, so the ref thread is not spammed by quota warnings.
func (a *Automoderation) temporaryReply(ctx context.Context, msg RefMessage, text string) {
	id, err := a.sender.Send(ctx, domain.OutMessage{
		ChatID: msg.ChatID, ThreadID: msg.ThreadID, Text: text,
	})
	if err != nil {
		a.logger(ctx, "ref").Error("ref: reply failed", slog.Any("err", err))
		return
	}
	time.AfterFunc(12*time.Second, func() {
		deleteCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.sender.Delete(deleteCtx, msg.ChatID, id); err != nil {
			a.logger(deleteCtx, "ref").Warn("ref: temporary reply delete failed", slog.Any("err", err))
		}
	})
}
