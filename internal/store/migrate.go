package store

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tbvdm/sigtop/sqlcipher"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const maxRetainedBackups = 3

type migrationFile struct {
	version int
	name    string
	sql     string
	sha256  string
}

func loadMigrations() ([]migrationFile, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	var migs []migrationFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		parts := strings.SplitN(entry.Name(), "_", 2)
		ver, err := strconv.Atoi(parts[0])
		if err != nil {
			return nil, fmt.Errorf("invalid migration filename %q: %w", entry.Name(), err)
		}
		raw, err := migrationsFS.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}
		sum := sha256.Sum256(raw)
		migs = append(migs, migrationFile{
			version: ver,
			name:    entry.Name(),
			sql:     string(raw),
			sha256:  hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].version < migs[j].version })
	return migs, nil
}

// applyMigrations checks schema version compatibility, verifies checksums of applied migrations,
// performs a WAL-checkpointed backup with pruning before applying pending migrations, and reports
// whether migrations 0003 or 0004 were newly applied.
func applyMigrations(db *sqlcipher.DB, dbPath string) (appliedV3, appliedV4 bool, err error) {
	if err := db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			name       TEXT NOT NULL,
			applied_at INTEGER NOT NULL,
			sha256     TEXT NOT NULL DEFAULT ''
		);
	`); err != nil {
		return false, false, fmt.Errorf("ensure schema_migrations: %w", err)
	}

	// Ensure sha256 column exists on vaults created prior to migration checksumming.
	if err := ensureMigrationSHA256Column(db); err != nil {
		return false, false, err
	}

	applied := make(map[int]string) // version -> recorded sha256
	maxApplied := 0
	stmt, _, err := db.Prepare("SELECT version, COALESCE(sha256, '') FROM schema_migrations")
	if err != nil {
		return false, false, fmt.Errorf("query applied migrations: %w", err)
	}
	for stmt.Step() {
		v := stmt.ColumnInt(0)
		applied[v] = stmt.ColumnText(1)
		if v > maxApplied {
			maxApplied = v
		}
	}
	if err := stmt.Finalize(); err != nil {
		return false, false, fmt.Errorf("finalize applied migrations: %w", err)
	}

	migs, err := loadMigrations()
	if err != nil {
		return false, false, err
	}
	maxKnown := 0
	knownByVer := make(map[int]migrationFile, len(migs))
	for _, m := range migs {
		knownByVer[m.version] = m
		if m.version > maxKnown {
			maxKnown = m.version
		}
	}

	// Refuse to open a database whose schema is newer than this binary.
	if maxApplied > maxKnown {
		return false, false, fmt.Errorf("%w: db has v%d, binary supports up to v%d", ErrNewerSchema, maxApplied, maxKnown)
	}

	// Verify immutability of already-applied migrations via recorded SHA-256.
	for ver, recorded := range applied {
		known, ok := knownByVer[ver]
		if !ok {
			return false, false, fmt.Errorf("%w: unknown applied migration v%d", ErrNewerSchema, ver)
		}
		if recorded == "" {
			// Backfill checksum once for legacy vaults created before checksum tracking.
			upd, _, err := db.Prepare("UPDATE schema_migrations SET sha256 = ? WHERE version = ?")
			if err != nil {
				return false, false, err
			}
			if err := bindStmt(upd, known.sha256, ver); err != nil {
				return false, false, err
			}
			upd.Step()
			if err := upd.Finalize(); err != nil {
				return false, false, err
			}
		} else if recorded != known.sha256 {
			return false, false, fmt.Errorf("%w: migration %s recorded=%s current=%s", ErrMigrationTampered, known.name, recorded, known.sha256)
		}
	}

	var pending []migrationFile
	for _, m := range migs {
		if _, ok := applied[m.version]; !ok {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return false, false, nil
	}

	// If migrating an already-initialized database, verify integrity, checkpoint WAL,
	// back up cuimhne.db with nanosecond uniqueness, and prune old backups.
	if len(applied) > 0 {
		if err := verifyIntegrity(db); err != nil {
			return false, false, fmt.Errorf("pre-migration integrity check: %w", err)
		}
		_ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
		if _, err := backupFile(dbPath); err != nil {
			return false, false, fmt.Errorf("pre-migration backup: %w", err)
		}
		pruneOldBackups(dbPath, maxRetainedBackups)
	}

	for _, m := range pending {
		if err := db.Exec("BEGIN IMMEDIATE"); err != nil {
			return false, false, fmt.Errorf("begin migration %s: %w", m.name, err)
		}
		if err := db.Exec(m.sql); err != nil {
			_ = db.Exec("ROLLBACK")
			return false, false, fmt.Errorf("execute migration %s: %w", m.name, err)
		}
		ins, _, err := db.Prepare("INSERT INTO schema_migrations(version, name, applied_at, sha256) VALUES (?, ?, ?, ?)")
		if err != nil {
			_ = db.Exec("ROLLBACK")
			return false, false, fmt.Errorf("prepare migration record %s: %w", m.name, err)
		}
		if err := bindStmt(ins, m.version, m.name, time.Now().UTC().UnixMilli(), m.sha256); err != nil {
			_ = db.Exec("ROLLBACK")
			return false, false, fmt.Errorf("bind migration record %s: %w", m.name, err)
		}
		ins.Step()
		if err := ins.Finalize(); err != nil {
			_ = db.Exec("ROLLBACK")
			return false, false, fmt.Errorf("record migration %s: %w", m.name, err)
		}
		if err := db.Exec("COMMIT"); err != nil {
			_ = db.Exec("ROLLBACK")
			return false, false, fmt.Errorf("commit migration %s: %w", m.name, err)
		}
		switch m.version {
		case 3:
			appliedV3 = true
		case 4:
			appliedV4 = true
		}
	}
	return appliedV3, appliedV4, nil
}

func ensureMigrationSHA256Column(db *sqlcipher.DB) error {
	stmt, _, err := db.Prepare("PRAGMA table_info(schema_migrations)")
	if err != nil {
		return err
	}
	hasCol := false
	for stmt.Step() {
		if stmt.ColumnText(1) == "sha256" {
			hasCol = true
		}
	}
	if err := stmt.Finalize(); err != nil {
		return err
	}
	if !hasCol {
		return db.Exec("ALTER TABLE schema_migrations ADD COLUMN sha256 TEXT NOT NULL DEFAULT ''")
	}
	return nil
}

func verifyIntegrity(db *sqlcipher.DB) error {
	stmt, _, err := db.Prepare("PRAGMA quick_check")
	if err != nil {
		return err
	}
	var result string
	if stmt.Step() {
		result = stmt.ColumnText(0)
	}
	if err := stmt.Finalize(); err != nil {
		return err
	}
	if strings.ToLower(strings.TrimSpace(result)) != "ok" {
		return fmt.Errorf("database integrity check failed: %s", result)
	}
	return nil
}

func backupFile(srcPath string) (string, error) {
	info, err := os.Stat(srcPath)
	if err != nil || info.Size() == 0 {
		return "", nil
	}
	dstPath := fmt.Sprintf("%s.bak-%d", srcPath, time.Now().UTC().UnixNano())
	in, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer in.Close()

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dstPath)
		return "", err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dstPath)
		return "", err
	}
	return dstPath, out.Close()
}

func pruneOldBackups(dbPath string, keep int) {
	dir := filepath.Dir(dbPath)
	prefix := filepath.Base(dbPath) + ".bak-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	if len(names) <= keep {
		return
	}
	sort.Strings(names)
	for _, old := range names[:len(names)-keep] {
		_ = os.Remove(filepath.Join(dir, old))
	}
}
