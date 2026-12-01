-- Cuimhne schema migration 0003:
-- 1. message_sources join table so deduplicated messages retain multi-source provenance.
-- 2. Unique natural key (message_id, sha256) on attachments for idempotent media backfilling.
-- 3. message_links index table so ListLinks and has:link avoid unanchored full-body LIKE scans.

CREATE TABLE IF NOT EXISTS message_sources (
    message_id INTEGER NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    source_id  TEXT    NOT NULL REFERENCES sources(id)  ON DELETE CASCADE,
    seen_at    INTEGER NOT NULL,
    PRIMARY KEY (message_id, source_id)
);
CREATE INDEX IF NOT EXISTS idx_message_sources_source ON message_sources(source_id);

INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at)
SELECT id, source_id, created_at FROM messages;

DELETE FROM attachments
WHERE rowid NOT IN (
    SELECT MIN(rowid) FROM attachments GROUP BY message_id, sha256
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_attachments_msg_sha ON attachments(message_id, sha256);

CREATE TABLE IF NOT EXISTS message_links (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id      INTEGER NOT NULL REFERENCES messages(id)      ON DELETE CASCADE,
    conversation_id TEXT    NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    sent_at_ms      INTEGER NOT NULL,
    local_date      TEXT    NOT NULL,
    url             TEXT    NOT NULL,
    snippet         TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_message_links_conv_date ON message_links(conversation_id, sent_at_ms DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_message_links_date      ON message_links(local_date, sent_at_ms DESC);
CREATE INDEX IF NOT EXISTS idx_message_links_msg       ON message_links(message_id);
