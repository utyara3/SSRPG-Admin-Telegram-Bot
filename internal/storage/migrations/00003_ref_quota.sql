-- +goose Up
-- Quota is enforced by counting rows per (user, day, kind) inside BEGIN IMMEDIATE
-- so REF_TEXT_PER_DAY / REF_PHOTO_PER_DAY can be greater than one. SQLite cannot
-- drop a UNIQUE constraint in place, so the table is rebuilt.

CREATE TABLE ref_posts_new (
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
    created_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
INSERT INTO ref_posts_new
    (id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
     content_hash, day, status, created_at)
SELECT id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
       content_hash, day, status, created_at
FROM ref_posts;
DROP TABLE ref_posts;
ALTER TABLE ref_posts_new RENAME TO ref_posts;
CREATE INDEX IF NOT EXISTS idx_ref_day  ON ref_posts(chat_id, thread_id, day, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ref_hash ON ref_posts(content_hash, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ref_quota ON ref_posts(user_id, day, kind);

-- +goose Down
DROP INDEX IF EXISTS idx_ref_quota;
CREATE TABLE ref_posts_old (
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
INSERT INTO ref_posts_old
    (id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
     content_hash, day, status, created_at)
SELECT id, chat_id, thread_id, user_id, message_id, media_group_id, kind, code,
       content_hash, day, status, created_at
FROM ref_posts;
DROP TABLE ref_posts;
ALTER TABLE ref_posts_old RENAME TO ref_posts;
CREATE INDEX IF NOT EXISTS idx_ref_day  ON ref_posts(chat_id, thread_id, day, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ref_hash ON ref_posts(content_hash, created_at DESC);
