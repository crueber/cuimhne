<p align="center"><img src="site/icon.png" width="112" height="112" alt="The Cuimhne app icon"></p>

<h1 align="center">CUIMHNE</h1>

<p align="center"><strong>Explore, search, and archive your Signal history locally — one 52-week Activity Atlas at a time.</strong></p>

<p align="center">
  A fast, local-first, encrypted desktop app for Windows, macOS, and Linux — works 100% offline with an optional daily update check. Your conversations never leave your machine.
</p>

<p align="center">
  <em>Cuimhne</em> is Irish for &ldquo;memory&rdquo; or &ldquo;remembrance&rdquo;, pronounced <strong>KIV-neh</strong> (/ˈkɪvʲnʲə/).
</p>

<p align="center">
  <a href="https://crueber.github.io/cuimhne/"><strong>Website</strong></a> ·
  <a href="https://github.com/crueber/cuimhne/releases/latest"><strong>Download</strong></a>
</p>

![Cuimhne Activity Atlas main view: contacts sidebar, 52-week text-volume heatmap, chronological transcript, and 24-hour scrubber](docs/images/01-activity-atlas-main.png)

<sub>All screenshots use invented sample data and fictional contacts.</sub>

---

## What it is

Signal is built for private, ephemeral messaging — not for looking back across five years of conversations, finding the spreadsheet someone sent last October, or merging chat histories from three different computers. **Cuimhne** gives your history a permanent, fully encrypted home on your own machine:

- **52-week text-volume heatmap.** Every contact and group gets a year-long GitHub-style Activity Atlas weighted by **full daily text volume** using an outlier-resistant Winsorized average. A day with two long, thoughtful essays glows brighter than a day of twenty one-word replies — and one giant copy-paste won't crush the rest of the year.
- **Click-and-drag multi-day swaths.** Click any day to read it, or press and drag across an entire week or month on the heatmap to stream the full multi-day conversation chronologically with date dividers and pagination.
- **Right-edge 24-hour scrubber.** A vertical `00:00`–`23:00` activity histogram sits beside the transcript so you can jump straight to the exact hour a conversation spiked.
- **Instant full-text Search &amp; Hit Map.** Powered by SQLite FTS5 across both message bodies and attachment filenames (`~24 ms` across 100,000 messages). Typing a query turns the heatmap into an amber-and-cyan **Search Hit Map** — scoped to one person or across **All Chats** — with structured filters (`has:file`, `has:link`, `from:me`) and one-click **Jump to context →**.
- **Month-grouped Media, Files &amp; Links.** Browse every photo, PDF, spreadsheet, and shared URL by month, cross-filter by clicking or dragging dates on the heatmap, and click **View in chat** to jump straight to the surrounding conversation.
- **Merge across machines and formats.** Pull directly from your local Signal Desktop installation (read-only snapshot — Signal's live database is never touched or locked) or import Signal's native `main.jsonl` chat exports, multi-format exported folders (`.jsonl`, `.json`, `.md`, `.html`, `.txt`), plaintext SQLite dumps, or portable `.cuimhne` bundles. Overlapping histories deduplicate automatically wherever sources expose the same conversation identifier (ACI/UUID, phone number, or matching group/contact name).
- **Encrypted at rest, zero network sockets.** Everything lives in Cuimhne's own SQLCipher AES-256 database and content-addressed `AES-256-GCM` attachment store, unlocked by an optional Argon2id passphrase or your OS keyring. Zero cloud sync, zero telemetry, zero local HTTP ports — plus optional once-daily GitHub release update checks (SHA-256 verified, easy one-click opt-out).
- **Export on your terms.** Export any contact, date range, or your full archive to an encrypted `.cuimhne` bundle, self-contained offline HTML + Media, Markdown + Media, or versioned JSON.

---

## Screenshots

**Drag across a swath of days.** Click and drag directly on the heatmap to pull an entire multi-day stretch into the transcript with date dividers, aggregated hourly activity, and a live text/message summary.

![Dragging across an 11-day swath on the heatmap to read a multi-day transcript](docs/images/08-drag-range-transcript.png)

**Search Mode &amp; Hit Map.** Non-matching days dim while matching days glow amber and cyan. Combine keywords with `has:file`, `has:link`, or `from:me` and jump straight into context.

![Search Hit Map with keyword highlights and attachment chips](docs/images/02-search-hit-map.png)

**All Chats global search.** Select **All Chats** to light up matches across every contact and group simultaneously.

![Global search across all chats](docs/images/07-global-search.png)

**Media, Files &amp; Links.** Month-grouped attachments with safe local previews and heatmap date cross-filtering.

![Month-grouped Media and Files gallery](docs/images/03-media-files.png)

**Data Sources &amp; Signal Sync.** Auto-detects Signal Desktop on Windows (DPAPI), macOS (Keychain), and Linux (`libsecret`/`kwallet`), syncs read-only, imports native `main.jsonl` or multi-format exports, and lets you remove any source cleanly.

![Data Sources and Signal Sync modal](docs/images/04-data-sources-sync.png)

**Encrypted Vault Unlock &amp; Scoped Export.** Protect your archive with an optional passphrase (Argon2id) or OS keyring, and export scoped chats to `.cuimhne`, HTML, Markdown, or JSON.

| Vault Unlock | Scoped Export |
|---|---|
| ![Vault Unlock screen](docs/images/05-vault-unlock.png) | ![Export from Archive modal](docs/images/06-export-modal.png) |

---

## Install

Download the latest release for your OS from **[GitHub Releases](https://github.com/crueber/cuimhne/releases/latest)**:

| Platform | Download | First launch |
|---|---|---|
| **Windows (amd64)** | `cuimhne-*-windows-amd64.zip` | Unzip and run `cuimhne.exe`. If SmartScreen appears, choose **More info → Run anyway** (unsigned build; uses built-in Windows WebView2). |
| **macOS (Apple Silicon)** | `cuimhne-*-macos-arm64.zip` | Unzip and move `Cuimhne.app` to Applications. Open `Cuimhne.app`; if Gatekeeper prompts, choose **System Settings → Privacy & Security → Open Anyway** (or run `xattr -dr com.apple.quarantine Cuimhne.app`). |
| **Linux (amd64)** | `cuimhne-*-linux-amd64.tar.gz` | Extract and run `./cuimhne`. Requires GTK 3 / WebKitGTK 4.1 (Ubuntu 24.04, Debian 13, or newer) and a Secret Service keyring (GNOME Keyring or KWallet) for Signal sync or keyring mode. |

Every release ships with `SHA256SUMS.txt` so you can verify your download before launching.

---

## Getting Started

1. **Create your encrypted archive.** Choose a name (e.g., *Personal Archive*). Set a passphrase to require typing it on launch (Argon2id), or leave it blank to store the key in your OS keyring.
2. **Bring in your Signal history.** Click **Sync** in the bottom-left sidebar:
   - Click **Sync Now** to snapshot and import your local Signal Desktop database (read-only — you don't even have to close Signal).
   - Click **+ Import Signal Export Folder** to merge a native Signal chat export (`main.jsonl` + `files/`) or exported folders from other machines. Duplicates are automatically skipped.
3. **Explore.** Pick a contact or **All Chats**, click or drag across days on the 52-week heatmap, scrub hours on the right edge, or press `/` to search across years of history.

### Keyboard Shortcuts

| Key | Action |
|---|---|
| `/` | Focus the search bar |
| `Esc` | Close active modal, or clear the current search |
| `Ctrl+B` / `⌘B` | Collapse or expand the left sidebar (responsive down to 800px width) |
| `←` `→` `↑` `↓` | Navigate day cells on the 52-week heatmap |
| `Click + Drag` / `Shift+Click` | Select a multi-day swath directly into the transcript or media gallery |

---

## Privacy &amp; Security

- **Local-first & zero ports:** Cuimhne communicates solely over in-process Wails IPC under a strict `connect-src 'none'` CSP and opens no local HTTP server ports. Your chat data and keys never leave your machine; the only outbound connection is an optional once-daily allow-listed HTTPS check to GitHub Releases (`crueber/cuimhne`) for app updates (SHA-256 verified before install, opt-out anytime in **Sync → Automatic Updates**).
- **Two-tier at-rest encryption:** An Argon2id passphrase (64 MiB, `t=3, p=4`, bounded &amp; authenticated in AAD) or OS-keyring KEK wraps a random 32-byte Master Key (`AES-256-GCM`). HKDF-SHA256 derives separate subkeys for `cuimhne.db` (SQLCipher AES-256), encrypted attachment contents, and HMAC-keyed blob paths (`blobs/<hmac[:2]>/<hmac>.enc`) so shared `.cuimhne` bundles never leak plaintext content hashes. Plaintext keys are never written to disk and are zeroed in memory on lock or exit.
- **Signal Desktop is strictly read-only:** Live sync copies `sql/db.sqlite` (+ `-wal`/`-shm`) to a private `0700` temporary snapshot and cleans up immediately afterward.
- **Untrusted content isolation &amp; export hygiene:** Message bodies, contact names, and attachment filenames are rendered exclusively through DOM text nodes (zero raw HTML injection). Exported conversation and `media/` filenames strip raw phone numbers, emails, and UUIDs automatically, Markdown exports neutralize inline and reference-style remote images, and HTML/Markdown/JSON plaintext exports offer an opt-in **Redact PII** toggle (off by default) to pseudonymize contacts and scrub phone numbers, emails, and IDs.

---

## Building from Source

Requires Go (version pinned in `go.mod`), a C compiler (`gcc` / `clang` / MinGW) for CGo SQLCipher, and Node.js 22+ for the Vanilla JS Vite build.

```sh
npm --prefix frontend ci
make check    # Format check, go vet, JS & Go unit tests, and repo-check
make build    # Build frontend bundle + native bin/cuimhne
make dev      # Launch Cuimhne locally
```

## Documentation &amp; License

- [Architecture](docs/ARCHITECTURE.md) — System boundaries, trust model, and public contracts
- [Schema &amp; Encryption](docs/SCHEMA-AND-ENCRYPTION.md) — Key hierarchy and SQLCipher + FTS5 schema
- [Operations](docs/OPERATIONS.md) — Default vault locations, backups, restores, and index rebuilds
- [Security Policy](SECURITY.md) — Threat model and vulnerability reporting

Licensed under the [MIT License](LICENSE). Signal is a trademark of Signal Technology Foundation; Cuimhne is an independent local-first project and is not affiliated with or endorsed by Signal.
