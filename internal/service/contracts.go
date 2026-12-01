// Package service declares the contracts (interfaces) consumed by use-cases.
// Interfaces are owned by the consumer: implementations live in storage/ and telegram/.
package service

import (
	"context"
	"time"

	"ssrpgtgbot/internal/domain"
)

// Clock abstracts time for deterministic tests.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// NewRealClock returns the production Clock.
func NewRealClock() Clock { return realClock{} }

// Users persists Telegram users. ByUsername backs moderation by @username:
// the Bot API's getChatMember needs a numeric id, while getChat("@name") only
// works for chats/channels, not for users.
type Users interface {
	Upsert(ctx context.Context, u domain.User) error
	Get(ctx context.Context, id int64) (domain.User, error)
	ByUsername(ctx context.Context, username string) (domain.User, error)
}

// ModerationStore persists moderation audit and current mutes. ApplyMute and
// ApplyUnmute are atomic: users, audit row and mute state change together.
type ModerationStore interface {
	ApplyMute(ctx context.Context, a domain.ModAction, m domain.Mute, actor, target domain.User) error
	ApplyUnmute(ctx context.Context, a domain.ModAction, actor, target domain.User) error
	ApplyBan(ctx context.Context, a domain.ModAction, ban domain.Ban, actor, target domain.User) error
	ApplyUnban(ctx context.Context, a domain.ModAction, actor, target domain.User) error
	GetMute(ctx context.Context, chatID, userID int64) (domain.Mute, error)
	GetBan(ctx context.Context, chatID, userID int64) (domain.Ban, error)
	ActiveMutes(ctx context.Context, chatID int64) ([]domain.Mute, error)
	ExpireMutes(ctx context.Context, before time.Time) (int64, error)
}

// RefStore enforces the per-user/per-day referral quota.
type RefStore interface {
	// Claim inserts an allowed post unless limit posts of this kind already
	// exist for the local day. false means the quota is exhausted.
	Claim(ctx context.Context, p domain.RefPost, user domain.User, limit int) (bool, error)
	RecentByHash(ctx context.Context, hash string, since time.Time) ([]domain.RefPost, error)
	ByUserDay(ctx context.Context, userID int64, day time.Time) ([]domain.RefPost, error)
}

// Events appends audit events.
type Events interface {
	Append(ctx context.Context, e domain.Event) error
}

// Settings stores feature toggles and other key/value settings.
type Settings interface {
	GetBool(ctx context.Context, key string, fallback bool) (bool, error)
	Set(ctx context.Context, key string, v any) error
}

// StatsStore provides read-only aggregates for the hidden admin commands and
// the metrics endpoint. Implementations use the read pool.
type StatsStore interface {
	Overview(ctx context.Context, since time.Time) (domain.Overview, error)
	RefStats(ctx context.Context, since time.Time, loc *time.Location, days int) (domain.RefStats, error)
	Snapshot(ctx context.Context) (domain.Snapshot, error)
}

// DocumentSender uploads a generated file (the /export snapshot). It is kept
// separate from Sender so ordinary use-cases never need file-upload support.
type DocumentSender interface {
	SendDocument(ctx context.Context, chatID int64, threadID int, filename, caption string, data []byte) (int, error)
}

// Sender is the outbound Telegram boundary implemented by the gateway.
type Sender interface {
	Send(ctx context.Context, m domain.OutMessage) (messageID int, err error)
	Edit(ctx context.Context, chatID int64, messageID int, text string, keyboard *domain.InlineKeyboard) error
	Delete(ctx context.Context, chatID int64, messageID int) error
	// Member resolves a numeric user id or an @username in the chat and
	// returns the user together with their current permissions.
	Member(ctx context.Context, chatID int64, identity string) (domain.ChatMember, error)
	// Restrict applies exactly the given permissions. A zero until means
	// forever; the gateway translates it to now+366d for the Bot API.
	Restrict(ctx context.Context, chatID, userID int64, permissions domain.ChatPermissions, until time.Time) error
	Ban(ctx context.Context, chatID, userID int64) error
	Unban(ctx context.Context, chatID, userID int64) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
}
