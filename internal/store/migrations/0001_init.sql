-- 0001_init.sql: Canonical Cuimhne encrypted SQLCipher + FTS5 schema.
-- Applied migrations are immutable.

CREATE TABLE sources (
    id              TEXT PRIMARY KEY,
    label           TEXT NOT NULL,          -- e.g. "Windows Desktop", "MacBook Pro"
    source_type     TEXT NOT NULL,          -- 'signal_desktop' | 'imported_archive'
    os_platform     TEXT NOT NULL,          -- 'windows' | 'macos' | 'linux' | 'unknown'
    last_synced_at  INTEGER NOT NULL,       -- Unix ms
    message_count   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE contacts (
    id              TEXT PRIMARY KEY,
    signal_uuid     TEXT UNIQUE,
    phone_e164      TEXT,
    profile_name    TEXT NOT NULL DEFAULT '',
    custom_alias    TEXT NOT NULL DEFAULT '',
    is_group        INTEGER NOT NULL DEFAULT 0,
    avatar_sha256   TEXT,
    created_at      INTEGER NOT NULL
);

CREATE TABLE conversations (
    id              TEXT PRIMARY KEY,
    contact_id      TEXT NOT NULL REFERENCES contacts(id),
    title           TEXT NOT NULL,
    is_group        INTEGER NOT NULL DEFAULT 0,
    first_msg_at    INTEGER,
    last_msg_at     INTEGER,
    message_count   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE messages (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    sender_id       TEXT REFERENCES contacts(id),
    source_id       TEXT NOT NULL REFERENCES sources(id),
    sent_at_ms      INTEGER NOT NULL,
    local_date      TEXT NOT NULL,          -- 'YYYY-MM-DD' in user's local timezone for heatmap
    local_hour      INTEGER NOT NULL,       -- 0..23 for 24h scrubber
    is_outgoing     INTEGER NOT NULL DEFAULT 0,
    body            TEXT NOT NULL DEFAULT '',
    quote_msg_id    INTEGER REFERENCES messages(id) ON DELETE SET NULL,
    dedup_hash      TEXT NOT NULL UNIQUE,   -- SHA256(conversation_key | sender_key | sent_at_ms | body)
    created_at      INTEGER NOT NULL
);

CREATE INDEX idx_messages_conv_time ON messages(conversation_id, sent_at_ms);
CREATE INDEX idx_messages_conv_date ON messages(conversation_id, local_date);
CREATE INDEX idx_messages_date      ON messages(local_date);
CREATE INDEX idx_messages_source    ON messages(source_id);

CREATE TABLE attachments (
    id              TEXT PRIMARY KEY,
    message_id      INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    file_name       TEXT NOT NULL DEFAULT '',
    mime_type       TEXT NOT NULL DEFAULT '',
    size_bytes      INTEGER NOT NULL DEFAULT 0,
    sha256          TEXT NOT NULL,
    width           INTEGER,
    height          INTEGER,
    duration_ms     INTEGER
);

CREATE INDEX idx_attachments_msg ON attachments(message_id);
CREATE INDEX idx_attachments_sha ON attachments(sha256);

CREATE TABLE daily_activity (
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    local_date      TEXT NOT NULL,          -- 'YYYY-MM-DD'
    message_count   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (conversation_id, local_date)
);

CREATE VIRTUAL TABLE messages_fts USING fts5(
    body,
    content='messages',
    content_rowid='id',
    tokenize='unicode61'
);
