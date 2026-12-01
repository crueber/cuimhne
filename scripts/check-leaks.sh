#!/usr/bin/env bash
# check-leaks.sh - scan a directory (default: git tracked files) for PII, secrets,
# real home paths, vault/Signal artifacts, image metadata leaks, and (when --private-host
# is provided in --strict-public mode) private forge references. Zero self-exemption.
set -Eeuo pipefail

STRICT_PUBLIC=0
PRIVATE_HOST="${LEAK_PRIVATE_HOST:-}"
TARGET=""
while [ $# -gt 0 ]; do
  case "$1" in
    --strict-public) STRICT_PUBLIC=1; shift ;;
    --private-host) PRIVATE_HOST="$2"; shift 2 ;;
    *) TARGET="$1"; shift ;;
  esac
done

PY=python3
if ! command -v python3 >/dev/null 2>&1 || ! python3 -c "import sys" >/dev/null 2>&1; then
  PY=python
fi
if [ -n "$TARGET" ] && command -v cygpath >/dev/null 2>&1; then
  TARGET="$(cygpath -m "$TARGET")"
fi

"$PY" - "$STRICT_PUBLIC" "$PRIVATE_HOST" "$TARGET" <<'PY'
import os, re, subprocess, sys

strict_public = sys.argv[1] == "1"
private_host = sys.argv[2].strip()
target = sys.argv[3]

if target:
    files = []
    for root, dirs, fnames in os.walk(target):
        dirs[:] = [d for d in dirs if d != ".git"]
        for fn in fnames:
            files.append(os.path.join(root, fn))
    rel = lambda p: os.path.relpath(p, target).replace("\\", "/")
else:
    files = subprocess.check_output(["git", "ls-files"], text=True).splitlines()
    rel = lambda p: p.replace("\\", "/")

# Assemble detector patterns dynamically so this script scans itself with zero self-exemption.
forbidden_ext = re.compile(
    r'(\.(db|sqlite|sqlite3|cuimhne|jsonl|enc|pem|key)|(^|/)vault\.meta\.json|(^|/)\.env(\.[^e]|$))$',
    re.I,
)
private_key_re = re.compile("-----BEGIN " + r"[A-Z ]*" + "PRIVATE KEY-----")
token_re = re.compile(
    r'\b('
    + "gh" + "p_" + r'[A-Za-z0-9]{20,}|'
    + "gh" + "o_" + r'[A-Za-z0-9]{20,}|'
    + "github_" + "pat_" + r'[A-Za-z0-9_]{20,}|'
    + "wk" + "_" + r'[a-z0-9]{16,}|'
    + "AK" + "IA" + r'[0-9A-Z]{16})\b'
)
home_path_re = re.compile(r'(?:/' + 'Users/|/' + 'home/|C:\\\\' + 'Users\\\\)([A-Za-z0-9._-]+)')
allowed_users = {"demo", "you", "alice", "user", "example", "runner", "root"}
email_re = re.compile(r'[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}')
allowed_emails = {"publish@users.noreply.github.com", "example@example.com"}
allowed_git_hosts = ("@github.com", "@gitlab.com", "@codeberg.org")
phone_re = re.compile(r'\+1\d{10}\b')
real_uuid_re = re.compile("aec8" + "63f1", re.I)
private_forge_re = re.compile(private_host, re.I) if (strict_public and private_host) else None
ascii_run_re = re.compile(rb'[\x20-\x7e]{6,}')
image_exts = (".png", ".jpg", ".jpeg", ".webp")
binary_skip_exts = (".ico", ".icns", ".woff2", ".gif")

def scan_text(rf, text, is_image_meta=False):
    found = []
    if private_key_re.search(text):
        found.append(("private_key", rf, "PRIVATE KEY block"))
    for m in token_re.finditer(text):
        found.append(("secret_token", rf, m.group(0)[:10] + "..."))
    for m in home_path_re.finditer(text):
        user = m.group(1)
        if user.lower() not in allowed_users and not user.startswith("<"):
            found.append(("home_path", rf, m.group(0)))
    for m in email_re.finditer(text):
        addr = m.group(0).lower().lstrip("-")
        if addr in allowed_emails or addr.endswith(("@example.com", "@example.org", "@2x.png", "@3x.png")):
            continue
        if addr.startswith("git@") and addr.endswith(allowed_git_hosts):
            continue
        found.append(("email", rf, addr))
    if not is_image_meta:
        for m in phone_re.finditer(text):
            num = m.group(0)
            # Allow NANP fictional 555-01xx or +1555... demo numbers
            if re.match(r'^\+1(?:555|500|800|000|\d{3}55501)', num):
                continue
            found.append(("phone", rf, num))
    if real_uuid_re.search(text):
        found.append(("sanitized_uuid_regression", rf, "sanitized-uuid-hit"))
    if private_forge_re is not None and private_forge_re.search(text):
        found.append(("private_forge_ref", rf, private_host))
    return found

hits = []
for f in files:
    if not os.path.isfile(f):
        continue
    rf = rel(f)
    if forbidden_ext.search(rf):
        hits.append(("forbidden_artifact", rf, rf))
    low_rf = rf.lower()
    if low_rf.endswith(binary_skip_exts):
        continue
    try:
        raw = open(f, "rb").read()
    except OSError:
        continue

    if low_rf.endswith(image_exts):
        # Scan printable ASCII runs (PNG tEXt/iTXt, JPEG COM/EXIF/XMP) for leaked paths/emails/secrets.
        meta_text = "\n".join(m.group(0).decode("ascii", errors="ignore") for m in ascii_run_re.finditer(raw))
        if meta_text:
            hits.extend(scan_text(rf, meta_text, is_image_meta=True))
        continue

    if b"\x00" in raw[:4096]:
        continue
    text = raw.decode("utf-8", errors="ignore")
    hits.extend(scan_text(rf, text, is_image_meta=False))

if hits:
    for kind, rf, detail in hits[:40]:
        print(f"LEAK [{kind}] {rf}: {detail}", file=sys.stderr)
    sys.exit(1)

print(f"leak-check: ok ({len(files)} files scanned, strict_public={strict_public})")
PY
