# Changelog

All notable changes to **Cuimhne** will be documented in this file.

## [Unreleased]

- **Reliable Pages deployments:** Split the Pages workflow into separate build and deploy jobs, because `actions/deploy-pages` intermittently reads empty artifact metadata right after upload ([actions/deploy-pages#458](https://github.com/actions/deploy-pages/issues/458)); the second runner gives the metadata backend time to settle.

## [v0.1.10] - 2026-12-07

- **Linux CI, nightly, and releases on Ubuntu 24.04 / WebKitGTK 4.1:** Pinned every GitHub Actions Linux job to `ubuntu-24.04` and moved the Wails Linux build to `libwebkit2gtk-4.1-dev`, because `ubuntu-latest` now resolves to Ubuntu 26.04, which no longer ships WebKitGTK 4.0 (the nightly job had been failing on `apt-get install` for five nights). The `Makefile` now adds the `webkit2_41` build tag automatically when the 4.1 pkg-config file exists (override with `WEBKIT_VERSION`) and applies it to `vet`, `test`, `test-slow`, and `bench`, the Forgejo bookworm runner keeps 4.0, and `scripts/check-repo.sh` rejects `ubuntu-latest` or WebKitGTK 4.0 in GitHub and publish-template workflows. Linux release binaries now require Ubuntu 24.04+ / Debian 13+ (glibc 2.39, WebKitGTK 4.1).

## [v0.1.9] - 2026-12-02

- **Jump to most recent history on conversation switch:** Switching to another contact or **All Chats** now clears stale date/range/hour selections and jumps directly to that conversation's most recent active year and day instead of carrying over the previous contact's date.

## [v0.1.8] - 2026-12-01

- **OS-aware direct Download Now on static site:** Added progressive-enhancement OS detection (`site/download.js`, version-baked via `scripts/site/build.sh`) so the GitHub Pages hero button and platform cards link directly to the matching macOS/Windows/Linux release binary, with a GitHub Releases & SHA-256 checksums link underneath.
- **Sync modal polish:** Fixed singular/plural relative sync timestamps (`1 hour ago`, `1 min ago`) and refreshed Loaded Archives immediately after clicking **Rebuild FTS5 & Heatmap Indexes**.
- **Docs & standardized release notes:** Updated macOS Sequoia/Tahoe launch steps and local-first offline phrasing in `README.md` and `site/index.html`, and added `scripts/render-release-notes.sh` so every GitHub Release includes feature highlights, `CHANGELOG.md` notes, provenance verification instructions, and first-launch guidance.

## [v0.1.7] - 2026-12-01

- **GitHub `publish` job repo context fix:** Added `GH_REPO: ${{ github.repository }}` and explicit `--repo "$GITHUB_REPOSITORY"` flags on `gh release` commands in `.github/workflows/release.yml` and `scripts/publish/release.yml` (guarded in `scripts/check-repo.sh`) so release publication succeeds without a `.git` checkout in the `publish` job.

## [v0.1.6] - 2026-12-01

- **GitHub `build-macos` container VCS fix:** Passed `-buildvcs=false` and configured `safe.directory` in `build-macos` (`.github/workflows/release.yml`, `scripts/publish/release.yml`, guarded in `scripts/check-repo.sh`) so `go build` succeeds inside GitHub Actions root containers over host-owned checkouts.

## [v0.1.5] - 2026-12-01

- **GitHub `build-macos` container shell fix:** Set `defaults.run.shell: bash` on the `build-macos` container job in `.github/workflows/release.yml` and `scripts/publish/release.yml` (and guarded it in `scripts/check-repo.sh`) so `set -euo pipefail` runs under Bash instead of Debian `dash`.

## [v0.1.4] - 2026-12-01

- **Signal Desktop re-sync & legacy dedup repair (migration `0004`):** Fixed `UpsertSource` to reuse existing local `signal_desktop` source rows on repeated **Sync Now** runs instead of creating duplicate Loaded Archive entries; added migration `0004_dedup_normalization.sql` + automatic pre-migration backup reconciliation that merges duplicate `signal_desktop` sources, upgrades legacy pre-v0.1.0 NUL-delimited `dedup_hash` rows, eliminates duplicate messages and media attachments across the hash format upgrade, and rebuilds FTS5/heatmap/link indexes.
- **Daily GitHub auto-updater with opt-out:** Added `internal/updater` with a strictly allow-listed HTTPS client (`api.github.com`, `github.com`, `*.githubusercontent.com`), 24-hour check cadence (default on, persistent opt-out in `<dataRoot>/settings.json` via **Sync → Automatic Updates**), in-app update banner with one-click **Download & Install**, mandatory constant-time SHA-256 verification against `SHA256SUMS.txt`, safe root-contained extraction, atomic binary / macOS `.app` bundle replacement, and relaunch.
- **Full-bleed macOS app icon:** Regenerated `build/darwin/iconfile.icns` and `build/appicon.png` as a seamless full-bleed 1024×1024 opaque dark-slate canvas so macOS applies its native squircle mask edge-to-edge without an outer frame.
- **Real application screenshots & search topbar fix:** Replaced all wireframe mockups in `README.md`, `site/`, and `docs/images/` with real screenshots captured from the live Cuimhne UI, and fixed topbar search heading/year-tab updates during in-place search queries.
- **Linux-hosted macOS releases on GitHub Actions:** Replaced `macos-latest` runners in GitHub CI and release workflows with Linux `osxcross` + SHA-256-pinned `rcodesign` cross-builds (`ubuntu-22.04` + `goreleaser-cross-toolchains:v0.2.2`), eliminating macOS runner queue failures.

## [v0.1.3] - 2026-12-01

- **macOS `.app` bundle signing:** Ad-hoc-signed the complete `Cuimhne.app` bundle (sealing `_CodeSignature/CodeResources` and binding `Info.plist`) using native `codesign --force --deep --sign -` on GitHub macOS runners and SHA-256-pinned `rcodesign` (`apple-codesign` 0.29.0) on Forgejo Linux cross-builds so `codesign --verify --deep --strict` passes cleanly instead of triggering macOS Gatekeeper's "damaged" error.

## [v0.1.2] - 2026-12-01

- **Windows CI & release fix:** Closed open vault handles in `internal/app` test cleanup (`t.Cleanup(a.LockVault)`) so `t.TempDir()` removal succeeds on Windows, and made `scripts/check-leaks.sh` Windows Git Bash compatible (`python` fallback, `cygpath -m`, POSIX path normalization).

## [v0.1.1] - 2026-12-01

- **Vault lifecycle & cryptographic erasure:** `CreateVault` now initializes into a temp DB before atomic rename (never deleting a pre-existing database); `DeleteVault` atomically renames the vault aside first (rolling back on pre-write failure), performs O(1) cryptographic erasure of `vault.meta.json` and the SQLCipher header (handling `0444` read-only files), deletes the OS keyring entry before directory removal, and surfaces non-`NotFound` keyring errors; enforced minimum 8-character passphrase policy (`ErrWeakPassphrase`) and checked all SQLite parameter binds across `internal/store`.
- **IPC confinement & external vault UX:** Bound strictly allowlisted `app.IPCFacade` to Wails (preventing WebView confinement bypass), confined `DeleteVault` strictly to subdirectories inside `dataRoot`, and disabled in-app deletion with OS file-manager guidance for externally opened archive folders.
- **Dedup & ingest hardening:** Protected existing contact/conversation display names and 1:1 classifications from weaker filename imports while allowing `"Unknown Contact"` placeholders to upgrade and explicit `group:` records to widen; surfaced `FilesFailed`, `LinesSkipped`, and warnings in `.warn-banner` UI alerts.
- **Export edge cases & safety:** Added per-run unique slug allocation (`O_EXCL`), rune-safe UTF-8 truncation, email and spaced-international-phone stripping in filenames/redaction, balanced Markdown escaping, case-insensitive/reference-style remote image neutralization, and `.cuimhne` bundle round-trip preserving distinct `SignalUUID`s across same-title conversations.
- **Frontend structure & CI:** Extracted `atlasPanels.js` and `modalControllers.js`, switched unlocked workspace updates to targeted slot updates, fixed double-`v` version label via shared `formatVersionLabel`, restored pinned `staticcheck` (`v0.8.2`) with Windows `.exe` probe, and added Apple Silicon (`darwin/arm64`) release packaging.

## [v0.1.0] - 2026-12-01

- Initial repository baseline, Activity Atlas UI design spec (`docs/ui-design-spec.md`), architecture documentation (`docs/ARCHITECTURE.md`), ADR-0001 (`docs/DECISIONS/0001-stack-and-storage.md`), ADR-0002 (`docs/DECISIONS/0002-sqlcipher-driver.md`), MVP plan (`docs/PLANS/0001-mvp.md`), and Forgejo/GitHub workflows.
- Scaffolded Go + Wails v2 desktop shell (`cmd/cuimhne`) using Wails IPC exclusively (zero HTTP server ports) with `desktop,production` build tags, macOS `UniformTypeIdentifiers` linking, and `internal/app`, `internal/store`, `internal/ingest`, and `internal/export` package boundaries.
- Implemented two-tier encrypted store (`internal/store`): `vault.meta.json`, optional Argon2id (`t=3, m=64MiB, p=4`) or OS-keyring KEK, `AES-256-GCM` wrapped Master Key with `AAD=vault_id`, HKDF-SHA256 subkeys, immutable SQLCipher migrations (`0001_init.sql` with `daily_activity` and `messages_fts`), content-addressed `AES-256-GCM` blobs, source/vault deletion, and index rebuild recovery.
- Implemented Signal Desktop ingest (`internal/ingest`) incorporating `sigtop` extraction and cross-platform `safeStorage` unwrapping (Windows DPAPI, macOS Keychain, Linux `libsecret`/`kwallet`, legacy plaintext fallback), read-only database snapshots, multi-machine `dedup_hash` merging, native Signal `main.jsonl` (`Backup.proto` v1 + `files/`) import with priority over sibling formats, and deduplicated multi-format (`.jsonl`, `.json`, `.md`, `.html`, `.txt`, `.sqlite`, `.cuimhne`) archive import.
- Implemented scoped export engine (`internal/export`) with live size estimation, XSS-safe offline HTML + Media, Markdown + Media, versioned JSON (`schema_version: 1`), and re-importable encrypted `.cuimhne` bundles (`version: 1`).
- Implemented dark-slate (`#0F1117`) Activity Atlas frontend in Vanilla JavaScript + Vite (zero TypeScript, zero frameworks, responsive down to `800px` width) bound strictly over Wails IPC, with 52-week heatmap intensity weighted by full daily text volume (`0002_daily_activity_char_count.sql`) using an outlier-resistant Winsorized active-day average, plus click-and-drag multi-day swath selection streaming directly into the transcript with date dividers and pagination.
- Audited repository and git history for PII/private domains (sanitized a synthetic UUID comment in `internal/ingest/signal_export_formats.go` and removed `author.email` from `wails.json`), wrote an end-user `README.md` with full screenshots, added the Forgejo-to-GitHub squash-publish pipeline (`.forgejo/workflows/publish-github.yml`, `scripts/publish-to-github.sh`, `scripts/publish/{ci,release,pages,nightly}.yml`) with 3-platform (Windows, macOS, Linux) release builds, and created the static GitHub Pages marketing site (`site/`, `scripts/site/build.sh`, `make site`).
- Generated cross-platform transparent app and installer icons from `docs/images/logo.jpeg` (`make icons` / `scripts/build-icons.sh`) and wired them into the macOS `.app` bundle (`build/darwin/iconfile.icns` + `CFBundleIconFile`), Windows executable PE resources (`build/windows/icon.ico` + `build/windows/cuimhne.rc` via `windres`), Linux desktop package (`build/linux/cuimhne.desktop` + `cuimhne.png`), Wails runtime options (`cmd/cuimhne/icon.png`), frontend favicon, `README.md`, and GitHub Pages marketing site.
- Completed comprehensive 20-card security, correctness, performance, and governance audit remediation (Batches 1–6):
  - **Release, PII & supply chain:** Replaced vacuous private-forge string rewrite with exact URL rewrites + fatal `scripts/check-leaks.sh` + negative tests (`scripts/test-leak-gate.sh`); dropped private SHAs/branch/subjects from public squash commits; scrubbed `docs/images/06-export-modal.jpg`; expanded `.gitignore`; fixed broken `actions/configure-pages` SHA pin (`983d7736d9b0ae728b81ab479565c72886d7745b`); added Sigstore/GitHub build provenance attestation (`actions/attest-build-provenance`); bundled `LICENSE`/`NOTICE` into macOS `.app`; generated full 118-module `NOTICE` (`make notice`); hardened `scripts/check-repo.sh`.
  - **Store, vault & performance:** Added migration `0003_provenance_links_attachments.sql` (`message_sources` provenance, unique attachment `(message_id, sha256)` for media backfill, indexed `message_links`); chunked attachment `IN` queries (`900` per batch, tested at `40,000` IDs); switched to `ON CONFLICT(dedup_hash) DO NOTHING`; incremental FTS5 deletes in `DeleteSource`; Argon2id KDF bounds + canonical KDF-bound AEAD AAD + distinct `%w` `ErrKeyringUnavailable` + `ErrMissingDatabase` + `ErrNewerSchema` + migration SHA-256 checksums + WAL-checkpointed pruned backups; anchor-centered `GetMessageContext`; `LIKE ESCAPE '\'`; asserted store budgets in `TestPerformanceBudgets`.
  - **Ingest hardening:** Removed `cleanParent` traversal bypass; introduced shared `filepath.IsLocal` + `EvalSymlinks` containment (`internal/ingest/safe_io.go`), zip-bomb/size/ratio caps with passphrase-first verification, `scanner.Err()` checks, canonical cross-format `conversation_key` normalization, always-recomputed `dedup_hash`, and tests for `importCuimhneJSON` / `importPlaintextSQLite`.
  - **Export & share security:** Failed closed on empty `ConversationID`/`date_range` scopes; added optional `RedactPII` pseudonymization toggle + plaintext warning + non-PII filename slugs; atomic temp staging with non-colliding output paths; neutralized Markdown remote images; HMAC-keyed encrypted blob paths (`blobs/<hmac[:2]>/<hmac>.enc`) eliminating `.cuimhne` content-confirmation oracles.
  - **Desktop IPC & frontend security:** Fail-closed `initIPC()` with `mockFixture.js` tree-shaken out of `frontend/dist`; strict CSP (`connect-src 'none'`); DOM-only cleared export passphrase; hardened `el()` against non-function `on*` and unsafe URL schemes; Wails `SingleInstanceLock`, session picker path allowlist, symlink-safe `DeleteVault`, dedicated `#modal-root`, async generation counters, modal focus trap, and `prefers-reduced-motion`.
  - **Governance & docs:** Amended `AGENTS.md` (Invariants 2 & 3) and `docs/ARCHITECTURE.md` for Cuimhne's single-user local desktop threat model + tested no-XSS invariant; aligned `SCHEMA-AND-ENCRYPTION.md`, `ADR-0002`, and `README.md` with implementation; added `-trimpath` and `-ldflags` version injection across `Makefile` and release workflows.
