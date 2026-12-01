package ingest

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tbvdm/sigtop/sqlcipher"

	"github.com/crueber/cuimhne/internal/store"
)

func TestResolveContainedFileTable(t *testing.T) {
	parent := t.TempDir()
	baseDir := filepath.Join(parent, "export")
	if err := os.MkdirAll(filepath.Join(baseDir, "media"), 0o700); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	insideFile := filepath.Join(baseDir, "media", "ok.txt")
	if err := os.WriteFile(insideFile, []byte("SAFE"), 0o600); err != nil {
		t.Fatal(err)
	}
	escapeLink := filepath.Join(baseDir, "media", "evil-link.txt")
	_ = os.Symlink(outsideFile, escapeLink)

	cases := []struct {
		name    string
		rel     string
		wantErr bool
	}{
		{"valid nested file", "media/ok.txt", false},
		{"parent traversal", "../secret.txt", true},
		{"multi-level traversal", "../../etc/passwd", true},
		{"nested escape", "media/../../secret.txt", true},
		{"absolute path", outsideFile, true},
		{"symlink escape", "media/evil-link.txt", true},
		{"empty path", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveContainedFile(baseDir, tc.rel)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error for %q, got allowed path %q", tc.rel, got)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("expected valid path for %q, got error: %v", tc.rel, err)
			}
		})
	}
}

func TestImportMarkdownBlocksParentDirectoryEscape(t *testing.T) {
	parent := t.TempDir()
	// Plant a "secret" sibling file in the parent directory (previously bypassed by cleanParent).
	secretPath := filepath.Join(parent, "id_rsa")
	if err := os.WriteFile(secretPath, []byte("PRIVATE-KEY-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	exportDir := filepath.Join(parent, "signal-export")
	if err := os.MkdirAll(filepath.Join(exportDir, "media"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exportDir, "media", "safe.txt"), []byte("safe media"), 0o600); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(exportDir, "Alice.md")
	// Use media/../../id_rsa so extractMDLinks extracts it (contains "media/") and
	// genuinely exercises resolveContainedFile rather than being dropped by the link regex.
	escapeLink := "media/../../id_rsa"
	if _, gotLinks := extractMDLinks("[secret](" + escapeLink + ")"); len(gotLinks) != 1 || gotLinks[0] != escapeLink {
		t.Fatalf("test setup broken: extractMDLinks must extract %q, got %v", escapeLink, gotLinks)
	}
	mdContent := "## 2026-06-01\n**Alice** `10:00`: Look [secret](" + escapeLink + ") and [ok](media/safe.txt)\n"
	if err := os.WriteFile(mdPath, []byte(mdContent), 0o600); err != nil {
		t.Fatal(err)
	}

	vaultDir := t.TempDir()
	st, err := store.CreateVault(vaultDir, "Test", "pass-1234", nil)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	res, err := ImportArchive(st, exportDir, "MDExport", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive: %v", err)
	}
	if res.BlobsStored != 1 {
		t.Fatalf("expected only 1 safe blob stored (../id_rsa must be rejected), got %d", res.BlobsStored)
	}
}

func TestCuimhneBundleRejectsWrongPassphraseAndZipBomb(t *testing.T) {
	// 1. Build a real encrypted vault meta, then pack a zip-bomb entry alongside it.
	srcVault := t.TempDir()
	stSrc, err := store.CreateVault(srcVault, "Src", "real-pass", nil)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	_ = stSrc.Close()
	metaBytes, err := os.ReadFile(filepath.Join(srcVault, store.VaultMetaFilename))
	if err != nil {
		t.Fatal(err)
	}

	bombZipPath := filepath.Join(t.TempDir(), "bomb.cuimhne")
	f, err := os.Create(bombZipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	mw, _ := zw.Create(store.VaultMetaFilename)
	_, _ = mw.Write(metaBytes)
	// 4 MiB of zeros compresses to ~4 KiB -> compression ratio ~1000:1 (> 100:1 cap).
	bw, _ := zw.Create("cuimhne.db")
	_, _ = bw.Write(bytes.Repeat([]byte{0}, 4*1024*1024))
	_ = zw.Close()
	_ = f.Close()

	dstVault := t.TempDir()
	dst, err := store.CreateVault(dstVault, "Dst", "dst-pass", nil)
	if err != nil {
		t.Fatalf("CreateVault dst: %v", err)
	}
	defer dst.Close()

	// Wrong passphrase fails fast before expanding the bomb entry.
	if _, err := ImportArchive(dst, bombZipPath, "WrongPass", "wrong-pass", nil); err == nil {
		t.Fatal("expected wrong passphrase error")
	}

	// Correct passphrase triggers the compression ratio cap and aborts safely.
	_, err = ImportArchive(dst, bombZipPath, "Bomb", "real-pass", nil)
	if err == nil || !strings.Contains(err.Error(), "compression ratio") {
		t.Fatalf("expected zip-bomb compression ratio rejection, got: %v", err)
	}
}

func TestImportCuimhneJSONRecomputesDedupAndDedupsAcrossFormats(t *testing.T) {
	exportDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(exportDir, "media"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exportDir, "media", "note.txt"), []byte("attached"), 0o600); err != nil {
		t.Fatal(err)
	}

	ts := time.Date(2026, 7, 15, 14, 30, 0, 0, time.Local).UnixMilli()
	// 1. Write Cuimhne JSON export with a FORGED dedup_hash (must be ignored & recomputed).
	payload := map[string]any{
		"schema_version": 1,
		"conversations": []map[string]any{{
			"id":    "c1",
			"title": "Sarah Chen",
			"messages": []map[string]any{{
				"sender_name": "Sarah Chen",
				"sent_at_ms":  ts,
				"local_date":  "2026-07-15",
				"local_hour":  14,
				"is_outgoing": false,
				"body":        "Cross-format dedup check",
				"dedup_hash":  "forged-attacker-hash-0000",
				"attachments": []map[string]any{{
					"file_name": "note.txt",
					"mime_type": "text/plain",
					"rel_path":  "media/note.txt",
				}},
			}},
		}},
	}
	jsonBytes, _ := json.Marshal(payload)
	jsonPath := filepath.Join(exportDir, "export.json")
	if err := os.WriteFile(jsonPath, jsonBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Write the exact same message as Markdown in a separate export folder.
	mdDir := t.TempDir()
	mdPath := filepath.Join(mdDir, "Sarah Chen.md")
	mdText := "## 2026-07-15\n**Sarah Chen** `14:30`: Cross-format dedup check\n"
	if err := os.WriteFile(mdPath, []byte(mdText), 0o600); err != nil {
		t.Fatal(err)
	}

	dstDir := t.TempDir()
	dst, err := store.CreateVault(dstDir, "DedupCross", "pass-cross", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	r1, err := ImportArchive(dst, jsonPath, "JSONSrc", "", nil)
	if err != nil || r1.MessagesInserted != 1 || r1.BlobsStored != 1 {
		t.Fatalf("JSON import failed: %+v err=%v", r1, err)
	}
	// Verify forged dedup_hash was NOT stored verbatim.
	convs, msgMap, err := dst.QueryExportData(store.ExportFilter{})
	if err != nil || len(convs) != 1 || len(msgMap[convs[0].ID]) != 1 {
		t.Fatalf("unexpected query export: convs=%d err=%v", len(convs), err)
	}
	if msgMap[convs[0].ID][0].DedupHash == "forged-attacker-hash-0000" {
		t.Fatal("importer trusted forged dedup_hash from untrusted JSON")
	}

	// Now import Markdown copy of the same conversation -> must dedup (0 new rows, 1 skipped)!
	r2, err := ImportArchive(dst, mdDir, "MDSrc", "", nil)
	if err != nil {
		t.Fatalf("MD import failed: %v", err)
	}
	if r2.MessagesInserted != 0 || r2.MessagesSkipped != 1 {
		t.Fatalf("expected cross-format dedup (0 inserted, 1 skipped), got ins=%d skip=%d", r2.MessagesInserted, r2.MessagesSkipped)
	}
}

func TestImportPlaintextSQLiteArchive(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "signal-plain.sqlite")
	db, err := sqlcipher.OpenFlags(dbPath, sqlcipher.OpenReadWrite|sqlcipher.OpenCreate)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Exec(`
		CREATE TABLE conversations (id TEXT PRIMARY KEY, name TEXT, profileFullName TEXT, profileName TEXT, type TEXT, e164 TEXT);
		CREATE TABLE messages (id TEXT PRIMARY KEY, conversationId TEXT, sent_at INTEGER, type TEXT, body TEXT);
		INSERT INTO conversations VALUES ('00000000-0000-4000-8000-000000000099', 'Marcus Vance', '', '', 'private', '+15550199');
		INSERT INTO messages VALUES ('m1', '00000000-0000-4000-8000-000000000099', 1775000000000, 'incoming', 'Hello from plaintext sqlite');
		INSERT INTO messages VALUES ('m2', '00000000-0000-4000-8000-000000000099', 1775000060000, 'outgoing', 'Reply from self');
	`); err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}
	_ = db.Close()

	dstDir := t.TempDir()
	dst, err := store.CreateVault(dstDir, "SQLiteTest", "pass-sql", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	res, err := ImportArchive(dst, dbPath, "PlainSQLite", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive sqlite: %v", err)
	}
	if res.MessagesInserted != 2 {
		t.Fatalf("expected 2 messages imported from plaintext sqlite, got %+v", res)
	}
	// Re-importing is idempotent (0 inserted, 2 skipped).
	res2, err := ImportArchive(dst, dbPath, "PlainSQLite2", "", nil)
	if err != nil || res2.MessagesInserted != 0 || res2.MessagesSkipped != 2 {
		t.Fatalf("expected idempotent re-import, got %+v err=%v", res2, err)
	}
}

func TestExtractZipCaps(t *testing.T) {
	makeZip := func(files map[string][]byte) *zip.ReadCloser {
		p := filepath.Join(t.TempDir(), "test.zip")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		for name, data := range files {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		_ = zw.Close()
		_ = f.Close()
		zr, err := zip.OpenReader(p)
		if err != nil {
			t.Fatal(err)
		}
		return zr
	}

	// 1. Entry-count cap
	zr1 := makeZip(map[string][]byte{"a.txt": []byte("1"), "b.txt": []byte("2"), "c.txt": []byte("3")})
	defer zr1.Close()
	err := extractZipEntriesWithLimits(zr1.File, t.TempDir(), nil, zipExtractLimits{
		maxEntries: 2, maxEntryBytes: 1024, maxTotalBytes: 4096, maxRatio: 100, ratioThreshold: 1 << 20,
	})
	if err == nil || !strings.Contains(err.Error(), "entry count") {
		t.Fatalf("expected entry-count rejection, got: %v", err)
	}

	// 2. Per-entry size cap
	zr2 := makeZip(map[string][]byte{"big.bin": bytes.Repeat([]byte("A"), 2048)})
	defer zr2.Close()
	err = extractZipEntriesWithLimits(zr2.File, t.TempDir(), nil, zipExtractLimits{
		maxEntries: 10, maxEntryBytes: 1024, maxTotalBytes: 8192, maxRatio: 100, ratioThreshold: 1 << 20,
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds maximum allowed size") {
		t.Fatalf("expected per-entry size rejection, got: %v", err)
	}

	// 3. Total uncompressed size cap across multiple smaller entries
	zr3 := makeZip(map[string][]byte{
		"p1.bin": bytes.Repeat([]byte("A"), 600),
		"p2.bin": bytes.Repeat([]byte("B"), 600),
	})
	defer zr3.Close()
	err = extractZipEntriesWithLimits(zr3.File, t.TempDir(), nil, zipExtractLimits{
		maxEntries: 10, maxEntryBytes: 1024, maxTotalBytes: 1000, maxRatio: 100, ratioThreshold: 1 << 20,
	})
	if err == nil || !strings.Contains(err.Error(), "maximum uncompressed size") {
		t.Fatalf("expected total-size rejection, got: %v", err)
	}
}

func TestImportMarkdownAndTextSkipOversizedLine(t *testing.T) {
	giant := strings.Repeat("x", maxChatLineBytes+4096)

	// Markdown with >4MiB line sandwiched between two valid messages
	mdDir := t.TempDir()
	mdContent := "## 2026-06-02\n" +
		"**Alice** `09:00`: First valid markdown message\n" +
		"**Alice** `09:01`: " + giant + "\n" +
		"**Alice** `09:02`: Second valid markdown message\n"
	if err := os.WriteFile(filepath.Join(mdDir, "Alice.md"), []byte(mdContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Plain text with >4MiB line sandwiched between two valid messages
	txtDir := t.TempDir()
	txtContent := "[2026-06-02 10:00:00] Bob: First valid text message\n" +
		"[2026-06-02 10:01:00] Bob: " + giant + "\n" +
		"[2026-06-02 10:02:00] Bob: Second valid text message\n"
	if err := os.WriteFile(filepath.Join(txtDir, "Bob.txt"), []byte(txtContent), 0o600); err != nil {
		t.Fatal(err)
	}

	dst, err := store.CreateVault(t.TempDir(), "BigLineVault", "pass-1234", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	rMD, err := ImportArchive(dst, mdDir, "GiantMD", "", nil)
	if err != nil {
		t.Fatalf("markdown import with >4MiB line failed: %v", err)
	}
	if rMD.MessagesInserted != 2 || rMD.LinesSkipped != 1 {
		t.Fatalf("expected 2 valid markdown messages and 1 LinesSkipped, got %+v", rMD)
	}

	rTXT, err := ImportArchive(dst, txtDir, "GiantTXT", "", nil)
	if err != nil {
		t.Fatalf("text import with >4MiB line failed: %v", err)
	}
	if rTXT.MessagesInserted != 2 || rTXT.LinesSkipped != 1 {
		t.Fatalf("expected 2 valid text messages and 1 LinesSkipped, got %+v", rTXT)
	}
}

func TestCanonicalConvKeyAndGroupDedupAcrossFormats(t *testing.T) {
	// 1. Bare UUID and parenthesized UUID must both normalize to aci:<uuid>.
	bare := "00000000-0000-4000-8000-000000000042"
	if got := canonicalConvKey(bare, "", "Alice"); got != "aci:"+bare {
		t.Fatalf("canonicalConvKey(bare UUID) = %q, want %q", got, "aci:"+bare)
	}
	if got := canonicalConvKey("("+strings.ToUpper(bare)+")", "", "Alice"); got != "aci:"+bare {
		t.Fatalf("canonicalConvKey(parenthesized uppercase UUID) = %q, want %q", got, "aci:"+bare)
	}

	// 2. HTML + Markdown group archives must detect is_group=true and unify group sender keys
	//    with existing aci: contacts so re-importing across formats produces zero duplicates.
	dst, err := store.CreateVault(t.TempDir(), "GroupDedup", "pass-1234", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	// Seed existing live contacts + group (as live Signal Desktop / JSONL would).
	srcLive, _ := dst.UpsertSource(store.Source{Label: "Live", SourceType: "signal_desktop", OSPlatform: "darwin"})
	alice, _ := dst.UpsertContact(store.Contact{SignalUUID: "aci:00000000-0000-4000-8000-000000000011", ProfileName: "Alice"})
	bob, _ := dst.UpsertContact(store.Contact{SignalUUID: "aci:00000000-0000-4000-8000-000000000022", ProfileName: "Bob"})
	grp, _ := dst.UpsertContact(store.Contact{SignalUUID: "group:team-alpha", ProfileName: "Team Alpha", IsGroup: true})
	grpConvID, _ := dst.UpsertConversation("", grp.ID, "Team Alpha", true)
	ts1 := time.Date(2026, 7, 20, 10, 0, 0, 0, time.Local).UnixMilli()
	ts2 := time.Date(2026, 7, 20, 10, 5, 0, 0, time.Local).UnixMilli()
	if _, _, err := dst.InsertMessagesBatch(srcLive.ID, []store.IncomingMessage{
		{ConversationID: grpConvID, ConversationKey: grp.SignalUUID, SenderID: alice.ID, SenderKey: alice.SignalUUID, SentAtMs: ts1, Body: "Morning team"},
		{ConversationID: grpConvID, ConversationKey: grp.SignalUUID, SenderID: bob.ID, SenderKey: bob.SignalUUID, SentAtMs: ts2, Body: "Ready to ship"},
	}); err != nil {
		t.Fatal(err)
	}

	// Import the exact same group chat as HTML.
	htmlDir := t.TempDir()
	htmlContent := `<!doctype html><html><body>
<div class="day">2026-07-20</div>
<div class="msg in"><div class="sender">Alice</div><div class="bubble">Morning team</div><div class="ts">10:00</div></div>
<div class="msg in"><div class="sender">Bob</div><div class="bubble">Ready to ship</div><div class="ts">10:05</div></div>
</body></html>`
	if err := os.WriteFile(filepath.Join(htmlDir, "Team Alpha.html"), []byte(htmlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	rHTML, err := ImportArchive(dst, htmlDir, "HTMLGroup", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive HTML group: %v", err)
	}
	if rHTML.MessagesInserted != 0 || rHTML.MessagesSkipped != 2 {
		t.Fatalf("expected HTML group import to dedup cleanly against live group (0 ins, 2 skip), got ins=%d skip=%d", rHTML.MessagesInserted, rHTML.MessagesSkipped)
	}

	// Also verify a brand-new Markdown group archive is stored with is_group=true.
	mdDir := t.TempDir()
	mdContent := "## 2026-07-21\n**Carol** `11:00`: Hi all\n**Dave** `11:01`: Hey Carol\n"
	if err := os.WriteFile(filepath.Join(mdDir, "Weekend Crew.md"), []byte(mdContent), 0o600); err != nil {
		t.Fatal(err)
	}
	rMD, err := ImportArchive(dst, mdDir, "MDGroup", "", nil)
	if err != nil || rMD.MessagesInserted != 2 {
		t.Fatalf("ImportArchive MD group: res=%+v err=%v", rMD, err)
	}
	convs, err := dst.ListConversations("")
	if err != nil {
		t.Fatal(err)
	}
	foundWeekend := false
	for _, c := range convs {
		if c.Title == "Weekend Crew" {
			foundWeekend = true
			if !c.IsGroup {
				t.Fatalf("expected Weekend Crew imported from Markdown to have IsGroup=true, got false")
			}
		}
	}
	if !foundWeekend {
		t.Fatalf("Weekend Crew conversation not found in ListConversations")
	}
}

func TestJSONLAndHTMLEndToEndDedupAndIdentityProtection(t *testing.T) {
	// 1. Bare UUID filename normalizes to aci:<uuid>, while an embedded mid-title UUID does NOT.
	bareUUID := "00000000-0000-4000-8000-0000000000aa"
	_, gotKey, _ := parseContactMetaFromPath("/tmp/" + bareUUID + ".html")
	if gotKey != "aci:"+bareUUID {
		t.Fatalf("parseContactMetaFromPath bare UUID filename = %q, want %q", gotKey, "aci:"+bareUUID)
	}
	_, midKey, _ := parseContactMetaFromPath("/tmp/Notes " + bareUUID + " draft.md")
	if strings.HasPrefix(midKey, "aci:") {
		t.Fatalf("mid-title UUID must not become aci: key, got %q", midKey)
	}

	// 2. End-to-end JSONL + HTML contract test covering:
	//    - bare-UUID 1:1 conversation
	//    - multi-participant group conversation (Alice + Bob)
	//    - oversized JSONL line (>16MiB) + orphan chatItem counted in LinesSkipped
	ts1 := time.Date(2026, 7, 25, 14, 0, 0, 0, time.Local).UnixMilli()
	ts2 := time.Date(2026, 7, 25, 14, 5, 0, 0, time.Local).UnixMilli()
	ts3 := time.Date(2026, 7, 25, 14, 6, 0, 0, time.Local).UnixMilli()

	jsonlDir := t.TempDir()
	oversizedLine := `{"chatItem":{"chatId":"1","authorId":"1","dateSent":"1785000000000","incoming":{},"standardMessage":{"text":{"body":"` +
		strings.Repeat("Z", 16*1024*1024+1024) + `"}}}}`

	jsonlLines := []string{
		`{"version":"1"}`,
		`{"recipient":{"id":"1","contact":{"aci":"` + bareUUID + `","profileGivenName":"Alice"}}}`,
		`{"recipient":{"id":"3","contact":{"aci":"00000000-0000-4000-8000-0000000000bb","profileGivenName":"Bob"}}}`,
		`{"recipient":{"id":"2","group":{"masterKey":"AAAAAAAAAAAAAAAAAAAAAA==","snapshot":{"title":{"title":"Launch Crew"}}}}}`,
		`{"chat":{"id":"1","recipientId":"1"}}`,
		`{"chat":{"id":"2","recipientId":"2"}}`,
		`{"chatItem":{"chatId":"1","authorId":"1","dateSent":"` + strings.TrimSpace(jsonNumber(ts1)) + `","incoming":{},"standardMessage":{"text":{"body":"Direct bare-UUID hello"}}}}`,
		oversizedLine,
		`{"chatItem":{"chatId":"999","authorId":"1","dateSent":"` + strings.TrimSpace(jsonNumber(ts1)) + `","incoming":{},"standardMessage":{"text":{"body":"Orphan chat item"}}}}`,
		`{"chatItem":{"chatId":"2","authorId":"1","dateSent":"` + strings.TrimSpace(jsonNumber(ts2)) + `","incoming":{},"standardMessage":{"text":{"body":"Group note from Alice"}}}}`,
		`{"chatItem":{"chatId":"2","authorId":"3","dateSent":"` + strings.TrimSpace(jsonNumber(ts3)) + `","incoming":{},"standardMessage":{"text":{"body":"Group reply from Bob"}}}}`,
	}
	if err := os.WriteFile(filepath.Join(jsonlDir, "main.jsonl"), []byte(strings.Join(jsonlLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Matching HTML exports: one bare-UUID 1:1 filename, one multi-participant group filename.
	htmlDir := t.TempDir()
	htmlDirect := `<!doctype html><html><body><div class="day">2026-07-25</div>` +
		`<div class="msg in"><div class="sender">Alice</div><div class="bubble">Direct bare-UUID hello</div><div class="ts">14:00</div></div></body></html>`
	htmlGroup := `<!doctype html><html><body><div class="day">2026-07-25</div>` +
		`<div class="msg in"><div class="sender">Alice</div><div class="bubble">Group note from Alice</div><div class="ts">14:05</div></div>` +
		`<div class="msg in"><div class="sender">Bob</div><div class="bubble">Group reply from Bob</div><div class="ts">14:06</div></div></body></html>`
	if err := os.WriteFile(filepath.Join(htmlDir, bareUUID+".html"), []byte(htmlDirect), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(htmlDir, "Launch Crew.html"), []byte(htmlGroup), 0o600); err != nil {
		t.Fatal(err)
	}

	dst, err := store.CreateVault(t.TempDir(), "JSONLHTML", "pass-1234", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	rJSONL, err := ImportArchive(dst, jsonlDir, "JSONLSrc", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive JSONL: %v", err)
	}
	// 1 oversized line + 1 orphan chatItem = 2 LinesSkipped
	if rJSONL.MessagesInserted != 3 || rJSONL.LinesSkipped != 2 {
		t.Fatalf("expected 3 inserted and 2 LinesSkipped (oversized+orphan) from JSONL, got %+v", rJSONL)
	}

	rHTML, err := ImportArchive(dst, htmlDir, "HTMLSrc", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive HTML: %v", err)
	}
	if rHTML.MessagesInserted != 0 || rHTML.MessagesSkipped != 3 {
		t.Fatalf("expected HTML bare-UUID + group to dedup cleanly against JSONL (0 ins, 3 skip), got %+v", rHTML)
	}

	// Verify deleting JSONLSrc preserves all 3 messages because HTMLSrc still owns provenance.
	if _, err := dst.DeleteSource(rJSONL.SourceID); err != nil {
		t.Fatalf("DeleteSource JSONLSrc: %v", err)
	}
	convs, msgMap, err := dst.QueryExportData(store.ExportFilter{})
	if err != nil {
		t.Fatal(err)
	}
	totalRemaining := 0
	for _, list := range msgMap {
		totalRemaining += len(list)
	}
	if len(convs) != 2 || totalRemaining != 3 {
		t.Fatalf("expected 2 conversations and 3 messages preserved by HTML provenance, got convs=%d msgs=%d", len(convs), totalRemaining)
	}

	// 3. Anti-corruption probes:
	//    a) "Bestie.html" with single sender "Alex Kim" must stay a 1:1 DM (IsGroup=false).
	//    b) Re-importing a shorter filename ("Alice A. (<uuid>).md") must NOT rename "Alice" or flip DM->group.
	//    c) A no-sender bare-UUID HTML must title as "Unknown Contact", never the raw UUID.
	protectDir := t.TempDir()
	bestieHTML := `<!doctype html><html><body><div class="day">2026-07-26</div>` +
		`<div class="msg in"><div class="sender">Alex Kim</div><div class="bubble">Coffee later?</div><div class="ts">09:00</div></div></body></html>`
	renameMD := "## 2026-07-26\n**Alice A.** `09:10`: Follow up\n"
	noSenderUUID := "00000000-0000-4000-8000-0000000000cc"
	noSenderHTML := `<!doctype html><html><body><div class="day">2026-07-26</div>` +
		`<div class="msg out"><div class="sender">You</div><div class="bubble">Ping</div><div class="ts">09:15</div></div></body></html>`
	_ = os.WriteFile(filepath.Join(protectDir, "Bestie.html"), []byte(bestieHTML), 0o600)
	_ = os.WriteFile(filepath.Join(protectDir, "Alice A. ("+bareUUID+").md"), []byte(renameMD), 0o600)
	_ = os.WriteFile(filepath.Join(protectDir, noSenderUUID+".html"), []byte(noSenderHTML), 0o600)

	if _, err := ImportArchive(dst, protectDir, "ProtectSrc", "", nil); err != nil {
		t.Fatalf("ImportArchive protectDir: %v", err)
	}
	allConvs, err := dst.ListConversations("")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range allConvs {
		if c.Title == "Bestie" && c.IsGroup {
			t.Fatalf("1:1 DM Bestie.html was misclassified as a group")
		}
		if c.Title == "Alice A." {
			t.Fatalf("weaker filename import overwrote existing contact title Alice -> Alice A.")
		}
		if c.Title == noSenderUUID {
			t.Fatalf("no-sender bare-UUID file stored raw UUID as conversation title")
		}
	}
}

func TestIngestReportsSkippedJunkLinesHTMLBlocksAndFileErrors(t *testing.T) {
	dst, err := store.CreateVault(t.TempDir(), "SkipReport", "pass-skip-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	// 1. Directory containing valid MD with 3 junk lines, valid HTML with 2 broken msg blocks,
	//    and an unsupported version:99 JSONL file -> must report LinesSkipped and FilesFailed+Warnings.
	dir := t.TempDir()
	md := "# Chat\n## 2026-08-01\n**Alice** `10:00`: Valid line\njunk line one\njunk line two\njunk line three\n"
	html := `<!doctype html><html><body><div class="day">2026-08-01</div>` +
		`<div class="msg in"><div class="sender">Bob</div><div class="bubble">Good HTML</div><div class="ts">10:05</div></div>` +
		`<div class="msg in"><div class="sender">Bob</div><div class="bubble">No timestamp</div></div>` +
		`<div class="msg in"><div class="sender">Bob</div><div class="ts">10:06</div></div>` +
		`</body></html>`
	badJSONL := "{\"version\":\"99\"}\n"
	_ = os.WriteFile(filepath.Join(dir, "Alice.md"), []byte(md), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "Bob.html"), []byte(html), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "backup.jsonl"), []byte(badJSONL), 0o600)

	res, err := ImportArchive(dst, dir, "MixedDir", "", nil)
	if err != nil {
		t.Fatalf("mixed directory import should succeed with warnings, got err=%v", err)
	}
	if res.MessagesInserted != 2 {
		t.Fatalf("expected 2 valid messages inserted, got %+v", res)
	}
	if res.LinesSkipped != 5 {
		t.Fatalf("expected 5 LinesSkipped (3 MD junk + 2 invalid HTML blocks), got %+v", res)
	}
	if res.FilesFailed != 1 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "backup.jsonl") {
		t.Fatalf("expected FilesFailed=1 with backup.jsonl warning, got %+v", res)
	}

	// 2. Directory containing ONLY an unsupported backup.jsonl must fail loudly (not err=nil).
	badOnlyDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badOnlyDir, "backup.jsonl"), []byte(badJSONL), 0o600)
	if _, err := ImportArchive(dst, badOnlyDir, "BadOnly", "", nil); err == nil {
		t.Fatal("expected directory with only unsupported backup.jsonl to return an error")
	}
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
