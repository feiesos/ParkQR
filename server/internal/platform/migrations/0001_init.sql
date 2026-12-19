CREATE TABLE user (
    id            TEXT PRIMARY KEY,
    nickname      TEXT NOT NULL,
    ntfy_topic    TEXT NOT NULL DEFAULT '',
    recovery_hash TEXT NOT NULL,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL
);

CREATE TABLE device (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT '',
    token_hash   TEXT NOT NULL UNIQUE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL
);
CREATE INDEX device_user ON device(user_id);

CREATE TABLE vehicle (
    id                          TEXT PRIMARY KEY,
    owner_user_id               TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    plate                       TEXT NOT NULL,
    leave_message               TEXT NOT NULL DEFAULT '',
    call_enabled                INTEGER NOT NULL DEFAULT 1,
    phone_fallback_enabled      INTEGER NOT NULL DEFAULT 0,
    phone_fallback_wait_seconds INTEGER NOT NULL DEFAULT 600,
    phone_enc                   BLOB,
    phone_last4                 TEXT NOT NULL DEFAULT '',
    created_at                  INTEGER NOT NULL,
    updated_at                  INTEGER NOT NULL
);

CREATE TABLE vehicle_member (
    vehicle_id TEXT NOT NULL REFERENCES vehicle(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES user(id) ON DELETE CASCADE,
    role       TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (vehicle_id, user_id)
);
CREATE INDEX vehicle_member_user ON vehicle_member(user_id);

CREATE TABLE qr_code (
    id         TEXT PRIMARY KEY,
    code       TEXT NOT NULL UNIQUE,
    vehicle_id TEXT NOT NULL REFERENCES vehicle(id) ON DELETE CASCADE,
    status     TEXT NOT NULL DEFAULT 'active',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX qr_code_vehicle ON qr_code(vehicle_id, status);

CREATE TABLE contact_request (
    id                     TEXT PRIMARY KEY,
    vehicle_id             TEXT NOT NULL REFERENCES vehicle(id) ON DELETE CASCADE,
    code                   TEXT NOT NULL,
    reason                 TEXT NOT NULL,
    message                TEXT NOT NULL DEFAULT '',
    status                 TEXT NOT NULL DEFAULT 'pending',
    visitor_token_hash     TEXT NOT NULL,
    requester_ip           TEXT NOT NULL DEFAULT '',
    strategy               TEXT NOT NULL,
    nudge_count            INTEGER NOT NULL DEFAULT 0,
    last_nudged_at         INTEGER,
    phone_stage_started_at INTEGER,
    created_at             INTEGER NOT NULL,
    updated_at             INTEGER NOT NULL,
    replied_at             INTEGER,
    closed_at              INTEGER
);
CREATE INDEX contact_request_vehicle ON contact_request(vehicle_id, status);
CREATE INDEX contact_request_created ON contact_request(created_at);

CREATE TABLE message (
    id         TEXT PRIMARY KEY,
    request_id TEXT NOT NULL REFERENCES contact_request(id) ON DELETE CASCADE,
    sender     TEXT NOT NULL,
    content    TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX message_request ON message(request_id, created_at);

CREATE TABLE job (
    id           TEXT PRIMARY KEY,
    type         TEXT NOT NULL,
    payload      TEXT NOT NULL DEFAULT '{}',
    idem_key     TEXT UNIQUE,
    status       TEXT NOT NULL DEFAULT 'pending',
    run_at       INTEGER NOT NULL,
    attempts     INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 5,
    last_error   TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
);
CREATE INDEX job_due ON job(status, run_at);

CREATE TABLE notify_log (
    id         TEXT PRIMARY KEY,
    request_id TEXT NOT NULL DEFAULT '',
    user_id    TEXT NOT NULL DEFAULT '',
    channel    TEXT NOT NULL,
    status     TEXT NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL
);
CREATE INDEX notify_log_created ON notify_log(created_at);

CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
