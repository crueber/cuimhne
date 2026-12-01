# Cuimhne — UI & Architecture Design Spec

**Project Name:** Cuimhne (*Irish: "memory" / "remembrance"*)  
**Date:** 2026-12-01  
**UI Concept:** Activity Atlas  
**Stack:** Go + Wails (full IPC, zero server ports), [`sigtop`](https://github.com/tbvdm/sigtop) extraction logic, encrypted SQLCipher + FTS5 + encrypted attachment store  
**Platforms:** Windows (primary), macOS, Linux

## 1. Project Goal

Build **Cuimhne**, a cross-platform, local-first desktop application for viewing, searching, and archiving Signal chat history—primarily for referring back to old conversations, finding messages from specific people, and pinpointing exact dates and times via a GitHub-style year-long activity heatmap.

Once imported, all text and attachments live inside Cuimhne's own fully encrypted managed store (with optional UI passphrase protection) and remain there until explicitly exported by the user.

The app should:
- Read exported Signal data and/or pull directly from a local Signal Desktop installation on any OS.
- Merge and deduplicate archives from multiple computers into a single unified history.
- Make person-filtering, date/time navigation, full-text search, and attachment lookup effortless.

---

## 2. Signal Desktop Storage & Extraction Notes

- **Local Database:** Signal Desktop stores messages in an **SQLCipher**-encrypted SQLite database (`sql/db.sqlite`).
- **Key Wrapping (`safeStorage`):** Since mid-2024, Signal Desktop no longer stores the SQLCipher key in plaintext in `config.json`. Instead, it stores an `encryptedKey` wrapped via Electron's `safeStorage` API:
  - **macOS:** Keychain (`Signal Safe Storage`)
  - **Windows:** DPAPI
  - **Linux:** `libsecret` / `kwallet`
- **Default Signal Desktop Paths:**
  - **macOS:** `~/Library/Application Support/Signal/`
  - **Windows:** `%APPDATA%\Signal\`
  - **Linux:** `~/.config/Signal/`
- **Go Integration (`sigtop`):** Because [`sigtop`](https://github.com/tbvdm/sigtop) is written in Go, its database-unlocking and message/attachment extraction logic can be incorporated directly into the Go backend rather than shelling out to an external CLI.

---

## 3. UI Design Specification: Activity Atlas

> **Note on Mockup Screenshots:** Save the 4 Activity Atlas mockup images from the design session into `docs/images/` using the filenames below so they render inline.

### Visual System
- **Theme:** Dark slate (`#0F1117` background, `#161B22` elevated panels, subtle `1px` borders).
- **Accents:** Signal Blue (`#3A76F0`) and Cyan for activity density; Amber-Gold for search hit highlights.
- **Typography:** Clean sans-serif UI with monospace timestamps and message counts.

### 3.1 Main View — Contacts, Heatmap & Transcript
![Activity Atlas Main View](images/01-activity-atlas-main.jpg)

- **Left Sidebar (`Chat Histories`):**
  - Instant contact/group filter input at top.
  - Contact list with avatar, display name, and total message count.
- **Top Main Panel (`52-Week Activity Heatmap`):**
  - Year selector tabs (`2024`, `2025`, `2026`) and global/local search bar.
  - GitHub-style 52-week × 7-day contribution grid weighted by **full daily text volume (characters)** using an outlier-resistant Winsorized active-day average (so days with a few very long messages glow appropriately relative to typical days), with tooltips and summary showing both text volume and message count.
  - Clicking any day cell scrolls the transcript pane directly to that date; clicking and dragging across a swath of days (or Shift+Click) highlights the selected range and streams the entire multi-day transcript chronologically with date dividers and pagination.
- **Bottom Main Panel (`Transcript` + `24h Scrubber`):**
  - Chronological message stream with date header (`TRANSCRIPT — Tuesday, Oct 14, 2026`), speaker labels, crisp message bubbles, and timestamps.
  - **Right-Edge Hourly Scrubber:** Vertical 24-hour (`00:00`–`23:00`) activity histogram for the selected day, allowing one-click jumping to specific hours when conversations spiked.

### 3.2 Search Mode & Hit Map
![Activity Atlas Search Hit Map](images/02-search-hit-map.jpg)

- **Hit-Density Heatmap:** Typing a query transforms the 52-week grid into a **Search Hit Map**—non-matching days dim to near-black while days with matches glow amber-gold/cyan based on hit count, with a summary readout (e.g., `14 matches across 5 days`).
- **Filter Chips & Query Syntax:**
  - Scope toggle between `In: <Contact>` and `All Chats`.
  - Structured filter tokens: `has:file`, `has:link`, `from:me`, date range (`2024–2026`).
- **Search Results List:**
  - Indexed via **SQLite FTS5** (message bodies + attachment filenames).
  - Results grouped by date header with highlighted keyword matches, attachment chips, and a **`Jump to context →`** action that opens the full chronological transcript at that exact message.

### 3.3 Media, Files & Links View
![Activity Atlas Media and Files](images/03-media-files.jpg)

- **Segmented Tabs:** `Transcript` | `Media & Files` | `Links` directly below the heatmap.
- **Month-Grouped Gallery:** Shared images, PDFs, spreadsheets, and documents grouped under month headers (`October 2026`, `August 2026`) with thumbnails, filenames, file sizes, and dates.
- **Heatmap Cross-Filtering:** Clicking a day or dragging a range on the top heatmap filters the gallery to that timeframe.
- **View in Chat:** Hovering any attachment card exposes a **`View in chat`** action to jump directly to the surrounding conversation.

### 3.4 Data Sources & Signal Sync Modal
![Activity Atlas Data Sources and Sync](images/04-data-sources-sync.jpg)

- **Local Signal Desktop Card:**
  - Auto-detects the OS-specific Signal Desktop path and OS keychain/safeStorage unlock status.
  - One-click **`Sync Now`** button to incrementally pull new messages and attachments via embedded `sigtop` logic.
- **Loaded Archives & Multi-Machine Merge:**
  - Lists imported archives from other machines (e.g., `MacBook Pro — 48,120 msgs`, `Old Linux Desktop — 19,405 msgs`).
  - Dropzone (`+ Import Exported Folder / SQLite`) to ingest additional exports.
  - Deduplication by `(sender_id, sent_timestamp, body_hash)` ensures overlapping backups merge cleanly without duplicate messages.

### 3.5 Vault Lock / Unlock Screen
![Cuimhne Vault Unlock Screen](images/05-vault-unlock.jpg)

- **Archive Selector:** Displays the active encrypted archive (`Personal Archive (cuimhne.db)`) and message count, with a quick link to create or open another archive.
- **Passphrase Unlock:** Derives the Key-Encrypting Key via Argon2id over Wails IPC and unwraps the archive Master Key before SQLCipher or any blob is touched (see `docs/SCHEMA-AND-ENCRYPTION.md`).

### 3.6 Export from Archive Modal
![Cuimhne Export Modal](images/06-export-modal.jpg)

- **Scope:** Export `All Chats`, a specific contact, or a custom date range.
- **Formats:** `Encrypted Cuimhne Bundle (.cuimhne)` for portable encrypted backups, plus `Readable HTML + Media`, `Markdown + Media`, and `JSON` for human or external consumption.
- **Attachments & Destination:** Toggle to include decrypted attachments with live size estimate, plus native OS folder picker over Wails IPC.

### 3.7 All-Chats Global Search View
![Activity Atlas All Chats Global Search](images/07-global-search.jpg)

- **All Chats Scope:** Selecting `All Chats` at the top of the left sidebar aggregates the 52-week Hit Map across every contact and group simultaneously (e.g., `9 matches across 4 contacts, 6 days`).
- **Cross-Contact Results:** Results are grouped by contact + date with highlighted FTS5 snippets and a **`Jump to context →`** action that opens that contact's transcript at the exact message.

