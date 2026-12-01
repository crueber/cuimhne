// Package app is Cuimhne's declared operation layer exposed strictly over
// Wails IPC. All reads, writes, syncs, exports, and vault lifecycle transitions
// flow through App methods; direct store access from the frontend is forbidden.
package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/crueber/cuimhne/internal/export"
	"github.com/crueber/cuimhne/internal/ingest"
	"github.com/crueber/cuimhne/internal/store"
	"github.com/crueber/cuimhne/internal/updater"
)

// ErrVaultLocked is returned by any protected operation invoked while the vault is locked.
var ErrVaultLocked = errors.New("vault is locked")

const maxInlinePreviewBytes = 8 * 1024 * 1024 // 8 MiB safety cap for base64 IPC image previews

// VaultStatus describes the current lock state and active vault metadata exposed to the UI.
type VaultStatus struct {
	Unlocked     bool   `json:"unlocked"`
	DataRoot     string `json:"dataRoot"`
	VaultDir     string `json:"vaultDir"`
	VaultID      string `json:"vaultId,omitempty"`
	VaultName    string `json:"vaultName,omitempty"`
	KeyMode      string `json:"keyMode,omitempty"` // "passphrase" | "keyring"
	MessageCount int    `json:"messageCount"`
	AppVersion   string `json:"appVersion"`
}

// AppVersion is injected at release build time via -ldflags; defaults to "dev" locally.
var AppVersion = "dev"

// App binds Cuimhne's Go operations to the Wails IPC bridge.
type App struct {
	mu                 sync.RWMutex
	ctx                context.Context
	dataRoot           string
	keyring            store.Keyring
	st                 *store.Store
	appVersion         string
	enforcePickerPaths bool
	allowedPaths       map[string]struct{}
	updater            *updater.Client
	lastUpdateResult   *updater.CheckResult
	updateCancel       context.CancelFunc
}

// New creates a new App bound to the given data root (or the OS default if empty).
func New(dataRoot string) *App {
	return NewWithKeyring(dataRoot, store.OSKeyring{})
}

// NewWithKeyring creates a new App with an explicit Keyring implementation (used in tests).
func NewWithKeyring(dataRoot string, kr store.Keyring) *App {
	if dataRoot == "" {
		dataRoot = DefaultDataRoot()
	}
	if kr == nil {
		kr = store.OSKeyring{}
	}
	a := &App{
		dataRoot:     dataRoot,
		keyring:      kr,
		appVersion:   AppVersion,
		allowedPaths: make(map[string]struct{}),
		updater:      updater.NewClient(AppVersion),
	}
	a.authorizePath(dataRoot)
	return a
}

// setEnforcePickerPaths toggles strict confinement of IPC filesystem arguments to
// paths under dataRoot, detected Signal Desktop dir, or explicitly chosen via native
// pickers during this session. Unexported so it can never be exposed over Wails IPC.
func (a *App) setEnforcePickerPaths(enforce bool) {
	a.mu.Lock()
	a.enforcePickerPaths = enforce
	a.mu.Unlock()
}

func resolveRealPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(eval), nil
	}
	// If the leaf does not exist yet (e.g. new vault dir), resolve its parent cleanly.
	parentEval, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err == nil {
		return filepath.Join(filepath.Clean(parentEval), filepath.Base(abs)), nil
	}
	return filepath.Clean(abs), nil
}

func (a *App) authorizePath(p string) {
	p = strings.TrimSpace(p)
	if p == "" {
		return
	}
	resolved, err := resolveRealPath(p)
	if err != nil {
		return
	}
	a.mu.Lock()
	a.allowedPaths[resolved] = struct{}{}
	a.mu.Unlock()
}

func (a *App) checkAuthorizedPath(target string) (string, error) {
	resolved, err := resolveRealPath(target)
	if err != nil {
		return "", err
	}
	a.mu.RLock()
	enforce := a.enforcePickerPaths
	roots := make([]string, 0, len(a.allowedPaths))
	for r := range a.allowedPaths {
		roots = append(roots, r)
	}
	a.mu.RUnlock()

	if !enforce {
		return resolved, nil
	}
	for _, r := range roots {
		if resolved == r || strings.HasPrefix(resolved, r+string(os.PathSeparator)) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("path %q was not selected via native file picker or managed data root", target)
}

// DefaultDataRoot returns the OS-standard managed archive root directory.
func DefaultDataRoot() string {
	if override := os.Getenv("CUIMHNE_DATA_DIR"); override != "" {
		return override
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			return filepath.Join(localAppData, "Cuimhne")
		}
		return filepath.Join(home, "AppData", "Local", "Cuimhne")
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cuimhne")
	default:
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, "cuimhne")
		}
		return filepath.Join(home, ".local", "share", "cuimhne")
	}
}

// Startup is invoked by Wails when the desktop shell boots.
func (a *App) Startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.enforcePickerPaths = true
	a.mu.Unlock()
	if sig := ingest.DetectLocalSignal("", false); sig.DetectedPath != "" {
		a.authorizePath(sig.DetectedPath)
	}
	a.startUpdateLoop(ctx)
}

// Shutdown is invoked by Wails when the desktop window closes.
// It unconditionally locks the vault, cancels background update checks, and zeroes in-memory keys.
func (a *App) Shutdown(_ context.Context) {
	a.mu.Lock()
	cancel := a.updateCancel
	a.updateCancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	_ = a.LockVault()
}

func (a *App) emitEvent(name string, payload any) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx != nil {
		wailsruntime.EventsEmit(ctx, name, payload)
	}
}

// GetVaultStatus returns the current lock state without exposing key material.
func (a *App) GetVaultStatus() VaultStatus {
	a.mu.RLock()
	st := a.st
	root := a.dataRoot
	ver := a.appVersion
	a.mu.RUnlock()

	status := VaultStatus{
		DataRoot:   root,
		AppVersion: ver,
	}
	if st != nil {
		meta := st.Meta()
		total, _ := st.TotalMessageCount()
		status.Unlocked = true
		status.VaultDir = st.Dir()
		status.VaultID = meta.VaultID
		status.VaultName = meta.Name
		status.KeyMode = meta.KeyMode
		status.MessageCount = total
	}
	return status
}

// ListVaults returns discovered Cuimhne encrypted vaults under dataRoot.
func (a *App) ListVaults() ([]store.VaultSummary, error) {
	a.mu.RLock()
	root := a.dataRoot
	a.mu.RUnlock()
	vaults, err := store.ListVaults(root)
	if err != nil {
		return nil, err
	}
	for _, v := range vaults {
		a.authorizePath(v.Dir)
	}
	return vaults, nil
}

// CreateVault creates and unlocks a new encrypted Cuimhne archive.
// If vaultDir is empty, creates a clean slug folder inside dataRoot.
// Passphrase is optional (empty uses OS keyring mode).
func (a *App) CreateVault(name, vaultDir, passphrase string) (VaultStatus, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Personal Archive"
	}
	if strings.TrimSpace(vaultDir) == "" {
		slug := strings.ToLower(export.SanitizeFileName(strings.ReplaceAll(name, " ", "-")))
		vaultDir = filepath.Join(a.dataRoot, slug)
		if _, err := os.Stat(filepath.Join(vaultDir, store.VaultMetaFilename)); err == nil {
			vaultDir = filepath.Join(a.dataRoot, slug+"-"+store.NewULID()[:8])
		}
	}
	resolvedDir, err := a.checkAuthorizedPath(vaultDir)
	if err != nil {
		return VaultStatus{}, err
	}

	st, err := store.CreateVault(resolvedDir, name, passphrase, a.keyring)
	if err != nil {
		return VaultStatus{}, err
	}
	a.authorizePath(resolvedDir)

	a.mu.Lock()
	if a.st != nil {
		_ = a.st.Close()
	}
	a.st = st
	a.mu.Unlock()

	return a.GetVaultStatus(), nil
}

// UnlockVault unlocks an existing encrypted Cuimhne archive via passphrase or OS keyring.
func (a *App) UnlockVault(vaultDir, passphrase string) (VaultStatus, error) {
	if strings.TrimSpace(vaultDir) == "" {
		return VaultStatus{}, errors.New("vault directory is required")
	}
	resolvedDir, err := a.checkAuthorizedPath(vaultDir)
	if err != nil {
		return VaultStatus{}, err
	}
	st, err := store.OpenVault(resolvedDir, passphrase, a.keyring)
	if err != nil {
		return VaultStatus{}, err
	}

	a.mu.Lock()
	if a.st != nil {
		_ = a.st.Close()
	}
	a.st = st
	a.mu.Unlock()

	return a.GetVaultStatus(), nil
}

// LockVault closes the active vault and zeroes all in-memory cryptographic state.
func (a *App) LockVault() error {
	a.mu.Lock()
	st := a.st
	a.st = nil
	a.mu.Unlock()

	if st != nil {
		return st.Close()
	}
	return nil
}

// DeleteVault locks the vault if currently active (resolving symlinks first), removes
// a managed vault directory strictly confined under dataRoot, and clears any OS keyring entry.
func (a *App) DeleteVault(vaultDir string) error {
	if strings.TrimSpace(vaultDir) == "" {
		return errors.New("vault directory is required")
	}
	resolvedTarget, err := resolveRealPath(vaultDir)
	if err != nil {
		return err
	}
	resolvedRoot, err := resolveRealPath(a.dataRoot)
	if err != nil {
		return err
	}
	// Strictly confine vault deletion to subdirectories inside dataRoot (never dataRoot
	// itself and never arbitrary external picker-authorized paths).
	if resolvedTarget == resolvedRoot || !strings.HasPrefix(resolvedTarget, resolvedRoot+string(os.PathSeparator)) {
		return fmt.Errorf("refusing to delete vault outside managed data root: %q", vaultDir)
	}

	a.mu.Lock()
	if a.st != nil {
		resolvedActive, _ := resolveRealPath(a.st.Dir())
		if resolvedActive == resolvedTarget {
			_ = a.st.Close()
			a.st = nil
		}
	}
	kr := a.keyring
	a.mu.Unlock()

	return store.DeleteVault(resolvedTarget, kr)
}

func (a *App) activeStore() (*store.Store, error) {
	a.mu.RLock()
	st := a.st
	a.mu.RUnlock()
	if st == nil {
		return nil, ErrVaultLocked
	}
	return st, nil
}

// PingUnlocked verifies default-deny when locked.
func (a *App) PingUnlocked() (string, error) {
	if _, err := a.activeStore(); err != nil {
		return "", err
	}
	return "ok", nil
}

// --- Activity Atlas Query IPC Methods ---

// ListConversations returns contacts/groups filtered by optional search query.
func (a *App) ListConversations(filter string) ([]store.ConversationSummary, error) {
	st, err := a.activeStore()
	if err != nil {
		return nil, err
	}
	return st.ListConversations(filter)
}

// GetYears returns sorted years with messages for conversationID (or all chats if empty).
func (a *App) GetYears(conversationID string) ([]int, error) {
	st, err := a.activeStore()
	if err != nil {
		return nil, err
	}
	return st.GetYears(conversationID)
}

// GetHeatmap returns 52-week daily counts for a contact (or all chats) and year.
func (a *App) GetHeatmap(conversationID string, year int) (store.HeatmapData, error) {
	st, err := a.activeStore()
	if err != nil {
		return store.HeatmapData{}, err
	}
	return st.GetHeatmap(conversationID, year)
}

// GetLatestActiveDate returns the most recent YYYY-MM-DD with messages.
func (a *App) GetLatestActiveDate(conversationID string) (string, error) {
	st, err := a.activeStore()
	if err != nil {
		return "", err
	}
	return st.GetLatestActiveDate(conversationID)
}

// GetDayTranscript returns chronological messages + 24h scrubber counts for one day.
func (a *App) GetDayTranscript(conversationID, localDate string, limit, offset int) (store.DayTranscript, error) {
	st, err := a.activeStore()
	if err != nil {
		return store.DayTranscript{}, err
	}
	return st.GetDayTranscript(conversationID, localDate, limit, offset)
}

// GetRangeTranscript returns chronological messages + aggregated 24h counts
// across a multi-day [startDate, endDate] swath selected on the heatmap.
func (a *App) GetRangeTranscript(conversationID, startDate, endDate string, limit, offset int) (store.DayTranscript, error) {
	st, err := a.activeStore()
	if err != nil {
		return store.DayTranscript{}, err
	}
	return st.GetRangeTranscript(conversationID, startDate, endDate, limit, offset)
}

// GetMessageContext jumps directly to the day containing messageID.
func (a *App) GetMessageContext(messageID int64) (store.DayTranscript, error) {
	st, err := a.activeStore()
	if err != nil {
		return store.DayTranscript{}, err
	}
	return st.GetMessageContext(messageID)
}

// Search executes FTS5 + attachment filename search and returns Hit Map + matched message rows.
func (a *App) Search(req store.SearchRequest) (store.SearchResponse, error) {
	st, err := a.activeStore()
	if err != nil {
		return store.SearchResponse{}, err
	}
	return st.Search(req)
}

// ListMedia returns month-grouped attachment entries, cross-filterable by date range.
func (a *App) ListMedia(req store.MediaRequest) ([]store.MediaItem, error) {
	st, err := a.activeStore()
	if err != nil {
		return nil, err
	}
	return st.ListMedia(req)
}

// ListLinks returns extracted HTTP/HTTPS links, cross-filterable by date range.
func (a *App) ListLinks(req store.MediaRequest) ([]store.LinkItem, error) {
	st, err := a.activeStore()
	if err != nil {
		return nil, err
	}
	return st.ListLinks(req)
}

// GetBlobPreviewDataURL decrypts a safe image attachment in memory and returns a
// base64 data URL strictly over Wails IPC (zero HTTP ports). Non-image MIME types
// are rejected so active content (HTML/SVG/JS) is never rendered inline.
func (a *App) GetBlobPreviewDataURL(sha256Hex, mimeType string) (string, error) {
	st, err := a.activeStore()
	if err != nil {
		return "", err
	}
	cleanMime := strings.ToLower(strings.TrimSpace(mimeType))
	switch cleanMime {
	case "image/jpeg", "image/jpg", "image/png", "image/webp", "image/gif":
	default:
		return "", fmt.Errorf("inline preview not permitted for mime type %q", mimeType)
	}
	raw, err := st.GetBlob(sha256Hex)
	if err != nil {
		return "", err
	}
	if len(raw) > maxInlinePreviewBytes {
		return "", errors.New("attachment exceeds inline preview size limit")
	}
	return "data:" + cleanMime + ";base64," + base64.StdEncoding.EncodeToString(raw), nil
}

// RebuildIndexes reconstructs daily_activity and messages_fts from canonical rows.
func (a *App) RebuildIndexes() error {
	st, err := a.activeStore()
	if err != nil {
		return err
	}
	return st.RebuildIndexes()
}

// --- Data Sources, Signal Sync & Archive Import IPC Methods ---

// DetectLocalSignal reports the OS-specific Signal Desktop path and safeStorage status.
func (a *App) DetectLocalSignal() ingest.SignalStatus {
	st := ingest.DetectLocalSignal("", false)
	if st.DetectedPath != "" {
		a.authorizePath(st.DetectedPath)
	}
	return st
}

// ListSources returns synced machines and imported archives.
func (a *App) ListSources() ([]store.Source, error) {
	st, err := a.activeStore()
	if err != nil {
		return nil, err
	}
	return st.ListSources()
}

// SyncLocalSignal snapshots and merges the local Signal Desktop database idempotently.
func (a *App) SyncLocalSignal(customDir, label string) (ingest.SyncResult, error) {
	st, err := a.activeStore()
	if err != nil {
		return ingest.SyncResult{}, err
	}
	if strings.TrimSpace(customDir) != "" {
		resolved, err := a.checkAuthorizedPath(customDir)
		if err != nil {
			return ingest.SyncResult{}, err
		}
		customDir = resolved
	}
	return ingest.SyncSignalDesktop(st, ingest.SignalSyncOptions{
		SignalDir:  customDir,
		Label:      label,
		SourceType: "signal_desktop",
	}, func(p ingest.SyncProgress) {
		a.emitEvent("cuimhne:sync-progress", p)
	})
}

// ImportArchive imports a Signal Desktop folder, SQLite file, JSON export, or .cuimhne bundle.
func (a *App) ImportArchive(path, label, passphrase string) (ingest.SyncResult, error) {
	st, err := a.activeStore()
	if err != nil {
		return ingest.SyncResult{}, err
	}
	resolved, err := a.checkAuthorizedPath(path)
	if err != nil {
		return ingest.SyncResult{}, err
	}
	return ingest.ImportArchive(st, resolved, label, passphrase, func(p ingest.SyncProgress) {
		a.emitEvent("cuimhne:sync-progress", p)
	})
}

// DeleteSource deletes a synced source, its source-owned messages, recalculates
// derived indexes, and prunes unreferenced encrypted blobs.
func (a *App) DeleteSource(sourceID string) (int, error) {
	st, err := a.activeStore()
	if err != nil {
		return 0, err
	}
	return st.DeleteSource(sourceID)
}

// --- Export IPC Methods ---

// EstimateExport calculates projected message and attachment totals for an export scope.
func (a *App) EstimateExport(req export.Request) (export.Estimate, error) {
	st, err := a.activeStore()
	if err != nil {
		return export.Estimate{}, err
	}
	return export.EstimateExport(st, req)
}

// ExportArchive exports scoped conversations/dates/attachments in the chosen format.
func (a *App) ExportArchive(req export.Request) (export.Result, error) {
	st, err := a.activeStore()
	if err != nil {
		return export.Result{}, err
	}
	resolvedDest, err := a.checkAuthorizedPath(req.DestinationDir)
	if err != nil {
		return export.Result{}, err
	}
	req.DestinationDir = resolvedDest
	return export.Run(st, req)
}

// --- Native OS Picker Dialogs via Wails IPC ---

// PickDirectory opens a native OS folder picker over Wails IPC and authorizes the chosen root.
func (a *App) PickDirectory(title string) (string, error) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return "", errors.New("desktop window context unavailable")
	}
	if title == "" {
		title = "Select Folder"
	}
	chosen, err := wailsruntime.OpenDirectoryDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: title,
	})
	if err == nil && chosen != "" {
		a.authorizePath(chosen)
	}
	return chosen, err
}

// PickArchiveFile opens a native OS file picker and authorizes the chosen path for import.
func (a *App) PickArchiveFile(title string) (string, error) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		return "", errors.New("desktop window context unavailable")
	}
	if title == "" {
		title = "Select Archive File"
	}
	chosen, err := wailsruntime.OpenFileDialog(ctx, wailsruntime.OpenDialogOptions{
		Title: title,
		Filters: []wailsruntime.FileFilter{
			{
				DisplayName: "Signal & Cuimhne Exports (*.jsonl, *.cuimhne, *.sqlite, *.db, *.json, *.md, *.html, *.txt)",
				Pattern:     "*.jsonl;*.cuimhne;*.sqlite;*.db;*.json;*.md;*.html;*.htm;*.txt",
			},
		},
	})
	if err == nil && chosen != "" {
		a.authorizePath(chosen)
	}
	return chosen, err
}
