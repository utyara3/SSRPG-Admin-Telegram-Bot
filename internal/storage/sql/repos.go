package sql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"ssrpgtgbot/internal/domain"
)

// tsLayout has a fixed width so RFC3339 values sort lexicographically in SQL.
const tsLayout = "2006-01-02T15:04:05.000000000Z"

const dayLayout = "2006-01-02"

func ts(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(tsLayout)
}

func tsPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ts(*t)
}

func parseTS(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(tsLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// UserRepo stores Telegram users.
type UserRepo struct{ q Querier }

func NewUserRepo(q Querier) *UserRepo { return &UserRepo{q: q} }

func (r *UserRepo) Upsert(ctx context.Context, u domain.User) error {
	if u.FirstSeenAt.IsZero() {
		u.FirstSeenAt = time.Now()
	}
	if u.LastSeenAt.IsZero() {
		u.LastSeenAt = u.FirstSeenAt
	}
	_, err := r.q.ExecContext(ctx, `
INSERT INTO users (id, username, first_name, last_name, language_code, is_bot, first_seen_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
    username = COALESCE(excluded.username, users.username),
    first_name = excluded.first_name,
    last_name = excluded.last_name,
    language_code = COALESCE(excluded.language_code, users.language_code),
    is_bot = excluded.is_bot,
    last_seen_at = excluded.last_seen_at`,
		u.ID, nullString(u.Username), u.FirstName, u.LastName,
		nullString(u.LanguageCode), u.IsBot, ts(u.FirstSeenAt), ts(u.LastSeenAt))
	return err
}

func (r *UserRepo) Get(ctx context.Context, id int64) (domain.User, error) {
	return scanUser(r.q.QueryRowContext(ctx, `
SELECT id, username, first_name, last_name, language_code, is_bot, first_seen_at, last_seen_at
FROM users WHERE id = ?`, id))
}

// ByUsername resolves an @username to the most recently seen user with that
// name. Usernames are stored without '@' and compared case-insensitively.
func (r *UserRepo) ByUsername(ctx context.Context, username string) (domain.User, error) {
	return scanUser(r.q.QueryRowContext(ctx, `
SELECT id, username, first_name, last_name, language_code, is_bot, first_seen_at, last_seen_at
FROM users
WHERE username = ? COLLATE NOCASE
ORDER BY last_seen_at DESC
LIMIT 1`, strings.TrimPrefix(strings.TrimSpace(username), "@")))
}

func scanUser(row rowScanner) (domain.User, error) {
	var (
		u                   domain.User
		username, lang      sql.NullString
		firstSeen, lastSeen string
		isBot               int
	)
	err := row.Scan(
		&u.ID, &username, &u.FirstName, &u.LastName, &lang, &isBot, &firstSeen, &lastSeen)
	if err != nil {
		return domain.User{}, err
	}
	u.Username = username.String
	u.LanguageCode = lang.String
	u.IsBot = isBot != 0
	u.FirstSeenAt = parseTS(firstSeen)
	u.LastSeenAt = parseTS(lastSeen)
	return u, nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ModRepo stores moderation audit records and current mutes.
type ModRepo struct{ q Querier }

func NewModRepo(q Querier) *ModRepo { return &ModRepo{q: q} }

func (r *ModRepo) RecordAction(ctx context.Context, a domain.ModAction) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	_, err := r.q.ExecContext(ctx, `
INSERT INTO moderation_actions
    (chat_id, user_id, actor_id, action, reason, duration_raw, until_date, message_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ChatID, a.UserID, a.ActorID, a.Action, nullString(a.Reason),
		nullString(a.DurationRaw), tsPtr(a.Until), a.MessageID, ts(a.CreatedAt))
	return err
}

func (r *ModRepo) UpsertMute(ctx context.Context, m domain.Mute) error {
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	var permissions any
	if m.Permissions != nil {
		raw, err := json.Marshal(m.Permissions)
		if err != nil {
			return err
		}
		permissions = string(raw)
	}
	_, err := r.q.ExecContext(ctx, `
INSERT INTO mutes (chat_id, user_id, until_date, reason, created_by, created_at, permissions)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (chat_id, user_id) DO UPDATE SET
    until_date = excluded.until_date,
    reason = excluded.reason,
    created_by = excluded.created_by,
    created_at = excluded.created_at,
    permissions = excluded.permissions`,
		m.ChatID, m.UserID, tsPtr(m.Until), nullString(m.Reason), m.CreatedBy, ts(m.CreatedAt), permissions)
	return err
}

const muteColumns = `chat_id, user_id, until_date, reason, created_by, created_at, permissions`

type rowScanner interface{ Scan(dest ...any) error }

func scanMute(row rowScanner) (domain.Mute, error) {
	var (
		m                        domain.Mute
		until, reason, permsJSON sql.NullString
		createdAt                string
	)
	if err := row.Scan(&m.ChatID, &m.UserID, &until, &reason, &m.CreatedBy, &createdAt, &permsJSON); err != nil {
		return domain.Mute{}, err
	}
	if until.Valid {
		t := parseTS(until.String)
		m.Until = &t
	}
	if permsJSON.Valid {
		var perms domain.ChatPermissions
		if err := json.Unmarshal([]byte(permsJSON.String), &perms); err != nil {
			return domain.Mute{}, err
		}
		m.Permissions = &perms
	}
	m.Reason = reason.String
	m.CreatedAt = parseTS(createdAt)
	return m, nil
}

func (r *ModRepo) ActiveMutes(ctx context.Context, chatID int64) ([]domain.Mute, error) {
	rows, err := r.q.QueryContext(ctx, `
SELECT `+muteColumns+`
FROM mutes
WHERE chat_id = ? AND (until_date IS NULL OR until_date > ?)
ORDER BY created_at DESC`, chatID, ts(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Mute
	for rows.Next() {
		m, err := scanMute(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetMute returns the current mute for a user. A missing row is not an error.
func (r *ModRepo) GetMute(ctx context.Context, chatID, userID int64) (domain.Mute, error) {
	m, err := scanMute(r.q.QueryRowContext(ctx, `
SELECT `+muteColumns+` FROM mutes WHERE chat_id = ? AND user_id = ?`, chatID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Mute{}, nil
	}
	return m, err
}

// DeleteMute removes the current mute of a user in a chat.
func (r *ModRepo) DeleteMute(ctx context.Context, chatID, userID int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM mutes WHERE chat_id = ? AND user_id = ?`, chatID, userID)
	return err
}

// ExpireMutes deletes mutes whose deadline has passed and returns their count.
func (r *ModRepo) ExpireMutes(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.q.ExecContext(ctx, `
DELETE FROM mutes
WHERE until_date IS NOT NULL AND until_date <= ?`, ts(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpsertBan saves the rights snapshot taken before a ban. A nil snapshot
// keeps an earlier one: re-banning an already banned user must not lose the
// permissions captured when they were still a chat member.
func (r *ModRepo) UpsertBan(ctx context.Context, b domain.Ban) error {
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now()
	}
	var permissions any
	if b.Permissions != nil {
		raw, err := json.Marshal(b.Permissions)
		if err != nil {
			return err
		}
		permissions = string(raw)
	}
	_, err := r.q.ExecContext(ctx, `
INSERT INTO bans (chat_id, user_id, permissions, reason, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (chat_id, user_id) DO UPDATE SET
    permissions = COALESCE(excluded.permissions, bans.permissions),
    reason = excluded.reason,
    created_by = excluded.created_by,
    created_at = excluded.created_at`,
		b.ChatID, b.UserID, permissions, nullString(b.Reason), b.CreatedBy, ts(b.CreatedAt))
	return err
}

const banColumns = `chat_id, user_id, permissions, reason, created_by, created_at`

func scanBan(row rowScanner) (domain.Ban, error) {
	var (
		b                 domain.Ban
		reason, permsJSON sql.NullString
		createdAt         string
	)
	if err := row.Scan(&b.ChatID, &b.UserID, &permsJSON, &reason, &b.CreatedBy, &createdAt); err != nil {
		return domain.Ban{}, err
	}
	if permsJSON.Valid {
		var perms domain.ChatPermissions
		if err := json.Unmarshal([]byte(permsJSON.String), &perms); err != nil {
			return domain.Ban{}, err
		}
		b.Permissions = &perms
	}
	b.Reason = reason.String
	b.CreatedAt = parseTS(createdAt)
	return b, nil
}

// GetBan returns the stored pre-ban rights snapshot, if any. A missing row
// (a ban from an older version) is not an error.
func (r *ModRepo) GetBan(ctx context.Context, chatID, userID int64) (domain.Ban, error) {
	b, err := scanBan(r.q.QueryRowContext(ctx, `
SELECT `+banColumns+` FROM bans WHERE chat_id = ? AND user_id = ?`, chatID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Ban{}, nil
	}
	return b, err
}

// DeleteBan removes the stored snapshot once the user is unbanned.
func (r *ModRepo) DeleteBan(ctx context.Context, chatID, userID int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM bans WHERE chat_id = ? AND user_id = ?`, chatID, userID)
	return err
}

// RefRepo enforces the per-user/per-day referral quota.
type RefRepo struct{ q Querier }

func NewRefRepo(q Querier) *RefRepo { return &RefRepo{q: q} }

// Claim records an allowed post unless the per-day quota for this content
// kind is already exhausted. Must run inside InTx so counting and inserting
// are atomic with respect to other workers.
func (r *RefRepo) Claim(ctx context.Context, p domain.RefPost, limit int) (bool, error) {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now()
	}
	if limit <= 0 {
		return false, nil
	}
	day := p.Day.Format(dayLayout) // local calendar day, not UTC
	var used int
	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM ref_posts WHERE user_id = ? AND day = ? AND kind = ?`,
		p.UserID, day, p.Kind).Scan(&used); err != nil {
		return false, err
	}
	if used >= limit {
		return false, nil
	}
	_, err := r.q.ExecContext(ctx, `
INSERT INTO ref_posts
    (chat_id, thread_id, user_id, message_id, media_group_id, kind, code, content_hash, day, status, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ChatID, p.ThreadID, p.UserID, p.MessageID, nullString(p.MediaGroupID),
		p.Kind, nullString(p.Code), nullString(p.ContentHash), day, p.Status, ts(p.CreatedAt))
	return err == nil, err
}

func (r *RefRepo) RecentByHash(ctx context.Context, hash string, since time.Time) ([]domain.RefPost, error) {
	rows, err := r.q.QueryContext(ctx, `
SELECT id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
       content_hash, day, status, created_at
FROM ref_posts
WHERE content_hash = ? AND created_at >= ?
ORDER BY created_at DESC`, hash, ts(since))
	if err != nil {
		return nil, err
	}
	return scanRefPosts(rows)
}

func (r *RefRepo) ByUserDay(ctx context.Context, userID int64, day time.Time) ([]domain.RefPost, error) {
	rows, err := r.q.QueryContext(ctx, `
SELECT id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
       content_hash, day, status, created_at
FROM ref_posts
WHERE user_id = ? AND day = ?
ORDER BY created_at DESC`, userID, day.Format(dayLayout))
	if err != nil {
		return nil, err
	}
	return scanRefPosts(rows)
}

func scanRefPosts(rows *sql.Rows) ([]domain.RefPost, error) {
	defer rows.Close()
	var out []domain.RefPost
	for rows.Next() {
		var (
			p                      domain.RefPost
			mediaGroup, code, hash sql.NullString
			day, createdAt         string
		)
		if err := rows.Scan(&p.ID, &p.ChatID, &p.ThreadID, &p.UserID, &p.MessageID,
			&mediaGroup, &p.Kind, &code, &hash, &day, &p.Status, &createdAt); err != nil {
			return nil, err
		}
		p.MediaGroupID = mediaGroup.String
		p.Code = code.String
		p.ContentHash = hash.String
		d, _ := time.Parse(dayLayout, day)
		p.Day = d
		p.CreatedAt = parseTS(createdAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

// EventRepo appends audit events.
type EventRepo struct{ q Querier }

func NewEventRepo(q Querier) *EventRepo { return &EventRepo{q: q} }

func (r *EventRepo) Append(ctx context.Context, e domain.Event) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	_, err := r.q.ExecContext(ctx, `
INSERT INTO events (chat_id, thread_id, user_id, message_id, kind, name, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		e.ChatID, e.ThreadID, e.UserID, e.MessageID, e.Kind, nullString(e.Name), ts(e.CreatedAt))
	return err
}

// SettingsRepo stores JSON-encoded key/value settings.
type SettingsRepo struct{ q Querier }

func NewSettingsRepo(q Querier) *SettingsRepo { return &SettingsRepo{q: q} }

func (r *SettingsRepo) GetBool(ctx context.Context, key string, fallback bool) (bool, error) {
	var raw string
	err := r.q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return false, err
	}
	var v bool
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return false, err
	}
	return v, nil
}

func (r *SettingsRepo) Set(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = r.q.ExecContext(ctx, `
INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, string(raw), ts(time.Now()))
	return err
}

// UpdatesRepo guards against redelivered Telegram updates.
type UpdatesRepo struct{ q Querier }

func NewUpdatesRepo(q Querier) *UpdatesRepo { return &UpdatesRepo{q: q} }

func (r *UpdatesRepo) Claim(ctx context.Context, updateID int64) (bool, error) {
	res, err := r.q.ExecContext(ctx, `
INSERT INTO processed_updates (update_id) VALUES (?)
ON CONFLICT (update_id) DO NOTHING`, updateID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
