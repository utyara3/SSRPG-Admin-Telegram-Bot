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
	DurationRaw string // only the second word of /mute; empty = forever
	Reason      string
}

// Mute is the current moderation state for a user in a chat.
type Mute struct {
	ChatID    int64
	UserID    int64
	Until     *time.Time // nil = forever in the database
	Reason    string
	CreatedBy int64
	CreatedAt time.Time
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
