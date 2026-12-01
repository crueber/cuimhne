#!/usr/bin/env bash
# build-icons.sh - generate cross-platform desktop, installer, and web icons from docs/images/logo.jpeg.
# Requires macOS iconutil, sips, and python3 with Pillow.
set -Eeuo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
SRC="$ROOT/docs/images/logo.jpeg"

[ -s "$SRC" ] || { echo "missing source logo: $SRC" >&2; exit 1; }

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$ROOT/build/darwin" "$ROOT/build/windows" "$ROOT/build/linux" "$ROOT/cmd/cuimhne" "$ROOT/frontend/public" "$ROOT/site"

# 1. Extract transparent squircle RGBA masters from docs/images/logo.jpeg:
#    - mac_master (1024x1024): preserves Apple HIG ~820px squircle grid inside 1024px canvas
#    - tight_master (1024x1024): tighter ~94% framing for Windows .ico, Linux, README, and web
python3 - "$SRC" "$WORK/mac_master.png" "$WORK/tight_master.png" "$ROOT/build/windows/icon.ico" <<'PY'
import os, struct, sys
from collections import deque
from PIL import Image, ImageFilter

src_path, mac_out, tight_out, ico_out = sys.argv[1:5]
img = Image.open(src_path).convert("RGBA")
w, h = img.size
px = img.load()

def lum(r, g, b):
    return 0.299 * r + 0.587 * g + 0.114 * b

visited = [[False] * w for _ in range(h)]
exterior = [[False] * w for _ in range(h)]
q = deque()
for sx, sy in ((0, 0), (w - 1, 0), (0, h - 1), (w - 1, h - 1)):
    visited[sy][sx] = True
    q.append((sx, sy))

while q:
    x, y = q.popleft()
    r, g, b, _ = px[x, y]
    if lum(r, g, b) < 68:
        exterior[y][x] = True
        for nx, ny in ((x + 1, y), (x - 1, y), (x, y + 1), (x, y - 1)):
            if 0 <= nx < w and 0 <= ny < h and not visited[ny][nx]:
                visited[ny][nx] = True
                q.append((nx, ny))

mask = Image.new("L", (w, h), 255)
mp = mask.load()
for y in range(h):
    for x in range(w):
        if exterior[y][x]:
            mp[x, y] = 0

# Trim 1px JPEG transition halo and feather slightly for crisp anti-aliased edges.
mask = mask.filter(ImageFilter.MinFilter(3)).filter(ImageFilter.GaussianBlur(radius=0.8))
mac_img = img.copy()
mac_img.putalpha(mask)
mac_img.save(mac_out, format="PNG", optimize=True)

# Tight-framed 1024x1024 master (~3% transparent margin) for Windows, Linux, README, and site.
bbox = mac_img.getbbox()
cropped = mac_img.crop(bbox)
target = 960
cropped_resized = cropped.resize((target, target), Image.Resampling.LANCZOS)
tight_img = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
pad = (1024 - target) // 2
tight_img.paste(cropped_resized, (pad, pad), cropped_resized)
tight_img.save(tight_out, format="PNG", optimize=True)

# Multi-resolution Windows .ico (PNG frames for 16, 32, 48, 64, 128, 256).
import io
sizes = [16, 32, 48, 64, 128, 256]
frames = []
for s in sizes:
    frame = tight_img.resize((s, s), Image.Resampling.LANCZOS)
    buf = io.BytesIO()
    frame.save(buf, format="PNG", optimize=True)
    frames.append((s, buf.getvalue()))

header = struct.pack("<HHH", 0, 1, len(frames))
offset = 6 + 16 * len(frames)
entries = bytearray()
payload = bytearray()
for s, data in frames:
    dim = 0 if s >= 256 else s
    entries += struct.pack("<BBBBHHII", dim, dim, 0, 0, 1, 32, len(data), offset)
    payload += data
    offset += len(data)

with open(ico_out, "wb") as f:
    f.write(header)
    f.write(entries)
    f.write(payload)
PY

# 2. Write canonical PNG outputs.
cp "$WORK/mac_master.png" "$ROOT/build/appicon.png"
sips -z 256 256 "$WORK/tight_master.png" --out "$ROOT/cmd/cuimhne/icon.png" >/dev/null
sips -z 256 256 "$WORK/tight_master.png" --out "$ROOT/site/icon.png" >/dev/null
sips -z 64 64 "$WORK/tight_master.png" --out "$ROOT/frontend/public/favicon.png" >/dev/null
rm -f "$ROOT/frontend/public/favicon.svg" "$ROOT/site/icon.svg"

# 3. Compile macOS .icns with all 10 standard iconset sizes.
ICONSET="$WORK/Cuimhne.iconset"
mkdir -p "$ICONSET"
for spec in \
  "16 icon_16x16.png" \
  "32 icon_16x16@2x.png" \
  "32 icon_32x32.png" \
  "64 icon_32x32@2x.png" \
  "128 icon_128x128.png" \
  "256 icon_128x128@2x.png" \
  "256 icon_256x256.png" \
  "512 icon_256x256@2x.png" \
  "512 icon_512x512.png" \
  "1024 icon_512x512@2x.png"; do
  size=${spec%% *}
  name=${spec#* }
  sips -z "$size" "$size" "$WORK/mac_master.png" --out "$ICONSET/$name" >/dev/null
done
iconutil -c icns "$ICONSET" -o "$ROOT/build/darwin/iconfile.icns"

echo "icons generated from docs/images/logo.jpeg:"
echo "  build/appicon.png"
echo "  build/darwin/iconfile.icns"
echo "  build/windows/icon.ico"
echo "  cmd/cuimhne/icon.png"
echo "  site/icon.png"
echo "  frontend/public/favicon.png"
