#!/usr/bin/env bash
# Rebuild the Vitro app icon, its per-size exports, the brand PNGs and the macOS
# .icns from design/app-icon/src. Vitro's CLI (MIT, v0.2.6) is macOS-only.
#
# Usage: design/app-icon/build.sh
# Env:   VITRO=/path/to/vitro   (default probed: /Applications/Vitro.app/...,
#                                /Volumes/Vitro/Vitro.app/...)
#
# Outputs:
#   design/app-icon/keel.icon               (committed Icon Composer document)
#   web/icon.png                            1024 squircle, 8-bit sRGB RGBA
#   web/assets/brand/keel-app-{16,24,32,512,1024}.png
#   web/assets/brand/keel.icns              macOS icns (10 representations)
#   site/docs/public/favicon-32.png, apple-touch-icon.png
#   web/assets/brand/manifest.json          (via scripts/keel-brand.mjs)
# It does NOT regenerate cmd/keel/rsrc_windows_amd64.syso; run
# `go run ./scripts/gen-win-icon` after this script (see design/app-icon/README.md).
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
src="$root/design/app-icon/src"
icon="$root/design/app-icon/keel.icon"
srgb_profile="/System/Library/ColorSync/Profiles/sRGB Profile.icc"

vitro="${VITRO:-}"
if [ -z "$vitro" ]; then
  for candidate in \
    /Applications/Vitro.app/Contents/Resources/vitro \
    /Volumes/Vitro/Vitro.app/Contents/Resources/vitro; do
    if [ -x "$candidate" ]; then vitro="$candidate"; break; fi
  done
fi
if [ ! -x "$vitro" ]; then
  echo "build.sh: Vitro's vitro CLI not found; set VITRO=/path/to/vitro" >&2
  exit 1
fi
if [ ! -f "$srgb_profile" ]; then
  echo "build.sh: missing $srgb_profile" >&2
  exit 1
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cp "$src/keel-spine.svg" "$src/keel-ribs.svg" "$work/"

# 1. Icon Composer document: groups top-to-bottom, materials, Dark spine fill.
"$vitro" new "$work/Keel.icon" \
  --group Spine="$work/keel-spine.svg" \
  --group Ribs="$work/keel-ribs.svg" \
  --background "linear:#1B6A56,#07241E" --platform macos,ios
"$vitro" set "$work/Keel.icon" --layer Spine/keel-spine fill=system-light --in-place
"$vitro" fix strokes "$work/Keel.icon"
"$vitro" set "$work/Keel Fixed.icon" --group Spine translucency=0.15 shadow=neutral:0.45 --in-place
"$vitro" set "$work/Keel Fixed.icon" --group Ribs translucency=0.2 shadow=neutral:0.55 --in-place
"$vitro" set "$work/Keel Fixed.icon" --appearance dark --layer Spine/keel-spine fill=#EFFFF8 --in-place
"$vitro" check --strict "$work/Keel Fixed.icon"

rm -rf "$icon"
cp -R "$work/Keel Fixed.icon" "$icon"

# 2. Exports: Default appearance at every size + a dedicated 24 px render.
mkdir -p "$work/sizes" "$work/size24" "$work/touch" "$work/iconset.iconset"
"$vitro" export iconset "$icon" --appearance default --sizes all -o "$work/sizes" >/dev/null
"$vitro" export iconset "$icon" --appearance default --sizes 24 -o "$work/size24" >/dev/null
# Apple touch icon is full-bleed on purpose: iOS applies its own mask.
"$vitro" export iconset "$icon" --appearance default --sizes 180 --no-shape -o "$work/touch" >/dev/null

# 3. Normalise to 8-bit sRGB RGBA with embedded sRGB profile (browser/Go/Rust safe).
to_srgb() { sips --matchTo "$srgb_profile" -s format png "$1" --out "$2" >/dev/null; }

brand="$root/web/assets/brand"
mkdir -p "$brand" "$root/site/docs/public"
to_srgb "$work/sizes/keel-Default-1024.png" "$root/web/icon.png"
cp "$root/web/icon.png" "$brand/keel-app-1024.png"
to_srgb "$work/sizes/keel-Default-Mac-512@1x.png" "$brand/keel-app-512.png"
to_srgb "$work/sizes/keel-Default-Mac-32@1x.png" "$brand/keel-app-32.png"
to_srgb "$work/size24/keel-Default-24px.png" "$brand/keel-app-24.png"
to_srgb "$work/sizes/keel-Default-Mac-16@1x.png" "$brand/keel-app-16.png"
to_srgb "$work/sizes/keel-Default-Mac-32@1x.png" "$root/site/docs/public/favicon-32.png"
to_srgb "$work/touch/keel-Default-180px.png" "$root/site/docs/public/apple-touch-icon.png"

# 4. macOS .icns from the same Default renders, all ten reps 8-bit sRGB.
for pair in \
  16:Mac-16@1x:16x16 \
  32:Mac-16@2x:16x16@2x \
  32:Mac-32@1x:32x32 \
  64:Mac-32@2x:32x32@2x \
  128:Mac-128@1x:128x128 \
  256:Mac-128@2x:128x128@2x \
  256:Mac-256@1x:256x256 \
  512:Mac-256@2x:256x256@2x \
  512:Mac-512@1x:512x512 \
  1024:Mac-512@2x:512x512@2x; do
  rest="${pair#*:}"; src_name="${rest%%:*}"; slot="${pair##*:}"
  to_srgb "$work/sizes/keel-Default-$src_name.png" "$work/iconset.iconset/icon_$slot.png"
done
iconutil -c icns "$work/iconset.iconset" -o "$brand/keel.icns"

# 5. Flat vector marks, tray template, flat vector tile and manifest hashes.
node "$root/scripts/keel-brand.mjs"

echo "built $icon, web/icon.png, brand PNGs, keel.icns, site favicons and manifest"
echo "next: go run ./scripts/gen-win-icon"
