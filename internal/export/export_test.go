package export_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crueber/cuimhne/internal/export"
	"github.com/crueber/cuimhne/internal/ingest"
	"github.com/crueber/cuimhne/internal/store"
)

type memKR struct{ m map[string]string }

func (k *memKR) Get(s, u string) (string, error) { return k.m[s+"/"+u], nil }
func (k *memKR) Set(s, u, v string) error        { k.m[s+"/"+u] = v; return nil }
func (k *memKR) Delete(s, u string) error        { delete(k.m, s+"/"+u); return nil }

func seedExportVault(t *testing.T) (*store.Store, string, string, string) {
	t.Helper()
	kr := &memKR{m: make(map[string]string)}
	st, err := store.CreateVault(filepath.Join(t.TempDir(), "srcvault"), "Source Vault", "", kr)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	src, _ := st.UpsertSource(store.Source{Label: "Win", SourceType: "signal_desktop", OSPlatform: "windows"})
	sarah, _ := st.UpsertContact(store.Contact{SignalUUID: "sarah", ProfileName: "Sarah Chen"})
	david, _ := st.UpsertContact(store.Contact{SignalUUID: "david", ProfileName: "David Kim"})
	convSarah, _ := st.UpsertConversation("", sarah.ID, "Sarah Chen", false)
	convDavid, _ := st.UpsertConversation("", david.ID, "David Kim", false)

	payload := []byte("confidential budget 2026")
	sha, sz, _, err := st.PutBlob(payload)
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}

	t1 := time.Date(2026, 10, 14, 10, 15, 0, 0, time.UTC).UnixMilli()
	t2 := time.Date(2025, 3, 10, 9, 0, 0, 0, time.UTC).UnixMilli()

	_, _, err = st.InsertMessagesBatch(src.ID, []store.IncomingMessage{
		{
			ConversationID: convSarah, ConversationKey: "sarah",
			SenderID: sarah.ID, SenderKey: "sarah",
			SentAtMs: t1, LocalDate: "2026-10-14", LocalHour: 10,
			Body: `Check <script>alert("xss")</script> & spreadsheet`,
			Attachments: []store.IncomingAttachment{
				{FileName: `..\..\CON.txt`, MimeType: "text/plain", SizeBytes: sz, SHA256: sha},
			},
		},
		{
			ConversationID: convDavid, ConversationKey: "david",
			SenderID: david.ID, SenderKey: "david",
			SentAtMs: t2, LocalDate: "2025-03-10", LocalHour: 9,
			Body: "Old 2025 message",
		},
	})
	if err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}
	return st, convSarah, convDavid, sha
}

func TestExportAllFormatsSecurityAndCuimhneRoundTrip(t *testing.T) {
	st, convSarah, _, attSHA := seedExportVault(t)
	defer st.Close()

	// 1. Estimate check (scoped to Sarah).
	est, err := export.EstimateExport(st, export.Request{
		Scope:          "contact",
		ConversationID: convSarah,
	})
	if err != nil || est.MessageCount != 1 || est.AttachmentCount != 1 || est.AttachmentSizeBytes != 24 {
		t.Fatalf("unexpected estimate: %+v err=%v", est, err)
	}

	dest := t.TempDir()

	// 2. HTML + Media export: verify XSS escaping & path-traversal/Windows-reserved sanitization.
	htmlRes, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     convSarah,
		Format:             export.FormatHTML,
		IncludeAttachments: true,
		DestinationDir:     dest,
	})
	if err != nil || htmlRes.MessageCount != 1 || htmlRes.AttachmentCount != 1 {
		t.Fatalf("HTML export failed: %+v err=%v", htmlRes, err)
	}
	convFiles, _ := filepath.Glob(filepath.Join(htmlRes.OutputPath, "conversations", "*.html"))
	if len(convFiles) != 1 {
		t.Fatalf("expected 1 conversation HTML file, got %v", convFiles)
	}
	htmlBytes, err := os.ReadFile(convFiles[0])
	if err != nil {
		t.Fatalf("read exported html: %v", err)
	}
	if bytes.Contains(htmlBytes, []byte("<script>alert")) {
		t.Fatalf("XSS payload was NOT escaped in HTML export!")
	}
	if !bytes.Contains(htmlBytes, []byte("&lt;script&gt;")) {
		t.Fatalf("expected escaped script text in HTML export")
	}
	mediaFiles, _ := os.ReadDir(filepath.Join(htmlRes.OutputPath, "media"))
	if len(mediaFiles) != 1 || strings.Contains(mediaFiles[0].Name(), "..") {
		t.Fatalf("unexpected media files: %+v", mediaFiles)
	}

	// 3. Markdown + Media export (without attachments).
	mdRes, err := export.Run(st, export.Request{
		Scope:              "all",
		StartDate:          "2026-01-01",
		EndDate:            "2026-12-31",
		Format:             export.FormatMarkdown,
		IncludeAttachments: false,
		DestinationDir:     dest,
	})
	if err != nil || mdRes.MessageCount != 1 || mdRes.AttachmentCount != 0 {
		t.Fatalf("Markdown export failed: %+v err=%v", mdRes, err)
	}
	if _, err := os.Stat(filepath.Join(mdRes.OutputPath, "media")); !os.IsNotExist(err) {
		t.Fatalf("expected no media directory when IncludeAttachments=false")
	}

	// 4. JSON export: verify schema_version = 1 and re-importability.
	jsonRes, err := export.Run(st, export.Request{
		Scope:              "all",
		Format:             export.FormatJSON,
		IncludeAttachments: true,
		DestinationDir:     dest,
	})
	if err != nil || jsonRes.MessageCount != 2 || jsonRes.AttachmentCount != 1 {
		t.Fatalf("JSON export failed: %+v err=%v", jsonRes, err)
	}
	rawJSON, err := os.ReadFile(filepath.Join(jsonRes.OutputPath, "export.json"))
	if err != nil {
		t.Fatalf("read export.json: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(rawJSON, &parsed); err != nil || parsed["schema_version"] != float64(1) {
		t.Fatalf("expected schema_version=1 in export.json, got %v err=%v", parsed["schema_version"], err)
	}

	// 5. Encrypted .cuimhne bundle export + lossless round-trip import into a brand-new vault.
	bundleRes, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     convSarah,
		Format:             export.FormatCuimhne,
		IncludeAttachments: true,
		DestinationDir:     dest,
		BundlePassphrase:   "bundle-passphrase-2026",
	})
	if err != nil || bundleRes.MessageCount != 1 || bundleRes.AttachmentCount != 1 {
		t.Fatalf("Cuimhne bundle export failed: %+v err=%v", bundleRes, err)
	}

	// Fresh vault import with wrong passphrase fails.
	kr2 := &memKR{m: make(map[string]string)}
	freshVault, err := store.CreateVault(filepath.Join(t.TempDir(), "freshvault"), "Fresh Vault", "", kr2)
	if err != nil {
		t.Fatalf("CreateVault fresh: %v", err)
	}
	defer freshVault.Close()

	if _, err := ingest.ImportArchive(freshVault, bundleRes.OutputPath, "Imported Bundle", "wrong-pass", nil); err == nil {
		t.Fatalf("expected wrong bundle passphrase to fail import")
	}

	// Fresh vault import with correct passphrase restores exact message + encrypted blob.
	impRes, err := ingest.ImportArchive(freshVault, bundleRes.OutputPath, "Imported Bundle", "bundle-passphrase-2026", nil)
	if err != nil || impRes.MessagesInserted != 1 || impRes.BlobsStored != 1 {
		t.Fatalf("bundle round-trip import failed: %+v err=%v", impRes, err)
	}
	blobBytes, err := freshVault.GetBlob(attSHA)
	if err != nil || string(blobBytes) != "confidential budget 2026" {
		t.Fatalf("round-trip blob mismatch: %q err=%v", string(blobBytes), err)
	}
}

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		`../../etc/passwd`: "passwd",
		`..\CON.txt`:       "_CON.txt",
		`CON`:              "_CON",
		`Q4:Report*.xlsx`:  "Q4_Report_.xlsx",
		`   ...   `:        "file",
	}
	for in, want := range cases {
		if got := export.SanitizeFileName(in); got != want {
			t.Errorf("SanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}
