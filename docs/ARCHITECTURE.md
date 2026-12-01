# Architecture — Cuimhne

## 1. System Shape

Cuimhne is a local-first **Wails** desktop application (Go backend + **Vanilla JavaScript + Vite** frontend over **Wails IPC**—zero HTTP server ports or network sockets, zero TypeScript or UI frameworks) with first-class support for **Windows**, **macOS**, and **Linux** (responsive down to `800px` minimum window width).

**Explicitly Out of Scope (MVP):**
- Sending or receiving live Signal messages.
- Android/iOS mobile `.backup` ingestion (Signal Desktop, exported folders/SQLite, and `.cuimhne` bundles only).
- Cloud sync and multi-user accounts.

**Public Versioned Contracts:**
- `vault.meta.json` (`version: 1`)
- `.cuimhne` encrypted export bundles (`version: 1`)
- JSON exports (`schema_version: 1`)
- Wails IPC methods are private to the bundled frontend.

1. **Ingest & Sync (`internal/ingest`):** Connects to local Signal Desktop installations (incorporating [`sigtop`](https://github.com/tbvdm/sigtop) Go extraction logic) or imports previously exported folders/SQLite files.
2. **Canonical Encrypted Store & Search (`internal/store`):** Owns Cuimhne's single canonical encrypted SQLite database (SQLCipher), encrypted attachment blob store, schema migrations, message deduplication, daily/hourly heatmap aggregations, and FTS5 full-text search index.
3. **Export Engine (`internal/export`):** Exports selected conversations, date ranges, and decrypted attachments out of Cuimhne's managed store on user request.
4. **Application & Wails IPC Layer (`internal/app`):** Exposes typed Go methods bound directly to the Activity Atlas UI via Wails IPC.

## 2. Storage, Encryption & Canonical Data

- **Self-Contained Managed Store:** Once imported, all text, metadata, and attachment blobs live inside Cuimhne's own managed data directory. Cuimhne does not depend on Signal Desktop remaining installed or retaining old messages.
- **Full Encryption at Rest:**
  - `cuimhne.db` is encrypted with **SQLCipher** (AES-256).
  - Imported attachment blobs are encrypted at rest inside Cuimhne's managed blob store using authenticated encryption (AEAD) keyed from the archive master key.
- **Key Management & Optional UI Password Lock:**
  - Cuimhne never stores a plaintext database key on disk.
  - Users can set an **optional UI passphrase** (derived via **Argon2id**) to lock the archive; the UI prompts for the passphrase on launch before unlocking `internal/store`.
  - When no UI passphrase is set, key material is protected via OS-native secret storage without writing raw keys to config files.
- **Signal Desktop Is Read-Only:** Cuimhne never writes to, locks, or modifies Signal Desktop's live `sql/db.sqlite`. Sync operations copy/snapshot the source database first.
- **Deduplication & Provenance:** Messages ingested from multiple machines or overlapping exports compute a length-framed `dedup_hash = SHA256(conversation_key, sender_key, sent_at_ms, body)` using canonical cross-format conversation keys (`aci:`, `phone:`, `group:`, or normalized `conv:`). Multi-source provenance is stored in `message_sources`, so deleting one source only removes messages with no remaining source, and richer later imports backfill missing attachments. Lossy third-party HTML/Markdown/Text exports that omit Signal group or user identifiers are best-effort and cannot deterministically merge single-speaker group transcripts with authoritative Signal Desktop `group:` records.

## 3. Sync, Query & Export Lifecycle

1. **Sync / Import:** User triggers local sync or archive import via Wails IPC -> `ingest` locates Signal Desktop (`config.json` + `sql/db.sqlite`), unwraps Signal's `safeStorage` key in memory (DPAPI on Windows, Keychain on macOS, `libsecret`/`kwallet` on Linux), reads a snapshot, and streams normalized records + encrypted attachment blobs into `store` inside short transactions. Untrusted archives are strictly root-contained (`filepath.IsLocal` + `EvalSymlinks`) and size/ratio-bounded, with passphrase verification before `.cuimhne` extraction.
2. **Heatmap Query:** Selecting a contact and year queries indexed daily message and character counts (`52 × 7` cells) plus 24-hour distribution for the selected day over Wails IPC.
3. **Search Query:** User query -> FTS5 match + optional filters (`contact_id`, `has:file`, `has:link`, `from:me`, `after:`/`before:`) executed in two indexed passes: Pass 1 aggregates Hit Map day counts and distinct contact counts; Pass 2 returns paginated message hits with attachment metadata and `message_id` anchors for `Jump to context` (which centers the transcript window around the anchor even on high-volume days).
4. **Export:** User selects scope (all chats, specific contact, or date range), format, and optional PII redaction -> `export` stages output atomically to a non-colliding `0700`/`0600` destination path. `.cuimhne` bundles are encrypted with a passphrase and HMAC-keyed blob filenames; HTML, Markdown, and JSON exports are clearly marked as plaintext with optional pseudonymization/redaction and neutralized Markdown remote images.

## 4. Trust Boundary & Security

- **Single-User Local Desktop Principal:** Cuimhne is a single-user local desktop application with no remote callers or multi-tenant server. Wails binds only the allowlisted `app.IPCFacade` (excluding lifecycle and confinement-control methods so the WebView cannot weaken confinement) and enforces a `SingleInstanceLock`. All vault content operations fail closed while locked (`ErrVaultLocked`); `ListVaults` reads non-secret `vault.meta.json` metadata and `DeleteVault` deletes only a vault subdirectory strictly inside `dataRoot` containing a parseable `vault.meta.json` (never `dataRoot` itself and never external picker-selected directories, gated by a UI confirmation step; external vaults opened via picker disable in-app deletion and direct the user to the OS file manager). Other bound IPC methods (with `DeleteVault` explicitly excepted from picker-authorized external paths) confine filesystem paths to `dataRoot`, the detected Signal Desktop directory auto-authorized at `Startup` for read-only local sync, or native OS picker selections made during the session.
- **No-XSS Frontend Invariant:** The security posture of the local WebView rests on zero XSS in the frontend: strict CSP (`default-src 'self'; script-src 'self'; connect-src 'none'`), fail-closed Wails IPC (dev mock tree-shaken out of production bundles), text-node DOM rendering only (zero `innerHTML`/`outerHTML`/`eval`/`srcdoc`, enforced by `scripts/check-repo.sh` and `frontend/tests/security.test.js`), and scheme-checked `href`/`src` attributes.
- **Secrets:** Both Signal Desktop's unwrapped import key and Cuimhne's unlocked archive master key live strictly in memory while active and are zeroed on lock/close. Neither is ever logged, serialized to config, or passed to the frontend over Wails IPC. Export bundle passphrases live only in the local DOM input and are cleared immediately after export or modal close.
- **Untrusted Input:** Message bodies, contact names, and attachment filenames from Signal are treated as untrusted data—never evaluated as code or HTML. On export, conversation and `media/` filenames strip traversal characters, phones, emails, and UUIDs, Markdown neutralizes inline and reference-style remote images, and plaintext HTML/Markdown/JSON formats provide an optional **Redact PII** toggle (off by default) to pseudonymize names and scrub PII from exported text.
- **Network & Automatic Updates:** Zero local listening ports, zero telemetry, and zero vault data ever leaving the machine. The WebView remains under a strict `connect-src 'none'` CSP. In the Go backend (`internal/updater`), Cuimhne checks GitHub Releases (`crueber/cuimhne`) once every 24 hours by default over a tested HTTPS-only allow-list (`api.github.com`, `github.com`, and GitHub's `*.githubusercontent.com` release-asset hosts) and prompts with an in-app **Download & Install** banner that verifies `SHA256SUMS.txt` before atomically replacing the binary/bundle. Users can opt out permanently via the **Automatic Updates** toggle (`<dataRoot>/settings.json`) for strictly offline-only operation.

## 5. Dependency Direction

```
Wails UI (IPC)  -->  internal/app (operations)  -->  internal/store (SQLCipher + FTS5 + encrypted blobs)
                             |
                             +--> internal/ingest (sigtop / archive reader)
                             +--> internal/export (archive / readable exporters)
```

- The Wails frontend never accesses SQLite or attachment files directly; all reads, writes, and media previews flow through typed `internal/app` IPC methods.
- `internal/ingest` and `internal/export` never bypass `internal/app` / `internal/store`.
