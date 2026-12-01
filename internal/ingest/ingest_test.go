package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tbvdm/sigtop/sqlcipher"

	"github.com/crueber/cuimhne/internal/store"
)

type testKeyring struct {
	m map[string]string
}

func (k *testKeyring) Get(s, u string) (string, error) { return k.m[s+"/"+u], nil }
func (k *testKeyring) Set(s, u, v string) error        { k.m[s+"/"+u] = v; return nil }
func (k *testKeyring) Delete(s, u string) error        { delete(k.m, s+"/"+u); return nil }

// createSyntheticSignalDir creates a realistic encrypted Signal Desktop SQLCipher 4
// directory (config.json + sql/db.sqlite + attachments.noindex) for deterministic tests.
func createSyntheticSignalDir(t *testing.T, extraMsg bool) string {
	t.Helper()
	dir := t.TempDir()
	sqlDir := filepath.Join(dir, "sql")
	attDir := filepath.Join(dir, "attachments.noindex", "ab")
	if err := os.MkdirAll(sqlDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(attDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Unencrypted attachment fixture referenced from message JSON.
	attFileName := "ab/fixture_att.txt"
	if err := os.WriteFile(filepath.Join(dir, "attachments.noindex", attFileName), []byte("Q4 revenue spreadsheet csv"), 0o600); err != nil {
		t.Fatal(err)
	}

	dbKeyHex := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cfg := map[string]string{"key": dbKeyHex}
	cfgBytes, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), cfgBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(sqlDir, "db.sqlite")
	db, err := sqlcipher.OpenFlags(dbPath, sqlcipher.OpenReadWrite|sqlcipher.OpenCreate)
	if err != nil {
		t.Fatalf("open fixture signal db: %v", err)
	}
	defer db.Close()

	if err := db.Exec(`PRAGMA key = "x'` + dbKeyHex + `'"`); err != nil {
		t.Fatalf("key fixture db: %v", err)
	}
	if err := db.Exec(`
		PRAGMA user_version = 1270;
		CREATE TABLE conversations (
			id TEXT PRIMARY KEY,
			type TEXT,
			e164 TEXT,
			serviceId TEXT,
			groupId TEXT,
			name TEXT,
			profileName TEXT,
			profileFamilyName TEXT,
			profileFullName TEXT,
			json TEXT
		);
		CREATE TABLE messages (
			id TEXT PRIMARY KEY,
			conversationId TEXT,
			sourceServiceId TEXT,
			type TEXT,
			body TEXT,
			json TEXT,
			sent_at INTEGER,
			received_at INTEGER,
			received_at_ms INTEGER
		);
		INSERT INTO conversations (id, type, e164, serviceId, name, profileName, profileFamilyName, profileFullName, json)
		VALUES ('conv-sarah', 'private', '+15550101', 'aci-sarah', 'Sarah Chen', 'Sarah', 'Chen', 'Sarah Chen', '{}');
	`); err != nil {
		t.Fatalf("init signal fixture schema: %v", err)
	}

	ts1 := time.Date(2026, 10, 14, 10, 14, 0, 0, time.UTC).UnixMilli()
	ts2 := time.Date(2026, 10, 14, 10, 17, 0, 0, time.UTC).UnixMilli()
	msgJSONWithAtt := `{"attachments":[{"fileName":"Q4_Data_Report.csv","contentType":"text/plain","path":"ab/fixture_att.txt","size":24}]}`

	if err := db.Execf(`
		INSERT INTO messages (id, conversationId, sourceServiceId, type, body, json, sent_at, received_at, received_at_ms)
		VALUES ('m1', 'conv-sarah', 'aci-sarah', 'incoming', 'Hey, are we still on for the data review?', '{}', %d, %d, %d);
		INSERT INTO messages (id, conversationId, sourceServiceId, type, body, json, sent_at, received_at, received_at_ms)
		VALUES ('m2', 'conv-sarah', 'aci-sarah', 'incoming', 'Perfect. Attached the updated spreadsheet.', '%s', %d, %d, %d);
	`, ts1, ts1, ts1, msgJSONWithAtt, ts2, ts2, ts2); err != nil {
		t.Fatalf("insert fixture messages: %v", err)
	}

	if extraMsg {
		ts3 := time.Date(2026, 10, 15, 9, 0, 0, 0, time.UTC).UnixMilli()
		if err := db.Execf(`
			INSERT INTO messages (id, conversationId, sourceServiceId, type, body, json, sent_at, received_at, received_at_ms)
			VALUES ('m3', 'conv-sarah', '', 'outgoing', 'Sounds good, see you tomorrow!', '{}', %d, %d, %d);
		`, ts3, ts3, ts3); err != nil {
			t.Fatalf("insert extra fixture message: %v", err)
		}
	}

	return dir
}

func sha256File(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestSignalSyncIdempotentReadOnlyAndMultiMachineMerge(t *testing.T) {
	sigDirWin := createSyntheticSignalDir(t, false)
	sigDirMac := createSyntheticSignalDir(t, true)

	// Verify detection works on legacy fixture.
	status := DetectLocalSignal(sigDirWin, false)
	if !status.Found || status.KeychainStatus != "legacy" {
		t.Fatalf("unexpected DetectLocalSignal: %+v", status)
	}

	winDBPath := filepath.Join(sigDirWin, "sql", "db.sqlite")
	beforeHash := sha256File(t, winDBPath)

	vaultDir := filepath.Join(t.TempDir(), "vault")
	kr := &testKeyring{m: make(map[string]string)}
	st, err := store.CreateVault(vaultDir, "Test Vault", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	defer st.Close()

	// Sync 1 (Windows machine): imports 2 messages + 1 attachment blob.
	res1, err := SyncSignalDesktop(st, SignalSyncOptions{
		SignalDir:  sigDirWin,
		Label:      "Windows Desktop",
		SourceType: "signal_desktop",
		OSPlatform: "windows",
	}, nil)
	if err != nil {
		t.Fatalf("SyncSignalDesktop #1: %v", err)
	}
	if res1.MessagesInserted != 2 || res1.MessagesSkipped != 0 || res1.BlobsStored != 1 {
		t.Fatalf("unexpected sync #1 result: %+v", res1)
	}

	// Verify live Signal DB file was NOT touched or modified.
	afterHash := sha256File(t, winDBPath)
	if beforeHash != afterHash {
		t.Fatalf("live Signal Desktop db.sqlite was modified during sync!")
	}

	// Sync 2 (same Windows source again): 100% idempotent -> 0 new messages, 2 skipped, 0 new blobs.
	res2, err := SyncSignalDesktop(st, SignalSyncOptions{
		SignalDir:  sigDirWin,
		SourceID:   res1.SourceID,
		Label:      "Windows Desktop",
		SourceType: "signal_desktop",
		OSPlatform: "windows",
	}, nil)
	if err != nil {
		t.Fatalf("SyncSignalDesktop #2: %v", err)
	}
	if res2.MessagesInserted != 0 || res2.MessagesSkipped != 2 || res2.BlobsStored != 0 {
		t.Fatalf("expected idempotent re-sync, got: %+v", res2)
	}

	// Sync 3 (overlapping MacBook Pro archive with 1 extra message): merges cleanly -> 1 inserted, 2 skipped.
	res3, err := SyncSignalDesktop(st, SignalSyncOptions{
		SignalDir:  sigDirMac,
		Label:      "MacBook Pro",
		SourceType: "imported_archive",
		OSPlatform: "macos",
	}, nil)
	if err != nil {
		t.Fatalf("SyncSignalDesktop mac overlap: %v", err)
	}
	if res3.MessagesInserted != 1 || res3.MessagesSkipped != 2 {
		t.Fatalf("expected clean multi-machine merge (1 inserted, 2 skipped), got: %+v", res3)
	}

	// Verify total canonical messages = 3 and 2 sources recorded.
	total, err := st.TotalMessageCount()
	if err != nil || total != 3 {
		t.Fatalf("expected 3 total messages, got %d (err=%v)", total, err)
	}
	sources, err := st.ListSources()
	if err != nil || len(sources) != 2 {
		t.Fatalf("expected 2 sources, got %+v (err=%v)", sources, err)
	}

	// Verify FTS5 search finds the synced message + attachment.
	sr, err := st.Search(store.SearchRequest{Query: "spreadsheet has:file"})
	if err != nil || sr.TotalMatches != 1 {
		t.Fatalf("expected synced attachment search hit, got %+v (err=%v)", sr, err)
	}
}
