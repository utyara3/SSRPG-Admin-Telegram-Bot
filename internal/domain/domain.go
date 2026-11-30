// Package domain contains pure business types shared between layers.
// It must not import Telegram, SQL or any other transport/infrastructure package.
package domain

import "time"

// User mirrors a Telegram user as stored by the bot.
type User struct {
	ID           int64
	Username     string
	FirstName    string
	LastName     string
	LanguageCode string
	IsBot        bool
	FirstSeenAt  time.Time
	LastSeenAt   time.Time
}

// ModAction is an append-only audit record for a moderation action.
type ModAction struct {
	ID          int64 `json:"id"`
	ChatID      int64
	UserID      int64
	ActorID     int64
	Action      string // mute|unmute|warn|ban|kick
	Reason      string
	DurationRaw string // "2h", "30m", "1d"; empty means forever
	Until       *time.Time
	MessageID   int
	CreatedAt   time.Time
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
	ChatID    int64
	UserID    int64
	Until     *time.Time // nil = forever in the database
	Reason    string
	CreatedBy int64
	CreatedAt time.Time
	// Permissions is the snapshot of the user's rights taken immediately
	// before the mute. Unmute restores exactly this set (never "all true").
	Permissions *ChatPermissions
}

// RefPost is a message posted in the "ref codes" topic.
type RefPost struct {
	ID           int64
	ChatID       int64
	ThreadID     int64
	UserID       int64
	MessageID    int
	MediaGroupID string
	Kind         string // text|photo
	Code         string
	ContentHash  string
	Day          time.Time
	Status       string // allowed|deleted_bad_code|deleted_quota|deleted_duplicate
	CreatedAt    time.Time
}

// Event is an audit record about something that happened to an update.
type Event struct {
	ID        int64 `json:"id"`
	ChatID    int64
	ThreadID  int // 0 = no thread
	UserID    int64
	MessageID int
	Kind      string // command|deleted|welcome|translate|ref
	Name      string
	CreatedAt time.Time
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
