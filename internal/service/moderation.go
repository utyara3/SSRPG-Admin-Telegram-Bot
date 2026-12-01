package service

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/domain/mute"
	"ssrpgtgbot/internal/keyedlock"
	"ssrpgtgbot/internal/log"
	"ssrpgtgbot/internal/logctx"
	"ssrpgtgbot/internal/render"
)

// Moderation implements /mute, /unmute, /mutes, /ban and /unban use-cases. It
// is transport and SQL agnostic: all Telegram work goes through Sender, all
// state through ModerationStore.
type Moderation struct {
	store   ModerationStore
	users   Users
	sender  Sender
	clock   Clock
	texts   *Texts
	loc     *time.Location
	locks   *keyedlock.Locks
	isAdmin func(int64) bool
}

func NewModeration(store ModerationStore, users Users, sender Sender, clock Clock, texts *Texts,
	loc *time.Location, isAdmin func(int64) bool) *Moderation {
	if loc == nil {
		loc = time.UTC
	}
	return &Moderation{
		store: store, users: users, sender: sender, clock: clock, texts: texts,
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

// resolveTarget validates the moderation target through getChatMember and
// replaces r.Target with the resolved user (needed when the command used an
// @username or a numeric id instead of a reply). allowInactive is used by the
// ban/unban commands, which also work on users who already left or were banned.
func (m *Moderation) resolveTarget(ctx context.Context, r *domain.ModRequest, allowInactive bool) (domain.ChatMember, bool) {
	identity := strconv.FormatInt(r.Target.ID, 10)
	if r.Target.ID == 0 && r.Target.Username != "" {
		username := strings.TrimPrefix(r.Target.Username, "@")
		if m.users == nil {
			m.logger(ctx).Warn("moderation: no user directory for username", slog.String("username", username))
			m.reply(ctx, *r, m.texts.TargetNotFound())
			return domain.ChatMember{}, false
		}
		user, err := m.users.ByUsername(ctx, username)
		if err != nil || user.ID == 0 {
			m.logger(ctx).Warn("moderation: username not found",
				slog.String("username", username), slog.Any("err", err))
			m.reply(ctx, *r, m.texts.TargetNotFound())
			return domain.ChatMember{}, false
		}
		identity = strconv.FormatInt(user.ID, 10)
	}
	member, err := m.sender.Member(ctx, r.ChatID, identity)
	if err != nil {
		m.logger(ctx).Warn("moderation: target lookup failed",
			slog.String("identity", identity), slog.Any("err", err))
		m.reply(ctx, *r, m.texts.TargetNotFound())
		return domain.ChatMember{}, false
	}
	r.Target = member.User
	inactive := member.Status == string(domain.ChatMemberTypeLeft) || member.Status == string(domain.ChatMemberTypeBanned)
	switch {
	case member.Privileged || m.isAdmin(member.User.ID):
		m.logger(ctx).Warn("moderation: refused to target an administrator",
			slog.Int64("target_id", member.User.ID))
		m.reply(ctx, *r, m.texts.TargetNotAllowed())
		return domain.ChatMember{}, false
	case member.User.IsBot || member.User.ID == r.Actor.ID:
		m.logger(ctx).Warn("moderation: refused to target a bot or the actor",
			slog.Int64("target_id", member.User.ID))
		m.reply(ctx, *r, m.texts.TargetNotAllowed())
		return domain.ChatMember{}, false
	case inactive && !allowInactive:
		m.logger(ctx).Warn("moderation: target is not a chat member",
			slog.String("status", member.Status), slog.Int64("target_id", member.User.ID))
		m.reply(ctx, *r, m.texts.TargetNotFound())
		return domain.ChatMember{}, false
	}
	return member, true
}

func (m *Moderation) reasonLabel(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return m.texts.NotSpecified()
	}
	return reason
}

// Mute restricts a user, then atomically records the audit row and mute state.
// The user's rights are snapshotted first and restored verbatim by Unmute.
func (m *Moderation) Mute(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "mute") {
		return
	}
	parsed := mute.Parse(r.DurationRaw)
	logger := m.logger(ctx).With(
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID),
		slog.String("duration_raw", parsed.Raw))
	if !parsed.Valid {
		logger.Warn("invalid mute duration, muting forever", slog.String("duration", r.DurationRaw))
	}
	member, ok := m.resolveTarget(ctx, &r, false)
	if !ok {
		return
	}

	unlock := m.lock(r)
	defer unlock()

	now := m.clock.Now()
	until := parsed.Until(now)
	var restrictUntil time.Time
	if until != nil {
		restrictUntil = *until
	}
	if err := m.sender.Restrict(ctx, r.ChatID, r.Target.ID, domain.NoPermissions(), restrictUntil); err != nil {
		logger.Error("mute: restrict failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.MuteFail())
		return
	}

	permissions := member.Permissions
	action := domain.ModAction{
		ChatID: r.ChatID, UserID: r.Target.ID, ActorID: r.Actor.ID,
		Action: "mute", Reason: r.Reason, DurationRaw: parsed.Raw,
		Until: until, MessageID: r.MessageID, CreatedAt: now,
	}
	state := domain.Mute{
		ChatID: r.ChatID, UserID: r.Target.ID, Until: until,
		Reason: r.Reason, CreatedBy: r.Actor.ID, CreatedAt: now,
		Permissions: &permissions,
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
	log.AdminAction(logger, m.texts.LogMute(target, actor, label, m.reasonLabel(r.Reason)),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID),
		slog.String("reason", r.Reason))
	logger.Info("mute applied", slog.String("duration", label))
	m.reply(ctx, r, m.texts.MuteOK(target))
}

// Unmute restores exactly the permissions snapshotted before the mute. If the
// snapshot is missing (a mute from an older version) no API call is made:
// granting all rights would be worse than leaving the mute in place.
func (m *Moderation) Unmute(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "unmute") {
		return
	}
	logger := m.logger(ctx).With(
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID))
	if _, ok := m.resolveTarget(ctx, &r, false); !ok {
		return
	}

	unlock := m.lock(r)
	defer unlock()

	state, err := m.store.GetMute(ctx, r.ChatID, r.Target.ID)
	if err != nil {
		logger.Error("unmute: read state failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnmuteFail())
		return
	}
	if state.Permissions == nil {
		logger.Warn("unmute: no saved permissions snapshot, refusing to guess rights")
		m.reply(ctx, r, m.texts.RestoreFail())
		return
	}
	if err := m.sender.Restrict(ctx, r.ChatID, r.Target.ID, *state.Permissions, time.Time{}); err != nil {
		logger.Error("unmute: restore permissions failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnmuteFail())
		return
	}

	action := domain.ModAction{
		ChatID: r.ChatID, UserID: r.Target.ID, ActorID: r.Actor.ID,
		Action: "unmute", Reason: r.Reason, MessageID: r.MessageID,
		CreatedAt: m.clock.Now(),
	}
	if err := m.store.ApplyUnmute(ctx, action, r.Actor, r.Target); err != nil {
		logger.Error("unmute: persist failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnmuteFail())
		return
	}

	target, actor := render.Mention(r.Target), render.Mention(r.Actor)
	log.AdminAction(logger, m.texts.LogUnmute(target, actor, m.reasonLabel(r.Reason)),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID),
		slog.String("reason", r.Reason))
	logger.Info("unmute applied (original permissions restored)")
	m.reply(ctx, r, m.texts.UnmuteOK(target))
}

// permissionSnapshot returns the rights Telegram exposed for a chat member.
// Only "member" (chat defaults) and "restricted" carry a ChatPermissions
// object; a user who already left or is banned has none to save.
func permissionSnapshot(member domain.ChatMember) *domain.ChatPermissions {
	switch member.Status {
	case domain.ChatMemberTypeMember, domain.ChatMemberTypeRestricted:
		permissions := member.Permissions
		return &permissions
	default:
		return nil
	}
}

// Ban excludes a user permanently (with message revocation). Like a mute, it
// first snapshots the user's rights so /unban can restore them verbatim.
func (m *Moderation) Ban(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "ban") {
		return
	}
	logger := m.logger(ctx).With(
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID))
	member, ok := m.resolveTarget(ctx, &r, true)
	if !ok {
		return
	}

	unlock := m.lock(r)
	defer unlock()

	if err := m.sender.Ban(ctx, r.ChatID, r.Target.ID); err != nil {
		logger.Error("ban: API failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.BanFail())
		return
	}
	now := m.clock.Now()
	action := domain.ModAction{
		ChatID: r.ChatID, UserID: r.Target.ID, ActorID: r.Actor.ID,
		Action: "ban", Reason: r.Reason, MessageID: r.MessageID,
		CreatedAt: now,
	}
	state := domain.Ban{
		ChatID: r.ChatID, UserID: r.Target.ID, Reason: r.Reason,
		CreatedBy: r.Actor.ID, CreatedAt: now,
		Permissions: permissionSnapshot(member),
	}
	if err := m.store.ApplyBan(ctx, action, state, r.Actor, r.Target); err != nil {
		logger.Error("ban: persist failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.BanFail())
		return
	}

	target, actor := render.Mention(r.Target), render.Mention(r.Actor)
	log.AdminAction(logger, m.texts.LogBan(target, actor, m.reasonLabel(r.Reason)),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID),
		slog.String("reason", r.Reason))
	logger.Info("ban applied")
	m.reply(ctx, r, m.texts.BanOK(target))
}

// Unban lifts a ban and restores exactly the rights snapshotted before it.
// Telegram's unbanChatMember may otherwise leave the user with default rights,
// granting permissions they did not have before the ban.
func (m *Moderation) Unban(ctx context.Context, r domain.ModRequest) {
	if m.deny(ctx, r, "unban") {
		return
	}
	logger := m.logger(ctx).With(
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID))
	if _, ok := m.resolveTarget(ctx, &r, true); !ok {
		return
	}

	unlock := m.lock(r)
	defer unlock()

	state, err := m.store.GetBan(ctx, r.ChatID, r.Target.ID)
	if err != nil {
		logger.Error("unban: read state failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnbanFail())
		return
	}
	if err := m.sender.Unban(ctx, r.ChatID, r.Target.ID); err != nil {
		logger.Error("unban: API failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnbanFail())
		return
	}

	// The ban is already lifted, so a failed restore cannot be rolled back;
	// log it and tell the admin instead of pretending everything is exact.
	restoreFailed := false
	switch {
	case state.Permissions != nil:
		if err := m.sender.Restrict(ctx, r.ChatID, r.Target.ID, *state.Permissions, time.Time{}); err != nil {
			logger.Error("unban: restore permissions failed", slog.Any("err", err))
			restoreFailed = true
		} else {
			logger.Info("unban applied (original permissions restored)")
		}
	default:
		// Legacy ban without a snapshot: never guess all-rights=true.
		logger.Warn("unban: no saved permissions snapshot, Telegram defaults apply")
	}

	action := domain.ModAction{
		ChatID: r.ChatID, UserID: r.Target.ID, ActorID: r.Actor.ID,
		Action: "unban", Reason: r.Reason, MessageID: r.MessageID,
		CreatedAt: m.clock.Now(),
	}
	if err := m.store.ApplyUnban(ctx, action, r.Actor, r.Target); err != nil {
		logger.Error("unban: persist failed", slog.Any("err", err))
		m.reply(ctx, r, m.texts.UnbanFail())
		return
	}

	target, actor := render.Mention(r.Target), render.Mention(r.Actor)
	log.AdminAction(logger, m.texts.LogUnban(target, actor, m.reasonLabel(r.Reason)),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Target.ID),
		slog.Int64("actor_id", r.Actor.ID),
		slog.String("reason", r.Reason))
	if restoreFailed {
		m.reply(ctx, r, m.texts.UnbanRestoreFail())
		return
	}
	logger.Info("unban applied")
	m.reply(ctx, r, m.texts.UnbanOK(target))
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
