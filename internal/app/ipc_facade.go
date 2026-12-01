package app

import (
	"github.com/crueber/cuimhne/internal/export"
	"github.com/crueber/cuimhne/internal/ingest"
	"github.com/crueber/cuimhne/internal/store"
	"github.com/crueber/cuimhne/internal/updater"
)

// IPCFacade is the strictly allowlisted Wails IPC surface bound to the WebView.
// Lifecycle hooks (Startup/Shutdown) and internal path-confinement controls
// (setEnforcePickerPaths/authorizePath) are deliberately excluded so the WebView
// cannot weaken or bypass confinement.
type IPCFacade struct {
	app *App
}

// NewIPCFacade returns a Wails-bindable IPC facade wrapping a.
func NewIPCFacade(a *App) *IPCFacade {
	return &IPCFacade{app: a}
}

func (f *IPCFacade) GetVaultStatus() VaultStatus { return f.app.GetVaultStatus() }
func (f *IPCFacade) ListVaults() ([]store.VaultSummary, error) {
	return f.app.ListVaults()
}
func (f *IPCFacade) CreateVault(name, vaultDir, passphrase string) (VaultStatus, error) {
	return f.app.CreateVault(name, vaultDir, passphrase)
}
func (f *IPCFacade) UnlockVault(vaultDir, passphrase string) (VaultStatus, error) {
	return f.app.UnlockVault(vaultDir, passphrase)
}
func (f *IPCFacade) LockVault() error                  { return f.app.LockVault() }
func (f *IPCFacade) DeleteVault(vaultDir string) error { return f.app.DeleteVault(vaultDir) }
func (f *IPCFacade) ListConversations(filter string) ([]store.ConversationSummary, error) {
	return f.app.ListConversations(filter)
}
func (f *IPCFacade) GetYears(conversationID string) ([]int, error) {
	return f.app.GetYears(conversationID)
}
func (f *IPCFacade) GetHeatmap(conversationID string, year int) (store.HeatmapData, error) {
	return f.app.GetHeatmap(conversationID, year)
}
func (f *IPCFacade) GetLatestActiveDate(conversationID string) (string, error) {
	return f.app.GetLatestActiveDate(conversationID)
}
func (f *IPCFacade) GetDayTranscript(conversationID, localDate string, limit, offset int) (store.DayTranscript, error) {
	return f.app.GetDayTranscript(conversationID, localDate, limit, offset)
}
func (f *IPCFacade) GetRangeTranscript(conversationID, startDate, endDate string, limit, offset int) (store.DayTranscript, error) {
	return f.app.GetRangeTranscript(conversationID, startDate, endDate, limit, offset)
}
func (f *IPCFacade) GetMessageContext(messageID int64) (store.DayTranscript, error) {
	return f.app.GetMessageContext(messageID)
}
func (f *IPCFacade) Search(req store.SearchRequest) (store.SearchResponse, error) {
	return f.app.Search(req)
}
func (f *IPCFacade) ListMedia(req store.MediaRequest) ([]store.MediaItem, error) {
	return f.app.ListMedia(req)
}
func (f *IPCFacade) ListLinks(req store.MediaRequest) ([]store.LinkItem, error) {
	return f.app.ListLinks(req)
}
func (f *IPCFacade) GetBlobPreviewDataURL(sha256Hex, mimeType string) (string, error) {
	return f.app.GetBlobPreviewDataURL(sha256Hex, mimeType)
}
func (f *IPCFacade) RebuildIndexes() error { return f.app.RebuildIndexes() }
func (f *IPCFacade) DetectLocalSignal() ingest.SignalStatus {
	return f.app.DetectLocalSignal()
}
func (f *IPCFacade) ListSources() ([]store.Source, error) { return f.app.ListSources() }
func (f *IPCFacade) SyncLocalSignal(customDir, label string) (ingest.SyncResult, error) {
	return f.app.SyncLocalSignal(customDir, label)
}
func (f *IPCFacade) ImportArchive(path, label, passphrase string) (ingest.SyncResult, error) {
	return f.app.ImportArchive(path, label, passphrase)
}
func (f *IPCFacade) DeleteSource(sourceID string) (int, error) { return f.app.DeleteSource(sourceID) }
func (f *IPCFacade) EstimateExport(req export.Request) (export.Estimate, error) {
	return f.app.EstimateExport(req)
}
func (f *IPCFacade) ExportArchive(req export.Request) (export.Result, error) {
	return f.app.ExportArchive(req)
}
func (f *IPCFacade) PickDirectory(title string) (string, error) {
	return f.app.PickDirectory(title)
}
func (f *IPCFacade) PickArchiveFile(title string) (string, error) {
	return f.app.PickArchiveFile(title)
}
func (f *IPCFacade) GetUpdateSettings() UpdateSettings {
	return f.app.GetUpdateSettings()
}
func (f *IPCFacade) SetAutoUpdateEnabled(enabled bool) (UpdateSettings, error) {
	return f.app.SetAutoUpdateEnabled(enabled)
}
func (f *IPCFacade) CheckForUpdates(force bool) (updater.CheckResult, error) {
	return f.app.CheckForUpdates(force)
}
func (f *IPCFacade) InstallUpdate() error {
	return f.app.InstallUpdate()
}
