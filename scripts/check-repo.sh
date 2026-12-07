#!/usr/bin/env bash
# Verifies the repository still has the baseline files, sane workflows, and invariants.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

status=0
fail() { echo "FAIL: $*" >&2; status=1; }
need() { [ -s "$1" ] || fail "missing or empty: $1"; }

for f in README.md AGENTS.md CONTRIBUTING.md SECURITY.md LICENSE CODE_OF_CONDUCT.md NOTICE .env.example Makefile docs/ARCHITECTURE.md docs/OPERATIONS.md; do
  need "$f"
done

grep -q "MIT License" LICENSE || fail "LICENSE is not the MIT text"

# Verify .gitignore covers every vault, export, log, and Signal artifact pattern.
for pat in '\.env' '\.env\.\*' '/exports/' '\.opencode/' '\*\.db' '\*\.sqlite' '\*\.sqlite-wal' '\*\.sqlite-shm' '\*\.cuimhne' '\*\.jsonl' '\*\.log' '\*\.bak-\*' 'vault\.meta\.json' 'blobs/' 'attachments\.noindex/'; do
  grep -qE "^${pat}$" .gitignore || fail ".gitignore missing safety pattern: $pat"
done

# Verify workflows declare required keys, pin actions by 40-char SHA, and call existing Makefile targets.
for f in .github/workflows/*.yml .forgejo/workflows/*.yml scripts/publish/*.yml; do
  [ -e "$f" ] || continue
  grep -q "^jobs:" "$f" || fail "$f has no jobs:"
  for key in runs-on timeout-minutes steps; do
    grep -q "^[[:space:]]*$key:" "$f" || fail "$f has no $key:"
  done
  # Check every uses: is pinned by 40-char commit SHA.
  while IFS= read -r uline; do
    [ -z "$uline" ] && continue
    echo "$uline" | grep -qE '@[0-9a-f]{40}\b' || fail "$f has unpinned action: $uline"
  done < <(grep -E '^[[:space:]]*-?[[:space:]]*uses:' "$f" || true)
  # Check all make <target> invocations (both single-line run: and multi-line run: | blocks).
  while IFS= read -r target; do
    [ -z "$target" ] && continue
    grep -q "^${target}:" Makefile || fail "$f calls 'make $target' which is not in Makefile"
  done < <(grep -oE '\bmake[[:space:]]+[a-zA-Z0-9_-]+' "$f" | awk '{print $2}' | sort -u || true)
done

# Verify Go production code never binds an HTTP server or opens network listeners.
if [ -d cmd ] || [ -d internal ]; then
  if grep -rnE 'http\.ListenAndServe|net\.Listen\(' cmd internal 2>/dev/null | grep -v '_test\.go:'; then
    fail "forbidden network listener found in production Go code (Wails IPC only)"
  fi
fi
if [ -f cmd/cuimhne/main.go ]; then
  grep -q 'app\.NewIPCFacade(' cmd/cuimhne/main.go || fail "cmd/cuimhne/main.go must bind app.NewIPCFacade, not raw *app.App"
fi

# Verify direct Go dependency count stays within confirmed budget (<= 12); fail closed if go list fails.
if [ -f go.mod ]; then
  if ! deps_out=$(go list -m -f '{{if and (not .Main) (not .Indirect)}}{{.Path}}{{end}}' all); then
    fail "go list -m failed while verifying dependency budget"
  else
    direct_deps=$(printf '%s\n' "$deps_out" | grep -c . || true)
    if [ "$direct_deps" -gt 12 ]; then
      fail "direct Go dependency count ($direct_deps) exceeds budget (12)"
    fi
  fi
fi

# Verify no TypeScript files exist in frontend (Vanilla JS policy).
if [ -d frontend/src ]; then
  if find frontend/src -type f \( -name '*.ts' -o -name '*.tsx' \) | grep -q .; then
    fail "TypeScript files found under frontend/src (Vanilla JS policy)"
  fi
  # Enforce the no-XSS frontend invariant: zero innerHTML/outerHTML/eval/srcdoc in frontend/src.
  if grep -rnE '\.(innerHTML|outerHTML|insertAdjacentHTML)\b|\beval\s*\(|new Function\s*\(|\bsrcdoc\b' frontend/src 2>/dev/null; then
    fail "forbidden raw-HTML/eval sink found in frontend/src (no-XSS invariant)"
  fi
fi

# Verify repository metadata does not embed personal email addresses.
if [ -f wails.json ]; then
  if grep -qE '"email"[[:space:]]*:[[:space:]]*"[^"]+@' wails.json; then
    fail "email address found in wails.json (remove author.email)"
  fi
fi

# Verify cross-platform app/installer icons exist and are wired into release packaging.
for f in build/appicon.png build/darwin/iconfile.icns build/windows/icon.ico build/windows/cuimhne.rc build/linux/cuimhne.desktop cmd/cuimhne/icon.png site/icon.png frontend/public/favicon.png; do
  need "$f"
done
for wf in .github/workflows/release.yml scripts/publish/release.yml; do
  [ -e "$wf" ] || continue
  for asset in iconfile.icns cuimhne.rc cuimhne.desktop attest-build-provenance goreleaser-cross-toolchains rcodesign CodeResources "shell: bash" "-buildvcs=false" "GH_REPO" "render-release-notes.sh"; do
    grep -q -- "$asset" "$wf" || fail "$wf does not include $asset"
  done
done
need scripts/render-release-notes.sh
NOTES_OUT=$(bash scripts/render-release-notes.sh v0.1.7 CHANGELOG.md)
if ! printf '%s\n' "$NOTES_OUT" | grep -q '### Highlights'; then
  fail "scripts/render-release-notes.sh did not produce Highlights section"
fi
for wf in .github/workflows/*.yml scripts/publish/*.yml; do
  [ -e "$wf" ] || continue
  if grep -q 'macos-latest' "$wf"; then
    fail "$wf must not require a GitHub macos-latest runner (use Linux osxcross + rcodesign)"
  fi
done

# Pin Linux runners: ubuntu-latest rolls onto new Ubuntu images that no longer ship WebKitGTK 4.0.
# GitHub and the publish templates build Wails against WebKitGTK 4.1; Forgejo keeps its 4.0 runner.
for wf in .github/workflows/*.yml scripts/publish/*.yml; do
  [ -e "$wf" ] || continue
  if grep -q 'ubuntu-latest' "$wf"; then
    fail "$wf must pin a Linux runner image (ubuntu-24.04), not ubuntu-latest"
  fi
  if grep -q 'libwebkit2gtk-4.0-dev' "$wf"; then
    fail "$wf must use libwebkit2gtk-4.1-dev (WebKitGTK 4.0 is gone from current images)"
  fi
done

# Verify Forgejo CI installs Go and Wails Linux desktop dev headers on its node:20-bookworm runner.
if [ -f .forgejo/workflows/ci.yml ]; then
  for dep in "go.dev/dl/" "libwebkit2gtk-4.0-dev" "libsecret-1-dev"; do
    grep -q "$dep" .forgejo/workflows/ci.yml || fail ".forgejo/workflows/ci.yml missing required toolchain setup: $dep"
  done
fi
if [ -f .forgejo/workflows/release.yml ]; then
  for dep in "x86_64-w64-mingw32-gcc" "cuimhne.rc" "cuimhne.desktop" "goreleaser-cross-toolchains" "GOOS=darwin" "GOARCH=arm64" "iconfile.icns" "macos-arm64.zip" "rcodesign" "CodeResources" "SHA256SUMS.txt" "JSON.parse" "DELETE"; do
    grep -q "$dep" .forgejo/workflows/release.yml || fail ".forgejo/workflows/release.yml missing required cross-release step: $dep"
  done
  if grep -q 'sed.*\"id\"' .forgejo/workflows/release.yml; then
    fail ".forgejo/workflows/release.yml must not parse JSON release id with greedy sed"
  fi
fi
grep -q 'CGO_LDFLAGS := -lm' Makefile || fail "Makefile must link -lm on Linux for SQLite FTS5 BM25"
grep -q 'webkit2_41' Makefile || fail "Makefile must pass the Wails webkit2_41 tag when WebKitGTK 4.1 is installed"

# Verify SCHEMA-AND-ENCRYPTION.md does not contradict HMAC-keyed blob paths.
if [ -f docs/SCHEMA-AND-ENCRYPTION.md ]; then
  if grep -q 'blobs/<sha256\[:2\]>' docs/SCHEMA-AND-ENCRYPTION.md; then
    fail "docs/SCHEMA-AND-ENCRYPTION.md still contains legacy unkeyed blobs/<sha256[:2]> path"
  fi
fi

# Run tracked-file PII/secret/artifact leak check + negative leak-gate self-test.
bash scripts/check-leaks.sh || fail "tracked-file leak check failed"
bash scripts/test-leak-gate.sh || fail "leak-gate negative tests failed"

if [ "$status" -eq 0 ]; then
  echo "repo-check: ok"
fi
exit "$status"
