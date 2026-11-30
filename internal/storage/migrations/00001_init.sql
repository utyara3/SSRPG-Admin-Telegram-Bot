-- +goose Up
-- Initial schema. Timestamps are stored as RFC3339 UTC text; the local "day"
-- used by the referral quota is stored separately in ref_posts.day.

CREATE TABLE IF NOT EXISTS users (
    id            INTEGER PRIMARY KEY,
    username      TEXT,
    first_name    TEXT NOT NULL DEFAULT '',
    last_name     TEXT NOT NULL DEFAULT '',
    language_code TEXT,
    is_bot        INTEGER NOT NULL DEFAULT 0,
    first_seen_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    last_seen_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE IF NOT EXISTS moderation_actions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id      INTEGER NOT NULL,
    user_id      INTEGER NOT NULL REFERENCES users(id),
    actor_id     INTEGER NOT NULL REFERENCES users(id),
    action       TEXT NOT NULL CHECK (action IN ('mute','unmute','warn','ban','kick')),
    reason       TEXT,
    duration_raw TEXT,
    until_date   TEXT,
    message_id   INTEGER,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_mod_user ON moderation_actions(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_chat ON moderation_actions(chat_id, created_at DESC);

CREATE TABLE IF NOT EXISTS mutes (
    chat_id    INTEGER NOT NULL,
    user_id    INTEGER NOT NULL REFERENCES users(id),
    until_date TEXT,
    reason     TEXT,
    created_by INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (chat_id, user_id)
);

CREATE TABLE IF NOT EXISTS ref_posts (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id        INTEGER NOT NULL,
    thread_id      INTEGER NOT NULL,
    user_id        INTEGER NOT NULL REFERENCES users(id),
    message_id     INTEGER NOT NULL,
    media_group_id TEXT,
    kind           TEXT NOT NULL CHECK (kind IN ('text','photo')),
    code           TEXT,
    content_hash   TEXT,
    day            TEXT NOT NULL,
    status         TEXT NOT NULL CHECK (status IN
                   ('allowed','deleted_bad_code','deleted_quota','deleted_duplicate')),
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (user_id, day, kind)
);
CREATE INDEX IF NOT EXISTS idx_ref_day  ON ref_posts(chat_id, thread_id, day, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ref_hash ON ref_posts(content_hash, created_at DESC);

CREATE TABLE IF NOT EXISTS events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id    INTEGER NOT NULL,
    thread_id  INTEGER,
    user_id    INTEGER,
    message_id INTEGER,
    kind       TEXT NOT NULL,
    name       TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_events_created ON events(created_at DESC);

CREATE TABLE IF NOT EXISTS settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- Idempotency guard for redelivered updates (§7.3).
CREATE TABLE IF NOT EXISTS processed_updates (
    update_id  INTEGER PRIMARY KEY,
    processed_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE IF EXISTS processed_updates;
DROP TABLE IF EXISTS settings;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS ref_posts;
DROP TABLE IF EXISTS mutes;
DROP TABLE IF EXISTS moderation_actions;
DROP TABLE IF EXISTS users;
