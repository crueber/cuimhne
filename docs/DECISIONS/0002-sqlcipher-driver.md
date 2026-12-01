# ADR-0002: Unified SQLCipher + FTS5 Driver via `sigtop/sqlcipher`

**Date:** 2026-12-01  
**Status:** Accepted

## Context

Cuimhne requires SQLCipher AES-256 encryption and SQLite FTS5 full-text search in `internal/store`, AND requires reading Signal Desktop's modern SQLCipher 4 databases in `internal/ingest`.

Linking two separate SQLite/SQLCipher C amalgamations (for example, `mutecomm/go-sqlcipher/v4` alongside `tbvdm/sigtop/sqlcipher`) into the same Go binary causes duplicate C symbol (`sqlite3_*`) collisions at link time and version skew (older wrappers bundle SQLite 3.31 / SQLCipher 4.4, whereas modern Signal Desktop uses SQLCipher 4.19+ / SQLite 3.53+).

## Decision

Use `github.com/tbvdm/sigtop/sqlcipher` (`v0.26.0`, ISC license) as the **single unified SQLCipher engine** for both `internal/store` and `internal/ingest`, compiled with:

```sh
CGO_CPPFLAGS="-DSQLITE_ENABLE_FTS5 -DSQLITE_SECURE_DELETE"
```

## Rationale

- **Zero symbol collisions:** One SQLCipher amalgamation (`SQLCipher v4.19.0`, `SQLite 3.53.4`) is linked into the binary.
- **Zero OpenSSL / LibTomCrypt dependency:** `sigtop/sqlcipher` bridges SQLCipher's crypto provider directly to Go's standard library (`crypto/aes`, `crypto/sha256`, `crypto/sha512`, `crypto/hmac`, `crypto/rand`), simplifying Windows, macOS, and Linux builds.
- **FTS5 & Secure Delete supported natively:** `SQLITE_ENABLE_FTS5` and `SQLITE_SECURE_DELETE` are supported directly in the bundled amalgamation via `CGO_CPPFLAGS` wired through `Makefile`.
- **Lean dependency footprint:** Keeps Cuimhne at 5 direct Go dependencies (well within the `<= 12` dependency budget).

## Consequences

- All `make` targets (`dev`, `test`, `test-slow`, `bench`, `build`, `release`) export `CGO_CPPFLAGS="-DSQLITE_ENABLE_FTS5 -DSQLITE_SECURE_DELETE"` (plus `CGO_LDFLAGS="-lm"` on Linux/Windows for FTS5 BM25 `log()`).
- `internal/store` serializes database access under `Store.mu`, uses `execBound`/`querySingleInt64` prepared-statement helpers, and brackets multi-statement writes in explicit `BEGIN IMMEDIATE` / `COMMIT` / `ROLLBACK` transactions.
