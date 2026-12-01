package ingest

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/crueber/cuimhne/internal/store"
)

var reBareUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const (
	// Explicit caps against local DoS / zip-bomb / OOM from untrusted archives.
	maxZipEntries          = 100_000
	maxZipEntryBytes       = 512 << 20 // 512 MiB per zip entry
	maxZipTotalBytes       = 4 << 30   // 4 GiB total decompressed bytes
	maxZipCompressionRatio = 100       // reject ratio > 100:1 on entries > 1 MiB
	maxZipRatioThreshold   = 1 << 20   // 1 MiB minimum before enforcing ratio cap
	maxVaultMetaBytes      = 64 << 10  // 64 KiB cap for vault.meta.json

	maxTextFileBytes = 64 << 20  // 64 MiB cap for untrusted JSON/HTML/MD/TXT files
	maxBlobBytes     = 256 << 20 // 256 MiB cap for a single media attachment
)

// resolveContainedFile resolves a relative attachment path strictly inside rootDir,
// rejecting non-local paths (../, absolute paths) and symlinks whose target escapes rootDir.
func resolveContainedFile(rootDir, relPath string) (string, error) {
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", errors.New("empty relative path")
	}
	// Normalize both POSIX and Windows separators before checking locality.
	normalized := strings.ReplaceAll(relPath, `\`, "/")
	cleanRel := filepath.Clean(filepath.FromSlash(normalized))
	if !filepath.IsLocal(cleanRel) {
		return "", fmt.Errorf("path escapes export directory: %q", relPath)
	}
	candidate := filepath.Join(rootDir, cleanRel)
	return verifyContainedPath(rootDir, candidate)
}

// verifyContainedPath confirms that candidate resolves (after symlink evaluation)
// to a regular file strictly inside rootDir.
func verifyContainedPath(rootDir, candidate string) (string, error) {
	evalRoot, err := filepath.EvalSymlinks(rootDir)
	if err != nil {
		return "", fmt.Errorf("resolve export root: %w", err)
	}
	evalRoot = filepath.Clean(evalRoot)
	rootPrefix := evalRoot + string(os.PathSeparator)

	evalTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	evalTarget = filepath.Clean(evalTarget)
	if !strings.HasPrefix(evalTarget, rootPrefix) {
		return "", fmt.Errorf("resolved path escapes export directory: %q", candidate)
	}
	info, err := os.Stat(evalTarget)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("refusing non-regular file: %q", candidate)
	}
	return evalTarget, nil
}

// readFileBounded reads a file up to maxBytes, failing closed if the file exceeds the cap.
func readFileBounded(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if info, err := f.Stat(); err == nil && info.Size() > maxBytes {
		return nil, fmt.Errorf("file %q exceeds maximum allowed size (%d bytes)", filepath.Base(path), maxBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %q exceeds maximum allowed size (%d bytes)", filepath.Base(path), maxBytes)
	}
	return data, nil
}

// canonicalConvKey derives a deterministic cross-format conversation key so messages
// imported from live Signal Desktop, native JSONL, HTML, Markdown, TXT, Cuimhne JSON,
// and plaintext SQLite compute the same dedup_hash.
func canonicalConvKey(signalUUID, phoneE164, title string) string {
	u := strings.TrimSpace(signalUUID)
	if u != "" {
		low := strings.ToLower(u)
		if strings.HasPrefix(low, "aci:") || strings.HasPrefix(low, "pni:") || strings.HasPrefix(low, "group:") || strings.HasPrefix(low, "phone:") || strings.HasPrefix(low, "conv:") {
			return low
		}
		bare := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(low, "("), ")"))
		if reBareUUID.MatchString(bare) {
			return "aci:" + bare
		}
	}
	p := strings.TrimSpace(phoneE164)
	if p != "" {
		return "phone:" + p
	}
	t := strings.ToLower(strings.TrimSpace(title))
	if t != "" {
		return "conv:" + t
	}
	return "conv:unknown"
}

// resolveGroupSender resolves an incoming group-message sender by name, reconciling
// against an existing unique 1:1 contact in the store (preserving its aci:/phone: key)
// so group messages deduplicate consistently across live DB, JSONL, JSON, HTML, MD, and TXT.
func resolveGroupSender(dst *store.Store, cache map[string]store.Contact, senderName string) (store.Contact, error) {
	name := strings.TrimSpace(senderName)
	low := strings.ToLower(name)
	if c, ok := cache[low]; ok {
		return c, nil
	}
	c, err := dst.UpsertContact(store.Contact{
		SignalUUID:  canonicalConvKey("", "", name),
		ProfileName: name,
		IsGroup:     false,
	})
	if err != nil {
		return store.Contact{}, err
	}
	cache[low] = c
	return c, nil
}
