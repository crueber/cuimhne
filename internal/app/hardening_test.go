package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/crueber/cuimhne/internal/export"
)

func TestDeleteVaultViaSymlinkClosesActiveStore(t *testing.T) {
	root := t.TempDir()
	a := New(root)
	t.Cleanup(func() { _ = a.LockVault() })

	status, err := a.CreateVault("SymlinkVault", "", "pass-sym-123")
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	if !status.Unlocked {
		t.Fatal("expected unlocked vault")
	}

	linkPath := filepath.Join(root, "vault-symlink")
	if err := os.Symlink(status.VaultDir, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	if err := a.DeleteVault(linkPath); err != nil {
		t.Fatalf("DeleteVault via symlink: %v", err)
	}
	if a.GetVaultStatus().Unlocked {
		t.Fatal("expected active vault to be closed and locked when deleted via symlink")
	}
}

func TestDeleteVaultRefusesOutsideDataRootAndRootItself(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	a := New(root)
	t.Cleanup(func() { _ = a.LockVault() })
	a.setEnforcePickerPaths(true)

	// Even if a directory outside dataRoot is picker-authorized and contains a real vault,
	// DeleteVault MUST refuse to delete anything outside dataRoot.
	outsideVault := filepath.Join(outside, "external-vault")
	a.authorizePath(outsideVault)
	if _, err := a.CreateVault("External", outsideVault, "pass-ext-123"); err != nil {
		t.Fatalf("CreateVault external: %v", err)
	}
	if err := a.DeleteVault(outsideVault); err == nil {
		t.Fatal("expected DeleteVault to refuse vault outside dataRoot even when picker-authorized")
	}
	if _, err := os.Stat(filepath.Join(outsideVault, "vault.meta.json")); err != nil {
		t.Fatalf("external vault should still exist intact: %v", err)
	}

	// Refusing dataRoot itself protects all managed vaults inside it.
	if err := a.DeleteVault(root); err == nil {
		t.Fatal("expected DeleteVault to refuse deleting dataRoot itself")
	}
}

func TestPickerPathConfinementBlocksArbitraryPaths(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	a := New(root)
	t.Cleanup(func() { _ = a.LockVault() })
	a.setEnforcePickerPaths(true)
	facade := NewIPCFacade(a)

	if _, err := facade.CreateVault("Confined", "", "pass-conf-123"); err != nil {
		t.Fatalf("CreateVault under dataRoot: %v", err)
	}

	// Unpicked outside destination MUST be rejected when picker enforcement is enabled.
	if _, err := facade.ExportArchive(export.Request{
		Scope:          "all",
		Format:         export.FormatJSON,
		DestinationDir: outside,
	}); err == nil {
		t.Fatal("expected ExportArchive to reject unpicked destination outside dataRoot")
	}

	// Unpicked outside import path MUST also be rejected.
	if _, err := facade.ImportArchive(outside, "Unpicked", ""); err == nil {
		t.Fatal("expected ImportArchive to reject unpicked source outside dataRoot")
	}

	// Once authorized via internal native picker seam, the same destination succeeds.
	a.authorizePath(outside)
	if _, err := facade.ExportArchive(export.Request{
		Scope:          "all",
		Format:         export.FormatJSON,
		DestinationDir: outside,
	}); err != nil {
		t.Fatalf("expected authorized destination to succeed, got %v", err)
	}
}

func TestIPCFacadeSurfaceExcludesControlAndLifecycleMethods(t *testing.T) {
	allowed := map[string]bool{
		"GetVaultStatus":        true,
		"ListVaults":            true,
		"CreateVault":           true,
		"UnlockVault":           true,
		"LockVault":             true,
		"DeleteVault":           true,
		"ListConversations":     true,
		"GetYears":              true,
		"GetHeatmap":            true,
		"GetLatestActiveDate":   true,
		"GetDayTranscript":      true,
		"GetRangeTranscript":    true,
		"GetMessageContext":     true,
		"Search":                true,
		"ListMedia":             true,
		"ListLinks":             true,
		"GetBlobPreviewDataURL": true,
		"RebuildIndexes":        true,
		"DetectLocalSignal":     true,
		"ListSources":           true,
		"SyncLocalSignal":       true,
		"ImportArchive":         true,
		"DeleteSource":          true,
		"EstimateExport":        true,
		"ExportArchive":         true,
		"PickDirectory":         true,
		"PickArchiveFile":       true,
		"GetUpdateSettings":     true,
		"SetAutoUpdateEnabled":  true,
		"CheckForUpdates":       true,
		"InstallUpdate":         true,
	}

	ft := reflect.TypeOf(NewIPCFacade(New(t.TempDir())))
	if ft.NumMethod() != len(allowed) {
		t.Fatalf("IPCFacade exposes %d methods, want exact allowlist of %d", ft.NumMethod(), len(allowed))
	}
	for i := 0; i < ft.NumMethod(); i++ {
		name := ft.Method(i).Name
		if !allowed[name] {
			t.Fatalf("unexpected exported method on IPCFacade: %s", name)
		}
	}
	for _, forbidden := range []string{"SetEnforcePickerPaths", "AuthorizePath", "Startup", "Shutdown", "PingUnlocked"} {
		if _, ok := ft.MethodByName(forbidden); ok {
			t.Fatalf("forbidden method %s must not be exposed on IPCFacade", forbidden)
		}
	}
	// Also verify *App itself no longer exports confinement bypass controls.
	at := reflect.TypeOf(New(t.TempDir()))
	for _, forbidden := range []string{"SetEnforcePickerPaths", "AuthorizePath"} {
		if _, ok := at.MethodByName(forbidden); ok {
			t.Fatalf("forbidden method %s must not be exported on *App", forbidden)
		}
	}
}

func TestAutoUpdateOptOutSkipsOutboundChecks(t *testing.T) {
	root := t.TempDir()
	a := New(root)
	facade := NewIPCFacade(a)

	// Default is enabled (opt-out model).
	if s := facade.GetUpdateSettings(); !s.AutoUpdateEnabled {
		t.Fatal("expected AutoUpdateEnabled default true")
	}

	// Opt out and verify CheckForUpdates(false) returns SkippedReason=disabled without any network call.
	s, err := facade.SetAutoUpdateEnabled(false)
	if err != nil || s.AutoUpdateEnabled {
		t.Fatalf("SetAutoUpdateEnabled(false): s=%+v err=%v", s, err)
	}
	// Point updater URL to an invalid address to prove zero outbound requests occur when opted out.
	a.updater.LatestAPIURL = "https://invalid.local.test/should-not-be-called"
	res, err := facade.CheckForUpdates(false)
	if err != nil {
		t.Fatalf("CheckForUpdates(false) when disabled returned error: %v", err)
	}
	if res.SkippedReason != "disabled" || res.UpdateAvailable {
		t.Fatalf("expected SkippedReason=disabled, got %+v", res)
	}
}
