package ingest

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// PrepareReadOnlySnapshot copies Signal Desktop's config.json and sql/db.sqlite
// (including -wal and -shm when present) into an isolated 0700 temporary directory
// so Cuimhne never locks, writes to, or modifies Signal Desktop's live files.
func PrepareReadOnlySnapshot(signalDir string) (snapshotDir string, cleanup func(), err error) {
	tmpDir, err := os.MkdirTemp("", "cuimhne-signal-snap-*")
	if err != nil {
		return "", nil, fmt.Errorf("create snapshot temp dir: %w", err)
	}
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", nil, fmt.Errorf("chmod snapshot dir: %w", err)
	}
	cleanup = func() {
		_ = os.RemoveAll(tmpDir)
	}

	sqlDir := filepath.Join(tmpDir, "sql")
	if err := os.MkdirAll(sqlDir, 0o700); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("create snapshot sql dir: %w", err)
	}

	// Copy config.json if present.
	cfgSrc := filepath.Join(signalDir, "config.json")
	if _, err := os.Stat(cfgSrc); err == nil {
		if err := copyFileReadOnly(cfgSrc, filepath.Join(tmpDir, "config.json")); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("snapshot config.json: %w", err)
		}
	}

	// Copy sql/db.sqlite plus WAL/SHM siblings if present.
	dbSrc := filepath.Join(signalDir, "sql", "db.sqlite")
	if err := copyFileReadOnly(dbSrc, filepath.Join(sqlDir, "db.sqlite")); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("snapshot sql/db.sqlite: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sibSrc := dbSrc + suffix
		if _, err := os.Stat(sibSrc); err == nil {
			if err := copyFileReadOnly(sibSrc, filepath.Join(sqlDir, "db.sqlite"+suffix)); err != nil {
				cleanup()
				return "", nil, fmt.Errorf("snapshot sql/db.sqlite%s: %w", suffix, err)
			}
		}
	}

	// Link (or copy fallback) attachments.noindex read-only so sigtop can resolve attachment paths.
	attSrc := filepath.Join(signalDir, "attachments.noindex")
	if info, err := os.Stat(attSrc); err == nil && info.IsDir() {
		attDst := filepath.Join(tmpDir, "attachments.noindex")
		if err := os.Symlink(attSrc, attDst); err != nil {
			// Windows without symlink privilege fallback: copy directory read-only.
			if copyErr := copyDirReadOnly(attSrc, attDst); copyErr != nil {
				cleanup()
				return "", nil, fmt.Errorf("snapshot attachments.noindex: %w", copyErr)
			}
		}
	}

	return tmpDir, cleanup, nil
}

func copyFileReadOnly(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyDirReadOnly(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if err := copyFileReadOnly(path, target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
}
