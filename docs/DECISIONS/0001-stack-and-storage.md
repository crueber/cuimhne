# ADR-0001: Stack, Desktop Shell, Encrypted Storage, and Extraction

**Date:** 2026-12-01  
**Status:** Accepted

## Context

Cuimhne needs to:
1. Extract messages and attachments from Signal Desktop's SQLCipher-encrypted database (`sql/db.sqlite`) across Windows, macOS, and Linux.
2. Store and merge multi-year, multi-machine chat histories in a self-contained, encrypted local archive with fast full-text search and 52-week heatmap aggregation.
3. Present the **Activity Atlas** UI cleanly without opening local HTTP server ports or network sockets.

## Decision

- **Backend & Extraction:** **Go**, directly incorporating [`sigtop`](https://github.com/tbvdm/sigtop) extraction logic in-process.
- **Desktop Shell & Transport:** **Wails** with **full Wails IPC bindings**. No local HTTP server ports or sockets.
- **Target Platforms:** First-class support for **Windows**, **macOS**, and **Linux** (primary user on Windows; cross-platform parity required).
- **Canonical Storage & Encryption:**
  - All messages, metadata, FTS5 indexes, and attachment blobs are **copied and imported into Cuimhne's own managed database and filesystem** (independent of Signal Desktop once imported).
  - Cuimhne's managed SQLite database (**SQLCipher**) and attachment blobs are **fully encrypted at rest**.
  - **Optional UI Password Protection:** Users can protect the archive with an explicit passphrase (key derived via Argon2id). Cuimhne never writes plaintext or trivially recoverable keys next to the database.
- **Export:** Cuimhne includes first-class **export** capabilities so users can export conversations, date ranges, and attachments out of the encrypted archive on demand.
- **License & Forges:** MIT License (`LICENSE`), Forgejo (`tea`) for primary development, GitHub (`gh`) as public release mirror.

## Consequences

- Zero runtime dependency on external CLI tools, Python, Node, or local HTTP servers.
- All chat data, FTS5 indexes, and attachments remain strictly local, offline, and encrypted at rest even if Signal Desktop is uninstalled or clears old messages.
- Cross-platform CI and testing must cover Windows (DPAPI), macOS (Keychain), and Linux (`libsecret`/`kwallet`) key-unwrapping paths for Signal Desktop import, plus Wails builds for all three OSes.
