package ingest

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tbvdm/sigtop/sqlcipher"

	"github.com/crueber/cuimhne/internal/store"
)

// cuimhneJSONExport matches Cuimhne's versioned JSON export schema (schema_version: 1).
type cuimhneJSONExport struct {
	SchemaVersion int                       `json:"schema_version"`
	Conversations []cuimhneJSONConversation `json:"conversations"`
}

type cuimhneJSONConversation struct {
	ID       string               `json:"id"`
	Title    string               `json:"title"`
	IsGroup  bool                 `json:"is_group"`
	Messages []cuimhneJSONMessage `json:"messages"`
}

type cuimhneJSONMessage struct {
	SenderName  string                  `json:"sender_name"`
	SentAtMs    int64                   `json:"sent_at_ms"`
	LocalDate   string                  `json:"local_date"`
	LocalHour   int                     `json:"local_hour"`
	IsOutgoing  bool                    `json:"is_outgoing"`
	Body        string                  `json:"body"`
	DedupHash   string                  `json:"dedup_hash"`
	Attachments []cuimhneJSONAttachment `json:"attachments,omitempty"`
}

type cuimhneJSONAttachment struct {
	FileName  string `json:"file_name"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	RelPath   string `json:"rel_path,omitempty"`
}

// ImportArchive detects and imports a Signal Desktop folder, an encrypted
// .cuimhne bundle, a plaintext SQLite database, or a Cuimhne JSON export.
func ImportArchive(st *store.Store, path, label, passphrase string, onProgress func(SyncProgress)) (SyncResult, error) {
	if st == nil {
		return SyncResult{}, errors.New("store is required")
	}
	info, err := os.Stat(path)
	if err != nil {
		return SyncResult{}, fmt.Errorf("inspect import path: %w", err)
	}
	if strings.TrimSpace(label) == "" {
		label = filepath.Base(path)
	}

	if info.IsDir() {
		// Case 1 (Canonical Signal Native Export): if main.jsonl exists, use it exclusively
		// so sibling generated .txt/.html/.json helper files are never double-parsed.
		mainJSONL := filepath.Join(path, "main.jsonl")
		if _, err := os.Stat(mainJSONL); err == nil {
			return importSignalJSONL(st, mainJSONL, path, label, onProgress)
		}
		// Case 2: Cuimhne vault directory (vault.meta.json + cuimhne.db).
		if _, err := os.Stat(filepath.Join(path, store.VaultMetaFilename)); err == nil {
			return importCuimhneVaultDir(st, path, label, passphrase, onProgress)
		}
		// Case 3: Signal Desktop folder (config.json + sql/db.sqlite).
		if _, err := os.Stat(filepath.Join(path, "sql", "db.sqlite")); err == nil {
			return SyncSignalDesktop(st, SignalSyncOptions{
				SignalDir:  path,
				Label:      label,
				SourceType: "imported_archive",
				OSPlatform: "unknown",
			}, onProgress)
		}
		// Case 4: Folder containing Cuimhne export.json (+ optional media/).
		jsonFile := filepath.Join(path, "export.json")
		if _, err := os.Stat(jsonFile); err == nil {
			return importCuimhneJSON(st, jsonFile, path, label, onProgress)
		}
		// Case 5: Multi-format Signal export directory (.jsonl, .json, .md, .html, .txt),
		// parsed and deduplicated cleanly across all formats.
		return importMultiFormatExportDir(st, path, label, onProgress)
	}

	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".cuimhne"):
		return importCuimhneBundle(st, path, label, passphrase, onProgress)
	case strings.HasSuffix(lower, ".jsonl"):
		return importSignalJSONL(st, path, filepath.Dir(path), label, onProgress)
	case strings.HasSuffix(lower, ".json"):
		srcRec, err := st.UpsertSource(store.Source{Label: label, SourceType: "imported_archive", OSPlatform: "unknown"})
		if err != nil {
			return SyncResult{}, err
		}
		return importGenericOrCuimhneJSON(st, srcRec.ID, path, filepath.Dir(path))
	case strings.HasSuffix(lower, ".sqlite"), strings.HasSuffix(lower, ".db"):
		return importPlaintextSQLite(st, path, label, onProgress)
	case strings.HasSuffix(lower, ".md"):
		srcRec, err := st.UpsertSource(store.Source{Label: label, SourceType: "imported_archive", OSPlatform: "unknown"})
		if err != nil {
			return SyncResult{}, err
		}
		return importMarkdownChatFile(st, srcRec.ID, path)
	case strings.HasSuffix(lower, ".html"), strings.HasSuffix(lower, ".htm"):
		srcRec, err := st.UpsertSource(store.Source{Label: label, SourceType: "imported_archive", OSPlatform: "unknown"})
		if err != nil {
			return SyncResult{}, err
		}
		return importHTMLChatFile(st, srcRec.ID, path)
	case strings.HasSuffix(lower, ".txt"):
		srcRec, err := st.UpsertSource(store.Source{Label: label, SourceType: "imported_archive", OSPlatform: "unknown"})
		if err != nil {
			return SyncResult{}, err
		}
		return importTextChatFile(st, srcRec.ID, path)
	default:
		return SyncResult{}, fmt.Errorf("unsupported archive file format: %s", filepath.Base(path))
	}
}

type zipExtractLimits struct {
	maxEntries     int
	maxEntryBytes  int64
	maxTotalBytes  int64
	maxRatio       uint64
	ratioThreshold int64
}

var defaultZipLimits = zipExtractLimits{
	maxEntries:     maxZipEntries,
	maxEntryBytes:  maxZipEntryBytes,
	maxTotalBytes:  maxZipTotalBytes,
	maxRatio:       maxZipCompressionRatio,
	ratioThreshold: maxZipRatioThreshold,
}

func importCuimhneBundle(st *store.Store, bundlePath, label, passphrase string, onProgress func(SyncProgress)) (SyncResult, error) {
	zr, err := zip.OpenReader(bundlePath)
	if err != nil {
		return SyncResult{}, fmt.Errorf("open .cuimhne bundle: %w", err)
	}
	defer zr.Close()

	tmpDir, err := os.MkdirTemp("", "cuimhne-bundle-*")
	if err != nil {
		return SyncResult{}, err
	}
	defer os.RemoveAll(tmpDir)
	_ = os.Chmod(tmpDir, 0o700)

	if len(zr.File) > defaultZipLimits.maxEntries {
		return SyncResult{}, fmt.Errorf(".cuimhne bundle exceeds maximum entry count (%d > %d)", len(zr.File), defaultZipLimits.maxEntries)
	}

	// Pass 1: locate and extract ONLY vault.meta.json first, then verify the passphrase
	// BEFORE expanding the archive so an attacker-supplied zip bomb cannot fill disk.
	var metaEntry *zip.File
	for _, f := range zr.File {
		cleanName := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/")))
		if cleanName == store.VaultMetaFilename {
			metaEntry = f
			break
		}
	}
	if metaEntry == nil {
		return SyncResult{}, fmt.Errorf(".cuimhne bundle is missing %s", store.VaultMetaFilename)
	}
	if err := extractZipEntryBounded(metaEntry, tmpDir, maxVaultMetaBytes); err != nil {
		return SyncResult{}, fmt.Errorf("extract vault metadata: %w", err)
	}
	if err := store.VerifyVaultPassphrase(tmpDir, passphrase, nil); err != nil {
		return SyncResult{}, fmt.Errorf("unlock source Cuimhne vault: %w", err)
	}

	// Pass 2: expand remaining entries under strict per-entry, total-size, and ratio caps.
	if err := extractZipEntriesWithLimits(zr.File, tmpDir, metaEntry, defaultZipLimits); err != nil {
		return SyncResult{}, err
	}

	return importCuimhneVaultDir(st, tmpDir, label, passphrase, onProgress)
}

func extractZipEntriesWithLimits(files []*zip.File, tmpDir string, skipEntry *zip.File, lim zipExtractLimits) error {
	if len(files) > lim.maxEntries {
		return fmt.Errorf(".cuimhne bundle exceeds maximum entry count (%d > %d)", len(files), lim.maxEntries)
	}
	var totalWritten int64
	for _, f := range files {
		if f == skipEntry {
			continue
		}
		cleanRel := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/")))
		if !filepath.IsLocal(cleanRel) {
			return fmt.Errorf("unsafe path in .cuimhne bundle: %q", f.Name)
		}
		if f.FileInfo().Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink entry in .cuimhne bundle: %q", f.Name)
		}
		target := filepath.Join(tmpDir, cleanRel)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			continue
		}
		remaining := lim.maxTotalBytes - totalWritten
		if remaining <= 0 {
			return fmt.Errorf(".cuimhne bundle exceeds maximum uncompressed size (%d bytes)", lim.maxTotalBytes)
		}
		entryCap := lim.maxEntryBytes
		cappedByTotal := false
		if remaining < entryCap {
			entryCap = remaining
			cappedByTotal = true
		}
		written, err := extractZipEntryWithLimits(f, tmpDir, entryCap, lim)
		if err != nil {
			if cappedByTotal && strings.Contains(err.Error(), "exceeds maximum allowed size") {
				return fmt.Errorf(".cuimhne bundle exceeds maximum uncompressed size (%d bytes)", lim.maxTotalBytes)
			}
			return err
		}
		totalWritten += written
	}
	return nil
}

func extractZipEntryBounded(f *zip.File, rootDir string, maxBytes int64) error {
	_, err := extractZipEntryWithLimits(f, rootDir, maxBytes, defaultZipLimits)
	return err
}

func extractZipEntryWithLimits(f *zip.File, rootDir string, maxBytes int64, lim zipExtractLimits) (int64, error) {
	cleanRel := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(f.Name, `\`, "/")))
	if !filepath.IsLocal(cleanRel) {
		return 0, fmt.Errorf("unsafe path in .cuimhne bundle: %q", f.Name)
	}
	target := filepath.Join(rootDir, cleanRel)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return 0, err
	}
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, io.LimitReader(rc, maxBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(target)
		return 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(target)
		return 0, closeErr
	}
	if n > maxBytes {
		_ = os.Remove(target)
		return 0, fmt.Errorf("zip entry %q exceeds maximum allowed size (%d bytes)", f.Name, maxBytes)
	}
	if n > lim.ratioThreshold && f.CompressedSize64 > 0 && uint64(n) > f.CompressedSize64*lim.maxRatio {
		_ = os.Remove(target)
		return 0, fmt.Errorf("zip entry %q exceeds maximum compression ratio (%d:1)", f.Name, lim.maxRatio)
	}
	return n, nil
}

func importCuimhneVaultDir(dst *store.Store, srcDir, label, passphrase string, onProgress func(SyncProgress)) (SyncResult, error) {
	srcStore, err := store.OpenVault(srcDir, passphrase, nil)
	if err != nil {
		return SyncResult{}, fmt.Errorf("unlock source Cuimhne vault: %w", err)
	}
	defer srcStore.Close()

	srcRec, err := dst.UpsertSource(store.Source{
		Label:      label,
		SourceType: "imported_archive",
		OSPlatform: "unknown",
	})
	if err != nil {
		return SyncResult{}, err
	}

	convs, msgMap, err := srcStore.QueryExportData(store.ExportFilter{})
	if err != nil {
		return SyncResult{}, err
	}

	res := SyncResult{SourceID: srcRec.ID, Label: srcRec.Label}
	contactByName := make(map[string]string)

	for i, c := range convs {
		if onProgress != nil {
			onProgress(SyncProgress{
				Stage:            fmt.Sprintf("Importing archive conversations (%d/%d)", i+1, len(convs)),
				Conversations:    i + 1,
				MessagesScanned:  res.MessagesScanned,
				MessagesImported: res.MessagesInserted,
				BlobsImported:    res.BlobsStored,
				Percent:          10 + ((i + 1) * 85 / max(1, len(convs))),
			})
		}

		convKey := strings.TrimSpace(c.SignalUUID)
		if convKey == "" {
			convKey = "conv:" + c.ID
		}
		contact, err := dst.UpsertContact(store.Contact{
			SignalUUID:  convKey,
			ProfileName: c.Title,
			IsGroup:     c.IsGroup,
		})
		if err != nil {
			return res, err
		}
		if contact.SignalUUID != "" {
			convKey = contact.SignalUUID
		}
		dstConvID, err := dst.UpsertConversation("", contact.ID, c.Title, c.IsGroup)
		if err != nil {
			return res, err
		}

		msgs := msgMap[c.ID]
		batch := make([]store.IncomingMessage, 0, len(msgs))
		for _, m := range msgs {
			res.MessagesScanned++
			var senderID string
			senderKey := convKey
			if m.IsOutgoing {
				senderKey = "self"
			} else if m.SenderName != "" {
				if id, ok := contactByName[m.SenderName]; ok {
					senderID = id
				} else {
					sc, err := dst.UpsertContact(store.Contact{
						SignalUUID:  canonicalConvKey("", "", m.SenderName),
						ProfileName: m.SenderName,
					})
					if err != nil {
						return res, err
					}
					contactByName[m.SenderName] = sc.ID
					senderID = sc.ID
				}
			}

			var inAtts []store.IncomingAttachment
			for _, att := range m.Attachments {
				blobData, bErr := srcStore.GetBlob(att.SHA256)
				if bErr == nil {
					sha, sz, created, putErr := dst.PutBlob(blobData)
					if putErr != nil {
						return res, putErr
					}
					if created {
						res.BlobsStored++
					}
					inAtts = append(inAtts, store.IncomingAttachment{
						FileName:   att.FileName,
						MimeType:   att.MimeType,
						SizeBytes:  sz,
						SHA256:     sha,
						Width:      att.Width,
						Height:     att.Height,
						DurationMs: att.DurationMs,
					})
				}
			}

			// Always recompute dedup_hash in InsertMessagesBatch; never trust untrusted bundle values.
			batch = append(batch, store.IncomingMessage{
				ConversationID:  dstConvID,
				ConversationKey: convKey,
				SenderID:        senderID,
				SenderKey:       senderKey,
				SentAtMs:        m.SentAtMs,
				LocalDate:       m.LocalDate,
				LocalHour:       m.LocalHour,
				IsOutgoing:      m.IsOutgoing,
				Body:            m.Body,
				Attachments:     inAtts,
			})
		}

		ins, skip, err := dst.InsertMessagesBatch(srcRec.ID, batch)
		if err != nil {
			return res, err
		}
		res.MessagesInserted += ins
		res.MessagesSkipped += skip
	}

	if onProgress != nil {
		onProgress(SyncProgress{
			Stage:            "Import complete",
			Conversations:    len(convs),
			MessagesScanned:  res.MessagesScanned,
			MessagesImported: res.MessagesInserted,
			BlobsImported:    res.BlobsStored,
			Percent:          100,
		})
	}
	return res, nil
}

func importCuimhneJSON(dst *store.Store, jsonPath, baseDir, label string, onProgress func(SyncProgress)) (SyncResult, error) {
	raw, err := readFileBounded(jsonPath, maxTextFileBytes)
	if err != nil {
		return SyncResult{}, err
	}
	return importCuimhneJSONBytes(dst, raw, baseDir, label, onProgress)
}

func importCuimhneJSONBytes(dst *store.Store, raw []byte, baseDir, label string, onProgress func(SyncProgress)) (SyncResult, error) {
	var payload cuimhneJSONExport
	if err := json.Unmarshal(raw, &payload); err != nil {
		return SyncResult{}, fmt.Errorf("parse JSON export: %w", err)
	}
	if payload.SchemaVersion != 1 {
		return SyncResult{}, fmt.Errorf("unsupported JSON schema_version: %d", payload.SchemaVersion)
	}

	srcRec, err := dst.UpsertSource(store.Source{
		Label:      label,
		SourceType: "imported_archive",
		OSPlatform: "unknown",
	})
	if err != nil {
		return SyncResult{}, err
	}

	res := SyncResult{SourceID: srcRec.ID, Label: srcRec.Label}

	for i, conv := range payload.Conversations {
		convKey := canonicalConvKey("", "", conv.Title)
		contact, err := dst.UpsertContact(store.Contact{
			SignalUUID:  convKey,
			ProfileName: conv.Title,
			IsGroup:     conv.IsGroup,
		})
		if err != nil {
			return res, err
		}
		if contact.SignalUUID != "" {
			convKey = contact.SignalUUID
		}
		convID, err := dst.UpsertConversation("", contact.ID, conv.Title, conv.IsGroup)
		if err != nil {
			return res, err
		}

		senderCache := make(map[string]store.Contact)
		batch := make([]store.IncomingMessage, 0, len(conv.Messages))
		for _, m := range conv.Messages {
			res.MessagesScanned++
			var inAtts []store.IncomingAttachment
			for _, att := range m.Attachments {
				if att.RelPath != "" {
					if mediaPath, pErr := resolveContainedFile(baseDir, att.RelPath); pErr == nil {
						if data, rErr := readFileBounded(mediaPath, maxBlobBytes); rErr == nil {
							if sha, sz, created, putErr := dst.PutBlob(data); putErr == nil {
								if created {
									res.BlobsStored++
								}
								inAtts = append(inAtts, store.IncomingAttachment{
									FileName:  att.FileName,
									MimeType:  att.MimeType,
									SizeBytes: sz,
									SHA256:    sha,
								})
							}
						}
					}
				}
			}
			localDate := m.LocalDate
			localHour := m.LocalHour
			if localDate == "" && m.SentAtMs > 0 {
				lt := time.UnixMilli(m.SentAtMs).Local()
				localDate = lt.Format("2006-01-02")
				localHour = lt.Hour()
			}
			senderID := contact.ID
			senderKey := convKey
			if m.IsOutgoing {
				senderID = ""
				senderKey = "self"
			} else if conv.IsGroup && strings.TrimSpace(m.SenderName) != "" {
				sc, sErr := resolveGroupSender(dst, senderCache, m.SenderName)
				if sErr != nil {
					return res, sErr
				}
				senderID = sc.ID
				senderKey = sc.SignalUUID
			}
			// Never trust m.DedupHash from untrusted JSON; recompute canonically in store.
			batch = append(batch, store.IncomingMessage{
				ConversationID:  convID,
				ConversationKey: convKey,
				SenderID:        senderID,
				SenderKey:       senderKey,
				SentAtMs:        m.SentAtMs,
				LocalDate:       localDate,
				LocalHour:       localHour,
				IsOutgoing:      m.IsOutgoing,
				Body:            m.Body,
				Attachments:     inAtts,
			})
		}

		ins, skip, err := dst.InsertMessagesBatch(srcRec.ID, batch)
		if err != nil {
			return res, err
		}
		res.MessagesInserted += ins
		res.MessagesSkipped += skip

		if onProgress != nil {
			onProgress(SyncProgress{
				Stage:            fmt.Sprintf("Importing JSON (%d/%d)", i+1, len(payload.Conversations)),
				Conversations:    i + 1,
				MessagesScanned:  res.MessagesScanned,
				MessagesImported: res.MessagesInserted,
				BlobsImported:    res.BlobsStored,
				Percent:          (i + 1) * 100 / max(1, len(payload.Conversations)),
			})
		}
	}
	return res, nil
}

// importPlaintextSQLite imports a decrypted Signal Desktop SQLite dump (e.g., from sigtop export-database).
func importPlaintextSQLite(dst *store.Store, dbPath, label string, onProgress func(SyncProgress)) (SyncResult, error) {
	db, err := sqlcipher.OpenFlags(dbPath, sqlcipher.OpenReadOnly)
	if err != nil {
		return SyncResult{}, fmt.Errorf("open plaintext sqlite: %w", err)
	}
	defer db.Close()

	srcRec, err := dst.UpsertSource(store.Source{
		Label:      label,
		SourceType: "imported_archive",
		OSPlatform: "unknown",
	})
	if err != nil {
		return SyncResult{}, err
	}

	cStmt, _, err := db.Prepare(`
		SELECT id, COALESCE(NULLIF(name, ''), NULLIF(profileFullName, ''), NULLIF(profileName, ''), COALESCE(e164, id)),
		       COALESCE(type, 'private'), COALESCE(e164, '')
		FROM conversations
	`)
	if err != nil {
		return SyncResult{}, fmt.Errorf("query conversations in sqlite archive: %w", err)
	}
	type rawConv struct {
		id      string
		title   string
		isGroup bool
		phone   string
	}
	var convs []rawConv
	for cStmt.Step() {
		convs = append(convs, rawConv{
			id:      cStmt.ColumnText(0),
			title:   cStmt.ColumnText(1),
			isGroup: cStmt.ColumnText(2) == "group",
			phone:   cStmt.ColumnText(3),
		})
	}
	if err := cStmt.Finalize(); err != nil {
		return SyncResult{}, err
	}

	res := SyncResult{SourceID: srcRec.ID, Label: srcRec.Label}
	for i, c := range convs {
		mStmt, _, err := db.Prepare(`
			SELECT COALESCE(sent_at, 0), COALESCE(type, ''), COALESCE(body, '')
			FROM messages
			WHERE conversationId = ? AND body IS NOT NULL AND body != ''
			ORDER BY sent_at ASC
		`)
		if err != nil {
			return res, err
		}
		_ = mStmt.Bind(1, c.id)

		var msgs []store.IncomingMessage
		convKey := canonicalConvKey(c.id, c.phone, c.title)
		contact, err := dst.UpsertContact(store.Contact{
			SignalUUID:  convKey,
			PhoneE164:   c.phone,
			ProfileName: c.title,
			IsGroup:     c.isGroup,
		})
		if err != nil {
			_ = mStmt.Finalize()
			return res, err
		}
		if contact.SignalUUID != "" {
			convKey = contact.SignalUUID
		}
		dstConvID, err := dst.UpsertConversation("", contact.ID, c.title, c.isGroup)
		if err != nil {
			_ = mStmt.Finalize()
			return res, err
		}

		for mStmt.Step() {
			sentAt := mStmt.ColumnInt64(0)
			msgType := mStmt.ColumnText(1)
			body := mStmt.ColumnText(2)
			if sentAt <= 0 || body == "" {
				continue
			}
			res.MessagesScanned++
			isOut := msgType == "outgoing"
			senderKey := convKey
			senderID := contact.ID
			if isOut {
				senderKey = "self"
				senderID = ""
			}
			lt := time.UnixMilli(sentAt).Local()
			msgs = append(msgs, store.IncomingMessage{
				ConversationID:  dstConvID,
				ConversationKey: convKey,
				SenderID:        senderID,
				SenderKey:       senderKey,
				SentAtMs:        sentAt,
				LocalDate:       lt.Format("2006-01-02"),
				LocalHour:       lt.Hour(),
				IsOutgoing:      isOut,
				Body:            body,
				DedupHash:       store.ComputeDedupHash(convKey, senderKey, sentAt, body),
			})
		}
		if err := mStmt.Finalize(); err != nil {
			return res, err
		}
		if len(msgs) > 0 {
			ins, skip, err := dst.InsertMessagesBatch(srcRec.ID, msgs)
			if err != nil {
				return res, err
			}
			res.MessagesInserted += ins
			res.MessagesSkipped += skip
		}
		if onProgress != nil {
			onProgress(SyncProgress{
				Stage:            fmt.Sprintf("Importing SQLite (%d/%d)", i+1, len(convs)),
				Conversations:    i + 1,
				MessagesScanned:  res.MessagesScanned,
				MessagesImported: res.MessagesInserted,
				Percent:          (i + 1) * 100 / max(1, len(convs)),
			})
		}
	}
	return res, nil
}
