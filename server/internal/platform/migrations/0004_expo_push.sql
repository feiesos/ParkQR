-- Replace the legacy per-user topic column with per-device Expo push tokens.
--
-- A user can have several devices, each holding its own Expo push token.
-- Tokens are unique globally so re-registering a token under another account
-- moves it instead of leaving a stale mapping behind.
CREATE TABLE push_token (
    token      TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    platform   TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX push_token_user ON push_token(user_id);

ALTER TABLE user DROP COLUMN ntfy_topic;
