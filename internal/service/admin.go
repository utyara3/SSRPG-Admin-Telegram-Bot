package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"ssrpgtgbot/internal/domain"
	"ssrpgtgbot/internal/logctx"
)

const (
	adminStatsWindow = 24 * time.Hour
	adminRefDays     = 7
)

// Admin implements the hidden, admin-only use-cases: /stats, /refstats,
// /export and /settings. Every method checks rights again after the handler,
// so a future caller cannot accidentally expose statistics to ordinary users.
type Admin struct {
	store     StatsStore
	features  *Features
	sender    Sender
	docs      DocumentSender
	texts     *Texts
	clock     Clock
	startedAt time.Time
	loc       *time.Location
	isAdmin   func(int64) bool
}

func NewAdmin(store StatsStore, features *Features, sender Sender, docs DocumentSender,
	texts *Texts, clock Clock, loc *time.Location, isAdmin func(int64) bool) *Admin {
	if loc == nil {
		loc = time.UTC
	}
	return &Admin{
		store: store, features: features, sender: sender, docs: docs, texts: texts,
		clock: clock, startedAt: clock.Now(), loc: loc, isAdmin: isAdmin,
	}
}

func (a *Admin) logger(ctx context.Context) *slog.Logger {
	return logctx.From(ctx).With(slog.String("logger", "ChatLogger.admin"))
}

func (a *Admin) deny(ctx context.Context, r domain.AdminRequest, command string) bool {
	if a.isAdmin != nil && a.isAdmin(r.Actor.ID) {
		return false
	}
	a.logger(ctx).Warn("attempt to call admin command without rights",
		slog.String("command", command),
		slog.Int64("chat_id", r.ChatID),
		slog.Int64("user_id", r.Actor.ID))
	a.reply(ctx, r, a.texts.AdminNoRights())
	return true
}

func (a *Admin) reply(ctx context.Context, r domain.AdminRequest, text string) {
	if _, err := a.sender.Send(ctx, domain.OutMessage{
		ChatID: r.ChatID, ThreadID: r.ThreadID, Text: text,
		ReplyToMessageID: r.MessageID,
	}); err != nil {
		a.logger(ctx).Error("admin: failed to send reply", slog.Any("err", err))
	}
}

// Stats reports activity for the last 24 hours plus all-time totals.
func (a *Admin) Stats(ctx context.Context, r domain.AdminRequest) {
	if a.deny(ctx, r, "stats") {
		return
	}
	now := a.clock.Now()
	since := now.Add(-adminStatsWindow)
	overview, err := a.store.Overview(ctx, since)
	if err != nil {
		a.logger(ctx).Error("admin: overview failed", slog.Any("err", err))
		a.reply(ctx, r, a.texts.AdminFail())
		return
	}
	overview.Since, overview.GeneratedAt = since.In(a.loc), now
	overview.Uptime = now.Sub(a.startedAt)
	a.reply(ctx, r, a.texts.AdminStats(overview))
	a.logger(ctx).Info("admin statistics viewed", slog.Int64("user_id", r.Actor.ID))
}

// RefStats reports the last seven local calendar days of the referral topic.
func (a *Admin) RefStats(ctx context.Context, r domain.AdminRequest) {
	if a.deny(ctx, r, "refstats") {
		return
	}
	now := a.clock.Now()
	local := now.In(a.loc)
	start := time.Date(local.Year(), local.Month(), local.Day()-adminRefDays+1,
		0, 0, 0, 0, a.loc)
	stats, err := a.store.RefStats(ctx, start, a.loc, adminRefDays)
	if err != nil {
		a.logger(ctx).Error("admin: ref stats failed", slog.Any("err", err))
		a.reply(ctx, r, a.texts.AdminFail())
		return
	}
	stats.Since, stats.GeneratedAt = start, now
	a.reply(ctx, r, a.texts.AdminRefStats(stats))
	a.logger(ctx).Info("admin ref statistics viewed", slog.Int64("user_id", r.Actor.ID))
}

// Export uploads a JSON snapshot of all bot tables as a Telegram document.
func (a *Admin) Export(ctx context.Context, r domain.AdminRequest) {
	if a.deny(ctx, r, "export") {
		return
	}
	snapshot, err := a.store.Snapshot(ctx)
	if err != nil {
		a.logger(ctx).Error("admin: snapshot failed", slog.Any("err", err))
		a.reply(ctx, r, a.texts.AdminExportFail())
		return
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		a.logger(ctx).Error("admin: snapshot encode failed", slog.Any("err", err))
		a.reply(ctx, r, a.texts.AdminExportFail())
		return
	}
	if a.docs == nil {
		a.logger(ctx).Error("admin: document sender is not configured")
		a.reply(ctx, r, a.texts.AdminExportFail())
		return
	}
	now := a.clock.Now()
	filename := "ssrpgtgbot-" + now.UTC().Format("20060102-150405") + ".json"
	if _, err := a.docs.SendDocument(ctx, r.ChatID, r.ThreadID, filename,
		a.texts.AdminExportCaption(now.In(a.loc)), data); err != nil {
		a.logger(ctx).Error("admin: document upload failed", slog.Any("err", err))
		a.reply(ctx, r, a.texts.AdminExportFail())
		return
	}
	a.logger(ctx).Info("admin data exported",
		slog.Int64("user_id", r.Actor.ID), slog.String("file", filename))
}

// SettingsCmd lists toggles or changes one: /settings [welcome|ref] [on|off].
func (a *Admin) SettingsCmd(ctx context.Context, r domain.AdminRequest, args []string) {
	if a.deny(ctx, r, "settings") {
		return
	}
	if len(args) == 0 {
		states, err := a.features.List(ctx)
		if err != nil {
			a.logger(ctx).Error("admin: settings list failed", slog.Any("err", err))
			a.reply(ctx, r, a.texts.AdminSettingsFail())
			return
		}
		a.reply(ctx, r, a.texts.AdminSettings(states))
		return
	}
	if len(args) != 2 {
		a.reply(ctx, r, a.texts.AdminSettingsUsage())
		return
	}
	key, ok := ParseFeature(strings.ToLower(args[0]))
	if !ok {
		a.reply(ctx, r, a.texts.AdminUnknownFlag(args[0]))
		return
	}
	var enabled bool
	switch strings.ToLower(args[1]) {
	case "on", "true", "1":
		enabled = true
	case "off", "false", "0":
		enabled = false
	default:
		a.reply(ctx, r, a.texts.AdminUnknownValue())
		return
	}
	if err := a.features.Set(ctx, key, enabled); err != nil {
		a.logger(ctx).Error("admin: settings update failed", slog.Any("err", err))
		a.reply(ctx, r, a.texts.AdminSettingsFail())
		return
	}
	a.reply(ctx, r, a.texts.AdminSettingsChanged(args[0], enabled))
	// Diagnostic only: admin settings are not moderation log-topic actions.
	a.logger(ctx).Info("admin feature toggled",
		slog.String("key", key), slog.Bool("enabled", enabled),
		slog.Int64("user_id", r.Actor.ID))
}
