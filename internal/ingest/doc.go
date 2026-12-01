// Package ingest extracts and normalizes conversations, messages, and
// attachments from local Signal Desktop installations (incorporating sigtop
// extraction and cross-platform safeStorage unwrapping logic) as well as
// exported folders, SQLite dumps, and encrypted .cuimhne archive bundles.
package ingest

// SignalStatus describes the detected local Signal Desktop installation.
type SignalStatus struct {
	DetectedPath   string `json:"detectedPath"`
	Found          bool   `json:"found"`
	KeychainStatus string `json:"keychainStatus"` // "unlocked" | "locked" | "unavailable" | "legacy"
	OSPlatform     string `json:"osPlatform"`     // "windows" | "macos" | "linux" | "unknown"
}

// SyncProgress reports incremental progress during sync or archive import.
type SyncProgress struct {
	Stage            string `json:"stage"`
	Conversations    int    `json:"conversations"`
	MessagesScanned  int    `json:"messagesScanned"`
	MessagesImported int    `json:"messagesImported"`
	BlobsImported    int    `json:"blobsImported"`
	Percent          int    `json:"percent"`
}

// SyncResult summarizes a completed sync or archive import.
type SyncResult struct {
	SourceID         string   `json:"sourceId"`
	Label            string   `json:"label"`
	MessagesScanned  int      `json:"messagesScanned"`
	MessagesInserted int      `json:"messagesInserted"`
	MessagesSkipped  int      `json:"messagesSkipped"`
	LinesSkipped     int      `json:"linesSkipped"`
	FilesFailed      int      `json:"filesFailed"`
	Warnings         []string `json:"warnings,omitempty"`
	BlobsStored      int      `json:"blobsStored"`
}
