-- 0002_daily_activity_char_count.sql: Track full daily UTF-8 text length in
-- daily_activity so the 52-week Activity Atlas heatmap weights days by text volume
-- rather than raw message count. Derived/rebuildable from canonical messages.

ALTER TABLE daily_activity ADD COLUMN char_count INTEGER NOT NULL DEFAULT 0;

UPDATE daily_activity
SET char_count = COALESCE((
    SELECT SUM(LENGTH(m.body))
    FROM messages m
    WHERE m.conversation_id = daily_activity.conversation_id
      AND m.local_date = daily_activity.local_date
), 0);
