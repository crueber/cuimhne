package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/hkdf"
)

const (
	VaultMetaVersion  = 1
	VaultMetaFilename = "vault.meta.json"
	VaultDBFilename   = "cuimhne.db"

	KeyModePassphrase = "passphrase"
	KeyModeKeyring    = "keyring"

	Argon2Time      uint32 = 3
	Argon2MemoryKiB uint32 = 65536
	Argon2Threads   uint8  = 4

	// Safe Argon2id parameter bounds to prevent DoS/OOM via tampered vault.meta.json.
	MinArgon2Time      uint32 = 1
	MaxArgon2Time      uint32 = 20
	MinArgon2MemoryKiB uint32 = 16 * 1024   // 16 MiB
	MaxArgon2MemoryKiB uint32 = 1024 * 1024 // 1 GiB
	MinArgon2Threads   uint8  = 1
	MaxArgon2Threads   uint8  = 32

	KeySizeBytes   = 32
	SaltSizeBytes  = 16
	NonceSizeBytes = 12

	hkdfInfoSQLCipher = "cuimhne-sqlcipher-v1"
	hkdfInfoBlobs     = "cuimhne-blobs-v1"
	hkdfInfoBlobPath  = "cuimhne-blobpath-v1"
	keyringService    = "cuimhne"
)

var (
	// ErrInvalidPassphrase is returned when AEAD unwrapping of the Master Key fails.
	ErrInvalidPassphrase = errors.New("invalid passphrase or key")
	// ErrKeyringUnavailable is returned when OS keyring access fails in keyring mode.
	ErrKeyringUnavailable = errors.New("OS keyring unavailable or locked")
	// ErrInvalidVaultMeta is returned when vault.meta.json is missing, corrupted, or unsupported.
	ErrInvalidVaultMeta = errors.New("invalid vault metadata")
	// ErrMissingDatabase is returned when vault.meta.json exists but cuimhne.db is missing.
	ErrMissingDatabase = errors.New("vault database file is missing")
	// ErrNewerSchema is returned when cuimhne.db has a schema version newer than this binary supports.
	ErrNewerSchema = errors.New("vault schema version is newer than this version of Cuimhne")
	// ErrMigrationTampered is returned when an already-applied migration's checksum does not match.
	ErrMigrationTampered = errors.New("applied migration checksum mismatch")
	// ErrBlobIntegrity is returned when an encrypted blob fails AEAD or SHA-256 verification.
	ErrBlobIntegrity = errors.New("encrypted blob integrity check failed")
	// ErrNotFound is returned when a requested record or vault does not exist.
	ErrNotFound = errors.New("not found")
)

// KDFParams records non-secret Argon2id parameters stored in vault.meta.json.
type KDFParams struct {
	Algorithm string `json:"algorithm"`
	SaltB64   string `json:"salt_b64"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
}

// VaultMeta is the public versioned metadata file (vault.meta.json) stored alongside cuimhne.db.
// It contains zero plaintext key material.
type VaultMeta struct {
	Version             int        `json:"version"`
	VaultID             string     `json:"vault_id"`
	Name                string     `json:"name,omitempty"`
	KeyMode             string     `json:"key_mode"`
	KDF                 *KDFParams `json:"kdf,omitempty"`
	WrappedMasterKeyB64 string     `json:"wrapped_master_key_b64"`
	WrapNonceB64        string     `json:"wrap_nonce_b64"`
	MessageCountHint    int        `json:"message_count_hint,omitempty"`
}

// Keyring abstracts OS-native secret storage for keyless vault mode and deterministic tests.
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// OSKeyring delegates to Windows Credential Manager, macOS Keychain, or Linux Secret Service.
type OSKeyring struct{}

func (OSKeyring) Get(service, user string) (string, error) {
	return keyring.Get(service, user)
}

func (OSKeyring) Set(service, user, secret string) error {
	return keyring.Set(service, user, secret)
}

func (OSKeyring) Delete(service, user string) error {
	return keyring.Delete(service, user)
}

// NewULID generates a lexicographically sortable cryptographically random ULID
// without panicking if crypto/rand returns an error.
func NewULID() string {
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), rand.Reader)
	if err != nil {
		// Fallback to monotonic pseudo-random ULID rather than panicking on the write path.
		return ulid.Make().String()
	}
	return id.String()
}

// zeroBytes overwrites sensitive key material in memory and prevents dead-store elimination.
func zeroBytes(b []byte) {
	if len(b) == 0 {
		return
	}
	clear(b)
	runtime.KeepAlive(b)
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return nil, fmt.Errorf("crypto/rand: %w", err)
	}
	return b, nil
}

func encodeB64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

func decodeB64(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

func deriveArgon2idKEK(passphrase string, salt []byte, t, memoryKiB uint32, threads uint8) []byte {
	pw := []byte(passphrase)
	defer zeroBytes(pw)
	return argon2.IDKey(pw, salt, t, memoryKiB, threads, KeySizeBytes)
}

func deriveSubkey(masterKey []byte, info string) ([]byte, error) {
	r := hkdf.New(sha256.New, masterKey, nil, []byte(info))
	out := make([]byte, KeySizeBytes)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, fmt.Errorf("hkdf derive %s: %w", info, err)
	}
	return out, nil
}

// canonicalWrapAAD authenticates vault_id, key_mode, and KDF parameters alongside the wrapped Master Key.
func canonicalWrapAAD(vaultID, keyMode string, kdf *KDFParams) []byte {
	if keyMode == KeyModePassphrase && kdf != nil {
		return []byte(fmt.Sprintf("v1|%s|%s|%s|%s|%d|%d|%d",
			vaultID, keyMode, kdf.Algorithm, kdf.SaltB64, kdf.Time, kdf.MemoryKiB, kdf.Threads))
	}
	return []byte(fmt.Sprintf("v1|%s|%s", vaultID, keyMode))
}

func wrapMasterKey(kek, masterKey, aad []byte) (wrapped, nonce []byte, err error) {
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, nil, fmt.Errorf("aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, fmt.Errorf("aes-gcm: %w", err)
	}
	nonce, err = randomBytes(NonceSizeBytes)
	if err != nil {
		return nil, nil, err
	}
	wrapped = gcm.Seal(nil, nonce, masterKey, aad)
	return wrapped, nonce, nil
}

func unwrapMasterKey(kek, wrapped, nonce, aad []byte) ([]byte, error) {
	if len(kek) != KeySizeBytes || len(nonce) != NonceSizeBytes {
		return nil, ErrInvalidPassphrase
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, fmt.Errorf("aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("aes-gcm: %w", err)
	}
	masterKey, err := gcm.Open(nil, nonce, wrapped, aad)
	if err != nil {
		return nil, ErrInvalidPassphrase
	}
	if len(masterKey) != KeySizeBytes {
		zeroBytes(masterKey)
		return nil, ErrInvalidVaultMeta
	}
	return masterKey, nil
}

// unwrapMasterKeyForMeta authenticates full KDF-bound AAD first, with legacy vault_id-only
// fallback for vaults initialized prior to canonical AAD authentication.
func unwrapMasterKeyForMeta(kek, wrapped, nonce []byte, meta *VaultMeta) ([]byte, error) {
	aad := canonicalWrapAAD(meta.VaultID, meta.KeyMode, meta.KDF)
	mk, err := unwrapMasterKey(kek, wrapped, nonce, aad)
	if err == nil {
		return mk, nil
	}
	// Legacy v1 vaults sealed with AAD=vault_id only.
	return unwrapMasterKey(kek, wrapped, nonce, []byte(meta.VaultID))
}

// ReadVaultMeta loads and validates vault.meta.json from a vault directory.
func ReadVaultMeta(vaultDir string) (*VaultMeta, error) {
	raw, err := os.ReadFile(filepath.Join(vaultDir, VaultMetaFilename))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read vault meta: %w", err)
	}
	var meta VaultMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidVaultMeta, err)
	}
	if err := validateVaultMeta(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func validateVaultMeta(meta *VaultMeta) error {
	if meta.Version != VaultMetaVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidVaultMeta, meta.Version)
	}
	if strings.TrimSpace(meta.VaultID) == "" {
		return fmt.Errorf("%w: missing vault_id", ErrInvalidVaultMeta)
	}
	if meta.WrappedMasterKeyB64 == "" || meta.WrapNonceB64 == "" {
		return fmt.Errorf("%w: missing wrapped master key", ErrInvalidVaultMeta)
	}
	switch meta.KeyMode {
	case KeyModePassphrase:
		if meta.KDF == nil || meta.KDF.Algorithm != "argon2id" || meta.KDF.SaltB64 == "" {
			return fmt.Errorf("%w: invalid argon2id kdf params", ErrInvalidVaultMeta)
		}
		if meta.KDF.Time < MinArgon2Time || meta.KDF.Time > MaxArgon2Time {
			return fmt.Errorf("%w: argon2id time %d outside safe bounds [%d..%d]", ErrInvalidVaultMeta, meta.KDF.Time, MinArgon2Time, MaxArgon2Time)
		}
		if meta.KDF.MemoryKiB < MinArgon2MemoryKiB || meta.KDF.MemoryKiB > MaxArgon2MemoryKiB {
			return fmt.Errorf("%w: argon2id memory_kib %d outside safe bounds [%d..%d]", ErrInvalidVaultMeta, meta.KDF.MemoryKiB, MinArgon2MemoryKiB, MaxArgon2MemoryKiB)
		}
		if meta.KDF.Threads < MinArgon2Threads || meta.KDF.Threads > MaxArgon2Threads {
			return fmt.Errorf("%w: argon2id threads %d outside safe bounds [%d..%d]", ErrInvalidVaultMeta, meta.KDF.Threads, MinArgon2Threads, MaxArgon2Threads)
		}
		salt, err := decodeB64(meta.KDF.SaltB64)
		if err != nil || len(salt) < SaltSizeBytes || len(salt) > 64 {
			return fmt.Errorf("%w: invalid argon2id salt length", ErrInvalidVaultMeta)
		}
	case KeyModeKeyring:
		// KDF is omitted in keyring mode.
	default:
		return fmt.Errorf("%w: unknown key_mode %q", ErrInvalidVaultMeta, meta.KeyMode)
	}
	return nil
}

func writeVaultMetaAtomic(vaultDir string, meta *VaultMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal vault meta: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(filepath.Join(vaultDir, VaultMetaFilename), data, 0o600)
}

func writeFileAtomic(target string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}

// ComputeDedupHash computes a length-framed SHA-256 over (conversation_key, sender_key,
// sent_at_ms, body) so embedded delimiters or NUL bytes cannot cause hash-input ambiguity.
func ComputeDedupHash(conversationKey, senderKey string, sentAtMs int64, body string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%d:%s|%d:%s|%d|%d:%s",
		len(conversationKey), conversationKey,
		len(senderKey), senderKey,
		sentAtMs,
		len(body), body,
	)
	return hex.EncodeToString(h.Sum(nil))
}

// computeLegacyDedupHash computes the pre-v0.1.0 NUL-delimited SHA-256 so existing
// vaults created before length-framed hashing are seamlessly upgraded and deduplicated.
func computeLegacyDedupHash(conversationKey, senderKey string, sentAtMs int64, body string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00%d\x00%s", conversationKey, senderKey, sentAtMs, body)
	return hex.EncodeToString(h.Sum(nil))
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
