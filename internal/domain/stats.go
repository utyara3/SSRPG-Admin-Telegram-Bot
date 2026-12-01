package domain

import "time"

// Count is one named value used in admin statistic reports.
type Count struct {
	Name  string
	Value int64
}

// Overview is the data behind /stats. The store fills all counters; the
// use-case adds Since, GeneratedAt and Uptime before rendering.
type Overview struct {
	Since       time.Time
	GeneratedAt time.Time
	Uptime      time.Duration

	UsersTotal  int64
	UsersHumans int64
	UsersNew    int64
	Updates     int64
	Commands    int64

	TopCommands []Count
	Moderation  []Count
	MutesActive int64
	Welcomes    int64
	Translates  int64
	Deleted     []Count
	RefAllowed  int64
	RefDeleted  int64
}

// RefDay aggregates referral-topic activity for one local calendar day.
type RefDay struct {
	Day       string // YYYY-MM-DD in the configured time zone
	Text      int64
	Photo     int64
	BadCode   int64
	Quota     int64
	Duplicate int64
}

// RefUser is a top poster of allowed referral codes.
type RefUser struct {
	User  User
	Count int64
}

// RefStats is the data behind /refstats.
type RefStats struct {
	Since        time.Time
	GeneratedAt  time.Time
	Days         []RefDay
	TopUsers     []RefUser
	AllowedTotal int64
	DeletedTotal int64
}

// Snapshot is the full JSON export produced by /export.
type Snapshot struct {
	GeneratedAt       time.Time         `json:"generated_at"`
	Users             []User            `json:"users"`
	ModerationActions []ModAction       `json:"moderation_actions"`
	Mutes             []Mute            `json:"mutes"`
	Bans              []Ban             `json:"bans"`
	RefPosts          []RefPost         `json:"ref_posts"`
	Events            []Event           `json:"events"`
	Settings          map[string]string `json:"settings"`
	ProcessedUpdates  int64             `json:"processed_updates"`
}

// AdminRequest is the transport-agnostic input of an admin command.
type AdminRequest struct {
	ChatID    int64
	ThreadID  int
	MessageID int
	Actor     User
}

// FlagState is one feature toggle reported by /settings.
type FlagState struct {
	Key     string // canonical settings key
	Alias   string // short name accepted on the command line
	Enabled bool
}
