package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/crueber/cuimhne/internal/updater"
)

// UpdateSettings exposes the user's auto-update preference and version metadata over Wails IPC.
type UpdateSettings struct {
	AutoUpdateEnabled bool   `json:"autoUpdateEnabled"`
	CurrentVersion    string `json:"currentVersion"`
	LastUpdateCheckAt int64  `json:"lastUpdateCheckAt"`
}

func (a *App) updaterClient() *updater.Client {
	a.mu.RLock()
	uc := a.updater
	ver := a.appVersion
	a.mu.RUnlock()
	if uc != nil {
		return uc
	}
	return updater.NewClient(ver)
}

func (a *App) startUpdateLoop(ctx context.Context) {
	if exe, err := os.Executable(); err == nil {
		updater.CleanupStaleBackups(exe)
	}
	loopCtx, cancel := context.WithCancel(ctx)
	a.mu.Lock()
	if a.updateCancel != nil {
		a.updateCancel()
	}
	a.updateCancel = cancel
	a.mu.Unlock()

	go func() {
		// Brief startup settle delay so UI bootstrap finishes first.
		select {
		case <-loopCtx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		if res, err := a.checkForUpdatesWithContext(loopCtx, false); err == nil && res.UpdateAvailable {
			a.emitEvent("cuimhne:update-available", res)
		}

		ticker := time.NewTicker(1 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				if res, err := a.checkForUpdatesWithContext(loopCtx, false); err == nil && res.UpdateAvailable {
					a.emitEvent("cuimhne:update-available", res)
				}
			}
		}
	}()
}

// GetUpdateSettings returns the current auto-update opt-in/opt-out setting and version.
func (a *App) GetUpdateSettings() UpdateSettings {
	a.mu.RLock()
	root := a.dataRoot
	ver := a.appVersion
	a.mu.RUnlock()
	s := updater.LoadSettings(root)
	return UpdateSettings{
		AutoUpdateEnabled: s.AutoUpdateEnabled,
		CurrentVersion:    ver,
		LastUpdateCheckAt: s.LastUpdateCheckAt,
	}
}

// SetAutoUpdateEnabled persists the user's automatic update check preference.
func (a *App) SetAutoUpdateEnabled(enabled bool) (UpdateSettings, error) {
	a.mu.RLock()
	root := a.dataRoot
	ver := a.appVersion
	a.mu.RUnlock()

	s := updater.LoadSettings(root)
	s.AutoUpdateEnabled = enabled
	if err := updater.SaveSettings(root, s); err != nil {
		return UpdateSettings{}, err
	}
	return UpdateSettings{
		AutoUpdateEnabled: s.AutoUpdateEnabled,
		CurrentVersion:    ver,
		LastUpdateCheckAt: s.LastUpdateCheckAt,
	}, nil
}

// CheckForUpdates checks GitHub Releases for a newer Cuimhne release.
// When force is false, respects both the user's opt-out setting and the 24-hour check interval.
func (a *App) CheckForUpdates(force bool) (updater.CheckResult, error) {
	a.mu.RLock()
	ctx := a.ctx
	a.mu.RUnlock()
	if ctx == nil {
		ctx = context.Background()
	}
	return a.checkForUpdatesWithContext(ctx, force)
}

func (a *App) checkForUpdatesWithContext(ctx context.Context, force bool) (updater.CheckResult, error) {
	a.mu.RLock()
	root := a.dataRoot
	ver := a.appVersion
	cached := a.lastUpdateResult
	a.mu.RUnlock()

	uc := a.updaterClient()
	s := updater.LoadSettings(root)
	if !force {
		if !s.AutoUpdateEnabled {
			return updater.CheckResult{
				CurrentVersion: ver,
				SkippedReason:  "disabled",
			}, nil
		}
		if !uc.ShouldAutoCheck(s) {
			if cached != nil {
				return *cached, nil
			}
			return updater.CheckResult{
				CurrentVersion: ver,
				CheckedAt:      s.LastUpdateCheckAt,
				SkippedReason:  "recent",
			}, nil
		}
	}

	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := uc.Check(reqCtx)
	if err != nil {
		return res, err
	}
	s.LastUpdateCheckAt = res.CheckedAt
	_ = updater.SaveSettings(root, s)

	resCopy := res
	a.mu.Lock()
	a.lastUpdateResult = &resCopy
	a.mu.Unlock()
	return res, nil
}

// InstallUpdate downloads the latest GitHub release archive, verifies its SHA-256
// against SHA256SUMS.txt, atomically replaces the installed binary/bundle, locks
// the vault, relaunches the updated app, and quits the current instance.
func (a *App) InstallUpdate() error {
	a.mu.RLock()
	ctx := a.ctx
	cached := a.lastUpdateResult
	a.mu.RUnlock()
	if ctx == nil {
		ctx = context.Background()
	}

	var res updater.CheckResult
	if cached != nil && cached.UpdateAvailable {
		res = *cached
	} else {
		var err error
		res, err = a.checkForUpdatesWithContext(ctx, true)
		if err != nil {
			return err
		}
	}
	if !res.UpdateAvailable {
		return errors.New("application is already up to date")
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate current executable: %w", err)
	}
	stageDir, err := os.MkdirTemp("", "cuimhne-update-*")
	if err != nil {
		return fmt.Errorf("create update temp dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	dlCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	archivePath, err := a.updaterClient().DownloadAndVerify(dlCtx, res, stageDir)
	if err != nil {
		return err
	}

	relaunchPath, err := updater.ApplyArchive(archivePath, exePath, runtime.GOOS)
	if err != nil {
		return err
	}

	_ = a.LockVault()
	if err := updater.Relaunch(relaunchPath); err != nil {
		return fmt.Errorf("updated successfully, please restart Cuimhne manually: %w", err)
	}
	a.mu.RLock()
	wailsCtx := a.ctx
	a.mu.RUnlock()
	if wailsCtx != nil {
		wailsruntime.Quit(wailsCtx)
	}
	return nil
}
