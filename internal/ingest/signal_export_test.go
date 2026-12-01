package ingest

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/crueber/cuimhne/internal/store"
)

func TestImportSignalNativeJSONLExportPriorityAndCrossSourceDedup(t *testing.T) {
	// 1. Seed a vault with a live Signal Desktop sync first (using the existing fixture).
	sigDirLive := createSyntheticSignalDir(t, false)
	vaultDir := filepath.Join(t.TempDir(), "vault")
	kr := &testKeyring{m: make(map[string]string)}
	st, err := store.CreateVault(vaultDir, "Dedup Vault", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	liveRes, err := SyncSignalDesktop(st, SignalSyncOptions{
		SignalDir:  sigDirLive,
		Label:      "Current Signal Desktop",
		SourceType: "signal_desktop",
		OSPlatform: "macos",
	}, nil)
	if err != nil || liveRes.MessagesInserted != 2 {
		t.Fatalf("live sync failed: %+v err=%v", liveRes, err)
	}

	// 2. Build a synthetic Signal native export directory (main.jsonl + metadata.json + files/<2hex>/<sha256>.jpg)
	//    PLUS sibling .txt and .html files that MUST be ignored because main.jsonl is present.
	exportDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(exportDir, "metadata.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	attPayload := []byte("synthetic jpeg image payload 2026")
	attSum := sha256.Sum256(attPayload)
	attHex := hex.EncodeToString(attSum[:])
	attB64 := base64.StdEncoding.EncodeToString(attSum[:])

	attSubdir := filepath.Join(exportDir, "files", attHex[:2])
	if err := os.MkdirAll(attSubdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attSubdir, attHex+".jpg"), attPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	// Same timestamp & body as live Signal fixture message #1 (should deduplicate against live sync via phone +15550101!).
	tsOverlap := time.Date(2026, 10, 14, 10, 14, 0, 0, time.UTC).UnixMilli()
	// New older message only in the export, with attachment.
	tsOlder := time.Date(2025, 6, 1, 14, 30, 0, 0, time.UTC).UnixMilli()
	// Group message in the export.
	tsGroup := time.Date(2025, 7, 4, 18, 0, 0, 0, time.UTC).UnixMilli()

	// 16-byte synthetic ACI UUID for another contact + Sarah matched by E164 (+15550101).
	groupMK := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

	lines := []string{
		`{"version":"1","backupTimeMs":"1769435716000","mediaRootBackupKey":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","currentAppVersion":"7.40.0"}`,
		`{"account":{"givenName":"Chris","familyName":"Test"}}`,
		`{"recipient":{"id":"1","self":{}}}`,
		`{"recipient":{"id":"2","contact":{"e164":"15550101","profileGivenName":"Sarah","profileFamilyName":"Chen"}}}`,
		fmt.Sprintf(`{"recipient":{"id":"3","group":{"masterKey":%q,"snapshot":{"title":{"title":"Weekend Crew"}}}}}`, groupMK),
		`{"chat":{"id":"10","recipientId":"2"}}`,
		`{"chat":{"id":"11","recipientId":"3"}}`,
		// Overlapping message with live Signal Desktop sync -> MUST be deduplicated!
		fmt.Sprintf(`{"chatItem":{"chatId":"10","authorId":"2","dateSent":"%d","incoming":{"dateReceived":"%d"},"standardMessage":{"text":{"body":"Hey, are we still on for the data review?"}}}}`, tsOverlap, tsOverlap),
		// Historical message with attachment -> MUST be inserted + blob encrypted!
		fmt.Sprintf(`{"chatItem":{"chatId":"10","authorId":"1","dateSent":"%d","outgoing":{"dateReceived":"%d"},"standardMessage":{"text":{"body":"Throwing back to last summer!"},"attachments":[{"wasDownloaded":true,"pointer":{"contentType":"image/jpeg","fileName":"summer_trip.jpg","width":800,"height":600,"locatorInfo":{"plaintextHash":%q,"size":33}}}]}}}`, tsOlder, tsOlder, attB64),
		// Group message -> MUST be inserted!
		fmt.Sprintf(`{"chatItem":{"chatId":"11","authorId":"2","dateSent":"%d","incoming":{"dateReceived":"%d"},"standardMessage":{"text":{"body":"Happy Fourth everyone!"}}}}`, tsGroup, tsGroup),
		// Directionless updateMessage -> MUST be skipped cleanly!
		fmt.Sprintf(`{"chatItem":{"chatId":"11","authorId":"2","dateSent":"%d","directionless":{},"updateMessage":{}}}`, tsGroup+1000),
	}

	jsonlContent := ""
	for _, l := range lines {
		jsonlContent += l + "\n"
	}
	if err := os.WriteFile(filepath.Join(exportDir, "main.jsonl"), []byte(jsonlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	// Sibling .txt file with a decoy message: MUST be ignored because main.jsonl takes priority!
	decoyTxt := "[2024-01-01 08:00:00] Decoy: This file should NOT be parsed when main.jsonl exists\n"
	if err := os.WriteFile(filepath.Join(exportDir, "Decoy (+15559999).txt"), []byte(decoyTxt), 0o600); err != nil {
		t.Fatal(err)
	}

	impRes, err := ImportArchive(st, exportDir, "Signal Export 2026-01-26", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive main.jsonl: %v", err)
	}
	// 3 chatItems scanned: 1 overlapped with live Signal Desktop (skipped), 2 new inserted, 1 attachment blob stored.
	if impRes.MessagesScanned != 3 || impRes.MessagesInserted != 2 || impRes.MessagesSkipped != 1 || impRes.BlobsStored != 1 {
		t.Fatalf("unexpected main.jsonl import result: %+v", impRes)
	}

	// Verify decoy .txt was NOT imported.
	decoySearch, err := st.Search(store.SearchRequest{Query: "should NOT be parsed"})
	if err != nil || decoySearch.TotalMatches != 0 {
		t.Fatalf("expected sibling .txt to be ignored when main.jsonl exists, got %+v", decoySearch)
	}

	// Verify encrypted attachment blob decrypts to original payload.
	gotBlob, err := st.GetBlob(attHex)
	if err != nil || string(gotBlob) != string(attPayload) {
		t.Fatalf("imported JSONL blob mismatch: %q err=%v", string(gotBlob), err)
	}

	// Re-importing the exact same export folder is 100% idempotent.
	impRes2, err := ImportArchive(st, exportDir, "Signal Export 2026-01-26", "", nil)
	if err != nil || impRes2.MessagesInserted != 0 || impRes2.MessagesSkipped != 3 || impRes2.BlobsStored != 0 {
		t.Fatalf("expected idempotent re-import of main.jsonl, got %+v err=%v", impRes2, err)
	}
}

func TestImportMultiFormatExportDirHandlesAllFormatsAndDeduplicates(t *testing.T) {
	vaultDir := filepath.Join(t.TempDir(), "vault")
	kr := &testKeyring{m: make(map[string]string)}
	st, err := store.CreateVault(vaultDir, "Multi-Format Vault", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	exportDir := t.TempDir()
	sarahDir := filepath.Join(exportDir, "Sarah Chen")
	mediaDir := filepath.Join(sarahDir, "media")
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "chart.png"), []byte("png-chart-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Markdown file (2 messages: M1 + M2 with media link)
	md := `## 2026-05-10
**Sarah Chen** ` + "`09:15`" + `: Good morning from Markdown!
**You** ` + "`09:20`" + `: Shared chart ![chart](media/chart.png)
`
	if err := os.WriteFile(filepath.Join(sarahDir, "chat.md"), []byte(md), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. HTML file (contains M1 duplicate + M3 unique)
	htmlDoc := `<!DOCTYPE html><html><body>
<div class="day">2026-05-10</div>
<div class="msg"><div class="sender">Sarah Chen</div><div class="bubble">Good morning from Markdown!</div><div class="ts">09:15</div></div>
<div class="msg out"><div class="sender">You</div><div class="bubble">Unique message only in HTML &amp; escaped!</div><div class="ts">09:25</div></div>
</body></html>`
	if err := os.WriteFile(filepath.Join(sarahDir, "index.html"), []byte(htmlDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. Plaintext file at root matching Sarah Chen (contains M1 duplicate + M4 unique)
	txt := `[2026-05-10 09:15:00] Sarah Chen: Good morning from Markdown!
[2026-05-10 09:30:00] Sarah Chen: Unique message only in TXT!
`
	if err := os.WriteFile(filepath.Join(exportDir, "Sarah Chen.txt"), []byte(txt), 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. Generic JSON file inside Sarah Chen folder (contains M1 duplicate + M5 unique)
	jsonItems := []map[string]any{
		{"date": "2026-05-10 09:15:00", "sender": "Sarah Chen", "body": "Good morning from Markdown!"},
		{"date": "2026-05-10 09:35:00", "sender": "Sarah Chen", "body": "Unique message only in JSON!"},
	}
	jsonRaw, _ := json.Marshal(jsonItems)
	if err := os.WriteFile(filepath.Join(sarahDir, "data.json"), jsonRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Auxiliary noise files that must be ignored cleanly.
	_ = os.WriteFile(filepath.Join(exportDir, "metadata.json"), []byte(`{}`), 0o600)
	_ = os.WriteFile(filepath.Join(exportDir, "description.txt"), []byte("random notes"), 0o600)

	res, err := ImportArchive(st, exportDir, "Mixed Signal Export", "", nil)
	if err != nil {
		t.Fatalf("ImportArchive multi-format dir: %v", err)
	}

	// 8 total message records scanned across .json(2) + .md(2) + .html(2) + .txt(2):
	// 5 unique messages inserted, 3 duplicates of M1 skipped, 1 media blob stored!
	if res.MessagesInserted != 5 || res.MessagesSkipped != 3 || res.BlobsStored != 1 {
		t.Fatalf("expected 5 inserted, 3 skipped, 1 blob; got %+v", res)
	}

	total, err := st.TotalMessageCount()
	if err != nil || total != 5 {
		t.Fatalf("expected 5 canonical messages in store, got %d (err=%v)", total, err)
	}
}
