package store_test

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/tbvdm/sigtop/sqlcipher"
)

func TestSQLCipherEncryptionAndFTS5(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "smoke.db")

	rawKey := make([]byte, 32)
	if _, err := rand.Read(rawKey); err != nil {
		t.Fatalf("generate key: %v", err)
	}
	hexKey := "x'" + hex.EncodeToString(rawKey) + "'"

	db, err := sqlcipher.OpenFlags(dbPath, sqlcipher.OpenReadWrite|sqlcipher.OpenCreate)
	if err != nil {
		t.Fatalf("open encrypted db: %v", err)
	}
	if err := db.Exec("PRAGMA key = \"" + hexKey + "\""); err != nil {
		db.Close()
		t.Fatalf("set key: %v", err)
	}
	if err := db.Exec(`
		CREATE TABLE messages (id INTEGER PRIMARY KEY AUTOINCREMENT, body TEXT NOT NULL);
		CREATE VIRTUAL TABLE messages_fts USING fts5(body, content='messages', content_rowid='id', tokenize='unicode61');
		INSERT INTO messages(body) VALUES ('Quarterly spreadsheet review at 10am');
		INSERT INTO messages_fts(rowid, body) VALUES (1, 'Quarterly spreadsheet review at 10am');
	`); err != nil {
		db.Close()
		t.Fatalf("create encrypted schema and FTS5 table: %v", err)
	}

	stmt, _, err := db.Prepare("SELECT m.id, m.body FROM messages_fts f JOIN messages m ON m.id = f.rowid WHERE messages_fts MATCH ?")
	if err != nil {
		db.Close()
		t.Fatalf("prepare FTS5 query: %v", err)
	}
	if err := stmt.Bind(1, "spreadsheet"); err != nil {
		stmt.Finalize()
		db.Close()
		t.Fatalf("bind FTS5 query: %v", err)
	}
	if !stmt.Step() {
		stmt.Finalize()
		db.Close()
		t.Fatalf("expected FTS5 match row")
	}
	if got := stmt.ColumnText(1); got != "Quarterly spreadsheet review at 10am" {
		stmt.Finalize()
		db.Close()
		t.Fatalf("unexpected FTS5 body: %q", got)
	}
	if err := stmt.Finalize(); err != nil {
		db.Close()
		t.Fatalf("finalize stmt: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	// Verify ciphertext at rest: plaintext must not appear in the database file.
	rawBytes, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read raw db bytes: %v", err)
	}
	if bytes.Contains(rawBytes, []byte("Quarterly spreadsheet")) {
		t.Fatalf("plaintext message body leaked into raw SQLCipher database file")
	}

	// Verify wrong key is rejected.
	wrongKey := make([]byte, 32)
	for i := range wrongKey {
		wrongKey[i] = rawKey[i] ^ 0xFF
	}
	wrongHex := "x'" + hex.EncodeToString(wrongKey) + "'"
	badDB, err := sqlcipher.OpenFlags(dbPath, sqlcipher.OpenReadOnly)
	if err != nil {
		t.Fatalf("reopen db with wrong key: %v", err)
	}
	defer badDB.Close()
	if err := badDB.Exec("PRAGMA key = \"" + wrongHex + "\""); err != nil {
		t.Fatalf("pragma key: %v", err)
	}
	if err := badDB.Exec("SELECT count(*) FROM sqlite_master"); err == nil {
		t.Fatalf("expected wrong SQLCipher key to fail reading database")
	}
}
