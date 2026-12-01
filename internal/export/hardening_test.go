package export_test

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/crueber/cuimhne/internal/export"
	"github.com/crueber/cuimhne/internal/ingest"
	"github.com/crueber/cuimhne/internal/store"
)

func seedHardeningVault(t *testing.T) (*store.Store, string, string) {
	t.Helper()
	st, err := store.CreateVault(t.TempDir(), "ExportHardening", "pass-exp-123", nil)
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	src, _ := st.UpsertSource(store.Source{Label: "Signal", SourceType: "signal_desktop"})
	// Contact whose display title is a raw phone number (tests filename slug safety + PII redaction).
	ct1, _ := st.UpsertContact(store.Contact{SignalUUID: "aci:11111111-1111-4111-8111-111111111111", PhoneE164: "+15550101", ProfileName: "+15550101"})
	ct2, _ := st.UpsertContact(store.Contact{SignalUUID: "aci:22222222-2222-4222-8222-222222222222", ProfileName: "Elena Rostova"})
	c1, _ := st.UpsertConversation("", ct1.ID, "+15550101", false)
	c2, _ := st.UpsertConversation("", ct2.ID, "Elena Rostova", false)

	blobBytes := []byte("known-secret-document-bytes-for-oracle-test")
	sha, sz, _, err := st.PutBlob(blobBytes)
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	ts := time.Date(2026, 8, 12, 11, 0, 0, 0, time.UTC).UnixMilli()
	_, _, err = st.InsertMessagesBatch(src.ID, []store.IncomingMessage{
		{
			ConversationID:  c1,
			ConversationKey: ct1.SignalUUID,
			SenderID:        ct1.ID,
			SenderKey:       ct1.SignalUUID,
			SentAtMs:        ts,
			LocalDate:       "2026-08-12",
			LocalHour:       11,
			Body:            "Call +15550199 or email alice@example.com ![pixel](https://tracker.example/x.png) <img src=x>",
			Attachments: []store.IncomingAttachment{{
				FileName:  "john-doe-ssn.pdf",
				MimeType:  "application/pdf",
				SizeBytes: sz,
				SHA256:    sha,
			}},
		},
		{
			ConversationID:  c2,
			ConversationKey: ct2.SignalUUID,
			SenderID:        ct2.ID,
			SenderKey:       ct2.SignalUUID,
			SentAtMs:        ts + 60000,
			LocalDate:       "2026-08-12",
			LocalHour:       11,
			Body:            "Separate conversation with Elena",
		},
	})
	if err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}
	return st, c1, sha
}

func TestContactScopeRejectsEmptyConversationID(t *testing.T) {
	st, _, _ := seedHardeningVault(t)
	dest := t.TempDir()

	if _, err := export.EstimateExport(st, export.Request{Scope: "contact", ConversationID: ""}); err == nil {
		t.Fatal("EstimateExport must reject scope=contact with empty ConversationID")
	}
	if _, err := export.Run(st, export.Request{
		Scope:          "contact",
		ConversationID: "",
		Format:         export.FormatJSON,
		DestinationDir: dest,
	}); err == nil {
		t.Fatal("Run must reject scope=contact with empty ConversationID")
	}
	if _, err := export.Run(st, export.Request{
		Scope:          "date_range",
		Format:         export.FormatJSON,
		DestinationDir: dest,
	}); err == nil {
		t.Fatal("Run must reject scope=date_range with no startDate or endDate")
	}
}

func TestExportRedactionFilenamesNoOverwriteAndMarkdownRemoteImages(t *testing.T) {
	st, conv1, rawSHA := seedHardeningVault(t)
	dest := t.TempDir()

	// 1. Markdown export WITHOUT redaction: filename must still NOT contain raw phone number,
	//    and remote image markdown/HTML img must be neutralized.
	res1, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     conv1,
		Format:             export.FormatMarkdown,
		IncludeAttachments: true,
		RedactPII:          false,
		DestinationDir:     dest,
	})
	if err != nil {
		t.Fatalf("Run markdown: %v", err)
	}
	// Back-to-back export in the same second MUST allocate a distinct path (no silent overwrite).
	res2, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     conv1,
		Format:             export.FormatMarkdown,
		IncludeAttachments: false,
		RedactPII:          true,
		DestinationDir:     dest,
	})
	if err != nil {
		t.Fatalf("Run markdown redacted: %v", err)
	}
	if res1.OutputPath == res2.OutputPath {
		t.Fatalf("back-to-back exports collided on same path: %s", res1.OutputPath)
	}

	// Verify no filename in unredacted export contains raw phone "+15550101".
	entries, _ := os.ReadDir(res1.OutputPath)
	var mdBody string
	for _, e := range entries {
		if strings.Contains(e.Name(), "15550101") {
			t.Fatalf("exported filename leaked raw phone number: %s", e.Name())
		}
		if strings.HasSuffix(e.Name(), ".md") && e.Name() != "README.md" {
			b, _ := os.ReadFile(filepath.Join(res1.OutputPath, e.Name()))
			mdBody = string(b)
		}
	}
	if strings.Contains(mdBody, "![pixel](https://tracker.example/x.png)") {
		t.Fatalf("Markdown export did not neutralize remote image embed: %s", mdBody)
	}
	if strings.Contains(mdBody, "<img") {
		t.Fatalf("Markdown export did not neutralize inline <img tag: %s", mdBody)
	}

	// Verify RedactPII=true scrubbed phone, email, and title/sender/attachment PII.
	entries2, _ := os.ReadDir(res2.OutputPath)
	var redactedMD string
	for _, e := range entries2 {
		if strings.HasSuffix(e.Name(), ".md") && e.Name() != "README.md" {
			b, _ := os.ReadFile(filepath.Join(res2.OutputPath, e.Name()))
			redactedMD = string(b)
		}
	}
	for _, forbidden := range []string{"+15550101", "+15550199", "alice@example.com", "john-doe-ssn"} {
		if strings.Contains(redactedMD, forbidden) {
			t.Fatalf("RedactPII=true leaked %q in markdown:\n%s", forbidden, redactedMD)
		}
	}
	if !strings.Contains(redactedMD, "Contact 1") || !strings.Contains(redactedMD, "[REDACTED-PHONE]") || !strings.Contains(redactedMD, "[REDACTED-EMAIL]") {
		t.Fatalf("expected pseudonymized Contact 1 and redaction markers in:\n%s", redactedMD)
	}

	// 2. .cuimhne bundle MUST NOT expose plaintext content SHA-256 as blob filenames (HMAC keyed).
	bundleRes, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     conv1,
		Format:             export.FormatCuimhne,
		IncludeAttachments: true,
		DestinationDir:     dest,
		BundlePassphrase:   "bundle-pass-123",
	})
	if err != nil {
		t.Fatalf("Run cuimhne bundle: %v", err)
	}
	zr, err := zip.OpenReader(bundleRes.OutputPath)
	if err != nil {
		t.Fatalf("open bundle zip: %v", err)
	}
	defer zr.Close()
	expectedPlainSHA := rawSHA
	if expectedPlainSHA == "" {
		sum := sha256.Sum256([]byte("known-secret-document-bytes-for-oracle-test"))
		expectedPlainSHA = hex.EncodeToString(sum[:])
	}
	foundBlob := false
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "blobs/") && strings.HasSuffix(f.Name, ".enc") {
			foundBlob = true
			if strings.Contains(f.Name, expectedPlainSHA) {
				t.Fatalf("bundle blob filename leaked plaintext SHA-256 (content-confirmation oracle): %s", f.Name)
			}
		}
	}
	if !foundBlob {
		t.Fatal("expected at least one encrypted blob inside .cuimhne bundle")
	}
}

func TestExportBurstNamelessContactsNeverOverwrite(t *testing.T) {
	st, err := store.CreateVault(t.TempDir(), "BurstExport", "pass-burst-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(store.Source{Label: "Signal", SourceType: "signal_desktop"})
	const count = 10
	ts := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	batch := make([]store.IncomingMessage, 0, count)
	for i := 0; i < count; i++ {
		phone := "+1555010" + string(rune('0'+i))
		ct, err := st.UpsertContact(store.Contact{
			SignalUUID:  "phone:" + phone,
			PhoneE164:   phone,
			ProfileName: phone,
		})
		if err != nil {
			t.Fatal(err)
		}
		convID, err := st.UpsertConversation("", ct.ID, phone, false)
		if err != nil {
			t.Fatal(err)
		}
		batch = append(batch, store.IncomingMessage{
			ConversationID:  convID,
			ConversationKey: ct.SignalUUID,
			SenderID:        ct.ID,
			SenderKey:       ct.SignalUUID,
			SentAtMs:        ts + int64(i*1000),
			LocalDate:       "2026-09-01",
			LocalHour:       10,
			Body:            "UNIQUE_BURST_MARKER_" + string(rune('A'+i)),
		})
	}
	if _, _, err := st.InsertMessagesBatch(src.ID, batch); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	htmlRes, err := export.Run(st, export.Request{
		Scope:          "all",
		Format:         export.FormatHTML,
		DestinationDir: dest,
	})
	if err != nil {
		t.Fatalf("HTML burst export failed: %v", err)
	}
	htmlFiles, err := os.ReadDir(filepath.Join(htmlRes.OutputPath, "conversations"))
	if err != nil {
		t.Fatal(err)
	}
	if len(htmlFiles) != count {
		t.Fatalf("expected %d distinct HTML conversation files, got %d", count, len(htmlFiles))
	}
	var allHTML strings.Builder
	for _, f := range htmlFiles {
		if strings.Contains(f.Name(), "1555010") {
			t.Fatalf("HTML conversation filename leaked phone number: %s", f.Name())
		}
		b, _ := os.ReadFile(filepath.Join(htmlRes.OutputPath, "conversations", f.Name()))
		allHTML.Write(b)
	}
	for i := 0; i < count; i++ {
		marker := "UNIQUE_BURST_MARKER_" + string(rune('A'+i))
		if !strings.Contains(allHTML.String(), marker) {
			t.Fatalf("silent overwrite detected in HTML export: missing %s", marker)
		}
	}
	idxBytes, _ := os.ReadFile(filepath.Join(htmlRes.OutputPath, "index.html"))
	idxText := string(idxBytes)
	for _, f := range htmlFiles {
		if !strings.Contains(idxText, "conversations/"+f.Name()) {
			t.Fatalf("index.html missing link to %s", f.Name())
		}
	}

	mdRes, err := export.Run(st, export.Request{
		Scope:          "all",
		Format:         export.FormatMarkdown,
		DestinationDir: dest,
	})
	if err != nil {
		t.Fatalf("Markdown burst export failed: %v", err)
	}
	mdEntries, err := os.ReadDir(mdRes.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	mdCount := 0
	var allMD strings.Builder
	for _, f := range mdEntries {
		if strings.HasSuffix(f.Name(), ".md") && f.Name() != "README.md" {
			mdCount++
			if strings.Contains(f.Name(), "1555010") {
				t.Fatalf("Markdown filename leaked phone number: %s", f.Name())
			}
			b, _ := os.ReadFile(filepath.Join(mdRes.OutputPath, f.Name()))
			allMD.Write(b)
		}
	}
	if mdCount != count {
		t.Fatalf("expected %d distinct Markdown files, got %d", count, mdCount)
	}
	for i := 0; i < count; i++ {
		marker := "UNIQUE_BURST_MARKER_" + string(rune('A'+i))
		if !strings.Contains(allMD.String(), marker) {
			t.Fatalf("silent overwrite detected in Markdown export: missing %s", marker)
		}
	}
}

func TestExportMediaFilenamesStripPIIAndMarkdownRefImages(t *testing.T) {
	st, err := store.CreateVault(t.TempDir(), "MediaAndRef", "pass-media-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(store.Source{Label: "Signal", SourceType: "signal_desktop"})
	ct, _ := st.UpsertContact(store.Contact{SignalUUID: "aci:33333333-3333-4333-8333-333333333333", ProfileName: "Priya"})
	convID, _ := st.UpsertConversation("", ct.ID, "Priya", false)
	sha, sz, _, err := st.PutBlob([]byte("invoice-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC).UnixMilli()
	body := "Call +44 20 7946 0958 or +33 1 42 68 53 00\n![tracker][px]\n![proto](//evil.example/p.png)\n\n[px]: https://evil.example/track.gif"
	_, _, err = st.InsertMessagesBatch(src.ID, []store.IncomingMessage{{
		ConversationID:  convID,
		ConversationKey: ct.SignalUUID,
		SenderID:        ct.ID,
		SenderKey:       ct.SignalUUID,
		SentAtMs:        ts,
		LocalDate:       "2026-09-02",
		LocalHour:       12,
		Body:            body,
		Attachments: []store.IncomingAttachment{{
			FileName:  "+44 20 7946 0958_33333333-3333-4333-8333-333333333333_invoice.pdf",
			MimeType:  "application/pdf",
			SizeBytes: sz,
			SHA256:    sha,
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	// 1. RedactPII=false: media/ filename must STILL strip phone & UUID, and reference images must be neutralized.
	resOff, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     convID,
		Format:             export.FormatMarkdown,
		IncludeAttachments: true,
		RedactPII:          false,
		DestinationDir:     dest,
	})
	if err != nil {
		t.Fatalf("export RedactPII=false: %v", err)
	}
	mediaEntries, err := os.ReadDir(filepath.Join(resOff.OutputPath, "media"))
	if err != nil || len(mediaEntries) != 1 {
		t.Fatalf("expected 1 media file, err=%v len=%d", err, len(mediaEntries))
	}
	mediaName := mediaEntries[0].Name()
	for _, leaked := range []string{"7946", "+44", "33333333"} {
		if strings.Contains(mediaName, leaked) {
			t.Fatalf("media/ filename leaked %q when RedactPII=false: %s", leaked, mediaName)
		}
	}
	if !strings.HasSuffix(mediaName, "_invoice.pdf") {
		t.Fatalf("expected sanitized media filename to preserve safe suffix _invoice.pdf, got %s", mediaName)
	}

	entriesOff, _ := os.ReadDir(resOff.OutputPath)
	var mdOff string
	for _, e := range entriesOff {
		if strings.HasSuffix(e.Name(), ".md") && e.Name() != "README.md" {
			b, _ := os.ReadFile(filepath.Join(resOff.OutputPath, e.Name()))
			mdOff = string(b)
		}
	}
	for _, active := range []string{"![tracker][px]", "![proto](//evil.example/p.png)", "[px]: https://evil.example/track.gif"} {
		if strings.Contains(mdOff, active) {
			t.Fatalf("Markdown export left active remote image/ref %q:\n%s", active, mdOff)
		}
	}

	// 2. RedactPII=true: spaced international phone numbers must be redacted.
	resOn, err := export.Run(st, export.Request{
		Scope:              "contact",
		ConversationID:     convID,
		Format:             export.FormatMarkdown,
		IncludeAttachments: true,
		RedactPII:          true,
		DestinationDir:     dest,
	})
	if err != nil {
		t.Fatalf("export RedactPII=true: %v", err)
	}
	entriesOn, _ := os.ReadDir(resOn.OutputPath)
	var mdOn string
	for _, e := range entriesOn {
		if strings.HasSuffix(e.Name(), ".md") && e.Name() != "README.md" {
			b, _ := os.ReadFile(filepath.Join(resOn.OutputPath, e.Name()))
			mdOn = string(b)
		}
	}
	for _, phone := range []string{"+44 20 7946 0958", "+33 1 42 68 53 00"} {
		if strings.Contains(mdOn, phone) {
			t.Fatalf("RedactPII=true missed spaced international phone %q:\n%s", phone, mdOn)
		}
	}
}

func TestExportEdgeCasesBundleRoundTripEmojiParensHTTPSAndEmail(t *testing.T) {
	st, err := store.CreateVault(t.TempDir(), "EdgeVault", "pass-edge-123", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	src, _ := st.UpsertSource(store.Source{Label: "Signal", SourceType: "signal_desktop"})
	ts := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC).UnixMilli()

	// 1. Three distinct conversations sharing the exact same title "Alex" (one with an attachment).
	wantAlexUUIDs := map[string]bool{}
	alexBlobBytes := []byte("alex-two-attachment-payload-bytes")
	alexBlobSHA, alexBlobSz, _, err := st.PutBlob(alexBlobBytes)
	if err != nil {
		t.Fatalf("PutBlob: %v", err)
	}
	for i := 0; i < 3; i++ {
		uid := "aci:44444444-4444-4444-8444-44444444444" + string(rune('1'+i))
		wantAlexUUIDs[uid] = true
		ct, err := st.UpsertContact(store.Contact{
			SignalUUID:  uid,
			ProfileName: "Alex",
		})
		if err != nil {
			t.Fatal(err)
		}
		convID, err := st.UpsertConversation("", ct.ID, "Alex", false)
		if err != nil {
			t.Fatal(err)
		}
		msg := store.IncomingMessage{
			ConversationID:  convID,
			ConversationKey: ct.SignalUUID,
			SenderID:        ct.ID,
			SenderKey:       ct.SignalUUID,
			SentAtMs:        ts + int64(i*1000),
			LocalDate:       "2026-10-01",
			LocalHour:       9,
			Body:            "Hello from Alex #" + string(rune('1'+i)),
		}
		if i == 1 {
			msg.Attachments = []store.IncomingAttachment{{
				FileName:  "alex-note.txt",
				MimeType:  "text/plain",
				SizeBytes: alexBlobSz,
				SHA256:    alexBlobSHA,
			}}
		}
		if _, _, err := st.InsertMessagesBatch(src.ID, []store.IncomingMessage{msg}); err != nil {
			t.Fatal(err)
		}
	}

	// 2. Non-4-byte-aligned emoji title ("a" + 35 x 4-byte emoji = 141 bytes) so byte 120
	//    straddles the middle of a multi-byte rune and fails on naive byte-slicing.
	emojiTitle := "a" + strings.Repeat("🔥", 35)
	ctEmoji, _ := st.UpsertContact(store.Contact{SignalUUID: "aci:55555555-5555-4555-8555-555555555555", ProfileName: emojiTitle})
	convEmoji, _ := st.UpsertConversation("", ctEmoji.ID, emojiTitle, false)

	// 3. Title with unbalanced "(" and email address, plus uppercase HTTPS:// remote image in body.
	trickyTitle := "Bob (Team bob@example.com"
	ctTricky, _ := st.UpsertContact(store.Contact{SignalUUID: "aci:66666666-6666-4666-8666-666666666666", ProfileName: trickyTitle})
	convTricky, _ := st.UpsertConversation("", ctTricky.ID, trickyTitle, false)

	if _, _, err := st.InsertMessagesBatch(src.ID, []store.IncomingMessage{
		{
			ConversationID: convEmoji, ConversationKey: ctEmoji.SignalUUID,
			SenderID: ctEmoji.ID, SenderKey: ctEmoji.SignalUUID,
			SentAtMs: ts + 10000, LocalDate: "2026-10-01", LocalHour: 9,
			Body: "Emoji conversation message",
		},
		{
			ConversationID: convTricky, ConversationKey: ctTricky.SignalUUID,
			SenderID: ctTricky.ID, SenderKey: ctTricky.SignalUUID,
			SentAtMs: ts + 20000, LocalDate: "2026-10-01", LocalHour: 9,
			Body: "Look ![pixel](HTTPS://EVIL.EXAMPLE/track.png)",
		},
	}); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()

	// Verify .cuimhne bundle round-trip preserves ALL 5 conversations (including all 3 "Alex"
	// chats with their exact SignalUUIDs and attachment payload).
	bundleRes, err := export.Run(st, export.Request{
		Scope:              "all",
		Format:             export.FormatCuimhne,
		IncludeAttachments: true,
		DestinationDir:     dest,
		BundlePassphrase:   "bundle-edge-pass",
	})
	if err != nil {
		t.Fatalf("bundle export failed: %v", err)
	}
	freshVault, err := store.CreateVault(t.TempDir(), "FreshEdge", "fresh-edge-pass", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer freshVault.Close()
	if _, err := ingest.ImportArchive(freshVault, bundleRes.OutputPath, "BundleIn", "bundle-edge-pass", nil); err != nil {
		t.Fatalf("bundle re-import failed: %v", err)
	}
	reimportedConvs, err := freshVault.ListConversations("")
	if err != nil {
		t.Fatal(err)
	}
	gotAlexUUIDs := map[string]bool{}
	var alex2ConvID string
	for _, c := range reimportedConvs {
		if c.Title == "Alex" {
			gotAlexUUIDs[c.SignalUUID] = true
			if c.SignalUUID == "aci:44444444-4444-4444-8444-444444444442" {
				alex2ConvID = c.ID
			}
		}
	}
	if len(gotAlexUUIDs) != len(wantAlexUUIDs) {
		t.Fatalf("bundle round-trip collapsed same-title conversations: got UUIDs %v, want %v", gotAlexUUIDs, wantAlexUUIDs)
	}
	for uid := range wantAlexUUIDs {
		if !gotAlexUUIDs[uid] {
			t.Fatalf("bundle round-trip lost Alex SignalUUID %q (got %v)", uid, gotAlexUUIDs)
		}
	}
	if alex2ConvID == "" {
		t.Fatal("expected reimported Alex #2 conversation")
	}
	tr, err := freshVault.GetDayTranscript(alex2ConvID, "2026-10-01", 20, 0)
	if err != nil || len(tr.Messages) != 1 || len(tr.Messages[0].Attachments) != 1 {
		t.Fatalf("expected Alex #2 message + attachment to survive bundle round-trip, err=%v msgs=%+v", err, tr.Messages)
	}
	att := tr.Messages[0].Attachments[0]
	if att.FileName != "alex-note.txt" {
		t.Fatalf("expected attachment filename alex-note.txt, got %q", att.FileName)
	}
	gotBytes, err := freshVault.GetBlob(att.SHA256)
	if err != nil || string(gotBytes) != string(alexBlobBytes) {
		t.Fatalf("expected decrypted attachment payload to survive bundle round-trip, err=%v got=%q", err, string(gotBytes))
	}

	// Verify Markdown export handles 35-emoji title, unbalanced "(", strips email from filename, and blocks HTTPS://.
	mdRes, err := export.Run(st, export.Request{
		Scope:          "all",
		Format:         export.FormatMarkdown,
		DestinationDir: dest,
	})
	if err != nil {
		t.Fatalf("markdown export with emoji/parens/email failed: %v", err)
	}
	entries, err := os.ReadDir(mdRes.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	var trickyMD string
	for _, e := range entries {
		name := e.Name()
		if !utf8.ValidString(name) {
			t.Fatalf("exported filename has invalid UTF-8: %q", name)
		}
		if strings.Contains(strings.ToLower(name), "bob@example.com") {
			t.Fatalf("exported conversation filename leaked email address: %s", name)
		}
		if strings.Contains(name, "(") || strings.Contains(name, ")") {
			t.Fatalf("exported conversation filename contains parenthesis that breaks MD links: %s", name)
		}
		if strings.HasPrefix(name, "Bob_") && strings.HasSuffix(name, ".md") {
			b, _ := os.ReadFile(filepath.Join(mdRes.OutputPath, name))
			trickyMD = string(b)
		}
	}
	if trickyMD == "" {
		t.Fatal("expected Bob_*.md exported file")
	}
	if strings.Contains(trickyMD, "![pixel](HTTPS://EVIL.EXAMPLE/track.png)") {
		t.Fatalf("case-insensitive HTTPS:// remote image was NOT neutralized:\n%s", trickyMD)
	}
	readmeBytes, err := os.ReadFile(filepath.Join(mdRes.OutputPath, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readmeBytes), `Bob \(Team bob@example.com`) {
		t.Fatalf("README.md did not escape unbalanced parenthesis in link label:\n%s", string(readmeBytes))
	}
}
