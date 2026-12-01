-- +goose Up
-- Keep the exact rights a user had before a ban, just like mutes. Unban must
-- restore this snapshot: Telegram's unbanChatMember can leave the user with
-- default rights, which grants permissions they did not have before the ban.

CREATE TABLE IF NOT EXISTS bans (
    chat_id    INTEGER NOT NULL,
    user_id    INTEGER NOT NULL REFERENCES users(id),
    permissions TEXT,
    reason     TEXT,
    created_by INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (chat_id, user_id)
);

-- +goose Down
DROP TABLE IF EXISTS bans;
