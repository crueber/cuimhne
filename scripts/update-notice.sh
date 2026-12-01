#!/usr/bin/env bash
# update-notice.sh - generate NOTICE from the real Go module graph + build toolchain.
set -Eeuo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

python3 - <<'PY'
import json, subprocess

# Direct dependencies with curated license + purpose (matches go.mod direct require)
direct_meta = {
    "github.com/wailsapp/wails/v2": ("MIT", "Desktop native WebView & IPC framework"),
    "github.com/tbvdm/sigtop": ("ISC", "Signal Desktop decryption and embedded SQLCipher amalgamation"),
    "github.com/zalando/go-keyring": ("MIT", "Cross-platform OS credential store integration"),
    "github.com/oklog/ulid/v2": ("Apache-2.0", "Lexicographically sortable ULID identifiers"),
    "golang.org/x/crypto": ("BSD-3-Clause", "Argon2id key derivation and HKDF-SHA256"),
}

raw = subprocess.check_output(["go", "list", "-m", "-json", "all"], text=True)
dec = json.JSONDecoder()
mods = []
idx = 0
while idx < len(raw):
    while idx < len(raw) and raw[idx].isspace():
        idx += 1
    if idx >= len(raw):
        break
    obj, idx = dec.raw_decode(raw, idx)
    if obj.get("Main"):
        continue
    mods.append(obj)

direct = [m for m in mods if not m.get("Indirect")]
indirect = [m for m in mods if m.get("Indirect")]

lines = [
    "# Third-Party Notices",
    "",
    "Cuimhne incorporates or links against the following open-source software.",
    "This file is generated from `go.mod` via `make notice` (`scripts/update-notice.sh`).",
    "",
    "## Embedded C Libraries & Build Tools",
    "",
    "- **SQLCipher Community Edition** (via `github.com/tbvdm/sigtop`) — BSD-3-Clause License — https://github.com/sqlcipher/sqlcipher",
    "- **SQLite** (embedded via SQLCipher amalgamation) — Public Domain — https://sqlite.org",
    "- **Vite** (build-time Vanilla JS bundler, `frontend/package-lock.json`) — MIT License — https://github.com/vitejs/vite",
    "",
    f"## Direct Go Modules ({len(direct)})",
    "",
]
for m in sorted(direct, key=lambda x: x["Path"]):
    path, ver = m["Path"], m.get("Version", "")
    lic, desc = direct_meta.get(path, ("See upstream LICENSE", ""))
    lines.append(f"- `{path}` `{ver}` — {lic} — {desc}")

lines += [
    "",
    f"## Transitive Go Modules ({len(indirect)})",
    "",
]
for m in sorted(indirect, key=lambda x: x["Path"]):
    lines.append(f"- `{m['Path']}` `{m.get('Version', '')}`")

lines.append("")
with open("NOTICE", "w", encoding="utf-8") as f:
    f.write("\n".join(lines))

print(f"NOTICE generated: {len(direct)} direct + {len(indirect)} transitive Go modules")
PY
