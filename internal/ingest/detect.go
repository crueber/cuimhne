package ingest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"github.com/tbvdm/sigtop/safestorage"
	"github.com/tbvdm/sigtop/signal"
)

type signalConfigJSON struct {
	Key          string `json:"key"`
	EncryptedKey string `json:"encryptedKey"`
	SafeStorage  string `json:"safeStorageBackend"`
}

// CurrentOSPlatform returns the normalized Cuimhne OS label.
func CurrentOSPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	default:
		return "unknown"
	}
}

// DefaultSignalDir returns the OS-specific Signal Desktop directory path.
func DefaultSignalDir(betaApp bool) string {
	dir, err := signal.DesktopDir(betaApp)
	if err != nil {
		return ""
	}
	return dir
}

// DetectLocalSignal inspects the local Signal Desktop directory and probes
// safeStorage/keychain status without ever returning or logging key bytes.
func DetectLocalSignal(customDir string, betaApp bool) SignalStatus {
	dir := customDir
	if dir == "" {
		dir = DefaultSignalDir(betaApp)
	}
	status := SignalStatus{
		DetectedPath:   dir,
		OSPlatform:     CurrentOSPlatform(),
		KeychainStatus: "unavailable",
	}
	if dir == "" {
		return status
	}

	dbPath := filepath.Join(dir, "sql", "db.sqlite")
	cfgPath := filepath.Join(dir, "config.json")
	if _, err := os.Stat(dbPath); err != nil {
		return status
	}
	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		return status
	}
	status.Found = true

	var cfg signalConfigJSON
	if err := json.Unmarshal(rawCfg, &cfg); err != nil {
		return status
	}
	if cfg.EncryptedKey == "" && cfg.Key != "" {
		status.KeychainStatus = "legacy"
		return status
	}
	if cfg.EncryptedKey != "" {
		appName := signal.AppName
		if betaApp {
			appName = signal.AppNameBeta
		}
		app := safestorage.NewApp(appName, dir)
		if cfg.SafeStorage != "" {
			_ = app.SetBackend(cfg.SafeStorage)
		}
		rawKey, err := app.EncryptionKey()
		if err != nil {
			status.KeychainStatus = "locked"
			return status
		}
		// Immediately zero probed key material in memory.
		if rawKey != nil {
			for i := range rawKey.Key {
				rawKey.Key[i] = 0
			}
		}
		status.KeychainStatus = "unlocked"
	}
	return status
}
