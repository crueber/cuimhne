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

# 1. Extract full-bleed opaque macOS master and tight squircle web/Windows/Linux master from docs/images/logo.jpeg:
#    - mac_master (1024x1024 opaque full-bleed): fills 100% of the canvas with the dark-slate interior
#      and enlarged shield (zero transparent outer padding so macOS Tahoe / Sequoia applies its native
#      squircle mask directly instead of shrinking the icon into a gray/white squircle frame).
#    - tight_master (1024x1024 RGBA): tight ~98% squircle framing for Windows .ico, Linux, README, and web.
python3 - "$SRC" "$WORK/mac_master.png" "$WORK/tight_master.png" "$ROOT/build/windows/icon.ico" <<'PY'
import io, os, struct, sys
from collections import deque
from PIL import Image, ImageDraw, ImageFilter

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
squircle_img = img.copy()
squircle_img.putalpha(mask)

# Tight-framed 1024x1024 RGBA squircle (~1% margin) for Windows, Linux, README, and web.
bbox = squircle_img.getbbox()
cropped = squircle_img.crop(bbox)
target = 1004
cropped_resized = cropped.resize((target, target), Image.Resampling.LANCZOS)
tight_img = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
pad = (1024 - target) // 2
tight_img.paste(cropped_resized, (pad, pad), cropped_resized)
tight_img.save(tight_out, format="PNG", optimize=True)

# Full-bleed opaque 1024x1024 macOS master: extract the blue/cyan shield cleanly from the
# interior of logo.jpeg and center it on an opaque dark-slate vertical gradient matching the
# logo interior so macOS applies its native full-size squircle mask with zero outer framing.
inner_rgb = img.convert("RGB")
ipx = inner_rgb.load()
sx0, sy0, sx1, sy1 = w, h, 0, 0
# Restrict shield scan to interior region (well inside the silver rim).
margin = int(w * 0.22)
for y in range(margin, h - margin):
    for x in range(margin, w - margin):
        r, g, b = ipx[x, y]
        # Shield pixels have strong blue/cyan chroma compared to the dark-slate interior (~21,28,38).
        if b - r > 22 or g - r > 22 or lum(r, g, b) > 55:
            if x < sx0: sx0 = x
            if y < sy0: sy0 = y
            if x > sx1: sx1 = x
            if y > sy1: sy1 = y

# Include a small dark-slate feather margin around the shield crop, then blend seamlessly onto
# a full-bleed 1024x1024 opaque dark-slate canvas matching the sampled interior tone.
crop_pad = 16
cx0, cy0 = max(margin, sx0 - crop_pad), max(margin, sy0 - crop_pad)
cx1, cy1 = min(w - margin, sx1 + crop_pad), min(h - margin, sy1 + crop_pad)
shield_crop = img.crop((cx0, cy0, cx1, cy1))

# Flood-fill the dark-slate pixels outside the shield in shield_crop to transparent so there is
# zero rectangular seam when composited onto the full-bleed 1024x1024 opaque dark-slate backdrop.
sw, sh = shield_crop.size
scpx = shield_crop.load()
s_vis = [[False] * sw for _ in range(sh)]
s_bg = [[False] * sw for _ in range(sh)]
sq = deque()
for x in range(sw):
    for sy in (0, sh - 1):
        if not s_vis[sy][x]:
            s_vis[sy][x] = True
            sq.append((x, sy))
for y in range(sh):
    for sx in (0, sw - 1):
        if not s_vis[y][sx]:
            s_vis[y][sx] = True
            sq.append((sx, y))
while sq:
    x, y = sq.popleft()
    r, g, b, _ = scpx[x, y]
    if lum(r, g, b) < 48 and (b - r) < 24 and (g - r) < 24:
        s_bg[y][x] = True
        for nx, ny in ((x + 1, y), (x - 1, y), (x, y + 1), (x, y - 1)):
            if 0 <= nx < sw and 0 <= ny < sh and not s_vis[ny][nx]:
                s_vis[ny][nx] = True
                sq.append((nx, ny))

smask = Image.new("L", (sw, sh), 255)
smp = smask.load()
for y in range(sh):
    for x in range(sw):
        if s_bg[y][x]:
            smp[x, y] = 0
smask = smask.filter(ImageFilter.GaussianBlur(radius=0.8))

# Smooth full-bleed opaque dark-slate gradient matching logo.jpeg interior (#161E2B -> #0F141E).
mac_img = Image.new("RGBA", (1024, 1024), (20, 27, 38, 255))
mpx = mac_img.load()
for y in range(1024):
    t = y / 1023.0
    rr = int(round(24 - 10 * t))
    gg = int(round(32 - 13 * t))
    bb = int(round(44 - 16 * t))
    for x in range(1024):
        mpx[x, y] = (rr, gg, bb, 255)

# Scale shield proportionally to ~70% of the full 1024x1024 icon canvas.
max_dim = max(sw, sh)
scale = 720.0 / max_dim
nw, nh = int(round(sw * scale)), int(round(sh * scale))
shield_resized = shield_crop.resize((nw, nh), Image.Resampling.LANCZOS)
smask_resized = smask.resize((nw, nh), Image.Resampling.LANCZOS)
mac_img.paste(shield_resized, ((1024 - nw) // 2, (1024 - nh) // 2), smask_resized)
mac_img.convert("RGB").save(mac_out, format="PNG", optimize=True)

# Multi-resolution Windows .ico (PNG frames for 16, 32, 48, 64, 128, 256).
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
