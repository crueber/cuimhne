// Package updater checks GitHub Releases (crueber/cuimhne) at most once per
// 24 hours when enabled (default on, persistent opt-out in settings.json),
// verifies downloaded archives against SHA256SUMS.txt over a strictly
// allow-listed HTTPS client, and atomically replaces the installed binary or
// macOS .app bundle before relaunching.
package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultRepo       = "crueber/cuimhne"
	LatestReleaseURL  = "https://api.github.com/repos/" + DefaultRepo + "/releases/latest"
	CheckInterval     = 24 * time.Hour
	SettingsFilename  = "settings.json"
	MaxChecksumsBytes = 1 * 1024 * 1024   // 1 MiB
	MaxArchiveBytes   = 200 * 1024 * 1024 // 200 MiB
	MaxExtractedBytes = 500 * 1024 * 1024 // 500 MiB
)

var allowedHosts = map[string]bool{
	"api.github.com":                        true,
	"github.com":                            true,
	"objects.githubusercontent.com":         true,
	"release-assets.githubusercontent.com":  true,
	"github-releases.githubusercontent.com": true,
}

// ValidateAllowedURL enforces Cuimhne's strict outbound allow-list for GitHub
// Releases update checks and asset downloads.
func ValidateAllowedURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid update URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("update URL must use https: %q", rawURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("update URL must not embed credentials")
	}
	if port := u.Port(); port != "" && port != "443" {
		return nil, fmt.Errorf("update URL uses disallowed port %q", port)
	}
	host := strings.ToLower(u.Hostname())
	if !allowedHosts[host] {
		return nil, fmt.Errorf("outbound host %q is not in Cuimhne's update allow-list", host)
	}
	switch host {
	case "api.github.com":
		if !strings.HasPrefix(u.Path, "/repos/"+DefaultRepo+"/releases") {
			return nil, fmt.Errorf("disallowed GitHub API path %q", u.Path)
		}
	case "github.com":
		if !strings.HasPrefix(u.Path, "/"+DefaultRepo+"/releases/") {
			return nil, fmt.Errorf("disallowed GitHub release path %q", u.Path)
		}
	}
	return u, nil
}

// Settings holds non-secret user preferences persisted in <dataRoot>/settings.json.
type Settings struct {
	AutoUpdateEnabled bool  `json:"autoUpdateEnabled"`
	LastUpdateCheckAt int64 `json:"lastUpdateCheckAt"`
}

// DefaultSettings returns the default settings (daily auto-update checks enabled, opt-out).
func DefaultSettings() Settings {
	return Settings{AutoUpdateEnabled: true}
}

// LoadSettings reads <dataRoot>/settings.json, returning DefaultSettings if absent.
func LoadSettings(dataRoot string) Settings {
	s := DefaultSettings()
	if strings.TrimSpace(dataRoot) == "" {
		return s
	}
	b, err := os.ReadFile(filepath.Join(dataRoot, SettingsFilename))
	if err != nil {
		return s
	}
	var parsed Settings
	if err := json.Unmarshal(b, &parsed); err != nil {
		return s
	}
	return parsed
}

// SaveSettings atomically persists <dataRoot>/settings.json with 0600 permissions.
func SaveSettings(dataRoot string, s Settings) error {
	if strings.TrimSpace(dataRoot) == "" {
		return errors.New("data root is required")
	}
	if err := os.MkdirAll(dataRoot, 0o700); err != nil {
		return fmt.Errorf("create settings dir: %w", err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dst := filepath.Join(dataRoot, SettingsFilename)
	tmp := dst + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write temp settings: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("commit settings: %w", err)
	}
	return nil
}

// CheckResult describes the outcome of a GitHub Releases update check.
type CheckResult struct {
	CurrentVersion  string `json:"currentVersion"`
	LatestVersion   string `json:"latestVersion"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	AssetURL        string `json:"assetUrl,omitempty"`
	ChecksumsURL    string `json:"checksumsUrl,omitempty"`
	CheckedAt       int64  `json:"checkedAt"`
	SkippedReason   string `json:"skippedReason,omitempty"`
}

// Client performs allow-listed GitHub Release checks and SHA-256 verified installs.
type Client struct {
	CurrentVersion   string
	LatestAPIURL     string
	HTTPClient       *http.Client
	EnforceAllowList bool
	GOOS             string
	GOARCH           string
	Now              func() time.Time
}

// NewClient constructs a production updater client pinned to crueber/cuimhne on GitHub.
func NewClient(currentVersion string) *Client {
	c := &Client{
		CurrentVersion:   strings.TrimSpace(currentVersion),
		LatestAPIURL:     LatestReleaseURL,
		EnforceAllowList: true,
		GOOS:             runtime.GOOS,
		GOARCH:           runtime.GOARCH,
		Now:              time.Now,
	}
	c.HTTPClient = &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects while fetching update")
			}
			if c.EnforceAllowList {
				if _, err := ValidateAllowedURL(req.URL.String()); err != nil {
					return err
				}
			}
			return nil
		},
	}
	return c
}

// ShouldAutoCheck reports whether an automatic daily check is due.
func (c *Client) ShouldAutoCheck(s Settings) bool {
	if !s.AutoUpdateEnabled {
		return false
	}
	if _, ok := parseSemVer(c.CurrentVersion); !ok {
		return false
	}
	now := c.nowUTC().Unix()
	if s.LastUpdateCheckAt <= 0 {
		return true
	}
	return now-s.LastUpdateCheckAt >= int64(CheckInterval.Seconds())
}

func (c *Client) nowUTC() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

type ghRelease struct {
	TagName string    `json:"tag_name"`
	HTMLURL string    `json:"html_url"`
	Body    string    `json:"body"`
	Draft   bool      `json:"draft"`
	Prerel  bool      `json:"prerelease"`
	Assets  []ghAsset `json:"assets"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// ExpectedAssetName returns the release archive filename for the given tag and platform.
func ExpectedAssetName(tag, goos, goarch string) (string, error) {
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	switch {
	case goos == "darwin" && goarch == "arm64":
		return fmt.Sprintf("cuimhne-%s-macos-arm64.zip", tag), nil
	case goos == "windows" && goarch == "amd64":
		return fmt.Sprintf("cuimhne-%s-windows-amd64.zip", tag), nil
	case goos == "linux" && goarch == "amd64":
		return fmt.Sprintf("cuimhne-%s-linux-amd64.tar.gz", tag), nil
	default:
		return "", fmt.Errorf("automatic updates are not supported on %s/%s", goos, goarch)
	}
}

func (c *Client) doGet(ctx context.Context, rawURL string, accept string) (*http.Response, error) {
	if c.EnforceAllowList {
		if _, err := ValidateAllowedURL(rawURL); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	ver := c.CurrentVersion
	if ver == "" {
		ver = "dev"
	}
	req.Header.Set("User-Agent", "cuimhne/"+ver)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = NewClient(c.CurrentVersion).HTTPClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GitHub release request failed: HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

// Check queries GitHub Releases for the latest release and compares versions.
func (c *Client) Check(ctx context.Context) (CheckResult, error) {
	nowUnix := c.nowUTC().Unix()
	res := CheckResult{
		CurrentVersion: c.CurrentVersion,
		CheckedAt:      nowUnix,
	}
	resp, err := c.doGet(ctx, c.LatestAPIURL, "application/vnd.github+json")
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxChecksumsBytes))
	if err != nil {
		return res, fmt.Errorf("read release metadata: %w", err)
	}
	var rel ghRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return res, fmt.Errorf("parse release metadata: %w", err)
	}
	if rel.TagName == "" || rel.Draft || rel.Prerel {
		res.SkippedReason = "no_stable_release"
		return res, nil
	}
	res.LatestVersion = rel.TagName
	res.ReleaseURL = rel.HTMLURL
	res.ReleaseNotes = strings.TrimSpace(rel.Body)

	wantAsset, err := ExpectedAssetName(rel.TagName, c.GOOS, c.GOARCH)
	if err != nil {
		res.SkippedReason = "unsupported_platform"
		return res, nil
	}
	for _, a := range rel.Assets {
		switch a.Name {
		case wantAsset:
			res.AssetName = a.Name
			res.AssetURL = a.BrowserDownloadURL
		case "SHA256SUMS.txt":
			res.ChecksumsURL = a.BrowserDownloadURL
		}
	}
	if res.AssetURL == "" || res.ChecksumsURL == "" {
		res.SkippedReason = "assets_pending"
		return res, nil
	}
	if _, ok := parseSemVer(c.CurrentVersion); !ok {
		res.SkippedReason = "dev_build"
		return res, nil
	}
	if CompareSemVer(rel.TagName, c.CurrentVersion) > 0 {
		res.UpdateAvailable = true
	}
	return res, nil
}

// DownloadAndVerify downloads SHA256SUMS.txt and the platform archive into stageDir
// and verifies a constant-time SHA-256 match before returning the archive path.
func (c *Client) DownloadAndVerify(ctx context.Context, res CheckResult, stageDir string) (string, error) {
	if res.AssetName == "" || res.AssetURL == "" || res.ChecksumsURL == "" {
		return "", errors.New("update metadata missing asset or checksums URL")
	}
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		return "", fmt.Errorf("create update staging dir: %w", err)
	}

	// 1. Download and parse SHA256SUMS.txt.
	sumResp, err := c.doGet(ctx, res.ChecksumsURL, "text/plain")
	if err != nil {
		return "", fmt.Errorf("download SHA256SUMS.txt: %w", err)
	}
	sumBody, readErr := io.ReadAll(io.LimitReader(sumResp.Body, MaxChecksumsBytes+1))
	_ = sumResp.Body.Close()
	if readErr != nil {
		return "", fmt.Errorf("read SHA256SUMS.txt: %w", readErr)
	}
	if len(sumBody) > MaxChecksumsBytes {
		return "", errors.New("SHA256SUMS.txt exceeds size limit")
	}
	expectedHex, err := ParseChecksum(string(sumBody), res.AssetName)
	if err != nil {
		return "", err
	}

	// 2. Stream archive to disk while computing SHA-256.
	archResp, err := c.doGet(ctx, res.AssetURL, "application/octet-stream")
	if err != nil {
		return "", fmt.Errorf("download %s: %w", res.AssetName, err)
	}
	defer archResp.Body.Close()

	archivePath := filepath.Join(stageDir, filepath.Base(res.AssetName))
	f, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create staged archive: %w", err)
	}
	h := sha256.New()
	limited := io.LimitReader(archResp.Body, MaxArchiveBytes+1)
	n, copyErr := io.Copy(io.MultiWriter(f, h), limited)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(archivePath)
		return "", fmt.Errorf("download archive body: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(archivePath)
		return "", closeErr
	}
	if n > MaxArchiveBytes {
		_ = os.Remove(archivePath)
		return "", fmt.Errorf("update archive exceeds %d-byte limit", MaxArchiveBytes)
	}

	gotHex := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(gotHex), []byte(expectedHex)) != 1 {
		_ = os.Remove(archivePath)
		return "", fmt.Errorf("SHA-256 verification failed for %s: expected %s, got %s", res.AssetName, expectedHex, gotHex)
	}
	return archivePath, nil
}

// ParseChecksum locates the 64-char hex SHA-256 digest for assetName in SHA256SUMS.txt.
func ParseChecksum(body, assetName string) (string, error) {
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		digest := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		name = strings.TrimPrefix(name, "./")
		if name == assetName {
			if len(digest) != 64 {
				return "", fmt.Errorf("invalid SHA-256 length for %s", assetName)
			}
			if _, err := hex.DecodeString(digest); err != nil {
				return "", fmt.Errorf("invalid SHA-256 hex for %s: %w", assetName, err)
			}
			return digest, nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS.txt does not contain an entry for %s", assetName)
}

// CompareSemVer compares two vMAJOR.MINOR.PATCH strings. Returns 1 if a>b, -1 if a<b, 0 if equal.
func CompareSemVer(a, b string) int {
	va, okA := parseSemVer(a)
	vb, okB := parseSemVer(b)
	if !okA && !okB {
		return 0
	}
	if !okA {
		return -1
	}
	if !okB {
		return 1
	}
	for i := 0; i < 3; i++ {
		if va[i] > vb[i] {
			return 1
		}
		if va[i] < vb[i] {
			return -1
		}
	}
	return 0
}

func parseSemVer(s string) ([3]int, bool) {
	var out [3]int
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// ApplyArchive safely extracts a SHA-256-verified archive and atomically swaps
// the target executable (or macOS .app bundle), returning the path to relaunch.
func ApplyArchive(archivePath, exePath, goos string) (string, error) {
	if strings.TrimSpace(exePath) == "" {
		return "", errors.New("executable path is required")
	}
	extractDir, err := os.MkdirTemp(filepath.Dir(archivePath), "extract-*")
	if err != nil {
		return "", fmt.Errorf("create extract dir: %w", err)
	}
	defer os.RemoveAll(extractDir)

	switch {
	case strings.HasSuffix(strings.ToLower(archivePath), ".zip"):
		if err := extractZipSafe(archivePath, extractDir); err != nil {
			return "", err
		}
	case strings.HasSuffix(strings.ToLower(archivePath), ".tar.gz"):
		if err := extractTarGzSafe(archivePath, extractDir); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("unsupported archive format: %s", filepath.Base(archivePath))
	}

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	switch goos {
	case "darwin":
		bundlePath, ok := findEnclosingAppBundle(exePath)
		if !ok {
			// Fallback when running a standalone darwin binary outside a .app bundle.
			newBin := filepath.Join(extractDir, "Cuimhne.app", "Contents", "MacOS", "cuimhne")
			return swapFileAtomic(newBin, exePath, suffix, 0o755)
		}
		newAppSrc := filepath.Join(extractDir, "Cuimhne.app")
		if info, err := os.Stat(newAppSrc); err != nil || !info.IsDir() {
			return "", errors.New("update archive missing Cuimhne.app bundle")
		}
		parentDir := filepath.Dir(bundlePath)
		stagedNew := filepath.Join(parentDir, ".Cuimhne.app.new-"+suffix)
		backupOld := filepath.Join(parentDir, ".Cuimhne.app.old-"+suffix)
		if err := copyDirTree(newAppSrc, stagedNew); err != nil {
			_ = os.RemoveAll(stagedNew)
			return "", fmt.Errorf("stage macOS app bundle: %w", err)
		}
		if err := os.Rename(bundlePath, backupOld); err != nil {
			_ = os.RemoveAll(stagedNew)
			return "", fmt.Errorf("backup existing app bundle: %w", err)
		}
		if err := os.Rename(stagedNew, bundlePath); err != nil {
			_ = os.Rename(backupOld, bundlePath)
			_ = os.RemoveAll(stagedNew)
			return "", fmt.Errorf("install new app bundle: %w", err)
		}
		_ = os.RemoveAll(backupOld)
		return bundlePath, nil

	case "windows":
		newExe := findFileByBase(extractDir, "cuimhne.exe")
		if newExe == "" {
			return "", errors.New("update archive missing cuimhne.exe")
		}
		return swapFileAtomic(newExe, exePath, suffix, 0o755)

	default:
		newBin := findFileByBase(extractDir, "cuimhne")
		if newBin == "" {
			return "", errors.New("update archive missing cuimhne binary")
		}
		return swapFileAtomic(newBin, exePath, suffix, 0o755)
	}
}

func findEnclosingAppBundle(exePath string) (string, bool) {
	cur := filepath.Clean(exePath)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		if strings.HasSuffix(strings.ToLower(cur), ".app") {
			return cur, true
		}
		cur = parent
	}
}

func findFileByBase(root, want string) string {
	var found string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" {
			return nil
		}
		if strings.EqualFold(d.Name(), want) {
			found = p
		}
		return nil
	})
	return found
}

func swapFileAtomic(srcBin, targetExe, suffix string, mode os.FileMode) (string, error) {
	parent := filepath.Dir(targetExe)
	stagedNew := filepath.Join(parent, "."+filepath.Base(targetExe)+".new-"+suffix)
	backupOld := filepath.Join(parent, "."+filepath.Base(targetExe)+".old-"+suffix)

	if err := copyFile(srcBin, stagedNew, mode); err != nil {
		_ = os.Remove(stagedNew)
		return "", fmt.Errorf("stage new binary: %w", err)
	}
	if _, err := os.Stat(targetExe); err == nil {
		if err := os.Rename(targetExe, backupOld); err != nil {
			_ = os.Remove(stagedNew)
			return "", fmt.Errorf("move current binary aside: %w", err)
		}
		if err := os.Rename(stagedNew, targetExe); err != nil {
			_ = os.Rename(backupOld, targetExe)
			_ = os.Remove(stagedNew)
			return "", fmt.Errorf("install new binary: %w", err)
		}
		_ = os.Remove(backupOld) // Best-effort; Windows cleans up on next startup.
		return targetExe, nil
	}
	if err := os.Rename(stagedNew, targetExe); err != nil {
		_ = os.Remove(stagedNew)
		return "", fmt.Errorf("install new binary: %w", err)
	}
	return targetExe, nil
}

// CleanupStaleBackups removes leftover .*.old-* or .*.new-* update artifacts next to exePath.
func CleanupStaleBackups(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		return
	}
	dirs := []string{filepath.Dir(exePath)}
	if bundle, ok := findEnclosingAppBundle(exePath); ok {
		dirs = append(dirs, filepath.Dir(bundle))
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") && (strings.Contains(name, ".old-") || strings.Contains(name, ".new-")) &&
				strings.Contains(strings.ToLower(name), "cuimhne") {
				_ = os.RemoveAll(filepath.Join(dir, name))
			}
		}
	}
}

// Relaunch starts the updated executable or macOS .app bundle detached from the current process.
func Relaunch(relaunchPath string) error {
	if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(relaunchPath), ".app") {
		return exec.Command("open", "-n", relaunchPath).Start()
	}
	return exec.Command(relaunchPath).Start()
}

func extractZipSafe(zipPath, dstDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open update zip: %w", err)
	}
	defer zr.Close()

	var total int64
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("update zip contains forbidden symlink: %s", f.Name)
		}
		cleanRel := filepath.Clean(filepath.FromSlash(f.Name))
		if cleanRel == "." {
			continue
		}
		if !filepath.IsLocal(cleanRel) {
			return fmt.Errorf("update zip contains unsafe path: %s", f.Name)
		}
		dstPath := filepath.Join(dstDir, cleanRel)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dstPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		n, copyErr := io.Copy(out, io.LimitReader(rc, MaxExtractedBytes-total+1))
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += n
		if total > MaxExtractedBytes {
			return errors.New("update archive exceeds extracted size limit")
		}
	}
	return nil
}

func extractTarGzSafe(tgzPath, dstDir string) error {
	f, err := os.Open(tgzPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open update gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read update tar: %w", err)
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return fmt.Errorf("update tarball contains forbidden link: %s", hdr.Name)
		}
		cleanRel := filepath.Clean(filepath.FromSlash(hdr.Name))
		if cleanRel == "." {
			continue
		}
		if !filepath.IsLocal(cleanRel) {
			return fmt.Errorf("update tarball contains unsafe path: %s", hdr.Name)
		}
		dstPath := filepath.Join(dstDir, cleanRel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dstPath, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, MaxExtractedBytes-total+1))
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			total += n
			if total > MaxExtractedBytes {
				return errors.New("update tarball exceeds extracted size limit")
			}
		}
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to copy symlink %s", p)
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		mode := info.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		return copyFile(p, target, mode)
	})
}
