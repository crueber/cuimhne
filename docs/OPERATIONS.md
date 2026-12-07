# Operations — Cuimhne

## 1. Supported Platforms & Signal Desktop Paths

Cuimhne provides first-class support for **Windows**, **macOS**, and **Linux**, and auto-detects Signal Desktop data directories by OS:

- **Windows:** `%APPDATA%\Signal\` (DPAPI `safeStorage` key unwrapping)
- **macOS:** `~/Library/Application Support/Signal/` (Keychain `Signal Safe Storage` unwrapping)
- **Linux:** `~/.config/Signal/` (`libsecret` / `kwallet` unwrapping)
- **Linux build/runtime libraries:** GTK 3, WebKitGTK **4.1** (`libwebkit2gtk-4.1-dev`; Ubuntu 24.04+, Debian 13+) and a Secret Service keyring. The `Makefile` adds the Wails `webkit2_41` build tag whenever that pkg-config file is present, and falls back to WebKitGTK 4.0 on older images; override with `WEBKIT_VERSION=4.0` or `WEBKIT_VERSION=4.1`.

## 2. Syncing, Importing & Exporting

- **Local Sync:** Reads Signal's `config.json` (`encryptedKey`), unwraps via OS secret storage in memory, and copies `sql/db.sqlite` (and `-wal` if present) to a temporary snapshot before reading. Signal Desktop does not need to be closed, though quitting Signal Desktop ensures the WAL is flushed.
- **Archive Import:** Accepts native Signal chat exports (`main.jsonl` + `metadata.json` + `files/`, preferring `main.jsonl` exclusively when present), multi-format exported folders (`.jsonl`, `.json`, `.md`, `.html`, `.txt` + `media/`), Signal Desktop folders, plaintext SQLite dumps, and encrypted `.cuimhne` bundles, merging and deduplicating them idempotently against existing live-synced messages.
- **Exporting from Cuimhne:** Once imported, data stays inside Cuimhne's encrypted store independently of Signal Desktop. Use the built-in **Export** feature to write selected conversations, date ranges, and attachments out to disk when needed.

## 3. Vault Locations, Lock, Backup, Restore & Deletion

- **Default Managed Vault Directories:**
  - **Windows:** `%LOCALAPPDATA%\Cuimhne\`
  - **macOS:** `~/Library/Application Support/Cuimhne/`
  - **Linux:** `$XDG_DATA_HOME/cuimhne/` (fallback `~/.local/share/cuimhne/`)
- **Password Protection:** Optional UI passphrase (Argon2id). When configured, Cuimhne prompts for it at startup before unlocking `cuimhne.db` and the encrypted attachment store, and provides a manual **Lock** control. Never lose this passphrase—there is no backdoor recovery. When no passphrase is set, the KEK is stored in the OS keyring.
- **Backup:** Back up Cuimhne's encrypted data directory (`vault.meta.json`, `cuimhne.db`, and `blobs/`). Because the store is encrypted at rest, backups are safe to store offline or on external media.
- **Restore:** Restore the backed-up data directory to the configured path and unlock with your passphrase.
- **Deletion:** Individual synced sources (and their source-owned messages + unreferenced blobs) or any vault subdirectory inside Cuimhne's default vault folder (`dataRoot`, verified via `vault.meta.json`) can be deleted from the UI with explicit confirmation through `internal/app` -> `internal/store`. External vault folders opened via **Open Another Folder…** outside `dataRoot` are never deleted in-app and must be removed manually via the OS file manager.
- **Automatic Updates & Opt-Out:** By default, Cuimhne checks GitHub Releases (`crueber/cuimhne`) once every 24 hours over an allow-listed HTTPS client and surfaces an in-app **Download & Install** banner when a newer version is available (verifying the downloaded archive against `SHA256SUMS.txt` before atomically replacing the app and restarting). Uncheck **Automatic Updates** in **Data Sources & Signal Sync** (persisted in `<dataRoot>/settings.json`) to opt out completely for strictly offline operation.
- **Index Rebuild:** If FTS5 or heatmap caches ever drift, rebuild them from canonical message rows without re-ingesting Signal Desktop.

## 4. Verification & Release Checklist

- Run `make install-tools` once to install the pinned `staticcheck` (`v0.8.2`, required for Go 1.27 export data) into `bin/tools/staticcheck` (`bin/tools/staticcheck.exe` on Windows).
- Run `make check` before committing any change to verify formatting, `go vet` (plus pinned `staticcheck` `v0.8.2` when installed locally via `make install-tools`; set `CI=true` or `REQUIRE_STATICCHECK=1` to fail if missing), frontend production build, JS/Go unit tests, leak gate, and repository baseline compliance. CI (`CI=true`) installs and enforces pinned `staticcheck` `v0.8.2` unconditionally on every platform.
- GitHub Actions Linux jobs pin `ubuntu-24.04` and install `libwebkit2gtk-4.1-dev`; the Forgejo `docker` runner stays on Debian bookworm with `libwebkit2gtk-4.0-dev`, and the `Makefile` picks the matching Wails tag on each. `scripts/check-repo.sh` fails a GitHub or publish-template workflow that uses `ubuntu-latest` or WebKitGTK 4.0, because `ubuntu-latest` now resolves to an image without the 4.0 packages.
- Before publishing new or updated screenshots (`docs/images/`), visually inspect every screenshot (or run OCR) to confirm only fictional sample contacts and synthetic paths (e.g. `C:\Users\demo\...`) appear; `scripts/check-leaks.sh` automatically scans embedded image metadata (`tEXt`/`iTXt`/EXIF/XMP) for paths, emails, and tokens, while visual pixels require human/OCR review.
