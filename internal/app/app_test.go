package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/crueber/cuimhne/internal/export"
	"github.com/crueber/cuimhne/internal/store"
)

type testKeyring struct {
	data map[string]string
}

func newTestKeyring() *testKeyring { return &testKeyring{data: make(map[string]string)} }
func (k *testKeyring) Get(s, u string) (string, error) {
	v, ok := k.data[s+"/"+u]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}
func (k *testKeyring) Set(s, u, v string) error { k.data[s+"/"+u] = v; return nil }
func (k *testKeyring) Delete(s, u string) error { delete(k.data, s+"/"+u); return nil }

func TestLockedVaultDefaultDeny(t *testing.T) {
	a := NewWithKeyring(t.TempDir(), newTestKeyring())

	if _, err := a.PingUnlocked(); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked, got %v", err)
	}
	if _, err := a.ListConversations(""); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked on ListConversations, got %v", err)
	}
	if _, err := a.Search(store.SearchRequest{Query: "test"}); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked on Search, got %v", err)
	}
	if _, err := a.GetRangeTranscript("c1", "2026-10-10", "2026-10-14", 50, 0); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked on GetRangeTranscript, got %v", err)
	}
	if _, err := a.DeleteSource("any"); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked on DeleteSource, got %v", err)
	}
	if a.GetVaultStatus().Unlocked {
		t.Fatalf("expected newly created App to be locked")
	}
}

func TestAppVaultLifecycleQueriesPreviewAndDelete(t *testing.T) {
	root := t.TempDir()
	kr := newTestKeyring()
	a := NewWithKeyring(root, kr)
	t.Cleanup(func() { _ = a.LockVault() })

	// Create vault with passphrase.
	status, err := a.CreateVault("Personal Archive", "", "test-passphrase-123")
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	if !status.Unlocked || status.KeyMode != store.KeyModePassphrase || status.VaultName != "Personal Archive" {
		t.Fatalf("unexpected status after create: %+v", status)
	}

	// ListVaults discovers it.
	vaults, err := a.ListVaults()
	if err != nil || len(vaults) != 1 || vaults[0].VaultID != status.VaultID {
		t.Fatalf("ListVaults: %+v err=%v", vaults, err)
	}

	// Seed a message & image blob through the store to verify IPC read/preview/export/delete.
	st, err := a.activeStore()
	if err != nil {
		t.Fatal(err)
	}
	src, _ := st.UpsertSource(store.Source{Label: "MacBook Pro", SourceType: "signal_desktop", OSPlatform: "macos"})
	ct, _ := st.UpsertContact(store.Contact{SignalUUID: "sarah", ProfileName: "Sarah Chen"})
	convID, _ := st.UpsertConversation("", ct.ID, "Sarah Chen", false)
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-png-payload")
	sha, sz, _, _ := st.PutBlob(pngBytes)
	ts := time.Date(2026, 10, 14, 10, 14, 0, 0, time.UTC).UnixMilli()
	_, _, err = st.InsertMessagesBatch(src.ID, []store.IncomingMessage{
		{
			ConversationID: convID, ConversationKey: "sarah",
			SenderID: ct.ID, SenderKey: "sarah",
			SentAtMs: ts, LocalDate: "2026-10-14", LocalHour: 10,
			Body: "Here is the design review screenshot!",
			Attachments: []store.IncomingAttachment{
				{FileName: "Design_Review.png", MimeType: "image/png", SizeBytes: sz, SHA256: sha},
			},
		},
	})
	if err != nil {
		t.Fatalf("InsertMessagesBatch: %v", err)
	}

	// Verify safe image preview works and active HTML/SVG MIME types are blocked.
	dataURL, err := a.GetBlobPreviewDataURL(sha, "image/png")
	if err != nil || !strings.HasPrefix(dataURL, "data:image/png;base64,") {
		t.Fatalf("GetBlobPreviewDataURL png failed: %q err=%v", dataURL, err)
	}
	if _, err := a.GetBlobPreviewDataURL(sha, "image/svg+xml"); err == nil {
		t.Fatalf("expected SVG inline preview to be rejected")
	}

	// Verify IPC export estimate & JSON export.
	est, err := a.EstimateExport(export.Request{Scope: "all"})
	if err != nil || est.MessageCount != 1 || est.AttachmentCount != 1 {
		t.Fatalf("EstimateExport: %+v err=%v", est, err)
	}
	expRes, err := a.ExportArchive(export.Request{
		Scope:              "all",
		Format:             export.FormatJSON,
		IncludeAttachments: true,
		DestinationDir:     filepath.Join(t.TempDir(), "out"),
	})
	if err != nil || expRes.MessageCount != 1 {
		t.Fatalf("ExportArchive: %+v err=%v", expRes, err)
	}

	// Verify Shutdown locks vault cleanly.
	a.Shutdown(context.Background())
	if a.GetVaultStatus().Unlocked {
		t.Fatalf("expected vault locked after Shutdown")
	}
	if _, err := a.PingUnlocked(); !errors.Is(err, ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked after Shutdown")
	}

	// Wrong passphrase fails; correct unlocks.
	if _, err := a.UnlockVault(status.VaultDir, "wrong"); err == nil {
		t.Fatalf("expected wrong passphrase to fail UnlockVault")
	}
	if st2, err := a.UnlockVault(status.VaultDir, "test-passphrase-123"); err != nil || !st2.Unlocked || st2.MessageCount != 1 {
		t.Fatalf("UnlockVault failed: %+v err=%v", st2, err)
	}

	// DeleteSource removes source + orphan blob cleanly.
	pruned, err := a.DeleteSource(src.ID)
	if err != nil || pruned != 1 {
		t.Fatalf("DeleteSource: pruned=%d err=%v", pruned, err)
	}

	// DeleteVault locks and removes vault directory cleanly.
	if err := a.DeleteVault(status.VaultDir); err != nil {
		t.Fatalf("DeleteVault: %v", err)
	}
	if a.GetVaultStatus().Unlocked {
		t.Fatalf("expected active vault to be locked after DeleteVault")
	}
	vaultsAfter, err := a.ListVaults()
	if err != nil || len(vaultsAfter) != 0 {
		t.Fatalf("expected 0 vaults after DeleteVault, got %+v err=%v", vaultsAfter, err)
	}
}
