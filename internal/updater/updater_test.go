package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateAllowedURLBlocksUntrustedHostsAndHTTP(t *testing.T) {
	allowed := []string{
		"https://api.github.com/repos/crueber/cuimhne/releases/latest",
		"https://github.com/crueber/cuimhne/releases/download/v0.2.0/cuimhne-v0.2.0-macos-arm64.zip",
		"https://objects.githubusercontent.com/github-production-release-asset-123/asset",
		"https://release-assets.githubusercontent.com/some-signed-asset",
	}
	for _, raw := range allowed {
		if _, err := ValidateAllowedURL(raw); err != nil {
			t.Fatalf("expected allow-listed URL %q to pass, got %v", raw, err)
		}
	}

	blocked := []string{
		"http://api.github.com/repos/crueber/cuimhne/releases/latest",
		"https://evil.example/repos/crueber/cuimhne/releases/latest",
		"https://api.github.com/repos/other/repo/releases/latest",
		"https://github.com/other/repo/releases/download/v1.0.0/file.zip",
		"https://127.0.0.1/releases/latest",
		"https://api.github.com:8443/repos/crueber/cuimhne/releases/latest",
		"https://user:pass" + "@" + "api.github.com/repos/crueber/cuimhne/releases/latest",
	}
	for _, raw := range blocked {
		if _, err := ValidateAllowedURL(raw); err == nil {
			t.Fatalf("expected disallowed URL %q to be rejected", raw)
		}
	}
}

func TestSettingsDefaultEnabledAndOptOutPersistence(t *testing.T) {
	dir := t.TempDir()
	s := LoadSettings(dir)
	if !s.AutoUpdateEnabled {
		t.Fatal("expected AutoUpdateEnabled to default to true (opt-out)")
	}

	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	c := NewClient("v0.1.3")
	c.Now = func() time.Time { return now }

	if !c.ShouldAutoCheck(s) {
		t.Fatal("expected first auto-check to be due when never checked")
	}

	// Checked 2 hours ago -> not due yet.
	s.LastUpdateCheckAt = now.Add(-2 * time.Hour).Unix()
	if c.ShouldAutoCheck(s) {
		t.Fatal("should not auto-check again within 24 hours")
	}

	// Checked 25 hours ago -> due.
	s.LastUpdateCheckAt = now.Add(-25 * time.Hour).Unix()
	if !c.ShouldAutoCheck(s) {
		t.Fatal("expected auto-check to be due after 24 hours")
	}

	// Opt out and persist.
	s.AutoUpdateEnabled = false
	if err := SaveSettings(dir, s); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	reloaded := LoadSettings(dir)
	if reloaded.AutoUpdateEnabled {
		t.Fatal("expected AutoUpdateEnabled=false to persist across reloads")
	}
	if c.ShouldAutoCheck(reloaded) {
		t.Fatal("opted-out client must never schedule automatic checks")
	}
}

func TestCompareSemVer(t *testing.T) {
	if CompareSemVer("v0.1.4", "v0.1.3") <= 0 {
		t.Fatal("expected v0.1.4 > v0.1.3")
	}
	if CompareSemVer("v0.1.3", "v0.1.3") != 0 {
		t.Fatal("expected v0.1.3 == v0.1.3")
	}
	if CompareSemVer("v0.1.2", "v0.1.3") >= 0 {
		t.Fatal("expected v0.1.2 < v0.1.3")
	}
	if CompareSemVer("v1.0.0", "v0.9.9") <= 0 {
		t.Fatal("expected v1.0.0 > v0.9.9")
	}
}

func makeTestTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCheckDownloadVerifyAndRejectTamperedSHA256(t *testing.T) {
	goodArchive := makeTestTarGz(t, map[string][]byte{
		"cuimhne-v0.2.0-linux-amd64/cuimhne": []byte("#!/bin/sh\necho v0.2.0\n"),
	})
	sum := sha256.Sum256(goodArchive)
	goodHex := hex.EncodeToString(sum[:])

	tamper := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(ghRelease{
				TagName: "v0.2.0",
				HTMLURL: srv.URL + "/releases/tag/v0.2.0",
				Body:    "Release notes for v0.2.0",
				Assets: []ghAsset{
					{Name: "cuimhne-v0.2.0-linux-amd64.tar.gz", BrowserDownloadURL: srv.URL + "/asset.tar.gz"},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/SHA256SUMS.txt"},
				},
			})
		case "/SHA256SUMS.txt":
			_, _ = w.Write([]byte(goodHex + "  cuimhne-v0.2.0-linux-amd64.tar.gz\n"))
		case "/asset.tar.gz":
			data := append([]byte(nil), goodArchive...)
			if tamper {
				data[len(data)-1] ^= 0xff
			}
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient("v0.1.3")
	c.EnforceAllowList = false // unit test local httptest.Server
	c.LatestAPIURL = srv.URL + "/latest"
	c.GOOS = "linux"
	c.GOARCH = "amd64"

	res, err := c.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !res.UpdateAvailable || res.LatestVersion != "v0.2.0" {
		t.Fatalf("expected UpdateAvailable=true for v0.2.0, got %+v", res)
	}

	// 1. Tampered archive MUST fail SHA-256 verification and delete staged file.
	tamper = true
	stageBad := t.TempDir()
	if _, err := c.DownloadAndVerify(context.Background(), res, stageBad); err == nil || !strings.Contains(err.Error(), "SHA-256 verification failed") {
		t.Fatalf("expected SHA-256 mismatch error, got %v", err)
	}
	entries, _ := os.ReadDir(stageBad)
	if len(entries) != 0 {
		t.Fatalf("expected failed archive to be deleted from staging dir, found %d files", len(entries))
	}

	// 2. Valid archive passes verification and atomically replaces the Linux binary.
	tamper = false
	stageGood := t.TempDir()
	archPath, err := c.DownloadAndVerify(context.Background(), res, stageGood)
	if err != nil {
		t.Fatalf("DownloadAndVerify good: %v", err)
	}
	installDir := t.TempDir()
	exePath := filepath.Join(installDir, "cuimhne")
	if err := os.WriteFile(exePath, []byte("old-v0.1.3"), 0o755); err != nil {
		t.Fatal(err)
	}
	relaunch, err := ApplyArchive(archPath, exePath, "linux")
	if err != nil {
		t.Fatalf("ApplyArchive linux: %v", err)
	}
	if relaunch != exePath {
		t.Fatalf("expected relaunch=%s, got %s", exePath, relaunch)
	}
	got, _ := os.ReadFile(exePath)
	if !strings.Contains(string(got), "echo v0.2.0") {
		t.Fatalf("expected binary replaced with v0.2.0, got %q", string(got))
	}
}

func TestApplyArchiveReplacesMacOSBundleAndRejectsTraversal(t *testing.T) {
	// 1. macOS .app bundle replacement.
	appsDir := t.TempDir()
	appBundle := filepath.Join(appsDir, "Cuimhne.app")
	oldExe := filepath.Join(appBundle, "Contents", "MacOS", "cuimhne")
	if err := os.MkdirAll(filepath.Dir(oldExe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldExe, []byte("old-mac-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	macZip := makeTestZip(t, map[string][]byte{
		"Cuimhne.app/Contents/MacOS/cuimhne": []byte("new-v0.2.0-mac-binary"),
		"Cuimhne.app/Contents/Info.plist":    []byte("<plist>v0.2.0</plist>"),
	})
	stageDir := t.TempDir()
	macZipPath := filepath.Join(stageDir, "cuimhne-v0.2.0-macos-arm64.zip")
	if err := os.WriteFile(macZipPath, macZip, 0o600); err != nil {
		t.Fatal(err)
	}
	relaunch, err := ApplyArchive(macZipPath, oldExe, "darwin")
	if err != nil {
		t.Fatalf("ApplyArchive darwin: %v", err)
	}
	if relaunch != appBundle {
		t.Fatalf("expected relaunch=%s, got %s", appBundle, relaunch)
	}
	got, _ := os.ReadFile(oldExe)
	if string(got) != "new-v0.2.0-mac-binary" {
		t.Fatalf("expected macOS bundle binary replaced, got %q", string(got))
	}

	// 2. Zip path traversal MUST be rejected.
	evilZip := makeTestZip(t, map[string][]byte{
		"../escape.txt": []byte("evil"),
	})
	evilPath := filepath.Join(stageDir, "evil.zip")
	_ = os.WriteFile(evilPath, evilZip, 0o600)
	if _, err := ApplyArchive(evilPath, oldExe, "darwin"); err == nil {
		t.Fatal("expected path-traversal update zip to be rejected")
	}
}
