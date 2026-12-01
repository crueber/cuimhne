package store

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type memoryKeyring struct {
	data map[string]string
}

func newMemoryKeyring() *memoryKeyring {
	return &memoryKeyring{data: make(map[string]string)}
}

func (m *memoryKeyring) Get(service, user string) (string, error) {
	v, ok := m.data[service+"/"+user]
	if !ok {
		return "", errors.New("secret not found")
	}
	return v, nil
}

func (m *memoryKeyring) Set(service, user, secret string) error {
	m.data[service+"/"+user] = secret
	return nil
}

func (m *memoryKeyring) Delete(service, user string) error {
	delete(m.data, service+"/"+user)
	return nil
}

func TestVaultKeyHierarchyPassphraseAndRewrap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "personal")
	kr := newMemoryKeyring()

	st, err := CreateVault(dir, "Personal Archive", "correct horse battery staple", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}

	// Verify vault.meta.json contains zero plaintext keys or passphrase.
	metaBytes, err := os.ReadFile(filepath.Join(dir, VaultMetaFilename))
	if err != nil {
		t.Fatalf("read meta: %v", err)
	}
	if bytes.Contains(metaBytes, []byte("correct horse")) {
		t.Fatalf("passphrase leaked into vault.meta.json")
	}

	// Store encrypted blob and verify ciphertext on disk.
	secretPayload := []byte("Top secret quarterly spreadsheet content 2026")
	sha, sz, created, err := st.PutBlob(secretPayload)
	if err != nil || !created || sz != int64(len(secretPayload)) {
		t.Fatalf("PutBlob: sha=%s sz=%d created=%v err=%v", sha, sz, created, err)
	}
	// Second PutBlob deduplicates.
	sha2, _, created2, err := st.PutBlob(secretPayload)
	if err != nil || created2 || sha2 != sha {
		t.Fatalf("expected deduplicated PutBlob, got created=%v sha=%s err=%v", created2, sha2, err)
	}

	if _, err := os.Stat(filepath.Join(dir, "blobs", sha[:2], sha+".enc")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected HMAC-keyed blob path (not plaintext sha256 filename)")
	}
	rawBlob, err := os.ReadFile(st.blobPath(sha))
	if err != nil {
		t.Fatalf("read raw blob: %v", err)
	}
	if bytes.Contains(rawBlob, []byte("Top secret quarterly")) {
		t.Fatalf("plaintext blob leaked onto disk")
	}

	// Close and verify keys are zeroed in memory.
	mkCopy := st.masterKey
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for _, b := range mkCopy {
		if b != 0 {
			t.Fatalf("masterKey was not zeroed on Close()")
		}
	}

	// Wrong passphrase fails AEAD before SQLite open.
	if _, err := OpenVault(dir, "wrong-passphrase", kr); !errors.Is(err, ErrInvalidPassphrase) {
		t.Fatalf("expected ErrInvalidPassphrase, got %v", err)
	}

	// Correct passphrase unlocks and decrypts blob cleanly.
	st2, err := OpenVault(dir, "correct horse battery staple", kr)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}
	got, err := st2.GetBlob(sha)
	if err != nil || !bytes.Equal(got, secretPayload) {
		t.Fatalf("GetBlob mismatch: err=%v got=%q", err, string(got))
	}

	// Tampering with encrypted blob fails AEAD integrity check.
	blobFile := st2.blobPath(sha)
	tampered := append([]byte(nil), rawBlob...)
	tampered[len(tampered)-1] ^= 0x01
	if err := os.WriteFile(blobFile, tampered, 0o600); err != nil {
		t.Fatalf("write tampered blob: %v", err)
	}
	if _, err := st2.GetBlob(sha); !errors.Is(err, ErrBlobIntegrity) {
		t.Fatalf("expected ErrBlobIntegrity on tampered blob, got %v", err)
	}
	// Restore original blob.
	if err := os.WriteFile(blobFile, rawBlob, 0o600); err != nil {
		t.Fatalf("restore blob: %v", err)
	}

	// Rotate passphrase (re-wrap only master key) -> old passphrase rejected, new works.
	if err := st2.ChangePassphrase("new-strong-passphrase"); err != nil {
		t.Fatalf("ChangePassphrase: %v", err)
	}
	_ = st2.Close()

	if _, err := OpenVault(dir, "correct horse battery staple", kr); !errors.Is(err, ErrInvalidPassphrase) {
		t.Fatalf("expected old passphrase to fail after rotation, got %v", err)
	}
	st3, err := OpenVault(dir, "new-strong-passphrase", kr)
	if err != nil {
		t.Fatalf("OpenVault with new passphrase: %v", err)
	}

	// Switch to OS keyring mode (passphrase optional) and verify unlock without passphrase.
	if err := st3.ChangePassphrase(""); err != nil {
		t.Fatalf("switch to keyring mode: %v", err)
	}
	_ = st3.Close()

	st4, err := OpenVault(dir, "", kr)
	if err != nil {
		t.Fatalf("OpenVault in keyring mode: %v", err)
	}
	got2, err := st4.GetBlob(sha)
	if err != nil || !bytes.Equal(got2, secretPayload) {
		t.Fatalf("GetBlob after keyring mode switch failed: %v", err)
	}
	_ = st4.Close()

	// DeleteVault cleans up directory and keyring entry.
	if err := DeleteVault(dir, kr); err != nil {
		t.Fatalf("DeleteVault: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected vault dir to be removed")
	}
	if len(kr.data) != 0 {
		t.Fatalf("expected keyring secret to be removed on DeleteVault")
	}
}

func TestRepositoryHeatmapSearchDeduplicationDeleteSourceAndRebuild(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "Atlas Test", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	srcWin, err := st.UpsertSource(Source{Label: "Windows Desktop", SourceType: "signal_desktop", OSPlatform: "windows"})
	if err != nil {
		t.Fatalf("UpsertSource win: %v", err)
	}
	srcMac, err := st.UpsertSource(Source{Label: "MacBook Pro", SourceType: "imported_archive", OSPlatform: "macos"})
	if err != nil {
		t.Fatalf("UpsertSource mac: %v", err)
	}

	sarah, err := st.UpsertContact(Contact{SignalUUID: "uuid-sarah", ProfileName: "Sarah Chen"})
	if err != nil {
		t.Fatalf("UpsertContact sarah: %v", err)
	}
	david, err := st.UpsertContact(Contact{SignalUUID: "uuid-david", ProfileName: "David Kim"})
	if err != nil {
		t.Fatalf("UpsertContact david: %v", err)
	}

	convSarah, err := st.UpsertConversation("", sarah.ID, "Sarah Chen", false)
	if err != nil {
		t.Fatalf("UpsertConversation sarah: %v", err)
	}
	convDavid, err := st.UpsertConversation("", david.ID, "David Kim", false)
	if err != nil {
		t.Fatalf("UpsertConversation david: %v", err)
	}

	attSHA, attSize, _, err := st.PutBlob([]byte("xlsx-bytes"))
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	macOnlySHA, macOnlySize, _, err := st.PutBlob([]byte("mac-only-pdf"))
	if err != nil {
		t.Fatalf("PutBlob mac: %v", err)
	}

	t1 := time.Date(2026, 10, 14, 10, 14, 0, 0, time.UTC).UnixMilli()
	t2 := time.Date(2026, 10, 14, 10, 17, 0, 0, time.UTC).UnixMilli()
	t3 := time.Date(2025, 4, 2, 15, 30, 0, 0, time.UTC).UnixMilli()

	batchWin := []IncomingMessage{
		{
			ConversationID: convSarah, ConversationKey: "uuid-sarah",
			SenderID: sarah.ID, SenderKey: "uuid-sarah",
			SentAtMs: t1, LocalDate: "2026-10-14", LocalHour: 10,
			Body: "Hey, check https://signal.org/docs before the review!",
		},
		{
			ConversationID: convSarah, ConversationKey: "uuid-sarah",
			SenderID: sarah.ID, SenderKey: "uuid-sarah",
			SentAtMs: t2, LocalDate: "2026-10-14", LocalHour: 10,
			Body: "Perfect. I'll bring the updated spreadsheets.",
			Attachments: []IncomingAttachment{
				{FileName: "Q4_Data_Report.xlsx", MimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", SizeBytes: attSize, SHA256: attSHA},
			},
		},
	}

	ins, skip, err := st.InsertMessagesBatch(srcWin.ID, batchWin)
	if err != nil || ins != 2 || skip != 0 {
		t.Fatalf("InsertMessagesBatch win: ins=%d skip=%d err=%v", ins, skip, err)
	}

	// Re-ingest overlapping message from MacBook Pro + 1 new message for David.
	batchMac := []IncomingMessage{
		batchWin[1], // duplicate!
		{
			ConversationID: convDavid, ConversationKey: "uuid-david",
			SenderID: david.ID, SenderKey: "uuid-david",
			SentAtMs: t3, LocalDate: "2025-04-02", LocalHour: 15,
			IsOutgoing: true,
			Body:       "Attached the tax return 2025 PDF for filing.",
			Attachments: []IncomingAttachment{
				{FileName: "tax_return_2025.pdf", MimeType: "application/pdf", SizeBytes: macOnlySize, SHA256: macOnlySHA},
			},
		},
	}
	ins2, skip2, err := st.InsertMessagesBatch(srcMac.ID, batchMac)
	if err != nil || ins2 != 1 || skip2 != 1 {
		t.Fatalf("InsertMessagesBatch mac overlap: ins=%d skip=%d err=%v", ins2, skip2, err)
	}

	// Heatmap check (messages + full UTF-8 text characters).
	hm, err := st.GetHeatmap(convSarah, 2026)
	expectedChars := len("Hey, check https://signal.org/docs before the review!") + len("Perfect. I'll bring the updated spreadsheets.")
	if err != nil || hm.TotalMessages != 2 || hm.Days["2026-10-14"] != 2 || hm.DayChars["2026-10-14"] != expectedChars || hm.TotalChars != expectedChars {
		t.Fatalf("unexpected heatmap: %+v wantChars=%d err=%v", hm, expectedChars, err)
	}

	// Day transcript + 24h scrubber check.
	tr, err := st.GetDayTranscript(convSarah, "2026-10-14", 50, 0)
	if err != nil || tr.TotalDayMessages != 2 || tr.HourlyCounts[10] != 2 || len(tr.Messages) != 2 {
		t.Fatalf("unexpected transcript: %+v err=%v", tr, err)
	}

	// FTS5 search with has:file filter.
	sr, err := st.Search(SearchRequest{Query: "spreadsheet has:file", ConversationID: convSarah})
	if err != nil || sr.TotalMatches != 1 || sr.MatchDays != 1 || sr.HitMap["2026-10-14"] != 1 {
		t.Fatalf("unexpected scoped search: %+v err=%v", sr, err)
	}

	// Global All Chats search by attachment filename + body.
	gsr, err := st.Search(SearchRequest{Query: "tax return 2025"})
	if err != nil || gsr.TotalMatches != 1 || gsr.MatchContacts != 1 || gsr.Hits[0].ConversationTitle != "David Kim" {
		t.Fatalf("unexpected global search: %+v err=%v", gsr, err)
	}

	// Links tab check.
	links, err := st.ListLinks(MediaRequest{ConversationID: convSarah})
	if err != nil || len(links) != 1 || links[0].URL != "https://signal.org/docs" {
		t.Fatalf("unexpected links: %+v err=%v", links, err)
	}

	// Media tab check.
	media, err := st.ListMedia(MediaRequest{ConversationID: convSarah})
	if err != nil || len(media) != 1 || media[0].FileName != "Q4_Data_Report.xlsx" {
		t.Fatalf("unexpected media: %+v err=%v", media, err)
	}

	// Recovery drill: wipe daily_activity and rebuild from canonical messages.
	if err := st.db.Exec("DELETE FROM daily_activity"); err != nil {
		t.Fatalf("wipe daily_activity: %v", err)
	}
	if err := st.RebuildIndexes(); err != nil {
		t.Fatalf("RebuildIndexes: %v", err)
	}
	hmAfter, err := st.GetHeatmap(convSarah, 2026)
	if err != nil || hmAfter.Days["2026-10-14"] != 2 || hmAfter.DayChars["2026-10-14"] != expectedChars {
		t.Fatalf("heatmap not restored after rebuild: %+v wantChars=%d err=%v", hmAfter, expectedChars, err)
	}

	// Delete MacBook Pro source -> removes David's message, empty David conversation, and prunes macOnlySHA blob.
	pruned, err := st.DeleteSource(srcMac.ID)
	if err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 orphan blob pruned, got %d", pruned)
	}
	if st.BlobExists(macOnlySHA) {
		t.Fatalf("expected orphan blob %s to be pruned", macOnlySHA)
	}
	if !st.BlobExists(attSHA) {
		t.Fatalf("expected referenced blob %s to remain", attSHA)
	}
	convs, err := st.ListConversations("")
	if err != nil || len(convs) != 1 || convs[0].ID != convSarah {
		t.Fatalf("expected only Sarah conversation after deleting Mac source, got %+v err=%v", convs, err)
	}
}

func TestMigration0001To0002BackupAndBackfill(t *testing.T) {
	// Rehearse upgrading an existing v0001 vault to v0002:
	// create a vault, roll daily_activity + schema_migrations back to v0001 state,
	// close, and re-open to trigger automatic pre-migration backup + backfill.
	dir := filepath.Join(t.TempDir(), "v1vault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "V1 Archive", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}

	src, _ := st.UpsertSource(Source{Label: "Laptop", SourceType: "signal_desktop", OSPlatform: "macos"})
	ct, _ := st.UpsertContact(Contact{SignalUUID: "u-mig", ProfileName: "Alex"})
	convID, _ := st.UpsertConversation("", ct.ID, "Alex", false)

	longBody := "This single message is a very long thoughtful essay with lots of text and emoji 🚀."
	ts := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC).UnixMilli()
	if _, _, err := st.InsertMessagesBatch(src.ID, []IncomingMessage{
		{
			ConversationID: convID, ConversationKey: "u-mig",
			SenderID: ct.ID, SenderKey: "u-mig",
			SentAtMs: ts, LocalDate: "2026-08-20", LocalHour: 12,
			Body: longBody,
		},
	}); err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}

	// Simulate an existing pre-0002 database state.
	if err := st.db.Exec(`
		DROP TABLE daily_activity;
		CREATE TABLE daily_activity (
			conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
			local_date      TEXT NOT NULL,
			message_count   INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (conversation_id, local_date)
		);
		INSERT INTO daily_activity(conversation_id, local_date, message_count)
		SELECT conversation_id, local_date, COUNT(*) FROM messages GROUP BY conversation_id, local_date;
		DELETE FROM schema_migrations WHERE version = 2;
	`); err != nil {
		t.Fatalf("simulate v0001 state: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close v1: %v", err)
	}

	// Re-open vault -> triggers automatic backup + 0002_daily_activity_char_count.sql backfill.
	upgraded, err := OpenVault(dir, "", kr)
	if err != nil {
		t.Fatalf("OpenVault upgrade 0001->0002: %v", err)
	}
	defer upgraded.Close()

	// Verify pre-migration backup file was written.
	baks, _ := filepath.Glob(filepath.Join(dir, VaultDBFilename+".bak-*"))
	if len(baks) == 0 {
		t.Fatalf("expected pre-migration backup file alongside %s", VaultDBFilename)
	}

	// Verify char_count backfilled accurately (UTF-8 rune length matches SQLite LENGTH(body)).
	hm, err := upgraded.GetHeatmap(convID, 2026)
	wantRunes := len([]rune(longBody))
	if err != nil || hm.Days["2026-08-20"] != 1 || hm.DayChars["2026-08-20"] != wantRunes {
		t.Fatalf("unexpected backfilled heatmap: %+v wantRunes=%d err=%v", hm, wantRunes, err)
	}
}

func TestGetRangeTranscriptMultiDayAndPagination(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rangevault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "Range Vault", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(Source{Label: "Mac", SourceType: "signal_desktop", OSPlatform: "macos"})
	ct, _ := st.UpsertContact(Contact{SignalUUID: "u-range", ProfileName: "Sarah Chen"})
	convID, _ := st.UpsertConversation("", ct.ID, "Sarah Chen", false)

	d1 := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC).UnixMilli()
	d2 := time.Date(2026, 10, 12, 14, 0, 0, 0, time.UTC).UnixMilli()
	d3 := time.Date(2026, 10, 14, 18, 0, 0, 0, time.UTC).UnixMilli()
	d4 := time.Date(2026, 10, 20, 11, 0, 0, 0, time.UTC).UnixMilli()

	if _, _, err := st.InsertMessagesBatch(src.ID, []IncomingMessage{
		{ConversationID: convID, ConversationKey: "u-range", SenderID: ct.ID, SenderKey: "u-range", SentAtMs: d1, LocalDate: "2026-10-10", LocalHour: 9, Body: "Day 10"},
		{ConversationID: convID, ConversationKey: "u-range", SenderID: ct.ID, SenderKey: "u-range", SentAtMs: d2, LocalDate: "2026-10-12", LocalHour: 14, Body: "Day 12"},
		{ConversationID: convID, ConversationKey: "u-range", SenderID: ct.ID, SenderKey: "u-range", SentAtMs: d3, LocalDate: "2026-10-14", LocalHour: 18, Body: "Day 14"},
		{ConversationID: convID, ConversationKey: "u-range", SenderID: ct.ID, SenderKey: "u-range", SentAtMs: d4, LocalDate: "2026-10-20", LocalHour: 11, Body: "Day 20 outside"},
	}); err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}

	// Reversed dates normalize automatically; excludes Oct 20.
	tr, err := st.GetRangeTranscript(convID, "2026-10-14", "2026-10-10", 2, 0)
	if err != nil {
		t.Fatalf("GetRangeTranscript: %v", err)
	}
	if tr.LocalDate != "2026-10-10" || tr.EndDate != "2026-10-14" || tr.TotalDayMessages != 3 || len(tr.Messages) != 2 {
		t.Fatalf("unexpected range page 1: %+v", tr)
	}
	if tr.HourlyCounts[9] != 1 || tr.HourlyCounts[14] != 1 || tr.HourlyCounts[18] != 1 {
		t.Fatalf("unexpected aggregated hourly counts: %+v", tr.HourlyCounts)
	}

	// Page 2 via offset returns the 3rd message chronologically.
	tr2, err := st.GetRangeTranscript(convID, "2026-10-10", "2026-10-14", 2, 2)
	if err != nil || len(tr2.Messages) != 1 || tr2.Messages[0].Body != "Day 14" {
		t.Fatalf("unexpected range page 2: %+v err=%v", tr2, err)
	}
}

func BenchmarkHeatmapAndSearch100k(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "benchvault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "Bench", "", kr)
	if err != nil {
		b.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(Source{Label: "Bench", SourceType: "signal_desktop", OSPlatform: "windows"})
	c1, _ := st.UpsertContact(Contact{SignalUUID: "u1", ProfileName: "Sarah Chen"})
	conv1, _ := st.UpsertConversation("", c1.ID, "Sarah Chen", false)

	// Seed 100,000 messages across 2025-2026 in 5,000-row transactions for fast benchmark setup.
	const totalMsgs = 100000
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	batch := make([]IncomingMessage, 0, 5000)
	for i := 0; i < totalMsgs; i++ {
		ts := base.Add(time.Duration(i*10) * time.Minute)
		body := fmt.Sprintf("Regular daily update number %d", i)
		if i%2500 == 0 {
			body = fmt.Sprintf("Quarterly spreadsheet tax return %d review", i)
		}
		batch = append(batch, IncomingMessage{
			ConversationID: conv1, ConversationKey: "u1",
			SenderID: c1.ID, SenderKey: "u1",
			SentAtMs:  ts.UnixMilli(),
			LocalDate: ts.Format("2006-01-02"),
			LocalHour: ts.Hour(),
			Body:      body,
		})
		if len(batch) == 5000 {
			if _, _, err := st.InsertMessagesBatch(src.ID, batch); err != nil {
				b.Fatalf("seed batch: %v", err)
			}
			batch = batch[:0]
		}
	}

	b.Run("Heatmap52Week_100k", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := st.GetHeatmap(conv1, 2026); err != nil {
				b.Fatalf("GetHeatmap: %v", err)
			}
		}
	})

	b.Run("FTS5SearchHitMap_100k", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := st.Search(SearchRequest{Query: "spreadsheet", ConversationID: conv1}); err != nil {
				b.Fatalf("Search: %v", err)
			}
		}
	})
}

func BenchmarkVaultUnlockArgon2id(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "argonbench")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "Bench", "correct horse battery staple", kr)
	if err != nil {
		b.Fatalf("CreateVault: %v", err)
	}
	_ = st.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := OpenVault(dir, "correct horse battery staple", kr)
		if err != nil {
			b.Fatalf("OpenVault: %v", err)
		}
		_ = s.Close()
	}
}

func TestPerformanceBudgets(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping budget assertion test in -short mode")
	}
	dir := filepath.Join(t.TempDir(), "budgetvault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "Budget", "correct horse battery staple", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	src, _ := st.UpsertSource(Source{Label: "Bench", SourceType: "signal_desktop", OSPlatform: "windows"})
	c1, _ := st.UpsertContact(Contact{SignalUUID: "u1", ProfileName: "Sarah Chen"})
	conv1, _ := st.UpsertConversation("", c1.ID, "Sarah Chen", false)

	// Seed 5,000 messages quickly to assert hot-path latency stays well within budgets.
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	batch := make([]IncomingMessage, 5000)
	for i := range batch {
		ts := base.Add(time.Duration(i*30) * time.Minute)
		body := fmt.Sprintf("Daily engineering sync update %d", i)
		if i%250 == 0 {
			body = fmt.Sprintf("Quarterly budget spreadsheet milestone %d", i)
		}
		batch[i] = IncomingMessage{
			ConversationID: conv1, ConversationKey: "u1",
			SenderID: c1.ID, SenderKey: "u1",
			SentAtMs:  ts.UnixMilli(),
			LocalDate: ts.Format("2006-01-02"),
			LocalHour: ts.Hour(),
			Body:      body,
		}
	}
	if _, _, err := st.InsertMessagesBatch(src.ID, batch); err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}

	// Budget 1: 52-week Heatmap query <= 50ms.
	t0 := time.Now()
	if _, err := st.GetHeatmap(conv1, 2026); err != nil {
		t.Fatalf("GetHeatmap: %v", err)
	}
	if d := time.Since(t0); d > 50*time.Millisecond {
		t.Fatalf("52-week heatmap exceeded 50ms budget: %v", d)
	}

	// Budget 2: FTS5 Search + Hit Map <= 150ms.
	t1 := time.Now()
	sr, err := st.Search(SearchRequest{Query: "spreadsheet", ConversationID: conv1})
	if err != nil || sr.TotalMatches == 0 {
		t.Fatalf("Search: total=%d err=%v", sr.TotalMatches, err)
	}
	if d := time.Since(t1); d > 150*time.Millisecond {
		t.Fatalf("FTS5 search exceeded 150ms budget: %v", d)
	}
	_ = st.Close()

	// Budget 3: Argon2id Vault Unlock <= 1000ms.
	t2 := time.Now()
	st2, err := OpenVault(dir, "correct horse battery staple", kr)
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}
	_ = st2.Close()
	if d := time.Since(t2); d > 1000*time.Millisecond {
		t.Fatalf("vault unlock exceeded 1000ms budget: %v", d)
	}
}

type failingSetKeyring struct{}

func (failingSetKeyring) Get(service, user string) (string, error) {
	return "", errors.New("keyring unavailable")
}
func (failingSetKeyring) Set(service, user, secret string) error {
	return errors.New("keyring write denied")
}
func (failingSetKeyring) Delete(service, user string) error { return nil }

func TestCreateVaultNeverDeletesExistingDBWithoutMeta(t *testing.T) {
	// Case A: pre-existing arbitrary cuimhne.db without vault.meta.json must be refused and left intact.
	dirA := t.TempDir()
	dbPathA := filepath.Join(dirA, VaultDBFilename)
	sentinel := []byte("PRECIOUS-PREEXISTING-DATABASE-BYTES")
	if err := os.WriteFile(dbPathA, sentinel, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateVault(dirA, "OverwriteAttempt", "pass-1234", newMemoryKeyring()); err == nil {
		t.Fatal("expected CreateVault to refuse directory containing pre-existing cuimhne.db")
	}
	got, err := os.ReadFile(dbPathA)
	if err != nil {
		t.Fatalf("CreateVault deleted pre-existing cuimhne.db: %v", err)
	}
	if string(got) != string(sentinel) {
		t.Fatalf("CreateVault corrupted pre-existing cuimhne.db: got %q", got)
	}

	// Case B: valid vault whose vault.meta.json was lost/deleted must NOT have cuimhne.db deleted.
	dirB := t.TempDir()
	stB, err := CreateVault(dirB, "RealVault", "pass-1234", newMemoryKeyring())
	if err != nil {
		t.Fatalf("CreateVault real: %v", err)
	}
	_ = stB.Close()
	dbPathB := filepath.Join(dirB, VaultDBFilename)
	origBytes, err := os.ReadFile(dbPathB)
	if err != nil || len(origBytes) == 0 {
		t.Fatalf("read original real db: err=%v len=%d", err, len(origBytes))
	}
	if err := os.Remove(filepath.Join(dirB, VaultMetaFilename)); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateVault(dirB, "RecreateAttempt", "new-pass-1234", newMemoryKeyring()); err == nil {
		t.Fatal("expected CreateVault to refuse recreating over existing real cuimhne.db")
	}
	afterBytes, err := os.ReadFile(dbPathB)
	if err != nil {
		t.Fatalf("CreateVault deleted real cuimhne.db: %v", err)
	}
	if !bytes.Equal(origBytes, afterBytes) {
		t.Fatal("CreateVault modified real cuimhne.db bytes")
	}

	// Case C: keyring write failure cleans up temp artifacts cleanly without leaving cuimhne.db or vault.meta.json.
	dirC := t.TempDir()
	if _, err := CreateVault(dirC, "FailKeyring", "", failingSetKeyring{}); err == nil {
		t.Fatal("expected CreateVault to fail when keyring.Set fails")
	}
	entries, _ := os.ReadDir(dirC)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), VaultDBFilename) || e.Name() == VaultMetaFilename {
			t.Fatalf("leftover artifact %q after failed CreateVault", e.Name())
		}
	}
}

func TestInsertMessagesBatchAlwaysRecomputesDedupHash(t *testing.T) {
	st, err := CreateVault(t.TempDir(), "DedupStore", "pass-1234", newMemoryKeyring())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(Source{Label: "S1", SourceType: "imported_archive", OSPlatform: "darwin"})
	c, _ := st.UpsertContact(Contact{SignalUUID: "aci:00000000-0000-4000-8000-000000000001", ProfileName: "Alice"})
	convID, _ := st.UpsertConversation("", c.ID, "Alice", false)
	ts := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC).UnixMilli()

	ins, skip, err := st.InsertMessagesBatch(src.ID, []IncomingMessage{{
		ConversationID:  convID,
		ConversationKey: "aci:00000000-0000-4000-8000-000000000001",
		SenderID:        c.ID,
		SenderKey:       "aci:00000000-0000-4000-8000-000000000001",
		SentAtMs:        ts,
		Body:            "Store-level dedup enforcement",
		DedupHash:       "forged-store-hash-9999",
	}})
	if err != nil || ins != 1 || skip != 0 {
		t.Fatalf("InsertMessagesBatch: ins=%d skip=%d err=%v", ins, skip, err)
	}
	_, msgMap, err := st.QueryExportData(ExportFilter{})
	if err != nil || len(msgMap[convID]) != 1 {
		t.Fatalf("QueryExportData: err=%v len=%d", err, len(msgMap[convID]))
	}
	want := ComputeDedupHash("aci:00000000-0000-4000-8000-000000000001", "aci:00000000-0000-4000-8000-000000000001", ts, "Store-level dedup enforcement")
	if got := msgMap[convID][0].DedupHash; got != want {
		t.Fatalf("store trusted caller DedupHash: got %q, want canonical %q", got, want)
	}
}

func TestPassphraseMinimumLengthPolicy(t *testing.T) {
	for _, weak := range []string{" ", "   ", "a", "short", "1234567", "  abc  "} {
		if _, err := CreateVault(t.TempDir(), "Weak", weak, newMemoryKeyring()); !errors.Is(err, ErrWeakPassphrase) {
			t.Fatalf("CreateVault(%q) = %v, want ErrWeakPassphrase", weak, err)
		}
	}
	st, err := CreateVault(t.TempDir(), "Strong", "valid-pass-8", newMemoryKeyring())
	if err != nil {
		t.Fatalf("CreateVault strong: %v", err)
	}
	defer st.Close()
	if err := st.ChangePassphrase("tiny"); !errors.Is(err, ErrWeakPassphrase) {
		t.Fatalf("ChangePassphrase(tiny) = %v, want ErrWeakPassphrase", err)
	}
}

func TestSecureDeleteEnabledAndScrubsFTSAndWAL(t *testing.T) {
	dir := t.TempDir()
	st, err := CreateVault(dir, "SecDel", "secure-del-pass", newMemoryKeyring())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Verify PRAGMA secure_delete = ON (1).
	sdVal, err := st.querySingleInt64("PRAGMA secure_delete")
	if err != nil || sdVal != 1 {
		t.Fatalf("PRAGMA secure_delete = %d (err=%v), want 1", sdVal, err)
	}

	src, _ := st.UpsertSource(Source{Label: "S1", SourceType: "signal_desktop", OSPlatform: "darwin"})
	c, _ := st.UpsertContact(Contact{SignalUUID: "aci:00000000-0000-4000-8000-000000000077", ProfileName: "Canary"})
	convID, _ := st.UpsertConversation("", c.ID, "Canary", false)
	canary := "UNIQUE_CANARY_TOKEN_99887766"
	ts := time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC).UnixMilli()
	if _, _, err := st.InsertMessagesBatch(src.ID, []IncomingMessage{{
		ConversationID: convID, ConversationKey: c.SignalUUID,
		SenderID: c.ID, SenderKey: c.SignalUUID,
		SentAtMs: ts, Body: canary,
	}}); err != nil {
		t.Fatal(err)
	}

	// Delete source, truncate WAL, and confirm both FTS5 and raw DB/WAL files contain zero traces.
	if _, err := st.DeleteSource(src.ID); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	sr, err := st.Search(SearchRequest{Query: canary})
	if err != nil || sr.TotalMatches != 0 {
		t.Fatalf("expected 0 FTS matches after DeleteSource, got %d err=%v", sr.TotalMatches, err)
	}
	st.mu.Lock()
	_ = st.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	st.mu.Unlock()
	for _, fname := range []string{VaultDBFilename, VaultDBFilename + "-wal"} {
		if raw, rErr := os.ReadFile(filepath.Join(dir, fname)); rErr == nil {
			if bytes.Contains(raw, []byte(canary)) {
				t.Fatalf("plaintext canary leaked in %s after deletion", fname)
			}
		}
	}
}

func TestDeleteVaultWipesKeyringAndRemovesFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "wipe-vault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "WipeTest", "", kr)
	if err != nil {
		t.Fatal(err)
	}
	vaultID := st.Meta().VaultID
	if _, _, _, err := st.PutBlob([]byte("encrypted blob payload")); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	if err := DeleteVault(dir, kr); err != nil {
		t.Fatalf("DeleteVault: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("expected vault directory to be removed, stat err=%v", err)
	}
	if _, err := kr.Get(keyringService, vaultID); err == nil {
		t.Fatal("expected keyring KEK to be deleted by DeleteVault")
	}
}

func TestWipeVaultKeyMaterialOverwritesReadOnlyMetaAndHeader(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ro-wipe-vault")
	st, err := CreateVault(dir, "ReadOnlyWipe", "wipe-pass-123", newMemoryKeyring())
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	metaPath := filepath.Join(dir, VaultMetaFilename)
	dbPath := filepath.Join(dir, VaultDBFilename)

	origMeta, err := os.ReadFile(metaPath)
	if err != nil || len(origMeta) == 0 || bytes.Equal(origMeta, make([]byte, len(origMeta))) {
		t.Fatalf("expected non-zero vault.meta.json before wipe, len=%d err=%v", len(origMeta), err)
	}
	origDB, err := os.ReadFile(dbPath)
	if err != nil || len(origDB) < vaultHeaderWipeBytes {
		t.Fatalf("expected cuimhne.db >= %d bytes, len=%d err=%v", vaultHeaderWipeBytes, len(origDB), err)
	}

	// Mark both files read-only (0444); wipeVaultKeyMaterial MUST chmod and zero-fill them rather than skipping.
	if err := os.Chmod(metaPath, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dbPath, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(metaPath, 0o600)
		_ = os.Chmod(dbPath, 0o600)
	})

	if wrote, err := wipeVaultKeyMaterial(dir); err != nil || !wrote {
		t.Fatalf("wipeVaultKeyMaterial failed on 0444 files: wrote=%v err=%v", wrote, err)
	}

	wipedMeta, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(wipedMeta) != len(origMeta) || !bytes.Equal(wipedMeta, make([]byte, len(wipedMeta))) {
		t.Fatalf("vault.meta.json was NOT completely zero-filled (len=%d)", len(wipedMeta))
	}

	wipedDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wipedDB[:vaultHeaderWipeBytes], make([]byte, vaultHeaderWipeBytes)) {
		t.Fatalf("first %d bytes of cuimhne.db were NOT zero-filled", vaultHeaderWipeBytes)
	}
}

type failingDeleteKeyring struct {
	*memoryKeyring
	err error
}

func (f failingDeleteKeyring) Delete(_, _ string) error {
	return f.err
}

func TestDeleteVaultSurfacesKeyringDeleteError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "kr-fail-vault")
	kr := failingDeleteKeyring{memoryKeyring: newMemoryKeyring(), err: errors.New("keyring backend locked")}
	st, err := CreateVault(dir, "KeyringErr", "", kr)
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	err = DeleteVault(dir, kr)
	if err == nil || !strings.Contains(err.Error(), "keyring backend locked") {
		t.Fatalf("DeleteVault swallowed kr.Delete error: got %v", err)
	}
}

func TestDeleteVaultRenameFailureLeavesVaultIntact(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("POSIX directory permission test not applicable as root or on Windows")
	}
	parent := filepath.Join(t.TempDir(), "locked-parent")
	vaultDir := filepath.Join(parent, "intact-vault")
	st, err := CreateVault(vaultDir, "Intact", "intact-pass-9", newMemoryKeyring())
	if err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	// Capture DB hash before failed delete so we prove cuimhne.db bytes were untouched.
	dbBefore, err := os.ReadFile(filepath.Join(vaultDir, VaultDBFilename))
	if err != nil {
		t.Fatal(err)
	}
	hashBefore := sha256.Sum256(dbBefore)

	// Make parent directory non-writable so staging rename fails.
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })

	if err := DeleteVault(vaultDir, newMemoryKeyring()); err == nil {
		t.Fatal("expected DeleteVault to fail when parent directory is non-writable")
	}

	// Vault metadata and database MUST remain completely intact and retryable after restoring permissions.
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	meta, err := ReadVaultMeta(vaultDir)
	if err != nil || meta.Name != "Intact" {
		t.Fatalf("failed DeleteVault corrupted vault.meta.json: meta=%+v err=%v", meta, err)
	}
	dbAfter, err := os.ReadFile(filepath.Join(vaultDir, VaultDBFilename))
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(dbAfter) != hashBefore {
		t.Fatal("failed DeleteVault modified cuimhne.db bytes")
	}
	if err := DeleteVault(vaultDir, newMemoryKeyring()); err != nil {
		t.Fatalf("retry DeleteVault after restoring permissions failed: %v", err)
	}
}

func TestDeleteVaultWipeFailureRollsBackRename(t *testing.T) {
	parent := t.TempDir()
	vaultDir := filepath.Join(parent, "rollback-vault")
	kr := newMemoryKeyring()
	st, err := CreateVault(vaultDir, "Rollback", "", kr)
	if err != nil {
		t.Fatal(err)
	}
	vaultID := st.Meta().VaultID
	_ = st.Close()

	// Simulate wipe failing before any byte is written (e.g., immutable vault.meta.json).
	err = deleteVaultWithWiper(vaultDir, kr, func(string) (bool, error) {
		return false, errors.New("immutable meta file")
	})
	if err == nil || !strings.Contains(err.Error(), "immutable meta file") {
		t.Fatalf("expected wipe failure error, got %v", err)
	}

	// Rename MUST have been rolled back to the original path, with no leftover .deleting-* dir and intact keyring.
	if meta, rErr := ReadVaultMeta(vaultDir); rErr != nil || meta.Name != "Rollback" {
		t.Fatalf("expected vault restored at original path after pre-write wipe failure, meta=%+v err=%v", meta, rErr)
	}
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".deleting-") {
			t.Fatalf("leftover staging dir %q after rollback", e.Name())
		}
	}
	if _, kErr := kr.Get(keyringService, vaultID); kErr != nil {
		t.Fatalf("keyring entry should remain intact after rolled-back delete: %v", kErr)
	}
}

func TestUpsertContactAndConversationUpgradesPlaceholderAndExplicitGroupOnly(t *testing.T) {
	st, err := CreateVault(t.TempDir(), "UpgradeTest", "upgrade-pass-8", newMemoryKeyring())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. Bare-UUID placeholder "Unknown Contact" MUST be upgraded when a later import provides a real name.
	c1, err := st.UpsertContact(Contact{SignalUUID: "aci:aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", ProfileName: "Unknown Contact"})
	if err != nil {
		t.Fatal(err)
	}
	conv1, err := st.UpsertConversation("", c1.ID, "Unknown Contact", false)
	if err != nil {
		t.Fatal(err)
	}
	c1Up, err := st.UpsertContact(Contact{SignalUUID: c1.SignalUUID, ProfileName: "Maya Lin"})
	if err != nil {
		t.Fatal(err)
	}
	if c1Up.ProfileName != "Maya Lin" {
		t.Fatalf("expected Unknown Contact placeholder to upgrade to Maya Lin, got %q", c1Up.ProfileName)
	}
	if _, err := st.UpsertConversation(conv1, c1.ID, "Maya Lin", false); err != nil {
		t.Fatal(err)
	}
	// Once real name is set, a weaker later import must NOT rename it or widen a non-group: DM.
	c1Weak, err := st.UpsertContact(Contact{SignalUUID: c1.SignalUUID, ProfileName: "Maya L.", IsGroup: true})
	if err != nil {
		t.Fatal(err)
	}
	if c1Weak.ProfileName != "Maya Lin" || c1Weak.IsGroup {
		t.Fatalf("weaker import corrupted contact: got name=%q isGroup=%v", c1Weak.ProfileName, c1Weak.IsGroup)
	}

	// 2. Authoritative group: key CAN widen is_group from 0 -> 1 on both contact and conversation.
	g1, err := st.UpsertContact(Contact{SignalUUID: "group:deadbeef", ProfileName: "Ops Team", IsGroup: false})
	if err != nil {
		t.Fatal(err)
	}
	gConv, err := st.UpsertConversation("", g1.ID, "Ops Team", false)
	if err != nil {
		t.Fatal(err)
	}
	g1Up, err := st.UpsertContact(Contact{SignalUUID: "group:deadbeef", ProfileName: "Ops Team", IsGroup: true})
	if err != nil {
		t.Fatal(err)
	}
	if !g1Up.IsGroup {
		t.Fatal("expected explicit group: key to widen contact is_group 0 -> 1")
	}
	if _, err := st.UpsertConversation(gConv, g1.ID, "Ops Team", true); err != nil {
		t.Fatal(err)
	}
	convs, err := st.ListConversations("")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range convs {
		if c.ID == conv1 && (c.Title != "Maya Lin" || c.IsGroup) {
			t.Fatalf("unexpected conv1 state: %+v", c)
		}
		if c.ID == gConv && !c.IsGroup {
			t.Fatalf("expected explicit group: key to widen conversation is_group 0 -> 1, got %+v", c)
		}
	}
}

func TestUpsertSourceReusesSignalDesktopSource(t *testing.T) {
	st, err := CreateVault(t.TempDir(), "ReuseSrc", "reuse-pass-8", newMemoryKeyring())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	s1, err := st.UpsertSource(Source{Label: "Signal Desktop (demo.local)", SourceType: "signal_desktop", OSPlatform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := st.UpsertSource(Source{Label: "Signal Desktop (demo.local)", SourceType: "signal_desktop", OSPlatform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	if s1.ID != s2.ID {
		t.Fatalf("repeated local Signal Desktop sync minted a second source ID: %s vs %s", s1.ID, s2.ID)
	}
	sources, err := st.ListSources()
	if err != nil || len(sources) != 1 {
		t.Fatalf("expected 1 signal_desktop source row, got %+v err=%v", sources, err)
	}
}

func TestMigration0004MergesDuplicateSourcesAndLegacyDedupMessages(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mig4-vault")
	kr := newMemoryKeyring()
	st, err := CreateVault(dir, "Mig4", "mig4-pass-8", kr)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an upgraded vault where:
	// - Sync #1 (7h ago) created source A and wrote messages using the legacy NUL-delimited dedup_hash.
	// - Sync #2 (just now, before this fix) created duplicate source B and wrote duplicate copies
	//   of the same messages & media attachments using the new length-framed dedup_hash, plus 1 new message.
	ct, _ := st.UpsertContact(Contact{SignalUUID: "aci:11111111-1111-4111-8111-111111111111", ProfileName: "Alex"})
	convID, _ := st.UpsertConversation("", ct.ID, "Alex", false)
	shaImg, szImg, _, err := st.PutBlob([]byte("fake-sweater-jpeg-bytes"))
	if err != nil {
		t.Fatal(err)
	}

	srcOldID := NewULID()
	srcNewID := NewULID()
	tOld := time.Date(2026, 11, 30, 12, 54, 0, 0, time.UTC).UnixMilli()
	tNew := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC).UnixMilli()
	legacyHashText := computeLegacyDedupHash(ct.SignalUUID, "self", tOld, "Check this out")
	legacyHashMedia := computeLegacyDedupHash(ct.SignalUUID, "self", tOld+1000, "")
	legacyOnlyHash := computeLegacyDedupHash(ct.SignalUUID, ct.SignalUUID, tOld+2000, "Legacy only message")

	// Insert two duplicate signal_desktop sources directly and seed legacy + canonical duplicate rows.
	if err := st.db.Exec(
		"INSERT INTO sources (id, label, source_type, os_platform, last_synced_at, message_count) VALUES " +
			"('" + srcOldID + "', 'Signal Desktop (demo.local)', 'signal_desktop', 'macos', 1700000000000, 3)," +
			"('" + srcNewID + "', 'Signal Desktop (demo.local)', 'signal_desktop', 'macos', 1700010000000, 3);",
	); err != nil {
		t.Fatalf("seed duplicate sources: %v", err)
	}
	// Seed legacy NUL-hashed rows owned by srcOldID.
	if err := st.execBound(`
		INSERT INTO messages (conversation_id, sender_id, source_id, sent_at_ms, local_date, local_hour, is_outgoing, body, dedup_hash, created_at)
		VALUES (?, NULL, ?, ?, '2026-11-30', 12, 1, 'Check this out', ?, ?)
	`, convID, srcOldID, tOld, legacyHashText, tOld); err != nil {
		t.Fatalf("seed legacy text msg: %v", err)
	}
	if err := st.execBound(`
		INSERT INTO messages (conversation_id, sender_id, source_id, sent_at_ms, local_date, local_hour, is_outgoing, body, dedup_hash, created_at)
		VALUES (?, NULL, ?, ?, '2026-11-30', 12, 1, '', ?, ?)
	`, convID, srcOldID, tOld+1000, legacyHashMedia, tOld+1000); err != nil {
		t.Fatalf("seed legacy media msg: %v", err)
	}
	legacyMediaMsgID, _ := st.querySingleInt64("SELECT id FROM messages WHERE dedup_hash = ?", legacyHashMedia)
	if err := st.execBound(`
		INSERT INTO attachments (id, message_id, file_name, mime_type, size_bytes, sha256)
		VALUES (?, ?, 'signal-2026-11-30.jpg', 'image/jpeg', ?, ?)
	`, NewULID(), legacyMediaMsgID, szImg, shaImg); err != nil {
		t.Fatalf("seed legacy attachment: %v", err)
	}
	if err := st.execBound(`
		INSERT INTO messages (conversation_id, sender_id, source_id, sent_at_ms, local_date, local_hour, is_outgoing, body, dedup_hash, created_at)
		VALUES (?, ?, ?, ?, '2026-11-30', 12, 0, 'Legacy only message', ?, ?)
	`, convID, ct.ID, srcOldID, tOld+2000, legacyOnlyHash, tOld+2000); err != nil {
		t.Fatalf("seed legacy-only msg: %v", err)
	}
	if err := st.db.Exec("INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at) SELECT id, source_id, created_at FROM messages"); err != nil {
		t.Fatal(err)
	}

	// Seed canonical duplicates (from a buggy re-sync before v0.1.4) + 1 genuinely new message under srcNewID.
	canonText := ComputeDedupHash(ct.SignalUUID, "self", tOld, "Check this out")
	canonMedia := ComputeDedupHash(ct.SignalUUID, "self", tOld+1000, "")
	canonNew := ComputeDedupHash(ct.SignalUUID, "self", tNew, "Brand new message")
	if err := st.execBound(`
		INSERT INTO messages (conversation_id, sender_id, source_id, sent_at_ms, local_date, local_hour, is_outgoing, body, dedup_hash, created_at)
		VALUES (?, NULL, ?, ?, '2026-11-30', 12, 1, 'Check this out', ?, ?)
	`, convID, srcNewID, tOld, canonText, tNew); err != nil {
		t.Fatal(err)
	}
	if err := st.execBound(`
		INSERT INTO messages (conversation_id, sender_id, source_id, sent_at_ms, local_date, local_hour, is_outgoing, body, dedup_hash, created_at)
		VALUES (?, NULL, ?, ?, '2026-11-30', 12, 1, '', ?, ?)
	`, convID, srcNewID, tOld+1000, canonMedia, tNew); err != nil {
		t.Fatal(err)
	}
	canonMediaMsgID, _ := st.querySingleInt64("SELECT id FROM messages WHERE dedup_hash = ?", canonMedia)
	if err := st.execBound(`
		INSERT INTO attachments (id, message_id, file_name, mime_type, size_bytes, sha256)
		VALUES (?, ?, 'signal-2026-11-30.jpg', 'image/jpeg', ?, ?)
	`, NewULID(), canonMediaMsgID, szImg, shaImg); err != nil {
		t.Fatal(err)
	}
	if err := st.execBound(`
		INSERT INTO messages (conversation_id, sender_id, source_id, sent_at_ms, local_date, local_hour, is_outgoing, body, dedup_hash, created_at)
		VALUES (?, NULL, ?, ?, '2026-12-01', 15, 1, 'Brand new message', ?, ?)
	`, convID, srcNewID, tNew, canonNew, tNew); err != nil {
		t.Fatal(err)
	}
	if err := st.db.Exec("INSERT OR IGNORE INTO message_sources (message_id, source_id, seen_at) SELECT id, source_id, created_at FROM messages"); err != nil {
		t.Fatal(err)
	}

	// Roll schema_migrations back to v3 so OpenVault runs migration 0004 cleanly.
	if err := st.db.Exec("DELETE FROM schema_migrations WHERE version >= 4"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Re-open vault -> runs pre-migration backup + migration 0004 reconciliation.
	reopened, err := OpenVault(dir, "mig4-pass-8", kr)
	if err != nil {
		t.Fatalf("OpenVault migration 0004: %v", err)
	}
	defer reopened.Close()

	// 1. Pre-migration backup created.
	baks, _ := filepath.Glob(filepath.Join(dir, VaultDBFilename+".bak-*"))
	if len(baks) == 0 {
		t.Fatal("expected pre-migration backup before migration 0004")
	}

	// 2. Duplicate signal_desktop sources merged into 1 (keeping the newest srcNewID).
	sources, err := reopened.ListSources()
	if err != nil || len(sources) != 1 || sources[0].ID != srcNewID || sources[0].MessageCount != 4 {
		t.Fatalf("expected 1 merged source (%s) with 4 messages, got %+v err=%v", srcNewID, sources, err)
	}

	// 3. Total messages collapsed from 6 (4 unique + 2 legacy duplicates) -> 4 unique,
	//    and media gallery has 1 copy of the sweater photo (not 2!).
	total, err := reopened.TotalMessageCount()
	if err != nil || total != 4 {
		t.Fatalf("expected 4 deduplicated messages, got %d err=%v", total, err)
	}
	media, err := reopened.ListMedia(MediaRequest{ConversationID: convID, Limit: 50})
	if err != nil || len(media) != 1 {
		t.Fatalf("expected 1 deduplicated attachment in Media gallery, got %d err=%v", len(media), err)
	}

	// 4. Subsequent re-sync of all 4 messages inserts 0 duplicates and keeps 1 source.
	srcAfter, err := reopened.UpsertSource(Source{Label: "Signal Desktop (demo.local)", SourceType: "signal_desktop", OSPlatform: "macos"})
	if err != nil || srcAfter.ID != srcNewID {
		t.Fatalf("re-sync did not reuse merged source ID: got %+v err=%v", srcAfter, err)
	}
	ins, skip, err := reopened.InsertMessagesBatch(srcAfter.ID, []IncomingMessage{
		{ConversationID: convID, ConversationKey: ct.SignalUUID, SenderKey: "self", SentAtMs: tOld, IsOutgoing: true, Body: "Check this out"},
		{ConversationID: convID, ConversationKey: ct.SignalUUID, SenderKey: "self", SentAtMs: tOld + 1000, IsOutgoing: true, Body: "", Attachments: []IncomingAttachment{{FileName: "signal-2026-11-30.jpg", MimeType: "image/jpeg", SizeBytes: szImg, SHA256: shaImg}}},
		{ConversationID: convID, ConversationKey: ct.SignalUUID, SenderID: ct.ID, SenderKey: ct.SignalUUID, SentAtMs: tOld + 2000, Body: "Legacy only message"},
		{ConversationID: convID, ConversationKey: ct.SignalUUID, SenderKey: "self", SentAtMs: tNew, IsOutgoing: true, Body: "Brand new message"},
	})
	if err != nil || ins != 0 || skip != 4 {
		t.Fatalf("expected 0 inserted and 4 skipped on re-sync, got ins=%d skip=%d err=%v", ins, skip, err)
	}
}
