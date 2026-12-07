#!/usr/bin/env bash
# Generates standardized GitHub Release notes for a given tag from CHANGELOG.md.
# Usage: bash scripts/render-release-notes.sh <tag> [changelog_path]
set -euo pipefail

TAG="${1:-}"
CHANGELOG="${2:-CHANGELOG.md}"

if [ -z "$TAG" ]; then
  echo "usage: $0 <tag> [changelog_path]" >&2
  exit 2
fi

CHANGES=""
if [ -f "$CHANGELOG" ]; then
  CHANGES=$(awk -v tag="$TAG" '
    index($0, "## [" tag "]") == 1 { in_sec = 1; next }
    in_sec && /^## / { exit }
    in_sec { print }
  ' "$CHANGELOG" | sed -e '/./,$!d' -e :a -e '/^\n*$/{$d;N;ba' -e '}')
fi

cat <<EOF
Cross-platform local-first desktop builds of **Cuimhne** for Windows (amd64), macOS (Apple Silicon \`.app\`), and Linux (amd64).

### Highlights
- **52-week text-volume Activity Atlas:** Winsorized text-volume heatmaps, click-and-drag multi-day transcript swaths, and a right-edge 24-hour hourly scrubber.
- **Instant encrypted search & Hit Map:** Local SQLite FTS5 across message bodies and attachment filenames, with structured filters (\`has:file\`, \`has:link\`, \`from:me\`) and **All Chats** global search.
- **Read-only Signal Desktop sync & multi-format import:** Snapshots Signal Desktop without locking its database, imports Signal \`main.jsonl\` / exported folders / \`.cuimhne\` bundles, and deduplicates across machines.
- **Encrypted at rest, local-first:** SQLCipher AES-256 database + content-addressed \`AES-256-GCM\` blobs (Argon2id passphrase or OS keyring), zero cloud sync, zero local HTTP ports, and optional daily SHA-256-verified GitHub update checks (one-click opt-out).
- **Scoped exports:** Export any contact, date range, or full archive to encrypted \`.cuimhne\`, self-contained offline HTML + Media, Markdown + Media, or JSON (with optional PII redaction).
EOF

if [ -n "$CHANGES" ]; then
  printf '\n### What'\''s changed in %s\n\n%s\n' "$TAG" "$CHANGES"
fi

cat <<'EOF'

### Verification
Verify downloads against `SHA256SUMS.txt` and GitHub SLSA build provenance:
```sh
gh attestation verify cuimhne-*.zip --owner crueber
```

### First launch notes (unsigned builds — no Apple notarization / Windows Authenticode cert yet)
- **macOS (Apple Silicon):** Unzip and move `Cuimhne.app` to Applications. Open `Cuimhne.app`; if Gatekeeper prompts, choose **System Settings → Privacy & Security → Open Anyway** (or run `xattr -dr com.apple.quarantine Cuimhne.app`).
- **Windows (amd64):** Unzip and run `cuimhne.exe`. If SmartScreen appears, choose **More info → Run anyway** (uses built-in Windows WebView2).
- **Linux (amd64):** Extract and run `./cuimhne` (requires GTK 3 / WebKitGTK 4.1 on Ubuntu 24.04, Debian 13 or newer, plus Secret Service / KWallet for Signal sync or keyring mode).
EOF
