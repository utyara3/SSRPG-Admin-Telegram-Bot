// Package domain contains pure business types shared between layers.
// It must not import Telegram, SQL or any other transport/infrastructure package.
package domain

import "time"

// User mirrors a Telegram user as stored by the bot.
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	FirstName    string    `json:"first_name"`
	LastName     string    `json:"last_name"`
	LanguageCode string    `json:"language_code"`
	IsBot        bool      `json:"is_bot"`
	FirstSeenAt  time.Time `json:"first_seen_at"`
	LastSeenAt   time.Time `json:"last_seen_at"`
}

// ModAction is an append-only audit record for a moderation action.
type ModAction struct {
	ID          int64      `json:"id"`
	ChatID      int64      `json:"chat_id"`
	UserID      int64      `json:"user_id"`
	ActorID     int64      `json:"actor_id"`
	Action      string     `json:"action"` // mute|unmute|warn|ban|kick
	Reason      string     `json:"reason"`
	DurationRaw string     `json:"duration_raw"` // "2h", "30m", "1d"; empty means forever
	Until       *time.Time `json:"until"`
	MessageID   int        `json:"message_id"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ModRequest is the transport-agnostic input for a moderation command.
type ModRequest struct {
	ChatID      int64
	ThreadID    int
	Actor       User
	Target      User
	MessageID   int
	DurationRaw string // leading duration words of /mute; empty = forever
	Reason      string
}

// ChatPermissions mirrors Telegram's ChatPermissions. It is intentionally a
// plain domain type so services can snapshot and restore the exact set of
// rights a user had before a mute without importing the Telegram SDK.
type ChatPermissions struct {
	CanSendMessages       bool `json:"can_send_messages"`
	CanSendAudios         bool `json:"can_send_audios"`
	CanSendDocuments      bool `json:"can_send_documents"`
	CanSendPhotos         bool `json:"can_send_photos"`
	CanSendVideos         bool `json:"can_send_videos"`
	CanSendVideoNotes     bool `json:"can_send_video_notes"`
	CanSendVoiceNotes     bool `json:"can_send_voice_notes"`
	CanSendPolls          bool `json:"can_send_polls"`
	CanSendOtherMessages  bool `json:"can_send_other_messages"`
	CanAddWebPagePreviews bool `json:"can_add_web_page_previews"`
	CanChangeInfo         bool `json:"can_change_info"`
	CanInviteUsers        bool `json:"can_invite_users"`
	CanPinMessages        bool `json:"can_pin_messages"`
	CanManageTopics       bool `json:"can_manage_topics"`
	CanEditTag            bool `json:"can_edit_tag"`
	CanReactToMessages    bool `json:"can_react_to_messages"`
}

// NoPermissions is the set used while muting: every can_* flag is false.
func NoPermissions() ChatPermissions { return ChatPermissions{} }

// Chat member statuses, same values as the Bot API uses.
const (
	ChatMemberTypeOwner         = "creator"
	ChatMemberTypeAdministrator = "administrator"
	ChatMemberTypeMember        = "member"
	ChatMemberTypeRestricted    = "restricted"
	ChatMemberTypeLeft          = "left"
	ChatMemberTypeBanned        = "kicked"
)

// ChatMember is the part of Telegram's ChatMember that moderation needs.
// Status is one of creator, administrator, member, restricted, left, kicked.
type ChatMember struct {
	User        User
	Status      string
	Permissions ChatPermissions
	// Privileged is true for chat owners and administrators. Such users are
	// never valid moderation targets.
	Privileged bool
}

// Mute is the current moderation state for a user in a chat.
type Mute struct {
	ChatID    int64      `json:"chat_id"`
	UserID    int64      `json:"user_id"`
	Until     *time.Time `json:"until"` // nil = forever in the database
	Reason    string     `json:"reason"`
	CreatedBy int64      `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	// Permissions is the snapshot of the user's rights taken immediately
	// before the mute. Unmute restores exactly this set (never "all true").
	Permissions *ChatPermissions `json:"permissions,omitempty"`
}

// Ban is the stored state of a ban: the rights snapshot taken immediately
// before banning, restored verbatim by /unban. Permissions is nil when the
// previous chat member status did not expose any rights (e.g. an old ban).
type Ban struct {
	ChatID      int64            `json:"chat_id"`
	UserID      int64            `json:"user_id"`
	Reason      string           `json:"reason"`
	CreatedBy   int64            `json:"created_by"`
	CreatedAt   time.Time        `json:"created_at"`
	Permissions *ChatPermissions `json:"permissions,omitempty"`
}

// RefPost is a message posted in the "ref codes" topic.
type RefPost struct {
	ID           int64     `json:"id"`
	ChatID       int64     `json:"chat_id"`
	ThreadID     int64     `json:"thread_id"`
	UserID       int64     `json:"user_id"`
	MessageID    int       `json:"message_id"`
	MediaGroupID string    `json:"media_group_id"`
	Kind         string    `json:"kind"` // text|photo
	Code         string    `json:"code"`
	ContentHash  string    `json:"content_hash"`
	Day          time.Time `json:"day"`
	Status       string    `json:"status"` // allowed|deleted_bad_code|deleted_quota|deleted_duplicate
	CreatedAt    time.Time `json:"created_at"`
}

// Event is an audit record about something that happened to an update.
type Event struct {
	ID        int64     `json:"id"`
	ChatID    int64     `json:"chat_id"`
	ThreadID  int       `json:"thread_id"` // 0 = no thread
	UserID    int64     `json:"user_id"`
	MessageID int       `json:"message_id"`
	Kind      string    `json:"kind"` // command|deleted|welcome|translate|ref
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// InlineKeyboard is a transport-agnostic description of an inline keyboard.
type InlineKeyboard struct {
	Rows [][]InlineButton
}

// InlineButton describes a single inline keyboard button.
type InlineButton struct {
	Text         string
	URL          string
	CallbackData string
}

// OutMessage is a transport-agnostic outgoing message.
type OutMessage struct {
	ChatID                   int64
	ThreadID                 int
	Text                     string
	ParseMode                string // HTML when empty
	ReplyToMessageID         int
	Keyboard                 *InlineKeyboard
	DisableNotification      bool
	AllowSendingWithoutReply bool
}
