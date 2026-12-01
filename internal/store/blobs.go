package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// PutBlob encrypts plaintext at rest into blobs/<hmac[:2]>/<hmac>.enc (keyed by HKDF
// blobPathKey so blob filenames cannot act as a plaintext content-confirmation oracle)
// using AES-256-GCM(blob_key, random_12B_nonce, AAD=sha256).
// Identical content is deduplicated by SHA-256.
func (s *Store) PutBlob(plaintext []byte) (sha256Hex string, sizeBytes int64, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", 0, false, errors.New("store is closed")
	}
	return s.putBlobLocked(plaintext)
}

func (s *Store) putBlobLocked(plaintext []byte) (string, int64, bool, error) {
	sum := sha256.Sum256(plaintext)
	shaHex := hex.EncodeToString(sum[:])
	target := s.blobPath(shaHex)

	if _, err := os.Stat(target); err == nil {
		return shaHex, int64(len(plaintext)), false, nil
	}
	if _, err := os.Stat(s.legacyBlobPath(shaHex)); err == nil {
		return shaHex, int64(len(plaintext)), false, nil
	}

	block, err := aes.NewCipher(s.blobKey)
	if err != nil {
		return "", 0, false, fmt.Errorf("blob aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", 0, false, fmt.Errorf("blob aes-gcm: %w", err)
	}
	nonce, err := randomBytes(NonceSizeBytes)
	if err != nil {
		return "", 0, false, err
	}
	ciphertext := gcm.Seal(nonce, nonce, plaintext, []byte(shaHex))

	if err := writeFileAtomic(target, ciphertext, 0o600); err != nil {
		return "", 0, false, fmt.Errorf("write encrypted blob: %w", err)
	}
	return shaHex, int64(len(plaintext)), true, nil
}

// GetBlob decrypts and verifies a content-addressed blob by its lowercase hex SHA-256.
func (s *Store) GetBlob(sha256Hex string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("store is closed")
	}
	return s.getBlobLocked(sha256Hex)
}

func (s *Store) getBlobLocked(sha256Hex string) ([]byte, error) {
	if !isValidSHA256Hex(sha256Hex) {
		return nil, fmt.Errorf("%w: invalid sha256", ErrBlobIntegrity)
	}
	raw, err := os.ReadFile(s.blobPath(sha256Hex))
	if errors.Is(err, os.ErrNotExist) {
		// Backward-compatible fallback for pre-HMAC vaults.
		raw, err = os.ReadFile(s.legacyBlobPath(sha256Hex))
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read encrypted blob: %w", err)
	}
	if len(raw) < NonceSizeBytes+16 {
		return nil, fmt.Errorf("%w: truncated blob", ErrBlobIntegrity)
	}
	nonce := raw[:NonceSizeBytes]
	ciphertext := raw[NonceSizeBytes:]

	block, err := aes.NewCipher(s.blobKey)
	if err != nil {
		return nil, fmt.Errorf("blob aes cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("blob aes-gcm: %w", err)
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, []byte(sha256Hex))
	if err != nil {
		return nil, fmt.Errorf("%w: aead authentication failed", ErrBlobIntegrity)
	}
	sum := sha256.Sum256(plaintext)
	if hex.EncodeToString(sum[:]) != sha256Hex {
		return nil, fmt.Errorf("%w: sha256 mismatch", ErrBlobIntegrity)
	}
	return plaintext, nil
}

// BlobExists checks whether the encrypted blob file exists on disk.
func (s *Store) BlobExists(sha256Hex string) bool {
	if !isValidSHA256Hex(sha256Hex) {
		return false
	}
	if _, err := os.Stat(s.blobPath(sha256Hex)); err == nil {
		return true
	}
	_, err := os.Stat(s.legacyBlobPath(sha256Hex))
	return err == nil
}

// PruneOrphanBlobs deletes encrypted blob files no longer referenced by any attachment or avatar.
func (s *Store) PruneOrphanBlobs() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errors.New("store is closed")
	}
	return s.pruneOrphanBlobsLocked()
}

func (s *Store) pruneOrphanBlobsLocked() (int, error) {
	referenced := make(map[string]struct{})
	for _, query := range []string{
		"SELECT DISTINCT sha256 FROM attachments WHERE sha256 != ''",
		"SELECT DISTINCT avatar_sha256 FROM contacts WHERE avatar_sha256 IS NOT NULL AND avatar_sha256 != ''",
	} {
		stmt, _, err := s.db.Prepare(query)
		if err != nil {
			return 0, err
		}
		for stmt.Step() {
			sha := stmt.ColumnText(0)
			referenced[sha] = struct{}{}
			if isValidSHA256Hex(sha) {
				referenced[s.blobKeyedID(sha)] = struct{}{}
			}
		}
		if err := stmt.Finalize(); err != nil {
			return 0, err
		}
	}

	blobsRoot := filepath.Join(s.dir, "blobs")
	if _, err := os.Stat(blobsRoot); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}

	pruned := 0
	err := filepath.WalkDir(blobsRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".enc") {
			return nil
		}
		fileID := strings.TrimSuffix(d.Name(), ".enc")
		if _, ok := referenced[fileID]; !ok {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			pruned++
		}
		return nil
	})
	return pruned, err
}

func (s *Store) blobKeyedID(sha256Hex string) string {
	mac := hmac.New(sha256.New, s.blobPathKey)
	_, _ = mac.Write([]byte(sha256Hex))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Store) blobPath(sha256Hex string) string {
	id := s.blobKeyedID(sha256Hex)
	return filepath.Join(s.dir, "blobs", id[:2], id+".enc")
}

func (s *Store) legacyBlobPath(sha256Hex string) string {
	return filepath.Join(s.dir, "blobs", sha256Hex[:2], sha256Hex+".enc")
}
