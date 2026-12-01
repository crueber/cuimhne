#!/bin/sh
# Assembles the Cuimhne GitHub Pages static marketing site (site/ + docs/images/).
#   scripts/site/build.sh [out-dir]    (default: bin/site)
set -eu
cd "$(dirname "$0")/../.."
OUT=${1:-bin/site}
rm -rf "$OUT"
mkdir -p "$OUT/img"

# Resolve latest released semver tag from CHANGELOG.md (falling back to git tags).
LATEST_VER=$(awk '/^## \[v[0-9]+\.[0-9]+\.[0-9]+/ { sub(/^## \[/, ""); sub(/\].*$/, ""); print; exit }' CHANGELOG.md 2>/dev/null || true)
if [ -z "$LATEST_VER" ]; then
  LATEST_VER=$(git describe --tags --abbrev=0 2>/dev/null || true)
fi

sed "s/__CUIMHNE_VERSION__/${LATEST_VER}/g" site/index.html > "$OUT/index.html"
cp site/site.css site/download.js "$OUT/"
cp site/icon.png "$OUT/img/icon.png"
cp docs/images/*.png "$OUT/img/"
touch "$OUT/.nojekyll"
echo "site built: $OUT (latest=${LATEST_VER:-none})"
