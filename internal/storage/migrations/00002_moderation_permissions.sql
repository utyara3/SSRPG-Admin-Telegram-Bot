-- +goose Up
-- Store the exact rights snapshot taken before a mute, so /unmute can restore
-- only those rights instead of granting every can_* flag. Also allow 'unban'
-- in the moderation audit (SQLite cannot ALTER a CHECK constraint in place).

ALTER TABLE mutes ADD COLUMN permissions TEXT;

CREATE TABLE moderation_actions_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id      INTEGER NOT NULL,
    user_id      INTEGER NOT NULL REFERENCES users(id),
    actor_id     INTEGER NOT NULL REFERENCES users(id),
    action       TEXT NOT NULL CHECK (action IN ('mute','unmute','warn','ban','unban','kick')),
    reason       TEXT,
    duration_raw TEXT,
    until_date   TEXT,
    message_id   INTEGER,
    created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
INSERT INTO moderation_actions_new
    (id, chat_id, user_id, actor_id, action, reason, duration_raw, until_date, message_id, created_at)
SELECT id, chat_id, user_id, actor_id, action, reason, duration_raw, until_date, message_id, created_at
FROM moderation_actions;
DROP TABLE moderation_actions;
ALTER TABLE moderation_actions_new RENAME TO moderation_actions;
CREATE INDEX IF NOT EXISTS idx_mod_user ON moderation_actions(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_chat ON moderation_actions(chat_id, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_mod_chat;
DROP INDEX IF EXISTS idx_mod_user;
CREATE TABLE moderation_actions_old (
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
INSERT INTO moderation_actions_old
    (id, chat_id, user_id, actor_id, action, reason, duration_raw, until_date, message_id, created_at)
SELECT id, chat_id, user_id, actor_id, action, reason, duration_raw, until_date, message_id, created_at
FROM moderation_actions;
DROP TABLE moderation_actions;
ALTER TABLE moderation_actions_old RENAME TO moderation_actions;
CREATE INDEX IF NOT EXISTS idx_mod_user ON moderation_actions(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_chat ON moderation_actions(chat_id, created_at DESC);
ALTER TABLE mutes DROP COLUMN permissions;
