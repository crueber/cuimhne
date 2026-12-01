-- Cuimhne schema migration 0004:
-- 1. Index sources by (source_type, label, os_platform) so repeated local
--    Signal Desktop syncs update their existing source row instead of creating duplicates.
-- 2. Trigger post-migration reconciliation in store.openDBFileWithMasterKey to
--    merge duplicate signal_desktop sources and upgrade/deduplicate any legacy
--    NUL-delimited dedup_hash rows created prior to length-framed dedup hashing.

CREATE INDEX IF NOT EXISTS idx_sources_type_label_os
    ON sources(source_type, label, os_platform);
