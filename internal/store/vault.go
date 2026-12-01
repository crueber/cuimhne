package store

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/tbvdm/sigtop/sqlcipher"
	"github.com/zalando/go-keyring"
)

const MinPassphraseLength = 8

var ErrWeakPassphrase = errors.New("passphrase must be at least 8 non-whitespace characters")

func validateNewPassphrase(passphrase string) error {
	if passphrase == "" {
		return nil // empty passphrase selects OS keyring mode
	}
	trimmed := strings.TrimSpace(passphrase)
	if trimmed == "" || utf8.RuneCountInString(trimmed) < MinPassphraseLength {
		return ErrWeakPassphrase
	}
	return nil
}

// Store manages one unlocked Cuimhne encrypted archive (cuimhne.db + encrypted blobs).
type Store struct {
	mu          sync.Mutex
	dir         string
	meta        VaultMeta
	keyring     Keyring
	masterKey   []byte
	dbKey       []byte
	blobKey     []byte
	blobPathKey []byte
	db          *sqlcipher.DB
	closed      bool
}

// CreateVault initializes a new encrypted Cuimhne archive at vaultDir.
// If passphrase is non-empty, key_mode is "passphrase" (Argon2id); otherwise
// key_mode is "keyring" and the KEK is stored in the provided OS Keyring.
func CreateVault(vaultDir, name, passphrase string, kr Keyring) (*Store, error) {
	if strings.TrimSpace(vaultDir) == "" {
		return nil, errors.New("vault directory is required")
	}
	if err := validateNewPassphrase(passphrase); err != nil {
		return nil, err
	}
	if kr == nil {
		kr = OSKeyring{}
	}
	if _, err := os.Stat(filepath.Join(vaultDir, VaultMetaFilename)); err == nil {
		return nil, fmt.Errorf("vault already exists at %s", vaultDir)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat vault metadata: %w", err)
	}
	finalDBPath := filepath.Join(vaultDir, VaultDBFilename)
	if _, err := os.Stat(finalDBPath); err == nil {
		return nil, fmt.Errorf("database file already exists at %s (refusing to overwrite existing database)", finalDBPath)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("stat vault database: %w", err)
	}
	if err := os.MkdirAll(vaultDir, 0o700); err != nil {
		return nil, fmt.Errorf("create vault dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(vaultDir, "blobs"), 0o700); err != nil {
		return nil, fmt.Errorf("create blobs dir: %w", err)
	}

	vaultID := NewULID()
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(vaultDir)
	}

	masterKey, err := randomBytes(KeySizeBytes)
	if err != nil {
		return nil, err
	}

	meta, kek, keyringSecret, err := buildVaultMeta(vaultID, name, passphrase, masterKey)
	if err != nil {
		zeroBytes(masterKey)
		return nil, err
	}
	zeroBytes(kek)

	// Initialize and migrate under a unique temp DB filename so CreateVault can never
	// touch or delete a pre-existing cuimhne.db on any failure path.
	tempDBName := VaultDBFilename + ".tmp-" + vaultID
	tempDBPath := filepath.Join(vaultDir, tempDBName)
	cleanupTempDB := func() {
		_ = os.Remove(tempDBPath)
		_ = os.Remove(tempDBPath + "-wal")
		_ = os.Remove(tempDBPath + "-shm")
	}

	tmpStore, err := openDBFileWithMasterKey(vaultDir, tempDBName, *meta, masterKey, kr, true)
	if err != nil {
		zeroBytes(masterKey)
		cleanupTempDB()
		return nil, err
	}
	// Checkpoint and close the temporary DB cleanly before renaming into place.
	_ = tmpStore.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	closeErr := tmpStore.db.Close()
	zeroBytes(tmpStore.dbKey)
	zeroBytes(tmpStore.blobKey)
	zeroBytes(tmpStore.blobPathKey)
	_ = os.Remove(tempDBPath + "-wal")
	_ = os.Remove(tempDBPath + "-shm")
	if closeErr != nil {
		zeroBytes(masterKey)
		cleanupTempDB()
		return nil, fmt.Errorf("finalize new vault db: %w", closeErr)
	}

	if meta.KeyMode == KeyModeKeyring {
		if err := kr.Set(keyringService, vaultID, keyringSecret); err != nil {
			zeroBytes(masterKey)
			cleanupTempDB()
			return nil, fmt.Errorf("store kek in OS keyring: %w", err)
		}
	}

	if err := writeVaultMetaAtomic(vaultDir, meta); err != nil {
		zeroBytes(masterKey)
		if meta.KeyMode == KeyModeKeyring {
			_ = kr.Delete(keyringService, vaultID)
		}
		cleanupTempDB()
		return nil, err
	}

	if _, err := os.Stat(finalDBPath); err == nil {
		zeroBytes(masterKey)
		_ = os.Remove(filepath.Join(vaultDir, VaultMetaFilename))
		if meta.KeyMode == KeyModeKeyring {
			_ = kr.Delete(keyringService, vaultID)
		}
		cleanupTempDB()
		return nil, fmt.Errorf("database file appeared at %s during vault creation", finalDBPath)
	}
	if err := os.Rename(tempDBPath, finalDBPath); err != nil {
		zeroBytes(masterKey)
		_ = os.Remove(filepath.Join(vaultDir, VaultMetaFilename))
		if meta.KeyMode == KeyModeKeyring {
			_ = kr.Delete(keyringService, vaultID)
		}
		cleanupTempDB()
		return nil, fmt.Errorf("install vault database: %w", err)
	}

	st, err := openWithMasterKey(vaultDir, *meta, masterKey, kr, false)
	if err != nil {
		zeroBytes(masterKey)
		return nil, err
	}
	return st, nil
}

// VerifyVaultPassphrase validates vault.meta.json and checks that passphrase (or keyring)
// can unwrap the Master Key, without opening cuimhne.db. Useful to fail fast before
// expanding an untrusted .cuimhne archive.
func VerifyVaultPassphrase(vaultDir, passphrase string, kr Keyring) error {
	if kr == nil {
		kr = OSKeyring{}
	}
	meta, err := ReadVaultMeta(vaultDir)
	if err != nil {
		return err
	}
	kek, err := resolveKEK(meta, passphrase, kr)
	if err != nil {
		return err
	}
	defer zeroBytes(kek)

	wrapped, err := decodeB64(meta.WrappedMasterKeyB64)
	if err != nil {
		return fmt.Errorf("%w: invalid wrapped key encoding", ErrInvalidVaultMeta)
	}
	nonce, err := decodeB64(meta.WrapNonceB64)
	if err != nil {
		return fmt.Errorf("%w: invalid wrap nonce encoding", ErrInvalidVaultMeta)
	}
	mk, err := unwrapMasterKeyForMeta(kek, wrapped, nonce, meta)
	if err != nil {
		return err
	}
	zeroBytes(mk)
	return nil
}

// OpenVault unlocks an existing encrypted Cuimhne archive at vaultDir.
// Wrong passphrases fail AEAD authentication immediately before SQLite is opened.
func OpenVault(vaultDir, passphrase string, kr Keyring) (*Store, error) {
	if kr == nil {
		kr = OSKeyring{}
	}
	meta, err := ReadVaultMeta(vaultDir)
	if err != nil {
		return nil, err
	}

	kek, err := resolveKEK(meta, passphrase, kr)
	if err != nil {
		return nil, err
	}
	defer zeroBytes(kek)

	wrapped, err := decodeB64(meta.WrappedMasterKeyB64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid wrapped key encoding", ErrInvalidVaultMeta)
	}
	nonce, err := decodeB64(meta.WrapNonceB64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid wrap nonce encoding", ErrInvalidVaultMeta)
	}

	masterKey, err := unwrapMasterKeyForMeta(kek, wrapped, nonce, meta)
	if err != nil {
		return nil, err
	}

	// Existing vaults must already have cuimhne.db on disk; never silently recreate an empty DB.
	st, err := openWithMasterKey(vaultDir, *meta, masterKey, kr, false)
	if err != nil {
		zeroBytes(masterKey)
		return nil, err
	}
	return st, nil
}

func buildVaultMeta(vaultID, name, passphrase string, masterKey []byte) (*VaultMeta, []byte, string, error) {
	var (
		kek           []byte
		keyMode       string
		kdf           *KDFParams
		keyringSecret string
		err           error
	)

	if passphrase != "" {
		keyMode = KeyModePassphrase
		salt, err := randomBytes(SaltSizeBytes)
		if err != nil {
			return nil, nil, "", err
		}
		kek = deriveArgon2idKEK(passphrase, salt, Argon2Time, Argon2MemoryKiB, Argon2Threads)
		kdf = &KDFParams{
			Algorithm: "argon2id",
			SaltB64:   encodeB64(salt),
			Time:      Argon2Time,
			MemoryKiB: Argon2MemoryKiB,
			Threads:   Argon2Threads,
		}
	} else {
		keyMode = KeyModeKeyring
		kek, err = randomBytes(KeySizeBytes)
		if err != nil {
			return nil, nil, "", err
		}
		keyringSecret = encodeB64(kek)
	}

	aad := canonicalWrapAAD(vaultID, keyMode, kdf)
	wrapped, nonce, err := wrapMasterKey(kek, masterKey, aad)
	if err != nil {
		zeroBytes(kek)
		return nil, nil, "", err
	}

	meta := &VaultMeta{
		Version:             VaultMetaVersion,
		VaultID:             vaultID,
		Name:                name,
		KeyMode:             keyMode,
		KDF:                 kdf,
		WrappedMasterKeyB64: encodeB64(wrapped),
		WrapNonceB64:        encodeB64(nonce),
	}
	return meta, kek, keyringSecret, nil
}

func resolveKEK(meta *VaultMeta, passphrase string, kr Keyring) ([]byte, error) {
	switch meta.KeyMode {
	case KeyModePassphrase:
		if passphrase == "" {
			return nil, ErrInvalidPassphrase
		}
		salt, err := decodeB64(meta.KDF.SaltB64)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid salt encoding", ErrInvalidVaultMeta)
		}
		return deriveArgon2idKEK(passphrase, salt, meta.KDF.Time, meta.KDF.MemoryKiB, meta.KDF.Threads), nil
	case KeyModeKeyring:
		secret, err := kr.Get(keyringService, meta.VaultID)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrKeyringUnavailable, err)
		}
		kek, err := decodeB64(secret)
		if err != nil || len(kek) != KeySizeBytes {
			return nil, fmt.Errorf("%w: corrupted keyring secret", ErrKeyringUnavailable)
		}
		return kek, nil
	default:
		return nil, fmt.Errorf("%w: unsupported key_mode %q", ErrInvalidVaultMeta, meta.KeyMode)
	}
}

func openWithMasterKey(vaultDir string, meta VaultMeta, masterKey []byte, kr Keyring, createDB bool) (*Store, error) {
	return openDBFileWithMasterKey(vaultDir, VaultDBFilename, meta, masterKey, kr, createDB)
}

func openDBFileWithMasterKey(vaultDir, dbFilename string, meta VaultMeta, masterKey []byte, kr Keyring, createDB bool) (*Store, error) {
	dbKey, err := deriveSubkey(masterKey, hkdfInfoSQLCipher)
	if err != nil {
		return nil, err
	}
	blobKey, err := deriveSubkey(masterKey, hkdfInfoBlobs)
	if err != nil {
		zeroBytes(dbKey)
		return nil, err
	}
	blobPathKey, err := deriveSubkey(masterKey, hkdfInfoBlobPath)
	if err != nil {
		zeroBytes(dbKey)
		zeroBytes(blobKey)
		return nil, err
	}

	cleanupKeys := func() {
		zeroBytes(dbKey)
		zeroBytes(blobKey)
		zeroBytes(blobPathKey)
	}

	dbPath := filepath.Join(vaultDir, dbFilename)
	flags := sqlcipher.OpenReadWrite | sqlcipher.OpenFullMutex
	if createDB {
		flags |= sqlcipher.OpenCreate
	} else {
		info, statErr := os.Stat(dbPath)
		if statErr != nil || info.IsDir() || info.Size() == 0 {
			cleanupKeys()
			return nil, fmt.Errorf("%w: %s", ErrMissingDatabase, dbPath)
		}
	}

	db, err := sqlcipher.OpenFlags(dbPath, flags)
	if err != nil {
		cleanupKeys()
		return nil, fmt.Errorf("open sqlcipher db: %w", err)
	}

	// Pass raw 256-bit hex key directly, bypassing SQLCipher's slower PBKDF2.
	keyHex := hex.EncodeToString(dbKey)
	if err := db.Exec(`PRAGMA key = "x'` + keyHex + `'"`); err != nil {
		_ = db.Close()
		cleanupKeys()
		return nil, fmt.Errorf("set sqlcipher key: %w", err)
	}
	if err := db.Exec("PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL; PRAGMA secure_delete = ON; PRAGMA busy_timeout = 5000;"); err != nil {
		_ = db.Close()
		cleanupKeys()
		return nil, fmt.Errorf("configure sqlcipher db: %w", err)
	}
	if err := db.Exec("SELECT count(*) FROM sqlite_master"); err != nil {
		_ = db.Close()
		cleanupKeys()
		return nil, fmt.Errorf("verify sqlcipher db: %w", err)
	}
	migratedTo3, migratedTo4, err := applyMigrations(db, dbPath)
	if err != nil {
		_ = db.Close()
		cleanupKeys()
		return nil, err
	}

	st := &Store{
		dir:         vaultDir,
		meta:        meta,
		keyring:     kr,
		masterKey:   masterKey,
		dbKey:       dbKey,
		blobKey:     blobKey,
		blobPathKey: blobPathKey,
		db:          db,
	}
	if migratedTo4 && !createDB {
		if err := st.reconcileLegacyDedupAndSourcesLocked(); err != nil {
			_ = st.Close()
			return nil, fmt.Errorf("reconcile legacy dedup hashes and sources: %w", err)
		}
	} else if migratedTo3 && !createDB {
		if err := st.backfillMessageLinksLocked(); err != nil {
			_ = st.Close()
			return nil, fmt.Errorf("backfill message links: %w", err)
		}
	}
	return st, nil
}

// ChangePassphrase re-wraps ONLY the 32-byte Master Key under a new passphrase
// (or switches to OS keyring mode when newPassphrase is empty).
func (s *Store) ChangePassphrase(newPassphrase string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("store is closed")
	}
	if err := validateNewPassphrase(newPassphrase); err != nil {
		return err
	}

	prevMode := s.meta.KeyMode
	var prevKeyringSecret string
	if prevMode == KeyModeKeyring {
		prevKeyringSecret, _ = s.keyring.Get(keyringService, s.meta.VaultID)
	}

	newMeta, kek, newKeyringSecret, err := buildVaultMeta(s.meta.VaultID, s.meta.Name, newPassphrase, s.masterKey)
	if err != nil {
		return err
	}
	zeroBytes(kek)
	newMeta.MessageCountHint = s.meta.MessageCountHint

	// Write vault.meta.json BEFORE mutating the keyring, or roll back keyring on meta failure,
	// so a failed write can never brick the vault.
	if newMeta.KeyMode == KeyModeKeyring {
		if err := s.keyring.Set(keyringService, s.meta.VaultID, newKeyringSecret); err != nil {
			return fmt.Errorf("store kek in OS keyring: %w", err)
		}
	}
	if err := writeVaultMetaAtomic(s.dir, newMeta); err != nil {
		if newMeta.KeyMode == KeyModeKeyring {
			if prevMode == KeyModeKeyring && prevKeyringSecret != "" {
				_ = s.keyring.Set(keyringService, s.meta.VaultID, prevKeyringSecret)
			} else {
				_ = s.keyring.Delete(keyringService, s.meta.VaultID)
			}
		}
		return err
	}
	if prevMode == KeyModeKeyring && newMeta.KeyMode == KeyModePassphrase {
		_ = s.keyring.Delete(keyringService, s.meta.VaultID)
	}
	s.meta = *newMeta
	return nil
}

// Close closes the SQLCipher handle and zeroes masterKey, dbKey, blobKey, and blobPathKey in memory.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var err error
	if s.db != nil {
		err = s.db.Close()
		s.db = nil
	}
	zeroBytes(s.masterKey)
	zeroBytes(s.dbKey)
	zeroBytes(s.blobKey)
	zeroBytes(s.blobPathKey)
	return err
}

// Dir returns the vault directory path.
func (s *Store) Dir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dir
}

// Meta returns a deep copy of the non-secret vault metadata.
func (s *Store) Meta() VaultMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.meta
	if s.meta.KDF != nil {
		k := *s.meta.KDF
		cp.KDF = &k
	}
	return cp
}

// ListVaults discovers Cuimhne vaults under dataRoot (either directly in dataRoot or immediate subdirectories).
func ListVaults(dataRoot string) ([]VaultSummary, error) {
	if _, err := os.Stat(dataRoot); errors.Is(err, os.ErrNotExist) {
		return []VaultSummary{}, nil
	}
	var out []VaultSummary
	seen := make(map[string]bool)

	addIfVault := func(dir string) {
		abs, err := filepath.Abs(dir)
		if err != nil || seen[abs] {
			return
		}
		meta, err := ReadVaultMeta(abs)
		if err != nil {
			return
		}
		seen[abs] = true
		name := meta.Name
		if name == "" {
			name = filepath.Base(abs)
		}
		out = append(out, VaultSummary{
			VaultID:          meta.VaultID,
			Name:             name,
			Dir:              abs,
			KeyMode:          meta.KeyMode,
			MessageCountHint: meta.MessageCountHint,
		})
	}

	addIfVault(dataRoot)
	entries, err := os.ReadDir(dataRoot)
	if err != nil {
		return nil, fmt.Errorf("read data root: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() && !strings.Contains(entry.Name(), ".deleting-") {
			addIfVault(filepath.Join(dataRoot, entry.Name()))
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

const vaultHeaderWipeBytes = 4096

// zeroFileRange overwrites up to maxBytes (or the entire file when maxBytes <= 0)
// of a regular non-symlink file with zeroes and syncs it to disk. Read-only files
// (e.g. 0444) are made owner-writable first so they are never silently skipped.
// It returns wrote=true once at least one byte has been overwritten on disk.
func zeroFileRange(path string, maxBytes int64) (wrote bool, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return false, nil
	}
	if info.Mode().Perm()&0o200 == 0 {
		if err := os.Chmod(path, info.Mode().Perm()|0o600); err != nil {
			return false, fmt.Errorf("make %s writable: %w", filepath.Base(path), err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false, fmt.Errorf("open %s for wipe: %w", filepath.Base(path), err)
	}
	toWrite := info.Size()
	if maxBytes > 0 && maxBytes < toWrite {
		toWrite = maxBytes
	}
	buf := make([]byte, vaultHeaderWipeBytes)
	rem := toWrite
	for rem > 0 {
		n := int64(len(buf))
		if rem < n {
			n = rem
		}
		written, wErr := f.Write(buf[:n])
		if written > 0 {
			wrote = true
		}
		if wErr != nil {
			_ = f.Close()
			return wrote, fmt.Errorf("zero-fill %s: %w", filepath.Base(path), wErr)
		}
		rem -= int64(written)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return wrote, fmt.Errorf("sync wiped %s: %w", filepath.Base(path), err)
	}
	return wrote, f.Close()
}

// wipeVaultKeyMaterial performs O(1) cryptographic key-material erasure inside a
// staged vault directory by zero-filling all of vault.meta.json (wrapped master
// key + KDF salt + nonce) and the first 4096 bytes of cuimhne.db (SQLCipher salt
// and header). Because cuimhne.db and blobs/ are AES-256 encrypted under the
// random master key wrapped only in vault.meta.json, this renders the entire
// vault irrecoverable in <1 ms regardless of vault size.
func wipeVaultKeyMaterial(dir string) (wroteAny bool, err error) {
	wMeta, err := zeroFileRange(filepath.Join(dir, VaultMetaFilename), 0)
	if wMeta {
		wroteAny = true
	}
	if err != nil {
		return wroteAny, err
	}
	wDB, err := zeroFileRange(filepath.Join(dir, VaultDBFilename), vaultHeaderWipeBytes)
	if wDB {
		wroteAny = true
	}
	return wroteAny, err
}

func chmodTreeWritable(root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if info.Mode().Perm()&0o700 != 0o700 {
				_ = os.Chmod(p, info.Mode().Perm()|0o700)
			}
		} else if info.Mode().Perm()&0o200 == 0 {
			_ = os.Chmod(p, info.Mode().Perm()|0o600)
		}
		return nil
	})
}

// DeleteVault permanently deletes a vault directory by atomically renaming it
// aside first (rolling the rename back if wiping fails before any bytes are
// overwritten), wiping its wrapped master key and SQLCipher header, deleting
// any OS keyring entry before directory removal, and removing the staged tree.
func DeleteVault(vaultDir string, kr Keyring) error {
	return deleteVaultWithWiper(vaultDir, kr, wipeVaultKeyMaterial)
}

func deleteVaultWithWiper(vaultDir string, kr Keyring, wiper func(string) (bool, error)) error {
	if kr == nil {
		kr = OSKeyring{}
	}
	meta, err := ReadVaultMeta(vaultDir)
	if err != nil {
		return err
	}
	stagedDir := filepath.Clean(vaultDir) + ".deleting-" + NewULID()
	if err := os.Rename(vaultDir, stagedDir); err != nil {
		return fmt.Errorf("stage vault for deletion: %w", err)
	}
	wroteAny, err := wiper(stagedDir)
	if err != nil {
		if !wroteAny {
			_ = os.Rename(stagedDir, vaultDir)
		}
		return fmt.Errorf("wipe vault key material: %w", err)
	}
	var krErr error
	if meta.KeyMode == KeyModeKeyring {
		if err := kr.Delete(keyringService, meta.VaultID); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			krErr = fmt.Errorf("delete vault keyring entry: %w", err)
		}
	}
	chmodTreeWritable(stagedDir)
	if err := os.RemoveAll(stagedDir); err != nil {
		if krErr != nil {
			return fmt.Errorf("remove vault dir: %w (and %v)", err, krErr)
		}
		return fmt.Errorf("remove vault dir: %w", err)
	}
	return krErr
}
