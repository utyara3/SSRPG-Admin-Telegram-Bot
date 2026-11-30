package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/mute"
	"ssrpgtgbot/internal/keyedlock"
	"ssrpgtgbot/internal/log"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/render"
)

// Moderation implements /mute, /unmute and /mutes use-cases. It is transport
// and SQL agnostic: all Telegram work goes through Sender, all state through
// ModerationStore.
type Moderation struct {
	store   ModerationStore
	sender  Sender
	clock   Clock
	texts   *Texts
	loc     *time.Location
	locks   *keyedlock.Locks
	isAdmin func(int64) bool
}

func NewModeration(store ModerationStore, sender Sender, clock Clock, texts *Texts,
	loc *time.Location, isAdmin func(int64) bool) *Moderation {
	if loc == nil {
		loc = time.UTC
	}
	return &Moderation{
		store: store, sender: sender, clock: clock, texts: texts,
		loc: loc, locks: &keyedlock.Locks{}, isAdmin: isAdmin,
	}
}

func (m *Moderation) logger(ctx context.Context) *slog.Logger {
	return logctx.From(ctx).With(slog.String("logger", "ChatLogger.moderation"))
}

func (m *Moderation) deny(ctx context.Context, r domain.ModRequest, command string) bool {
	if m.isAdmin(r.Actor.ID) {
		return false
	}
	m.logger(ctx).Warn("attempt to call moderation command without rights",
		slog.String("command", command),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Actor.ID))
	m.reply(ctx, r, m.texts.NoRights())
	return true
}

func (m *Moderation) reply(ctx context.Context, r domain.ModRequest, text string) {
	if _, err := m.sender.Send(ctx, domain.OutMessage{
		ChatID: r.ChatID, ThreadID: r.ThreadID, Text: text,
		ReplyToMessageID: r.MessageID,
	}); err != nil {
		m.logger(ctx).Error("moderation: failed to send reply", slog.Any("err", err))
	}
}

func (m *Moderation) lock(r domain.ModRequest) func() {
	return m.locks.Lock(fmt.Sprintf("%d:%d", r.ChatID, r.Target.ID))
}

// Mute restricts a user, then atomically records the audit row and mute state.
func (m *Moderation) Mute(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "mute") {
		return
	}
	parsed := mute.Parse(r.DurationRaw)
	logger := m.logger(ctx).With(
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID),
		slog.String("duration_raw", r.DurationRaw))
	if !parsed.Valid {
		logger.Warn("invalid mute duration, muting forever", slog.String("duration", r.DurationRaw))
	}

	unlock := m.lock(r)
	defer unlock()

	now := m.clock.Now()
	until := parsed.Until(now)
	// Sender.Restrict uses the zero time for "forever"; the gateway converts
	// it to now+366 days as required by the Bot API.
	var restrictUntil time.Time
	if until != nil {
		restrictUntil = *until
	}
	if err := m.sender.Restrict(ctx, r.ChatID, r.Target.ID, restrictUntil); err != nil {
		logger.Error("mute: restrict failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.MuteFail())
		return
	}

	action := domain.ModAction{
		ChatID: r.ChatID, UserID: r.Target.ID, ActorID: r.Actor.ID,
		Action: "mute", Reason: r.Reason, DurationRaw: parsed.Raw,
		Until: until, MessageID: r.MessageID, CreatedAt: now,
	}
	state := domain.Mute{
		ChatID: r.ChatID, UserID: r.Target.ID, Until: until,
		Reason: r.Reason, CreatedBy: r.Actor.ID, CreatedAt: now,
	}
	if err := m.store.ApplyMute(ctx, action, state, r.Actor, r.Target); err != nil {
		logger.Error("mute: persist failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.MuteFail())
		return
	}

	label := parsed.Raw
	if label == "" {
		label = m.texts.Forever()
	}
	target, actor := render.Mention(r.Target), render.Mention(r.Actor)
	log.AdminAction(logger, m.texts.LogMute(target, actor, label),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID))
	logger.Info("mute applied", slog.String("duration", label))
	m.reply(ctx, r, m.texts.MuteOK(target))
}

// Unmute lifts restrictions and clears the mute state atomically.
func (m *Moderation) Unmute(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "unmute") {
		return
	}
	logger := m.logger(ctx).With(
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID))

	unlock := m.lock(r)
	defer unlock()

	if err := m.sender.LiftRestrictions(ctx, r.ChatID, r.Target.ID); err != nil {
		logger.Error("unmute: lift restrictions failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnmuteFail())
		return
	}

	action := domain.ModAction{
		ChatID: r.ChatID, UserID: r.Target.ID, ActorID: r.Actor.ID,
		Action: "unmute", MessageID: r.MessageID, CreatedAt: m.clock.Now(),
	}
	if err := m.store.ApplyUnmute(ctx, action, r.Actor, r.Target); err != nil {
		logger.Error("unmute: persist failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnmuteFail())
		return
	}

	target, actor := render.Mention(r.Target), render.Mention(r.Actor)
	log.AdminAction(logger, m.texts.LogUnmute(target, actor),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID))
	logger.Info("unmute applied")
	m.reply(ctx, r, m.texts.UnmuteOK(target))
}

// Mutes lists active mutes in the chat (admin only).
func (m *Moderation) Mutes(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "mutes") {
		return
	}
	mutes, err := m.store.ActiveMutes(ctx, r.ChatID)
	if err != nil {
		m.logger(ctx).Error("mutes: read failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.MutesFail())
		return
	}
	if len(mutes) == 0 {
		m.reply(ctx, r, m.texts.MutesEmpty())
		return
	}
	lines := make([]string, 0, len(mutes)+1)
	lines = append(lines, m.texts.MutesHeader())
	for _, item := range mutes {
		until := m.texts.Forever()
		if item.Until != nil {
			until = item.Until.In(m.loc).Format("02.01.2006 15:04")
		}
		lines = append(lines, m.texts.MutesLine(
			render.Mention(domain.User{ID: item.UserID}), until))
	}
	m.reply(ctx, r, strings.Join(lines, "\n"))
	m.logger(ctx).Info("mutes listed", slog.Int("count", len(mutes)),
		slog.Int64("chat_id", r.ChatID), slog.Int64("actor_id", r.Actor.ID))
}
