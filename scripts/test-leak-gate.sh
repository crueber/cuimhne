#!/usr/bin/env bash
# test-leak-gate.sh - negative and positive tests proving scripts/check-leaks.sh catches planted leaks.
set -Eeuo pipefail

HERE=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

PRIVATE_HOST_ARG=$(printf '%s%s' 'pack' 'den')

expect_fail() {
  local name="$1"; shift
  local dir="$TMP/$name"
  mkdir -p "$dir"
  "$@" "$dir"
  if bash "$HERE/check-leaks.sh" --strict-public --private-host "$PRIVATE_HOST_ARG" "$dir" >/dev/null 2>&1; then
    echo "FAIL: check-leaks.sh did not catch planted leak: $name" >&2
    exit 1
  fi
}

plant_home()      { printf 'path=/%s/%s/Documents\n' 'Users' 'someone' > "$1/a.txt"; }
plant_winhome()   { printf 'C:\\%s\\%s\\Documents\n' 'Users' 'someone' > "$1/a.txt"; }
plant_email()     { printf 'contact=%s@%s.%s\n' 'person' 'private-corp' 'net' > "$1/a.txt"; }
plant_forge()     { printf 'host=git.%s%s.us\n' 'pack' 'den' > "$1/a.txt"; }
plant_vault()     { echo '{}' > "$1/vault.meta.json"; }
plant_bundle()    { echo 'zip' > "$1/backup.cuimhne"; }
plant_token()     { printf '%s_%s\n' 'ghp' '1234567890abcdefghij123456' > "$1/a.txt"; }
plant_self_leak() { mkdir -p "$1/scripts"; printf 'token=%s_%s\n' 'ghp' '1234567890abcdefghij123456' > "$1/scripts/check-leaks.sh"; }
plant_img_meta()  { printf '\x89PNG\r\n\x1a\n%s/%s/secret.png' '/Users' 'someone' > "$1/shot.png"; }

expect_fail home      plant_home
expect_fail winhome   plant_winhome
expect_fail email     plant_email
expect_fail forge     plant_forge
expect_fail vault     plant_vault
expect_fail bundle    plant_bundle
expect_fail token     plant_token
expect_fail self_leak plant_self_leak
expect_fail img_meta  plant_img_meta

# Positive cases: synthetic /Users/demo and scp-style public git URLs must pass
CLEAN="$TMP/clean"
mkdir -p "$CLEAN"
printf 'C:\\Users\\demo\\Documents\\Cuimhne-Exports\n' > "$CLEAN/ok.txt"
printf 'git clone git@github.com:crueber/cuimhne.git\n' > "$CLEAN/readme.md"
bash "$HERE/check-leaks.sh" --strict-public --private-host "$PRIVATE_HOST_ARG" "$CLEAN" >/dev/null

echo "test-leak-gate: ok (9 negative + 2 positive)"
