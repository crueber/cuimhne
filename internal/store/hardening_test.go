package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

type failingKeyring struct {
	err error
}

func (f failingKeyring) Get(service, user string) (string, error) { return "", f.err }
func (f failingKeyring) Set(service, user, secret string) error   { return f.err }
func (f failingKeyring) Delete(service, user string) error        { return f.err }

func TestLoadAttachmentsChunkedAbove32766(t *testing.T) {
	dir := t.TempDir()
	st, err := CreateVault(dir, "ChunkTest", "pass-chunk-123", newMemoryKeyring())
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	src, err := st.UpsertSource(Source{Label: "Src1", SourceType: "signal_desktop"})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	srcID := src.ID
	ct, err := st.UpsertContact(Contact{SignalUUID: "uuid-chunk", ProfileName: "Chunk User"})
	if err != nil {
		t.Fatalf("UpsertContact: %v", err)
	}
	convID, err := st.UpsertConversation("", ct.ID, "Chunk User", false)
	if err != nil {
		t.Fatalf("UpsertConversation: %v", err)
	}
	sha, sz, _, err := st.PutBlob([]byte("hello attachment payload"))
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	_, _, err = st.InsertMessagesBatch(srcID, []IncomingMessage{{
		ConversationID:  convID,
		ConversationKey: "uuid-chunk",
		SenderID:        ct.ID,
		SenderKey:       "uuid-chunk",
		SentAtMs:        time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC).UnixMilli(),
		LocalDate:       "2026-03-01",
		LocalHour:       10,
		Body:            "msg with file",
		Attachments: []IncomingAttachment{{
			FileName:  "doc.txt",
			MimeType:  "text/plain",
			SizeBytes: sz,
			SHA256:    sha,
		}},
	}})
	if err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}

	// Build 40,000 IDs (> SQLITE_MAX_VARIABLE_NUMBER = 32766) including real message ID 1.
	ids := make([]int64, 40000)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	st.mu.Lock()
	attMap, err := st.loadAttachmentsByMessageIDsLocked(ids)
	st.mu.Unlock()
	if err != nil {
		t.Fatalf("loadAttachmentsByMessageIDsLocked with 40k IDs failed: %v", err)
	}
	if len(attMap[1]) != 1 || attMap[1][0].FileName != "doc.txt" {
		t.Fatalf("expected attachment on msg 1, got %+v", attMap[1])
	}
}

func TestDedupProvenanceAndAttachmentBackfill(t *testing.T) {
	dir := t.TempDir()
	st, err := CreateVault(dir, "ProvTest", "pass-prov-123", newMemoryKeyring())
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	srcAObj, err := st.UpsertSource(Source{Label: "TextOnlyExport", SourceType: "signal_export"})
	if err != nil {
		t.Fatalf("UpsertSource A: %v", err)
	}
	srcA := srcAObj.ID
	srcBObj, err := st.UpsertSource(Source{Label: "FullSignalDB", SourceType: "signal_desktop"})
	if err != nil {
		t.Fatalf("UpsertSource B: %v", err)
	}
	srcB := srcBObj.ID
	ct, err := st.UpsertContact(Contact{SignalUUID: "uuid-prov", ProfileName: "Nora"})
	if err != nil {
		t.Fatalf("UpsertContact: %v", err)
	}
	convID, err := st.UpsertConversation("", ct.ID, "Nora", false)
	if err != nil {
		t.Fatalf("UpsertConversation: %v", err)
	}
	ts := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC).UnixMilli()

	// Pass 1: text-only import from Source A.
	ins, skip, err := st.InsertMessagesBatch(srcA, []IncomingMessage{{
		ConversationID:  convID,
		ConversationKey: "uuid-prov",
		SenderID:        ct.ID,
		SenderKey:       "uuid-prov",
		SentAtMs:        ts,
		LocalDate:       "2026-04-10",
		LocalHour:       12,
		Body:            "shared provenance message with media",
	}})
	if err != nil || ins != 1 || skip != 0 {
		t.Fatalf("pass 1 unexpected: ins=%d skip=%d err=%v", ins, skip, err)
	}

	// Pass 2: richer media-bearing import from Source B (same message dedupes, must backfill media).
	sha, sz, _, err := st.PutBlob([]byte("photo-bytes-here"))
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	ins, skip, err = st.InsertMessagesBatch(srcB, []IncomingMessage{{
		ConversationID:  convID,
		ConversationKey: "uuid-prov",
		SenderID:        ct.ID,
		SenderKey:       "uuid-prov",
		SentAtMs:        ts,
		LocalDate:       "2026-04-10",
		LocalHour:       12,
		Body:            "shared provenance message with media",
		Attachments: []IncomingAttachment{{
			FileName:  "photo.jpg",
			MimeType:  "image/jpeg",
			SizeBytes: sz,
			SHA256:    sha,
		}},
	}})
	if err != nil || ins != 0 || skip != 1 {
		t.Fatalf("pass 2 unexpected: ins=%d skip=%d err=%v", ins, skip, err)
	}

	tr, err := st.GetDayTranscript(convID, "2026-04-10", 50, 0)
	if err != nil || len(tr.Messages) != 1 || len(tr.Messages[0].Attachments) != 1 {
		t.Fatalf("expected 1 message with 1 backfilled attachment, got %+v err=%v", tr.Messages, err)
	}

	// Deleting Source A must NOT delete the message because Source B still owns provenance.
	if _, err := st.DeleteSource(srcA); err != nil {
		t.Fatalf("DeleteSource A: %v", err)
	}
	tr, err = st.GetDayTranscript(convID, "2026-04-10", 50, 0)
	if err != nil || len(tr.Messages) != 1 || len(tr.Messages[0].Attachments) != 1 {
		t.Fatalf("message/attachment lost after deleting first source: %+v err=%v", tr.Messages, err)
	}
	sr, err := st.Search(SearchRequest{Query: "provenance"})
	if err != nil || sr.TotalMatches != 1 {
		t.Fatalf("FTS search should still find surviving message, got %+v err=%v", sr, err)
	}

	// Deleting Source B removes the last provenance row -> message, FTS entry, and blob are deleted.
	pruned, err := st.DeleteSource(srcB)
	if err != nil {
		t.Fatalf("DeleteSource B: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 orphan blob pruned after final source deleted, got %d", pruned)
	}
	total, _ := st.TotalMessageCount()
	if total != 0 {
		t.Fatalf("expected 0 messages after deleting all sources, got %d", total)
	}
	sr, err = st.Search(SearchRequest{Query: "provenance"})
	if err != nil || sr.TotalMatches != 0 {
		t.Fatalf("expected 0 FTS hits after incremental FTS delete, got %+v err=%v", sr, err)
	}
}

func TestInsertRejectsFKErrorInsteadOfSilentSkip(t *testing.T) {
	dir := t.TempDir()
	st, err := CreateVault(dir, "FKTest", "pass-fk-123", newMemoryKeyring())
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(Source{Label: "Src", SourceType: "signal_desktop"})
	srcID := src.ID
	_, _, err = st.InsertMessagesBatch(srcID, []IncomingMessage{{
		ConversationID: "nonexistent-conv-id",
		SentAtMs:       time.Now().UnixMilli(),
		LocalDate:      "2026-04-10",
		Body:           "should fail FK",
	}})
	if err == nil {
		t.Fatal("expected FK constraint error for nonexistent conversation_id, got nil")
	}
}

func TestVaultLifecycleHardening(t *testing.T) {
	dir := t.TempDir()
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "HardVault", "strong-passphrase", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}

	// Meta() returns a deep copy of KDFParams.
	m1 := st.Meta()
	m1.KDF.Time = 999
	if st.Meta().KDF.Time == 999 {
		t.Fatal("Meta() aliased internal KDFParams pointer")
	}
	_ = st.Close()

	// 1. Tampered KDF MemoryKiB above safe bound rejected.
	metaPath := filepath.Join(dir, VaultMetaFilename)
	origBytes, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("read meta: %v", err)
	}
	var tampered VaultMeta
	_ = json.Unmarshal(origBytes, &tampered)
	tampered.KDF.MemoryKiB = MaxArgon2MemoryKiB + 1024
	badBytes, _ := json.Marshal(tampered)
	_ = os.WriteFile(metaPath, badBytes, 0o600)
	if _, err := OpenVault(dir, "strong-passphrase", kr); !errors.Is(err, ErrInvalidVaultMeta) {
		t.Fatalf("expected ErrInvalidVaultMeta for unbounded KDF memory, got %v", err)
	}

	// 2. Tampered KDF Time within bounds fails AEAD AAD authentication.
	_ = json.Unmarshal(origBytes, &tampered)
	tampered.KDF.Time = Argon2Time + 1
	badBytes, _ = json.Marshal(tampered)
	_ = os.WriteFile(metaPath, badBytes, 0o600)
	if _, err := OpenVault(dir, "strong-passphrase", kr); !errors.Is(err, ErrInvalidPassphrase) {
		t.Fatalf("expected AEAD auth failure for tampered KDF time, got %v", err)
	}

	// Restore valid meta.
	_ = os.WriteFile(metaPath, origBytes, 0o600)

	// 3. Missing cuimhne.db returns ErrMissingDatabase instead of creating empty DB.
	dbPath := filepath.Join(dir, VaultDBFilename)
	backupPath := dbPath + ".saved"
	if err := os.Rename(dbPath, backupPath); err != nil {
		t.Fatalf("rename db: %v", err)
	}
	if _, err := OpenVault(dir, "strong-passphrase", kr); !errors.Is(err, ErrMissingDatabase) {
		t.Fatalf("expected ErrMissingDatabase when cuimhne.db is missing, got %v", err)
	}
	_ = os.Rename(backupPath, dbPath)

	// 4. Newer schema version in schema_migrations returns ErrNewerSchema.
	st, err = OpenVault(dir, "strong-passphrase", kr)
	if err != nil {
		t.Fatalf("reopen vault: %v", err)
	}
	if err := st.db.Exec("INSERT INTO schema_migrations(version, name, applied_at, sha256) VALUES (999, '9999_future.sql', 1, 'abc')"); err != nil {
		t.Fatalf("insert future migration: %v", err)
	}
	_ = st.Close()
	if _, err := OpenVault(dir, "strong-passphrase", kr); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("expected ErrNewerSchema, got %v", err)
	}

	// 5. Keyring failure returns ErrKeyringUnavailable (wrapping root cause), not ErrInvalidPassphrase.
	krDir := t.TempDir()
	st2, err := CreateVault(krDir, "KeyringVault", "", kr)
	if err != nil {
		t.Fatalf("CreateVault keyring: %v", err)
	}
	_ = st2.Close()
	sentinel := errors.New("keychain locked by OS")
	_, err = OpenVault(krDir, "", failingKeyring{err: sentinel})
	if !errors.Is(err, ErrKeyringUnavailable) || !errors.Is(err, sentinel) {
		t.Fatalf("expected ErrKeyringUnavailable wrapping sentinel, got %v", err)
	}
	if errors.Is(err, ErrInvalidPassphrase) {
		t.Fatalf("keyring error must not be reported as ErrInvalidPassphrase: %v", err)
	}
}

func TestLinksAnchorAndLikeEscaping(t *testing.T) {
	dir := t.TempDir()
	st, err := CreateVault(dir, "PerfTest", "pass-perf-123", newMemoryKeyring())
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(Source{Label: "Src", SourceType: "signal_desktop"})
	srcID := src.ID
	ct1, _ := st.UpsertContact(Contact{SignalUUID: "u1", ProfileName: "100% Real_Name"})
	ct2, _ := st.UpsertContact(Contact{SignalUUID: "u2", ProfileName: "Plain Contact"})
	conv1, _ := st.UpsertConversation("", ct1.ID, "100% Real_Name", false)
	_, _ = st.UpsertConversation("", ct2.ID, "Plain Contact", false)

	// Insert 650 messages on one day + one long message with a link.
	baseTs := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC).UnixMilli()
	batch := make([]IncomingMessage, 0, 651)
	for i := 0; i < 650; i++ {
		batch = append(batch, IncomingMessage{
			ConversationID:  conv1,
			ConversationKey: "u1",
			SenderID:        ct1.ID,
			SenderKey:       "u1",
			SentAtMs:        baseTs + int64(i*1000),
			LocalDate:       "2026-05-01",
			LocalHour:       8,
			Body:            fmt.Sprintf("busy day message #%d", i),
		})
	}
	longBody := strings.Repeat("x", 5000) + " https://example.org/spec " + strings.Repeat("y", 5000)
	batch = append(batch, IncomingMessage{
		ConversationID:  conv1,
		ConversationKey: "u1",
		SenderID:        ct1.ID,
		SenderKey:       "u1",
		SentAtMs:        baseTs + 700000,
		LocalDate:       "2026-05-01",
		LocalHour:       9,
		Body:            longBody,
	})
	if _, _, err := st.InsertMessagesBatch(srcID, batch); err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}

	// ListLinks uses pre-extracted message_links and caps snippet length.
	links, err := st.ListLinks(MediaRequest{ConversationID: conv1})
	if err != nil || len(links) != 1 || links[0].URL != "https://example.org/spec" {
		t.Fatalf("unexpected ListLinks: %+v err=%v", links, err)
	}
	if utf8.RuneCountInString(links[0].Snippet) > 282 {
		t.Fatalf("expected truncated link snippet <= 282 runes, got %d", utf8.RuneCountInString(links[0].Snippet))
	}

	// GetMessageContext for message #640 (> 500 cap) MUST include the anchor message.
	ctxTr, err := st.GetMessageContext(640)
	if err != nil {
		t.Fatalf("GetMessageContext(640): %v", err)
	}
	foundAnchor := false
	for _, m := range ctxTr.Messages {
		if m.ID == 640 {
			foundAnchor = true
			break
		}
	}
	if !foundAnchor {
		t.Fatalf("anchor message 640 missing from GetMessageContext on 651-message day (returned %d msgs)", len(ctxTr.Messages))
	}

	// LIKE wildcard escaping in ListConversations: "%" should ONLY match "100% Real_Name", NOT "Plain Contact".
	convs, err := st.ListConversations("%")
	if err != nil {
		t.Fatalf("ListConversations: %v", err)
	}
	if len(convs) != 1 || convs[0].Title != "100% Real_Name" {
		t.Fatalf("expected LIKE wildcard escape to match only 100%% Real_Name, got %+v", convs)
	}
}
