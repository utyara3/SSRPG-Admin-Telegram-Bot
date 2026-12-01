package sql

import (
	"context"
	"database/sql"
	"time"

	"ssrpgtgbot/internal/domain"
)

// StatsRepo performs read-only aggregations for the admin commands and the
// metrics endpoint. It is built on the read pool: reports never block the
// single SQLite writer.
type StatsRepo struct{ q Querier }

func NewStatsRepo(q Querier) *StatsRepo { return &StatsRepo{q: q} }

// Overview counts activity since the given instant. All timestamps in the
// database use tsLayout, so string comparison is enough for a cutoff.
func (r *StatsRepo) Overview(ctx context.Context, since time.Time) (domain.Overview, error) {
	var out domain.Overview
	cutoff := ts(since)

	err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*),
       COALESCE(SUM(CASE WHEN is_bot = 0 THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN first_seen_at >= ? THEN 1 ELSE 0 END), 0)
FROM users`, cutoff).Scan(&out.UsersTotal, &out.UsersHumans, &out.UsersNew)
	if err != nil {
		return out, err
	}
	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM processed_updates WHERE processed_at >= ?`, cutoff).
		Scan(&out.Updates); err != nil {
		return out, err
	}
	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM events WHERE kind = 'command' AND created_at >= ?`, cutoff).
		Scan(&out.Commands); err != nil {
		return out, err
	}
	top, err := r.counts(ctx, `
SELECT name, COUNT(*) AS n FROM events
WHERE kind = 'command' AND created_at >= ?
GROUP BY name ORDER BY n DESC, name LIMIT 5`, cutoff)
	if err != nil {
		return out, err
	}
	out.TopCommands = top

	moderation, err := r.counts(ctx, `
SELECT action, COUNT(*) AS n FROM moderation_actions
WHERE created_at >= ? GROUP BY action ORDER BY n DESC, action`, cutoff)
	if err != nil {
		return out, err
	}
	out.Moderation = moderation

	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM mutes WHERE until_date IS NULL OR until_date > ?`, ts(time.Now())).
		Scan(&out.MutesActive); err != nil {
		return out, err
	}
	events, err := r.counts(ctx, `
SELECT kind, COUNT(*) AS n FROM events
WHERE kind IN ('welcome', 'translate') AND created_at >= ?
GROUP BY kind`, cutoff)
	if err != nil {
		return out, err
	}
	for _, c := range events {
		switch c.Name {
		case "welcome":
			out.Welcomes = c.Value
		case "translate":
			out.Translates = c.Value
		}
	}
	deleted, err := r.counts(ctx, `
SELECT name, COUNT(*) AS n FROM events
WHERE kind = 'deleted' AND created_at >= ?
GROUP BY name ORDER BY n DESC, name`, cutoff)
	if err != nil {
		return out, err
	}
	out.Deleted = deleted
	for _, c := range deleted {
		out.RefDeleted += c.Value
	}
	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM ref_posts WHERE status = 'allowed' AND created_at >= ?`, cutoff).
		Scan(&out.RefAllowed); err != nil {
		return out, err
	}
	return out, nil
}

func (r *StatsRepo) counts(ctx context.Context, query string, args ...any) ([]domain.Count, error) {
	rows, err := r.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Count
	for rows.Next() {
		var c domain.Count
		if err := rows.Scan(&c.Name, &c.Value); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// RefStats returns per-local-day aggregates plus the top allowed posters.
// Deleted messages live in events (they never occupy the quota), so their
// timestamps are converted to local days in Go using the configured zone.
func (r *StatsRepo) RefStats(ctx context.Context, since time.Time, loc *time.Location, days int) (domain.RefStats, error) {
	var out domain.RefStats
	if loc == nil {
		loc = time.UTC
	}
	cutoff := ts(since)
	dayIndex := make(map[string]int, days)
	// The use-case passes the start of the first local day; derive all days
	// from it rather than from the wall clock so a fake clock stays consistent.
	first := since.In(loc)
	first = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc)
	for i := 0; i < days; i++ {
		day := first.AddDate(0, 0, i).Format(dayLayout)
		dayIndex[day] = len(out.Days)
		out.Days = append(out.Days, domain.RefDay{Day: day})
	}

	rows, err := r.q.QueryContext(ctx, `
SELECT day, kind, COUNT(*) FROM ref_posts
WHERE status = 'allowed' AND created_at >= ?
GROUP BY day, kind`, cutoff)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var day, kind string
		var n int64
		if err := rows.Scan(&day, &kind, &n); err != nil {
			_ = rows.Close()
			return out, err
		}
		if i, ok := dayIndex[day]; ok {
			if kind == "photo" {
				out.Days[i].Photo = n
			} else {
				out.Days[i].Text = n
			}
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	deleted, err := r.q.QueryContext(ctx, `
SELECT created_at, name FROM events
WHERE kind = 'deleted' AND created_at >= ?`, cutoff)
	if err != nil {
		return out, err
	}
	for deleted.Next() {
		var createdAt, status string
		if err := deleted.Scan(&createdAt, &status); err != nil {
			_ = deleted.Close()
			return out, err
		}
		day := parseTS(createdAt).In(loc).Format(dayLayout)
		if i, ok := dayIndex[day]; ok {
			switch status {
			case "deleted_bad_code":
				out.Days[i].BadCode++
			case "deleted_quota":
				out.Days[i].Quota++
			case "deleted_duplicate":
				out.Days[i].Duplicate++
			}
		}
	}
	if err := deleted.Err(); err != nil {
		_ = deleted.Close()
		return out, err
	}
	_ = deleted.Close()

	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM ref_posts WHERE status = 'allowed' AND created_at >= ?`, cutoff).
		Scan(&out.AllowedTotal); err != nil {
		return out, err
	}
	if err := r.q.QueryRowContext(ctx, `
SELECT COUNT(*) FROM events WHERE kind = 'deleted' AND created_at >= ?`, cutoff).
		Scan(&out.DeletedTotal); err != nil {
		return out, err
	}

	rows, err = r.q.QueryContext(ctx, `
SELECT u.id, u.username, u.first_name, u.last_name, COUNT(*) AS n
FROM ref_posts r JOIN users u ON u.id = r.user_id
WHERE r.status = 'allowed' AND r.created_at >= ?
GROUP BY u.id ORDER BY n DESC, u.id LIMIT 5`, cutoff)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var u domain.RefUser
		var username sql.NullString
		if err := rows.Scan(&u.User.ID, &username, &u.User.FirstName, &u.User.LastName, &u.Count); err != nil {
			return out, err
		}
		u.User.Username = username.String
		out.TopUsers = append(out.TopUsers, u)
	}
	return out, rows.Err()
}

// Snapshot dumps every table for /export. Settings contain only feature
// toggles, never secrets.
func (r *StatsRepo) Snapshot(ctx context.Context) (domain.Snapshot, error) {
	var out domain.Snapshot

	rows, err := r.q.QueryContext(ctx, `
SELECT id, username, first_name, last_name, language_code, is_bot, first_seen_at, last_seen_at
FROM users ORDER BY id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var u domain.User
		var username, lang sql.NullString
		var isBot int
		var firstSeen, lastSeen string
		if err := rows.Scan(&u.ID, &username, &u.FirstName, &u.LastName, &lang, &isBot,
			&firstSeen, &lastSeen); err != nil {
			_ = rows.Close()
			return out, err
		}
		u.Username, u.LanguageCode = username.String, lang.String
		u.IsBot = isBot != 0
		u.FirstSeenAt, u.LastSeenAt = parseTS(firstSeen), parseTS(lastSeen)
		out.Users = append(out.Users, u)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	rows, err = r.q.QueryContext(ctx, `
SELECT id, chat_id, user_id, actor_id, action, reason, duration_raw, until_date, message_id, created_at
FROM moderation_actions ORDER BY id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var a domain.ModAction
		var reason, duration, until sql.NullString
		var messageID sql.NullInt64
		var createdAt string
		if err := rows.Scan(&a.ID, &a.ChatID, &a.UserID, &a.ActorID, &a.Action, &reason,
			&duration, &until, &messageID, &createdAt); err != nil {
			_ = rows.Close()
			return out, err
		}
		a.Reason, a.DurationRaw = reason.String, duration.String
		if until.Valid {
			t := parseTS(until.String)
			a.Until = &t
		}
		a.MessageID, a.CreatedAt = int(messageID.Int64), parseTS(createdAt)
		out.ModerationActions = append(out.ModerationActions, a)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	rows, err = r.q.QueryContext(ctx, `SELECT `+muteColumns+` FROM mutes ORDER BY chat_id, user_id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		m, err := scanMute(rows)
		if err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Mutes = append(out.Mutes, m)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	rows, err = r.q.QueryContext(ctx, `SELECT `+banColumns+` FROM bans ORDER BY chat_id, user_id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		b, err := scanBan(rows)
		if err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Bans = append(out.Bans, b)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	// RefRepo.scanRefPosts closes the rows itself.
	refRows, err := r.q.QueryContext(ctx, `
SELECT id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
       content_hash, day, status, created_at
FROM ref_posts ORDER BY id`)
	if err != nil {
		return out, err
	}
	out.RefPosts, err = scanRefPosts(refRows)
	if err != nil {
		return out, err
	}

	rows, err = r.q.QueryContext(ctx, `
SELECT id, chat_id, thread_id, user_id, message_id, kind, name, created_at
FROM events ORDER BY id`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var e domain.Event
		var threadID, userID, messageID sql.NullInt64
		var name sql.NullString
		var createdAt string
		if err := rows.Scan(&e.ID, &e.ChatID, &threadID, &userID, &messageID,
			&e.Kind, &name, &createdAt); err != nil {
			_ = rows.Close()
			return out, err
		}
		e.ThreadID, e.UserID, e.MessageID = int(threadID.Int64), userID.Int64, int(messageID.Int64)
		e.Name, e.CreatedAt = name.String, parseTS(createdAt)
		out.Events = append(out.Events, e)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	out.Settings = make(map[string]string)
	rows, err = r.q.QueryContext(ctx, `SELECT key, value FROM settings ORDER BY key`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Settings[key] = value
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return out, err
	}
	_ = rows.Close()

	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM processed_updates`).
		Scan(&out.ProcessedUpdates); err != nil {
		return out, err
	}
	return out, nil
}
