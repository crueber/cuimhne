#!/bin/sh
# Assembles the Cuimhne GitHub Pages static marketing site (site/ + docs/images/).
#   scripts/site/build.sh [out-dir]    (default: bin/site)
set -eu
cd "$(dirname "$0")/../.."
OUT=${1:-bin/site}
rm -rf "$OUT"
mkdir -p "$OUT/img"
cp site/index.html site/site.css "$OUT/"
cp site/icon.png "$OUT/img/icon.png"
cp docs/images/*.jpg docs/images/*.png "$OUT/img/"
touch "$OUT/.nojekyll"
echo "site built: $OUT"
