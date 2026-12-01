package store

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tbvdm/sigtop/sqlcipher"
)

var urlRegex = regexp.MustCompile(`https?://[^\s<>"'\)\]]+`)

// bindStmt binds 1-indexed positional parameters, finalizing stmt on any bind error
// so parameter-binding failures are never silently swallowed. Callers must NOT pair
// bindStmt with `defer stmt.Finalize()` because sqlcipher.Stmt.Finalize is not
// idempotent; callers finalize stmt once on the success path.
func bindStmt(stmt *sqlcipher.Stmt, args ...any) error {
	for i, arg := range args {
		if err := stmt.Bind(i+1, arg); err != nil {
			_ = stmt.Finalize()
			return fmt.Errorf("bind parameter %d: %w", i+1, err)
		}
	}
	return nil
}

// UpsertSource creates or updates a sync/import source record.
// For local Signal Desktop syncs (source_type="signal_desktop") without an explicit ID,
// reuses any existing source matching (source_type, label, os_platform) so repeated
// "Sync Now" runs update the existing entry instead of creating duplicate Loaded Archives.
func (s *Store) UpsertSource(src Source) (Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Source{}, errors.New("store is closed")
	}
	if src.LastSyncedAt == 0 {
		src.LastSyncedAt = time.Now().UTC().UnixMilli()
	}
	if src.OSPlatform == "" {
		src.OSPlatform = "unknown"
	}
	if src.ID == "" && src.SourceType == "signal_desktop" && strings.TrimSpace(src.Label) != "" {
		q, _, qErr := s.db.Prepare(`
			SELECT id FROM sources
			WHERE source_type = ? AND label = ? AND os_platform = ?
			ORDER BY last_synced_at DESC, id DESC
			LIMIT 1
		`)
		if qErr != nil {
			return Source{}, qErr
		}
		if err := bindStmt(q, src.SourceType, src.Label, src.OSPlatform); err != nil {
			return Source{}, err
		}
		if q.Step() {
			src.ID = q.ColumnText(0)
		}
		if err := q.Finalize(); err != nil {
			return Source{}, err
		}
	}
	if src.ID == "" {
		src.ID = NewULID()
	}
	stmt, _, err := s.db.Prepare(`
		INSERT INTO sources (id, label, source_type, os_platform, last_synced_at, message_count)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			label = excluded.label,
			source_type = excluded.source_type,
			os_platform = excluded.os_platform,
			last_synced_at = excluded.last_synced_at
	`)
	if err != nil {
		return Source{}, err
	}
	if err := bindStmt(stmt, src.ID, src.Label, src.SourceType, src.OSPlatform, src.LastSyncedAt, src.MessageCount); err != nil {
		return Source{}, err
	}
	stmt.Step()
	if err := stmt.Finalize(); err != nil {
		return Source{}, err
	}
	return src, nil
}

// ListSources returns all recorded sync sources ordered by most recently synced.
func (s *Store) ListSources() ([]Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("store is closed")
	}
	stmt, _, err := s.db.Prepare(`
		SELECT id, label, source_type, os_platform, last_synced_at, message_count
		FROM sources
		ORDER BY last_synced_at DESC, label ASC
	`)
	if err != nil {
		return nil, err
	}
	var out []Source
	for stmt.Step() {
		out = append(out, Source{
			ID:           stmt.ColumnText(0),
			Label:        stmt.ColumnText(1),
			SourceType:   stmt.ColumnText(2),
			OSPlatform:   stmt.ColumnText(3),
			LastSyncedAt: stmt.ColumnInt64(4),
			MessageCount: stmt.ColumnInt(5),
		})
	}
	if err := stmt.Finalize(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Source{}
	}
	return out, nil
}

// DeleteSource deletes a source and all messages ingested from that source,
// removes empty conversations, rebuilds derived indexes, and prunes orphan blobs.
func (s *Store) DeleteSource(sourceID string) (prunedBlobs int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("store is closed")
	}
	if strings.TrimSpace(sourceID) == "" {
		return 0, ErrNotFound
	}

	if err := s.db.Exec("BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	rollback := func(e error) (int, error) {
		_ = s.db.Exec("ROLLBACK")
		return 0, e
	}

	// Verify source exists.
	chk, _, err := s.db.Prepare("SELECT 1 FROM sources WHERE id = ?")
	if err != nil {
		return rollback(err)
	}
	if err := bindStmt(chk, sourceID); err != nil {
		return rollback(err)
	}
	exists := chk.Step()
	if err := chk.Finalize(); err != nil {
		return rollback(err)
	}
	if !exists {
		return rollback(ErrNotFound)
	}

	// Delete only this source's provenance rows first.
	if err := s.execBound("DELETE FROM message_sources WHERE source_id = ?", sourceID); err != nil {
		return rollback(err)
	}

	// Reassign messages.source_id for any message that is still referenced by another source.
	if err := s.execBound(`
		UPDATE messages
		SET source_id = (
			SELECT ms.source_id FROM message_sources ms
			WHERE ms.message_id = messages.id
			LIMIT 1
		)
		WHERE source_id = ?
		  AND EXISTS (SELECT 1 FROM message_sources ms WHERE ms.message_id = messages.id)
	`, sourceID); err != nil {
		return rollback(err)
	}

	// Find messages that now have zero remaining sources.
	type orphanMsg struct {
		id        int64
		convID    string
		localDate string
		body      string
	}
	var orphans []orphanMsg
	affectedConvs := make(map[string]bool)
	affectedDays := make(map[[2]string]bool)
	qOrph, _, err := s.db.Prepare(`
		SELECT id, conversation_id, local_date, body
		FROM messages
		WHERE source_id = ?
		   OR id NOT IN (SELECT message_id FROM message_sources)
	`)
	if err != nil {
		return rollback(err)
	}
	if err := bindStmt(qOrph, sourceID); err != nil {
		return rollback(err)
	}
	for qOrph.Step() {
		o := orphanMsg{
			id:        qOrph.ColumnInt64(0),
			convID:    qOrph.ColumnText(1),
			localDate: qOrph.ColumnText(2),
			body:      qOrph.ColumnText(3),
		}
		orphans = append(orphans, o)
		affectedConvs[o.convID] = true
		affectedDays[[2]string{o.convID, o.localDate}] = true
	}
	if err := qOrph.Finalize(); err != nil {
		return rollback(err)
	}

	// Incrementally remove only orphan messages from external-content FTS5 (no full-vault rebuild).
	for _, o := range orphans {
		if err := s.execBound("INSERT INTO messages_fts(messages_fts, rowid, body) VALUES ('delete', ?, ?)", o.id, o.body); err != nil {
			return rollback(err)
		}
		if err := s.execBound("DELETE FROM messages WHERE id = ?", o.id); err != nil {
			return rollback(err)
		}
	}

	// Delete the source itself.
	if err := s.execBound("DELETE FROM sources WHERE id = ?", sourceID); err != nil {
		return rollback(err)
	}

	// Recompute only affected (conversation_id, local_date) daily_activity buckets.
	for pair := range affectedDays {
		convID, localDate := pair[0], pair[1]
		if err := s.execBound("DELETE FROM daily_activity WHERE conversation_id = ? AND local_date = ?", convID, localDate); err != nil {
			return rollback(err)
		}
		if err := s.execBound(`
			INSERT INTO daily_activity (conversation_id, local_date, message_count, char_count)
			SELECT conversation_id, local_date, COUNT(*), COALESCE(SUM(LENGTH(body)), 0)
			FROM messages
			WHERE conversation_id = ? AND local_date = ?
			GROUP BY conversation_id, local_date
		`, convID, localDate); err != nil {
			return rollback(err)
		}
	}

	// Update stats for affected conversations and remove conversations that now have zero messages.
	for convID := range affectedConvs {
		cnt, err := s.querySingleInt64("SELECT COUNT(*) FROM messages WHERE conversation_id = ?", convID)
		if err != nil {
			return rollback(err)
		}
		if cnt == 0 {
			if err := s.execBound("DELETE FROM conversations WHERE id = ?", convID); err != nil {
				return rollback(err)
			}
		} else {
			if err := s.execBound(`
				UPDATE conversations SET
					first_msg_at  = (SELECT MIN(sent_at_ms) FROM messages m WHERE m.conversation_id = conversations.id),
					last_msg_at   = (SELECT MAX(sent_at_ms) FROM messages m WHERE m.conversation_id = conversations.id),
					message_count = (SELECT COUNT(*) FROM messages m WHERE m.conversation_id = conversations.id)
				WHERE id = ?
			`, convID); err != nil {
				return rollback(err)
			}
		}
	}

	// Keep remaining sources' message_count aligned with message_sources provenance.
	if err := s.db.Exec(`
		UPDATE sources SET
			message_count = (SELECT COUNT(*) FROM message_sources ms WHERE ms.source_id = sources.id)
	`); err != nil {
		return rollback(err)
	}

	if err := s.db.Exec("COMMIT"); err != nil {
		return rollback(err)
	}

	_ = s.updateMessageCountHintLocked()
	return s.pruneOrphanBlobsLocked()
}

// UpsertContact creates or updates a normalized person or group contact.
func (s *Store) UpsertContact(c Contact) (Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Contact{}, errors.New("store is closed")
	}
	return s.upsertContactLocked(c)
}

func (s *Store) upsertContactLocked(c Contact) (Contact, error) {
	if c.CreatedAt == 0 {
		c.CreatedAt = time.Now().UTC().UnixMilli()
	}
	// Resolve existing contact across machines and export formats:
	// 1) exact signal_uuid, 2) phone_e164 for 1:1 contacts, 3) exact group title for groups.
	var existingID, existingUUID string
	if c.SignalUUID != "" {
		q, _, err := s.db.Prepare("SELECT id, COALESCE(signal_uuid, '') FROM contacts WHERE signal_uuid = ?")
		if err != nil {
			return Contact{}, err
		}
		if err := bindStmt(q, c.SignalUUID); err != nil {
			return Contact{}, err
		}
		if q.Step() {
			existingID = q.ColumnText(0)
			existingUUID = q.ColumnText(1)
		}
		if err := q.Finalize(); err != nil {
			return Contact{}, err
		}
	}
	if existingID == "" && !c.IsGroup && c.PhoneE164 != "" {
		q, _, err := s.db.Prepare("SELECT id, COALESCE(signal_uuid, '') FROM contacts WHERE phone_e164 = ? AND is_group = 0 LIMIT 1")
		if err != nil {
			return Contact{}, err
		}
		if err := bindStmt(q, c.PhoneE164); err != nil {
			return Contact{}, err
		}
		if q.Step() {
			existingID = q.ColumnText(0)
			existingUUID = q.ColumnText(1)
		}
		if err := q.Finalize(); err != nil {
			return Contact{}, err
		}
	}
	isNameOnlyKey := c.SignalUUID == "" || c.SignalUUID == "conv:"+strings.ToLower(strings.TrimSpace(c.ProfileName))
	if existingID == "" && c.IsGroup && isNameOnlyKey && strings.TrimSpace(c.ProfileName) != "" {
		q, _, err := s.db.Prepare("SELECT id, COALESCE(signal_uuid, '') FROM contacts WHERE is_group = 1 AND LOWER(profile_name) = LOWER(?) LIMIT 1")
		if err != nil {
			return Contact{}, err
		}
		if err := bindStmt(q, strings.TrimSpace(c.ProfileName)); err != nil {
			return Contact{}, err
		}
		if q.Step() {
			existingID = q.ColumnText(0)
			existingUUID = q.ColumnText(1)
		}
		if err := q.Finalize(); err != nil {
			return Contact{}, err
		}
	}
	// When an export only knows a 1:1 contact/group-sender by display name (conv:<name>),
	// reconcile against an existing 1:1 contact ONLY when the lowercase display name is unique.
	if existingID == "" && !c.IsGroup && c.PhoneE164 == "" && isNameOnlyKey && strings.TrimSpace(c.ProfileName) != "" {
		q, _, err := s.db.Prepare("SELECT id, COALESCE(signal_uuid, '') FROM contacts WHERE is_group = 0 AND LOWER(profile_name) = LOWER(?) LIMIT 2")
		if err != nil {
			return Contact{}, err
		}
		if err := bindStmt(q, strings.TrimSpace(c.ProfileName)); err != nil {
			return Contact{}, err
		}
		var candID, candUUID string
		matches := 0
		for q.Step() {
			matches++
			if matches == 1 {
				candID = q.ColumnText(0)
				candUUID = q.ColumnText(1)
			}
		}
		if err := q.Finalize(); err != nil {
			return Contact{}, err
		}
		if matches == 1 {
			existingID = candID
			existingUUID = candUUID
		}
	}
	if existingID != "" {
		c.ID = existingID
		if existingUUID != "" {
			c.SignalUUID = existingUUID
		}
	}
	if c.ID == "" {
		c.ID = NewULID()
	}

	var uuidVal any
	if c.SignalUUID != "" {
		uuidVal = c.SignalUUID
	}
	var phoneVal any
	if c.PhoneE164 != "" {
		phoneVal = c.PhoneE164
	}
	var avatarVal any
	if c.AvatarSHA256 != "" {
		avatarVal = c.AvatarSHA256
	}
	isGroupInt := 0
	if c.IsGroup {
		isGroupInt = 1
	}

	stmt, _, err := s.db.Prepare(`
		INSERT INTO contacts (id, signal_uuid, phone_e164, profile_name, custom_alias, is_group, avatar_sha256, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			phone_e164    = COALESCE(contacts.phone_e164, excluded.phone_e164),
			profile_name  = CASE
				WHEN contacts.profile_name NOT IN ('', 'Unknown Contact') THEN contacts.profile_name
				WHEN excluded.profile_name != '' THEN excluded.profile_name
				ELSE contacts.profile_name
			END,
			custom_alias  = CASE WHEN excluded.custom_alias != '' THEN excluded.custom_alias ELSE contacts.custom_alias END,
			is_group      = CASE WHEN contacts.is_group = 1 OR excluded.signal_uuid LIKE 'group:%' THEN 1 ELSE 0 END,
			avatar_sha256 = COALESCE(contacts.avatar_sha256, excluded.avatar_sha256)
	`)
	if err != nil {
		return Contact{}, err
	}
	if err := bindStmt(stmt, c.ID, uuidVal, phoneVal, c.ProfileName, c.CustomAlias, isGroupInt, avatarVal, c.CreatedAt); err != nil {
		return Contact{}, err
	}
	stmt.Step()
	if err := stmt.Finalize(); err != nil {
		return Contact{}, err
	}
	// Reload canonical stored profile_name/is_group when updating an existing contact so callers
	// never observe a downgraded filename or flipped classification.
	if existingID != "" {
		q, _, qErr := s.db.Prepare("SELECT profile_name, is_group FROM contacts WHERE id = ?")
		if qErr == nil {
			if err := bindStmt(q, c.ID); err == nil {
				if q.Step() {
					c.ProfileName = q.ColumnText(0)
					c.IsGroup = q.ColumnInt(1) != 0
				}
				_ = q.Finalize()
			}
		}
	}
	return c, nil
}

// UpsertConversation creates or updates a conversation thread.
func (s *Store) UpsertConversation(id, contactID, title string, isGroup bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errors.New("store is closed")
	}
	return s.upsertConversationLocked(id, contactID, title, isGroup)
}

func (s *Store) upsertConversationLocked(id, contactID, title string, isGroup bool) (string, error) {
	// Reuse existing conversation for the same contact_id to merge multi-machine histories.
	if id == "" {
		q, _, err := s.db.Prepare("SELECT id FROM conversations WHERE contact_id = ?")
		if err != nil {
			return "", err
		}
		if err := bindStmt(q, contactID); err != nil {
			return "", err
		}
		if q.Step() {
			id = q.ColumnText(0)
		}
		if err := q.Finalize(); err != nil {
			return "", err
		}
	}
	if id == "" {
		id = NewULID()
	}
	isGroupInt := 0
	if isGroup {
		isGroupInt = 1
	}
	stmt, _, err := s.db.Prepare(`
		INSERT INTO conversations (id, contact_id, title, is_group)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title    = CASE
				WHEN conversations.title NOT IN ('', 'Unknown Contact') THEN conversations.title
				WHEN excluded.title != '' THEN excluded.title
				ELSE conversations.title
			END,
			is_group = CASE
				WHEN conversations.is_group = 1 THEN 1
				WHEN excluded.is_group = 1 AND EXISTS(SELECT 1 FROM contacts WHERE id = conversations.contact_id AND signal_uuid LIKE 'group:%') THEN 1
				ELSE 0
			END
	`)
	if err != nil {
		return "", err
	}
	if err := bindStmt(stmt, id, contactID, title, isGroupInt); err != nil {
		return "", err
	}
	stmt.Step()
	if err := stmt.Finalize(); err != nil {
		return "", err
	}
	return id, nil
}

// InsertMessagesBatch inserts a batch of normalized messages inside a single short
// transaction, deduplicating idempotently by dedup_hash and keeping daily_activity,
// messages_fts, conversations, and sources consistent.
func (s *Store) InsertMessagesBatch(sourceID string, msgs []IncomingMessage) (inserted, skipped int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, 0, errors.New("store is closed")
	}
	if len(msgs) == 0 {
		return 0, 0, nil
	}

	if err := s.db.Exec("BEGIN IMMEDIATE"); err != nil {
		return 0, 0, err
	}
	rollback := func(e error) (int, int, error) {
		_ = s.db.Exec("ROLLBACK")
		return 0, 0, e
	}

	nowMs := time.Now().UTC().UnixMilli()
	for i := range msgs {
		m := &msgs[i]
		localDate := m.LocalDate
		localHour := m.LocalHour
		if localDate == "" {
			t := time.UnixMilli(m.SentAtMs).Local()
			localDate = t.Format("2006-01-02")
			localHour = t.Hour()
		}
		// Always recompute dedup_hash from canonical fields in the store so untrusted
		// callers or imported data cannot forge collisions or bypass deduplication.
		convKey := m.ConversationKey
		if convKey == "" {
			convKey = m.ConversationID
		}
		senderKey := m.SenderKey
		if senderKey == "" {
			senderKey = m.SenderID
		}
		dedup := ComputeDedupHash(convKey, senderKey, m.SentAtMs, m.Body)
		legacyDedup := computeLegacyDedupHash(convKey, senderKey, m.SentAtMs, m.Body)

		// If an existing row still carries the legacy NUL-delimited dedup_hash, upgrade it
		// in place to the canonical hash (or merge provenance/attachments into it) instead
		// of inserting a duplicate row.
		existingLegacyID, err := s.querySingleInt64("SELECT COALESCE((SELECT id FROM messages WHERE dedup_hash = ? LIMIT 1), 0)", legacyDedup)
		if err != nil {
			return rollback(err)
		}
		if existingLegacyID > 0 {
			existingCanonicalID, err := s.querySingleInt64("SELECT COALESCE((SELECT id FROM messages WHERE dedup_hash = ? LIMIT 1), 0)", dedup)
			if err != nil {
				return rollback(err)
			}
			targetID := existingCanonicalID
			if targetID == 0 {
				if err := s.execBound("UPDATE messages SET dedup_hash = ? WHERE id = ?", dedup, existingLegacyID); err != nil {
					return rollback(err)
				}
				targetID = existingLegacyID
			}
			skipped++
			if err := s.execBound(`
				INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at)
				VALUES (?, ?, ?)
			`, targetID, sourceID, nowMs); err != nil {
				return rollback(err)
			}
			for _, att := range m.Attachments {
				if err := s.insertAttachmentInTx(targetID, att); err != nil {
					return rollback(err)
				}
			}
			continue
		}

		rowInserted, msgID, err := s.insertSingleMessageInTx(sourceID, m, localDate, localHour, dedup, nowMs)
		if err != nil {
			return rollback(err)
		}
		if !rowInserted {
			skipped++
			// Record multi-source provenance and backfill any attachments that were absent
			// when the message was first ingested from a text-only source.
			if msgID == 0 {
				msgID, err = s.querySingleInt64("SELECT id FROM messages WHERE dedup_hash = ?", dedup)
				if err != nil {
					return rollback(err)
				}
			}
			if msgID > 0 {
				if err := s.execBound(`
					INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at)
					VALUES (?, ?, ?)
				`, msgID, sourceID, nowMs); err != nil {
					return rollback(err)
				}
				for _, att := range m.Attachments {
					if err := s.insertAttachmentInTx(msgID, att); err != nil {
						return rollback(err)
					}
				}
			}
			continue
		}
		inserted++

		if err := s.execBound(`
			INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at)
			VALUES (?, ?, ?)
		`, msgID, sourceID, nowMs); err != nil {
			return rollback(err)
		}
		if err := s.insertMessageLinksInTx(msgID, m.ConversationID, m.SentAtMs, localDate, m.Body); err != nil {
			return rollback(err)
		}
		for _, att := range m.Attachments {
			if err := s.insertAttachmentInTx(msgID, att); err != nil {
				return rollback(err)
			}
		}
	}

	// Update source message_count from message_sources so provenance counts stay accurate.
	if err := s.execBound(`
		UPDATE sources
		SET message_count = (SELECT COUNT(*) FROM message_sources ms WHERE ms.source_id = sources.id),
		    last_synced_at = ?
		WHERE id = ?
	`, nowMs, sourceID); err != nil {
		return rollback(err)
	}

	if err := s.db.Exec("COMMIT"); err != nil {
		return rollback(err)
	}

	if inserted > 0 {
		_ = s.updateMessageCountHintLocked()
	}
	return inserted, skipped, nil
}

func (s *Store) insertSingleMessageInTx(sourceID string, m *IncomingMessage, localDate string, localHour int, dedup string, nowMs int64) (bool, int64, error) {
	// Use ON CONFLICT(dedup_hash) DO NOTHING instead of INSERT OR IGNORE so genuine
	// FK / NOT NULL constraint violations surface as errors instead of silent skips.
	stmt, _, err := s.db.Prepare(`
		INSERT INTO messages (
			conversation_id, sender_id, source_id, sent_at_ms,
			local_date, local_hour, is_outgoing, body, quote_msg_id, dedup_hash, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(dedup_hash) DO NOTHING
	`)
	if err != nil {
		return false, 0, err
	}
	var senderVal any
	if m.SenderID != "" {
		senderVal = m.SenderID
	}
	var quoteVal any
	if m.QuoteMsgID > 0 {
		quoteVal = m.QuoteMsgID
	}
	outgoingInt := 0
	if m.IsOutgoing {
		outgoingInt = 1
	}
	if err := bindStmt(stmt, m.ConversationID, senderVal, sourceID, m.SentAtMs, localDate, localHour, outgoingInt, m.Body, quoteVal, dedup, nowMs); err != nil {
		return false, 0, err
	}
	stmt.Step()
	if err := stmt.Finalize(); err != nil {
		return false, 0, err
	}

	changes, err := s.querySingleInt64("SELECT changes()")
	if err != nil {
		return false, 0, err
	}
	if changes == 0 {
		return false, 0, nil
	}

	msgID, err := s.querySingleInt64("SELECT last_insert_rowid()")
	if err != nil {
		return false, 0, err
	}

	if err := s.execBound("INSERT INTO messages_fts(rowid, body) VALUES (?, ?)", msgID, m.Body); err != nil {
		return false, 0, err
	}
	charLen := utf8.RuneCountInString(m.Body)
	if err := s.execBound(`
		INSERT INTO daily_activity(conversation_id, local_date, message_count, char_count)
		VALUES (?, ?, 1, ?)
		ON CONFLICT(conversation_id, local_date) DO UPDATE SET
			message_count = daily_activity.message_count + 1,
			char_count    = daily_activity.char_count + excluded.char_count
	`, m.ConversationID, localDate, charLen); err != nil {
		return false, 0, err
	}
	if err := s.execBound(`
		UPDATE conversations SET
			first_msg_at  = CASE WHEN first_msg_at IS NULL OR ? < first_msg_at THEN ? ELSE first_msg_at END,
			last_msg_at   = CASE WHEN last_msg_at IS NULL OR ? > last_msg_at THEN ? ELSE last_msg_at END,
			message_count = message_count + 1
		WHERE id = ?
	`, m.SentAtMs, m.SentAtMs, m.SentAtMs, m.SentAtMs, m.ConversationID); err != nil {
		return false, 0, err
	}

	return true, msgID, nil
}

func (s *Store) insertAttachmentInTx(msgID int64, att IncomingAttachment) error {
	var widthVal, heightVal, durVal any
	if att.Width > 0 {
		widthVal = att.Width
	}
	if att.Height > 0 {
		heightVal = att.Height
	}
	if att.DurationMs > 0 {
		durVal = att.DurationMs
	}
	return s.execBound(`
		INSERT INTO attachments (id, message_id, file_name, mime_type, size_bytes, sha256, width, height, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(message_id, sha256) DO NOTHING
	`, NewULID(), msgID, att.FileName, att.MimeType, att.SizeBytes, att.SHA256, widthVal, heightVal, durVal)
}

func truncateLinkSnippet(body string, maxRunes int) string {
	body = strings.TrimSpace(body)
	if utf8.RuneCountInString(body) <= maxRunes {
		return body
	}
	runes := []rune(body)
	return string(runes[:maxRunes]) + "…"
}

func (s *Store) insertMessageLinksInTx(msgID int64, convID string, sentAtMs int64, localDate, body string) error {
	if !strings.Contains(body, "http://") && !strings.Contains(body, "https://") {
		return nil
	}
	urls := urlRegex.FindAllString(body, -1)
	if len(urls) == 0 {
		return nil
	}
	snippet := truncateLinkSnippet(body, 280)
	for _, u := range urls {
		u = strings.TrimRight(u, ".,;:!?")
		if u == "" {
			continue
		}
		if err := s.execBound(`
			INSERT INTO message_links (message_id, conversation_id, sent_at_ms, local_date, url, snippet)
			VALUES (?, ?, ?, ?, ?, ?)
		`, msgID, convID, sentAtMs, localDate, u, snippet); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) backfillMessageLinksLocked() error {
	if err := s.db.Exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := s.backfillMessageLinksInTxLocked(); err != nil {
		_ = s.db.Exec("ROLLBACK")
		return err
	}
	if err := s.db.Exec("COMMIT"); err != nil {
		_ = s.db.Exec("ROLLBACK")
		return err
	}
	return nil
}

func (s *Store) backfillMessageLinksInTxLocked() error {
	if err := s.db.Exec("DELETE FROM message_links"); err != nil {
		return err
	}
	stmt, _, err := s.db.Prepare(`
		SELECT id, conversation_id, sent_at_ms, local_date, body
		FROM messages
		WHERE body LIKE '%http://%' OR body LIKE '%https://%'
	`)
	if err != nil {
		return err
	}
	type row struct {
		id        int64
		convID    string
		sentAtMs  int64
		localDate string
		body      string
	}
	var rows []row
	for stmt.Step() {
		rows = append(rows, row{
			id:        stmt.ColumnInt64(0),
			convID:    stmt.ColumnText(1),
			sentAtMs:  stmt.ColumnInt64(2),
			localDate: stmt.ColumnText(3),
			body:      stmt.ColumnText(4),
		})
	}
	if err := stmt.Finalize(); err != nil {
		return err
	}
	for _, r := range rows {
		if err := s.insertMessageLinksInTx(r.id, r.convID, r.sentAtMs, r.localDate, r.body); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) execBound(query string, args ...any) error {
	stmt, _, err := s.db.Prepare(query)
	if err != nil {
		return err
	}
	for i, arg := range args {
		if err := stmt.Bind(i+1, arg); err != nil {
			_ = stmt.Finalize()
			return err
		}
	}
	stmt.Step()
	return stmt.Finalize()
}

func (s *Store) querySingleInt64(query string, args ...any) (int64, error) {
	stmt, _, err := s.db.Prepare(query)
	if err != nil {
		return 0, err
	}
	for i, arg := range args {
		if err := stmt.Bind(i+1, arg); err != nil {
			_ = stmt.Finalize()
			return 0, err
		}
	}
	var v int64
	if stmt.Step() {
		v = stmt.ColumnInt64(0)
	}
	return v, stmt.Finalize()
}

func (s *Store) updateMessageCountHintLocked() error {
	total, err := s.querySingleInt64("SELECT COUNT(*) FROM messages")
	if err != nil {
		return err
	}
	s.meta.MessageCountHint = int(total)
	return writeVaultMetaAtomic(s.dir, &s.meta)
}

// TotalMessageCount returns the total number of canonical messages in the vault.
func (s *Store) TotalMessageCount() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("store is closed")
	}
	n, err := s.querySingleInt64("SELECT COUNT(*) FROM messages")
	return int(n), err
}

// ListConversations returns conversations matching an optional case-insensitive title filter.
func (s *Store) ListConversations(filter string) ([]ConversationSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("store is closed")
	}
	filter = strings.TrimSpace(filter)
	var (
		stmt *sqlcipher.Stmt
		err  error
	)
	if filter == "" {
		stmt, _, err = s.db.Prepare(`
			SELECT c.id, c.contact_id, c.title, c.is_group, COALESCE(ct.avatar_sha256, ''),
			       COALESCE(c.first_msg_at, 0), COALESCE(c.last_msg_at, 0), c.message_count,
			       COALESCE(ct.signal_uuid, '')
			FROM conversations c
			JOIN contacts ct ON ct.id = c.contact_id
			ORDER BY c.message_count DESC, COALESCE(c.last_msg_at, 0) DESC, c.title ASC
		`)
	} else {
		stmt, _, err = s.db.Prepare(`
			SELECT c.id, c.contact_id, c.title, c.is_group, COALESCE(ct.avatar_sha256, ''),
			       COALESCE(c.first_msg_at, 0), COALESCE(c.last_msg_at, 0), c.message_count,
			       COALESCE(ct.signal_uuid, '')
			FROM conversations c
			JOIN contacts ct ON ct.id = c.contact_id
			WHERE LOWER(c.title) LIKE LOWER(?) ESCAPE '\'
			   OR LOWER(ct.profile_name) LIKE LOWER(?) ESCAPE '\'
			   OR LOWER(ct.custom_alias) LIKE LOWER(?) ESCAPE '\'
			ORDER BY c.message_count DESC, COALESCE(c.last_msg_at, 0) DESC, c.title ASC
		`)
		if err == nil {
			like := "%" + escapeLike(filter) + "%"
			err = bindStmt(stmt, like, like, like)
		}
	}
	if err != nil {
		return nil, err
	}
	var out []ConversationSummary
	for stmt.Step() {
		out = append(out, ConversationSummary{
			ID:           stmt.ColumnText(0),
			ContactID:    stmt.ColumnText(1),
			Title:        stmt.ColumnText(2),
			IsGroup:      stmt.ColumnInt(3) != 0,
			AvatarSHA256: stmt.ColumnText(4),
			FirstMsgAt:   stmt.ColumnInt64(5),
			LastMsgAt:    stmt.ColumnInt64(6),
			MessageCount: stmt.ColumnInt(7),
			SignalUUID:   stmt.ColumnText(8),
		})
	}
	if err := stmt.Finalize(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []ConversationSummary{}
	}
	return out, nil
}

// GetYears returns sorted ascending years that have activity for conversationID (or all chats if empty).
func (s *Store) GetYears(conversationID string) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("store is closed")
	}
	var (
		stmt *sqlcipher.Stmt
		err  error
	)
	if conversationID == "" {
		stmt, _, err = s.db.Prepare("SELECT DISTINCT CAST(substr(local_date, 1, 4) AS INTEGER) AS y FROM daily_activity ORDER BY y ASC")
	} else {
		stmt, _, err = s.db.Prepare("SELECT DISTINCT CAST(substr(local_date, 1, 4) AS INTEGER) AS y FROM daily_activity WHERE conversation_id = ? ORDER BY y ASC")
		if err == nil {
			err = bindStmt(stmt, conversationID)
		}
	}
	if err != nil {
		return nil, err
	}
	var years []int
	for stmt.Step() {
		y := stmt.ColumnInt(0)
		if y > 0 {
			years = append(years, y)
		}
	}
	if err := stmt.Finalize(); err != nil {
		return nil, err
	}
	if years == nil {
		years = []int{}
	}
	return years, nil
}

// GetHeatmap returns the full-year daily message counts and UTF-8 text character
// counts from daily_activity in a single primary-key range scan.
func (s *Store) GetHeatmap(conversationID string, year int) (HeatmapData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return HeatmapData{}, errors.New("store is closed")
	}
	startDate := fmt.Sprintf("%04d-01-01", year)
	endDate := fmt.Sprintf("%04d-12-31", year)

	var (
		stmt *sqlcipher.Stmt
		err  error
	)
	if conversationID == "" {
		stmt, _, err = s.db.Prepare(`
			SELECT local_date, SUM(message_count), SUM(char_count)
			FROM daily_activity
			WHERE local_date BETWEEN ? AND ?
			GROUP BY local_date
			ORDER BY local_date ASC
		`)
		if err == nil {
			err = bindStmt(stmt, startDate, endDate)
		}
	} else {
		stmt, _, err = s.db.Prepare(`
			SELECT local_date, message_count, char_count
			FROM daily_activity
			WHERE conversation_id = ? AND local_date BETWEEN ? AND ?
			ORDER BY local_date ASC
		`)
		if err == nil {
			err = bindStmt(stmt, conversationID, startDate, endDate)
		}
	}
	if err != nil {
		return HeatmapData{}, err
	}

	days := make(map[string]int)
	dayChars := make(map[string]int)
	totalMsgs := 0
	totalChars := 0
	maxDayMsgs := 0
	maxDayChars := 0
	for stmt.Step() {
		d := stmt.ColumnText(0)
		c := stmt.ColumnInt(1)
		ch := stmt.ColumnInt(2)
		days[d] = c
		dayChars[d] = ch
		totalMsgs += c
		totalChars += ch
		if c > maxDayMsgs {
			maxDayMsgs = c
		}
		if ch > maxDayChars {
			maxDayChars = ch
		}
	}
	if err := stmt.Finalize(); err != nil {
		return HeatmapData{}, err
	}
	return HeatmapData{
		ConversationID: conversationID,
		Year:           year,
		Days:           days,
		DayChars:       dayChars,
		TotalMessages:  totalMsgs,
		TotalChars:     totalChars,
		MaxDayCount:    maxDayMsgs,
		MaxDayChars:    maxDayChars,
	}, nil
}

// GetLatestActiveDate returns the most recent YYYY-MM-DD with messages for a conversation (or all chats).
func (s *Store) GetLatestActiveDate(conversationID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errors.New("store is closed")
	}
	var (
		stmt *sqlcipher.Stmt
		err  error
	)
	if conversationID == "" {
		stmt, _, err = s.db.Prepare("SELECT MAX(local_date) FROM daily_activity")
	} else {
		stmt, _, err = s.db.Prepare("SELECT MAX(local_date) FROM daily_activity WHERE conversation_id = ?")
		if err == nil {
			err = bindStmt(stmt, conversationID)
		}
	}
	if err != nil {
		return "", err
	}
	var d string
	if stmt.Step() {
		d = stmt.ColumnText(0)
	}
	return d, stmt.Finalize()
}

// GetDayTranscript returns chronological messages and the 24-hour distribution for one day.
func (s *Store) GetDayTranscript(conversationID, localDate string, limit, offset int) (DayTranscript, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return DayTranscript{}, errors.New("store is closed")
	}
	return s.getRangeTranscriptLocked(conversationID, localDate, localDate, limit, offset, 0)
}

// GetRangeTranscript returns chronological messages and the aggregated 24-hour
// distribution across an inclusive [startDate, endDate] date range (for one
// conversation, or across all conversations when conversationID is empty).
func (s *Store) GetRangeTranscript(conversationID, startDate, endDate string, limit, offset int) (DayTranscript, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return DayTranscript{}, errors.New("store is closed")
	}
	if startDate == "" {
		return DayTranscript{ConversationID: conversationID, Messages: []Message{}}, nil
	}
	if endDate == "" {
		endDate = startDate
	}
	if endDate < startDate {
		startDate, endDate = endDate, startDate
	}
	return s.getRangeTranscriptLocked(conversationID, startDate, endDate, limit, offset, 0)
}

// GetMessageContext locates messageID and returns its day transcript centered around
// anchorMessageId so the anchor is always included even on days exceeding 500 messages.
func (s *Store) GetMessageContext(messageID int64) (DayTranscript, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return DayTranscript{}, errors.New("store is closed")
	}
	stmt, _, err := s.db.Prepare("SELECT conversation_id, local_date, sent_at_ms FROM messages WHERE id = ?")
	if err != nil {
		return DayTranscript{}, err
	}
	if err := bindStmt(stmt, messageID); err != nil {
		return DayTranscript{}, err
	}
	if !stmt.Step() {
		_ = stmt.Finalize()
		return DayTranscript{}, ErrNotFound
	}
	convID := stmt.ColumnText(0)
	localDate := stmt.ColumnText(1)
	sentAtMs := stmt.ColumnInt64(2)
	if err := stmt.Finalize(); err != nil {
		return DayTranscript{}, err
	}

	const pageSize = 500
	preceding, err := s.querySingleInt64(`
		SELECT COUNT(*) FROM messages
		WHERE conversation_id = ? AND local_date = ?
		  AND (sent_at_ms < ? OR (sent_at_ms = ? AND id < ?))
	`, convID, localDate, sentAtMs, sentAtMs, messageID)
	if err != nil {
		return DayTranscript{}, err
	}
	offset := 0
	if int(preceding) >= pageSize/2 {
		offset = int(preceding) - pageSize/2
	}
	return s.getRangeTranscriptLocked(convID, localDate, localDate, pageSize, offset, messageID)
}

func (s *Store) getRangeTranscriptLocked(conversationID, startDate, endDate string, limit, offset int, anchorID int64) (DayTranscript, error) {
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	var hourly [24]int
	totalMsgs := 0

	var (
		hStmt *sqlcipher.Stmt
		err   error
	)
	if conversationID != "" {
		hStmt, _, err = s.db.Prepare(`
			SELECT local_hour, COUNT(*)
			FROM messages
			WHERE conversation_id = ? AND local_date BETWEEN ? AND ?
			GROUP BY local_hour
		`)
		if err == nil {
			err = bindStmt(hStmt, conversationID, startDate, endDate)
		}
	} else {
		hStmt, _, err = s.db.Prepare(`
			SELECT local_hour, COUNT(*)
			FROM messages
			WHERE local_date BETWEEN ? AND ?
			GROUP BY local_hour
		`)
		if err == nil {
			err = bindStmt(hStmt, startDate, endDate)
		}
	}
	if err != nil {
		return DayTranscript{}, err
	}
	for hStmt.Step() {
		hr := hStmt.ColumnInt(0)
		cnt := hStmt.ColumnInt(1)
		if hr >= 0 && hr < 24 {
			hourly[hr] = cnt
		}
		totalMsgs += cnt
	}
	if err := hStmt.Finalize(); err != nil {
		return DayTranscript{}, err
	}

	var mStmt *sqlcipher.Stmt
	if conversationID != "" {
		mStmt, _, err = s.db.Prepare(`
			SELECT m.id, m.conversation_id, COALESCE(m.sender_id, ''),
			       COALESCE(NULLIF(ct.custom_alias, ''), NULLIF(ct.profile_name, ''), CASE WHEN m.is_outgoing = 1 THEN 'You' ELSE 'Unknown' END),
			       COALESCE(ct.avatar_sha256, ''),
			       m.source_id, m.sent_at_ms, m.local_date, m.local_hour, m.is_outgoing,
			       m.body, COALESCE(m.quote_msg_id, 0), m.dedup_hash
			FROM messages m
			LEFT JOIN contacts ct ON ct.id = m.sender_id
			WHERE m.conversation_id = ? AND m.local_date BETWEEN ? AND ?
			ORDER BY m.sent_at_ms ASC, m.id ASC
			LIMIT ? OFFSET ?
		`)
		if err == nil {
			err = bindStmt(mStmt, conversationID, startDate, endDate, limit, offset)
		}
	} else {
		mStmt, _, err = s.db.Prepare(`
			SELECT m.id, m.conversation_id, COALESCE(m.sender_id, ''),
			       COALESCE(NULLIF(ct.custom_alias, ''), NULLIF(ct.profile_name, ''), CASE WHEN m.is_outgoing = 1 THEN 'You' ELSE c.title END),
			       COALESCE(ct.avatar_sha256, ''),
			       m.source_id, m.sent_at_ms, m.local_date, m.local_hour, m.is_outgoing,
			       m.body, COALESCE(m.quote_msg_id, 0), m.dedup_hash
			FROM messages m
			JOIN conversations c ON c.id = m.conversation_id
			LEFT JOIN contacts ct ON ct.id = m.sender_id
			WHERE m.local_date BETWEEN ? AND ?
			ORDER BY m.sent_at_ms ASC, m.id ASC
			LIMIT ? OFFSET ?
		`)
		if err == nil {
			err = bindStmt(mStmt, startDate, endDate, limit, offset)
		}
	}
	if err != nil {
		return DayTranscript{}, err
	}

	var msgs []Message
	var msgIDs []int64
	for mStmt.Step() {
		msg := Message{
			ID:             mStmt.ColumnInt64(0),
			ConversationID: mStmt.ColumnText(1),
			SenderID:       mStmt.ColumnText(2),
			SenderName:     mStmt.ColumnText(3),
			SenderAvatar:   mStmt.ColumnText(4),
			SourceID:       mStmt.ColumnText(5),
			SentAtMs:       mStmt.ColumnInt64(6),
			LocalDate:      mStmt.ColumnText(7),
			LocalHour:      mStmt.ColumnInt(8),
			IsOutgoing:     mStmt.ColumnInt(9) != 0,
			Body:           mStmt.ColumnText(10),
			QuoteMsgID:     mStmt.ColumnInt64(11),
			DedupHash:      mStmt.ColumnText(12),
		}
		msgs = append(msgs, msg)
		msgIDs = append(msgIDs, msg.ID)
	}
	if err := mStmt.Finalize(); err != nil {
		return DayTranscript{}, err
	}
	if msgs == nil {
		msgs = []Message{}
	}

	attMap, err := s.loadAttachmentsByMessageIDsLocked(msgIDs)
	if err != nil {
		return DayTranscript{}, err
	}
	for i := range msgs {
		if atts := attMap[msgs[i].ID]; len(atts) > 0 {
			msgs[i].Attachments = atts
		}
	}

	outEndDate := ""
	if endDate != startDate {
		outEndDate = endDate
	}
	return DayTranscript{
		ConversationID:   conversationID,
		LocalDate:        startDate,
		EndDate:          outEndDate,
		TotalDayMessages: totalMsgs,
		HourlyCounts:     hourly,
		Messages:         msgs,
		AnchorMessageID:  anchorID,
	}, nil
}

// attachmentQueryBatchSize keeps IN (...) queries well under SQLite's SQLITE_MAX_VARIABLE_NUMBER (32766).
const attachmentQueryBatchSize = 900

func (s *Store) loadAttachmentsByMessageIDsLocked(msgIDs []int64) (map[int64][]Attachment, error) {
	res := make(map[int64][]Attachment)
	if len(msgIDs) == 0 {
		return res, nil
	}
	for start := 0; start < len(msgIDs); start += attachmentQueryBatchSize {
		end := start + attachmentQueryBatchSize
		if end > len(msgIDs) {
			end = len(msgIDs)
		}
		chunk := msgIDs[start:end]
		placeholders := make([]string, len(chunk))
		for i := range chunk {
			placeholders[i] = "?"
		}
		query := fmt.Sprintf(`
			SELECT id, message_id, file_name, mime_type, size_bytes, sha256,
			       COALESCE(width, 0), COALESCE(height, 0), COALESCE(duration_ms, 0)
			FROM attachments
			WHERE message_id IN (%s)
			ORDER BY id ASC
		`, strings.Join(placeholders, ","))
		stmt, _, err := s.db.Prepare(query)
		if err != nil {
			return nil, err
		}
		for i, id := range chunk {
			if err := stmt.Bind(i+1, id); err != nil {
				_ = stmt.Finalize()
				return nil, fmt.Errorf("bind attachment msg id: %w", err)
			}
		}
		for stmt.Step() {
			att := Attachment{
				ID:         stmt.ColumnText(0),
				MessageID:  stmt.ColumnInt64(1),
				FileName:   stmt.ColumnText(2),
				MimeType:   stmt.ColumnText(3),
				SizeBytes:  stmt.ColumnInt64(4),
				SHA256:     stmt.ColumnText(5),
				Width:      stmt.ColumnInt(6),
				Height:     stmt.ColumnInt(7),
				DurationMs: stmt.ColumnInt64(8),
			}
			res[att.MessageID] = append(res[att.MessageID], att)
		}
		if err := stmt.Finalize(); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// ListMedia returns attachments newest-first, optionally scoped by conversation and date range.
func (s *Store) ListMedia(req MediaRequest) ([]MediaItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("store is closed")
	}
	if req.Limit <= 0 || req.Limit > 1000 {
		req.Limit = 200
	}
	if req.Offset < 0 {
		req.Offset = 0
	}

	var conds []string
	var args []any
	if req.ConversationID != "" {
		conds = append(conds, "m.conversation_id = ?")
		args = append(args, req.ConversationID)
	}
	if req.StartDate != "" {
		conds = append(conds, "m.local_date >= ?")
		args = append(args, req.StartDate)
	}
	if req.EndDate != "" {
		conds = append(conds, "m.local_date <= ?")
		args = append(args, req.EndDate)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	query := fmt.Sprintf(`
		SELECT a.id, a.message_id, a.file_name, a.mime_type, a.size_bytes, a.sha256,
		       COALESCE(a.width, 0), COALESCE(a.height, 0), COALESCE(a.duration_ms, 0),
		       m.conversation_id, c.title,
		       COALESCE(NULLIF(ct.custom_alias, ''), NULLIF(ct.profile_name, ''), CASE WHEN m.is_outgoing = 1 THEN 'You' ELSE 'Unknown' END),
		       m.sent_at_ms, m.local_date
		FROM attachments a
		JOIN messages m ON m.id = a.message_id
		JOIN conversations c ON c.id = m.conversation_id
		LEFT JOIN contacts ct ON ct.id = m.sender_id
		%s
		ORDER BY m.sent_at_ms DESC, a.id DESC
		LIMIT ? OFFSET ?
	`, where)

	stmt, _, err := s.db.Prepare(query)
	if err != nil {
		return nil, err
	}
	bindArgs := append(append([]any{}, args...), req.Limit, req.Offset)
	if err := bindStmt(stmt, bindArgs...); err != nil {
		return nil, err
	}

	var out []MediaItem
	for stmt.Step() {
		localDate := stmt.ColumnText(13)
		ym := ""
		if len(localDate) >= 7 {
			ym = localDate[:7]
		}
		out = append(out, MediaItem{
			Attachment: Attachment{
				ID:         stmt.ColumnText(0),
				MessageID:  stmt.ColumnInt64(1),
				FileName:   stmt.ColumnText(2),
				MimeType:   stmt.ColumnText(3),
				SizeBytes:  stmt.ColumnInt64(4),
				SHA256:     stmt.ColumnText(5),
				Width:      stmt.ColumnInt(6),
				Height:     stmt.ColumnInt(7),
				DurationMs: stmt.ColumnInt64(8),
			},
			ConversationID:    stmt.ColumnText(9),
			ConversationTitle: stmt.ColumnText(10),
			SenderName:        stmt.ColumnText(11),
			SentAtMs:          stmt.ColumnInt64(12),
			LocalDate:         localDate,
			YearMonth:         ym,
		})
	}
	if err := stmt.Finalize(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []MediaItem{}
	}
	return out, nil
}

// ListLinks queries pre-extracted HTTP/HTTPS links from message_links, newest-first,
// avoiding full-table unanchored LIKE scans and whole-body memory copies.
func (s *Store) ListLinks(req MediaRequest) ([]LinkItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("store is closed")
	}
	if req.Limit <= 0 || req.Limit > 1000 {
		req.Limit = 200
	}
	if req.Offset < 0 {
		req.Offset = 0
	}

	var conds []string
	var args []any
	if req.ConversationID != "" {
		conds = append(conds, "ml.conversation_id = ?")
		args = append(args, req.ConversationID)
	}
	if req.StartDate != "" {
		conds = append(conds, "ml.local_date >= ?")
		args = append(args, req.StartDate)
	}
	if req.EndDate != "" {
		conds = append(conds, "ml.local_date <= ?")
		args = append(args, req.EndDate)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	query := fmt.Sprintf(`
		SELECT ml.message_id, ml.conversation_id, c.title,
		       COALESCE(NULLIF(ct.custom_alias, ''), NULLIF(ct.profile_name, ''), CASE WHEN m.is_outgoing = 1 THEN 'You' ELSE 'Unknown' END),
		       ml.sent_at_ms, ml.local_date, ml.url, ml.snippet
		FROM message_links ml
		JOIN messages m ON m.id = ml.message_id
		JOIN conversations c ON c.id = ml.conversation_id
		LEFT JOIN contacts ct ON ct.id = m.sender_id
		%s
		ORDER BY ml.sent_at_ms DESC, ml.id DESC
		LIMIT ? OFFSET ?
	`, where)

	stmt, _, err := s.db.Prepare(query)
	if err != nil {
		return nil, err
	}
	bindArgs := append(append([]any{}, args...), req.Limit, req.Offset)
	if err := bindStmt(stmt, bindArgs...); err != nil {
		return nil, err
	}

	var out []LinkItem
	for stmt.Step() {
		localDate := stmt.ColumnText(5)
		ym := ""
		if len(localDate) >= 7 {
			ym = localDate[:7]
		}
		out = append(out, LinkItem{
			MessageID:         stmt.ColumnInt64(0),
			ConversationID:    stmt.ColumnText(1),
			ConversationTitle: stmt.ColumnText(2),
			SenderName:        stmt.ColumnText(3),
			SentAtMs:          stmt.ColumnInt64(4),
			LocalDate:         localDate,
			YearMonth:         ym,
			URL:               stmt.ColumnText(6),
			Snippet:           stmt.ColumnText(7),
		})
	}
	if err := stmt.Finalize(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []LinkItem{}
	}
	return out, nil
}

// QueryExportData returns scoped conversations and messages (with attachments) for export.
func (s *Store) QueryExportData(filter ExportFilter) ([]ConversationSummary, map[string][]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, errors.New("store is closed")
	}

	var conds []string
	var args []any
	if filter.ConversationID != "" {
		conds = append(conds, "m.conversation_id = ?")
		args = append(args, filter.ConversationID)
	}
	if filter.StartDate != "" {
		conds = append(conds, "m.local_date >= ?")
		args = append(args, filter.StartDate)
	}
	if filter.EndDate != "" {
		conds = append(conds, "m.local_date <= ?")
		args = append(args, filter.EndDate)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	query := fmt.Sprintf(`
		SELECT m.id, m.conversation_id, COALESCE(m.sender_id, ''),
		       COALESCE(NULLIF(ct.custom_alias, ''), NULLIF(ct.profile_name, ''), CASE WHEN m.is_outgoing = 1 THEN 'You' ELSE 'Unknown' END),
		       COALESCE(ct.avatar_sha256, ''),
		       m.source_id, m.sent_at_ms, m.local_date, m.local_hour, m.is_outgoing,
		       m.body, COALESCE(m.quote_msg_id, 0), m.dedup_hash,
		       c.contact_id, c.title, c.is_group, COALESCE(cct.signal_uuid, '')
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		LEFT JOIN contacts cct ON cct.id = c.contact_id
		LEFT JOIN contacts ct ON ct.id = m.sender_id
		%s
		ORDER BY c.title ASC, m.sent_at_ms ASC, m.id ASC
	`, where)

	stmt, _, err := s.db.Prepare(query)
	if err != nil {
		return nil, nil, err
	}
	if err := bindStmt(stmt, args...); err != nil {
		return nil, nil, err
	}

	convMap := make(map[string]*ConversationSummary)
	msgMap := make(map[string][]Message)
	var allMsgIDs []int64

	for stmt.Step() {
		msg := Message{
			ID:             stmt.ColumnInt64(0),
			ConversationID: stmt.ColumnText(1),
			SenderID:       stmt.ColumnText(2),
			SenderName:     stmt.ColumnText(3),
			SenderAvatar:   stmt.ColumnText(4),
			SourceID:       stmt.ColumnText(5),
			SentAtMs:       stmt.ColumnInt64(6),
			LocalDate:      stmt.ColumnText(7),
			LocalHour:      stmt.ColumnInt(8),
			IsOutgoing:     stmt.ColumnInt(9) != 0,
			Body:           stmt.ColumnText(10),
			QuoteMsgID:     stmt.ColumnInt64(11),
			DedupHash:      stmt.ColumnText(12),
		}
		conv, ok := convMap[msg.ConversationID]
		if !ok {
			conv = &ConversationSummary{
				ID:         msg.ConversationID,
				ContactID:  stmt.ColumnText(13),
				Title:      stmt.ColumnText(14),
				IsGroup:    stmt.ColumnInt(15) != 0,
				SignalUUID: stmt.ColumnText(16),
				FirstMsgAt: msg.SentAtMs,
				LastMsgAt:  msg.SentAtMs,
			}
			convMap[msg.ConversationID] = conv
		}
		if msg.SentAtMs < conv.FirstMsgAt {
			conv.FirstMsgAt = msg.SentAtMs
		}
		if msg.SentAtMs > conv.LastMsgAt {
			conv.LastMsgAt = msg.SentAtMs
		}
		conv.MessageCount++
		msgMap[msg.ConversationID] = append(msgMap[msg.ConversationID], msg)
		allMsgIDs = append(allMsgIDs, msg.ID)
	}
	if err := stmt.Finalize(); err != nil {
		return nil, nil, err
	}

	attMap, err := s.loadAttachmentsByMessageIDsLocked(allMsgIDs)
	if err != nil {
		return nil, nil, err
	}
	for convID, list := range msgMap {
		for i := range list {
			if atts := attMap[list[i].ID]; len(atts) > 0 {
				list[i].Attachments = atts
			}
		}
		msgMap[convID] = list
	}

	convs := make([]ConversationSummary, 0, len(convMap))
	for _, c := range convMap {
		convs = append(convs, *c)
	}
	sort.Slice(convs, func(i, j int) bool {
		return strings.ToLower(convs[i].Title) < strings.ToLower(convs[j].Title)
	})
	return convs, msgMap, nil
}

// RebuildIndexes reconstructs daily_activity, messages_fts, conversation stats,
// and source message counts solely from canonical messages rows, after reconciling
// any duplicate signal_desktop sources or legacy NUL-delimited dedup_hash rows.
func (s *Store) RebuildIndexes() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("store is closed")
	}
	return s.reconcileLegacyDedupAndSourcesLocked()
}

func (s *Store) reconcileLegacyDedupAndSourcesLocked() error {
	if err := s.db.Exec("BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if err := s.reconcileLegacyDedupAndSourcesInTxLocked(); err != nil {
		_ = s.db.Exec("ROLLBACK")
		return err
	}
	if err := s.rebuildIndexesInTxLocked(); err != nil {
		_ = s.db.Exec("ROLLBACK")
		return err
	}
	if err := s.db.Exec("COMMIT"); err != nil {
		_ = s.db.Exec("ROLLBACK")
		return err
	}
	return s.updateMessageCountHintLocked()
}

func (s *Store) reconcileLegacyDedupAndSourcesInTxLocked() error {
	// 1. Merge duplicate signal_desktop sources sharing (source_type, label, os_platform),
	//    keeping the most recently synced ID.
	type srcRow struct {
		id, label, osPlatform string
	}
	qSrc, _, err := s.db.Prepare(`
		SELECT id, label, os_platform
		FROM sources
		WHERE source_type = 'signal_desktop'
		ORDER BY last_synced_at DESC, id DESC
	`)
	if err != nil {
		return err
	}
	keepByKey := make(map[string]string)
	var dupSources []struct{ dupID, keepID string }
	for qSrc.Step() {
		r := srcRow{id: qSrc.ColumnText(0), label: qSrc.ColumnText(1), osPlatform: qSrc.ColumnText(2)}
		key := r.label + "\x00" + r.osPlatform
		if keepID, ok := keepByKey[key]; ok {
			dupSources = append(dupSources, struct{ dupID, keepID string }{dupID: r.id, keepID: keepID})
		} else {
			keepByKey[key] = r.id
		}
	}
	if err := qSrc.Finalize(); err != nil {
		return err
	}
	for _, d := range dupSources {
		if err := s.execBound(`
			INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at)
			SELECT message_id, ?, seen_at FROM message_sources WHERE source_id = ?
		`, d.keepID, d.dupID); err != nil {
			return err
		}
		if err := s.execBound("UPDATE messages SET source_id = ? WHERE source_id = ?", d.keepID, d.dupID); err != nil {
			return err
		}
		if err := s.execBound("DELETE FROM sources WHERE id = ?", d.dupID); err != nil {
			return err
		}
	}

	// 2. Upgrade or merge legacy NUL-delimited dedup_hash rows with cryptographic certainty:
	//    only rows whose stored dedup_hash literally equals the legacy NUL hash are touched.
	type msgScan struct {
		id         int64
		convID     string
		convUUID   string
		senderID   string
		senderUUID string
		sentAtMs   int64
		isOutgoing bool
		body       string
		dedupHash  string
	}
	qMsg, _, err := s.db.Prepare(`
		SELECT m.id, m.conversation_id, COALESCE(conv_ct.signal_uuid, ''),
		       COALESCE(m.sender_id, ''), COALESCE(send_ct.signal_uuid, ''),
		       m.sent_at_ms, m.is_outgoing, m.body, m.dedup_hash
		FROM messages m
		JOIN conversations c ON c.id = m.conversation_id
		JOIN contacts conv_ct ON conv_ct.id = c.contact_id
		LEFT JOIN contacts send_ct ON send_ct.id = m.sender_id
		ORDER BY m.id ASC
	`)
	if err != nil {
		return err
	}
	var allMsgs []msgScan
	byHash := make(map[string]int64)
	for qMsg.Step() {
		ms := msgScan{
			id:         qMsg.ColumnInt64(0),
			convID:     qMsg.ColumnText(1),
			convUUID:   qMsg.ColumnText(2),
			senderID:   qMsg.ColumnText(3),
			senderUUID: qMsg.ColumnText(4),
			sentAtMs:   qMsg.ColumnInt64(5),
			isOutgoing: qMsg.ColumnInt(6) != 0,
			body:       qMsg.ColumnText(7),
			dedupHash:  qMsg.ColumnText(8),
		}
		allMsgs = append(allMsgs, ms)
		byHash[ms.dedupHash] = ms.id
	}
	if err := qMsg.Finalize(); err != nil {
		return err
	}

	for _, ms := range allMsgs {
		convKey := ms.convUUID
		if convKey == "" {
			convKey = ms.convID
		}
		var senderKey string
		if ms.isOutgoing {
			senderKey = "self"
		} else if ms.senderUUID != "" {
			senderKey = ms.senderUUID
		} else if ms.senderID != "" {
			senderKey = ms.senderID
		} else {
			senderKey = convKey
		}

		canonical := ComputeDedupHash(convKey, senderKey, ms.sentAtMs, ms.body)
		if ms.dedupHash == canonical {
			continue
		}

		// Match exact pre-v0.1.0 NUL-delimited hash (plus uppercase-ACI variant from early builds).
		isLegacy := ms.dedupHash == computeLegacyDedupHash(convKey, senderKey, ms.sentAtMs, ms.body)
		if !isLegacy && strings.HasPrefix(convKey, "aci:") {
			upperConv := "aci:" + strings.ToUpper(strings.TrimPrefix(convKey, "aci:"))
			upperSender := senderKey
			if strings.HasPrefix(senderKey, "aci:") {
				upperSender = "aci:" + strings.ToUpper(strings.TrimPrefix(senderKey, "aci:"))
			}
			isLegacy = ms.dedupHash == computeLegacyDedupHash(upperConv, upperSender, ms.sentAtMs, ms.body) ||
				ms.dedupHash == ComputeDedupHash(upperConv, upperSender, ms.sentAtMs, ms.body)
		}
		if !isLegacy {
			continue
		}

		if keepID, exists := byHash[canonical]; exists && keepID != ms.id {
			if err := s.execBound(`
				INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at)
				SELECT ?, source_id, seen_at FROM message_sources WHERE message_id = ?
			`, keepID, ms.id); err != nil {
				return err
			}
			if err := s.execBound("UPDATE OR IGNORE attachments SET message_id = ? WHERE message_id = ?", keepID, ms.id); err != nil {
				return err
			}
			if err := s.execBound("UPDATE messages SET quote_msg_id = ? WHERE quote_msg_id = ?", keepID, ms.id); err != nil {
				return err
			}
			if err := s.execBound("DELETE FROM messages WHERE id = ?", ms.id); err != nil {
				return err
			}
			delete(byHash, ms.dedupHash)
		} else {
			if err := s.execBound("UPDATE messages SET dedup_hash = ? WHERE id = ?", canonical, ms.id); err != nil {
				return err
			}
			delete(byHash, ms.dedupHash)
			byHash[canonical] = ms.id
		}
	}
	return nil
}

func (s *Store) rebuildIndexesInTxLocked() error {
	steps := []string{
		"DELETE FROM daily_activity",
		`INSERT INTO daily_activity (conversation_id, local_date, message_count, char_count)
		 SELECT conversation_id, local_date, COUNT(*), COALESCE(SUM(LENGTH(body)), 0)
		 FROM messages
		 GROUP BY conversation_id, local_date`,
		"INSERT INTO messages_fts(messages_fts) VALUES ('rebuild')",
		`UPDATE conversations SET
			first_msg_at  = (SELECT MIN(sent_at_ms) FROM messages m WHERE m.conversation_id = conversations.id),
			last_msg_at   = (SELECT MAX(sent_at_ms) FROM messages m WHERE m.conversation_id = conversations.id),
			message_count = (SELECT COUNT(*) FROM messages m WHERE m.conversation_id = conversations.id)`,
		`UPDATE sources SET
			message_count = (SELECT COUNT(*) FROM message_sources ms WHERE ms.source_id = sources.id)`,
	}
	for _, sql := range steps {
		if err := s.db.Exec(sql); err != nil {
			return fmt.Errorf("rebuild indexes (%s): %w", sql[:min(36, len(sql))], err)
		}
	}
	return s.backfillMessageLinksInTxLocked()
}
