// Package store owns Cuimhne's canonical encrypted SQLCipher database,
// two-tier key hierarchy (vault.meta.json + Argon2id/OS-keyring KEK + AES-256-GCM
// wrapped Master Key + HKDF subkeys), numbered immutable migrations, FTS5 search
// index, daily/hourly heatmap aggregations, and content-addressed encrypted blobs.
package store
