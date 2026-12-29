# Keel app icon · Vitro Liquid Glass source

Issue #702 (2026-12-29) replaces the programmatic flat app tile with an
Icon Composer document built and exported by [Vitro](https://github.com/jhao941/Vitro)
0.2.6 (MIT, macOS 27 Liquid Glass icon composer, bundled `vitro` CLI).

## Concept

**Joined Keel · Liquid Glass**: the continuous load-bearing spine and two pairs
of hull ribs from the original #228 mark, now rendered by the system's Liquid
Glass material on a deep-sea vertical gradient.

- **Spine** (`keel-spine`): `(512,140) → (512,884)`, 104 pt round stroke. Fill
  is `system-light` in Default and `#EFFFF8` in Dark so it stays bright on the
  near-black dark glass; specular automatic, translucency 15%, neutral shadow 45%.
- **Ribs** (`keel-ribs`): two mirrored pairs of cubic hull frames, 96 pt round
  stroke, `#54d2a4` (the dark brand colour of `web/theme.solid-glass.json`).
  Automatic fill, specular automatic, translucency 20%, neutral shadow 55%.
  The committed ribs layer is the outlined copy (`Assets/keel-ribs-outlined.svg`,
  produced by `vitro fix strokes`), so iOS 26 never fills the SVG strokes; the
  spine is a single straight stroke (`Assets/keel-spine.svg`, byte-identical to
  `src/keel-spine.svg`) and needs no outline.
- **Background**: `linear:#1B6A56,#07241E` top-to-bottom (deep sea). In Dark the
  system replaces the document background with its own system dark base.
- Two visible groups in every appearance (the Xcode limit is four); iOS and
  macOS share one design (`squares: shared`).

Directions considered (throwaway sketches, not committed): straight-stroke
glass-upgraded original (A), 2- and 3-pair ribcages (B/D/E/F/H), swept wishbone
(C), continuous arcs (G), and upward hooks (I/J). J's curve (readable as hull
frames *and* clean at 16 px) with the deep-sea background was chosen; the
committed result is `keel.icon`.

## Files

| Path | Role |
|---|---|
| `src/keel-spine.svg`, `src/keel-ribs.svg` | Layer artwork on the 1024 pt canvas (source strokes; same geometry as the flat marks in `scripts/keel-brand.mjs`) |
| `keel.icon/` | Committed Icon Composer document (`icon.json` + `Assets/`) |
| `build.sh` | Reproducible pipeline: `vitro new` → `set` materials/appearances → `fix strokes` → `check --strict` → `export iconset` → `sips` sRGB 8-bit → `iconutil` `.icns` → `node scripts/keel-brand.mjs` |
| `../app-icon-vitro/` | Generated before/after evidence board (`index.html`, `report.json`, renders) via `node scripts/app-icon-vitro-evidence.mjs`; `report.json` records `codeCommit` (the product commit it was generated from), the syso RT_ICON alpha table, and the `keel.icns` roundtrip (10 reps, 1024 rep pixel-identical to `web/icon.png`) |
| `scripts/app-icon-vitro-evidence.mjs` | Evidence generator; `--check` re-verifies report/assets/syso/icns in pure Node (CI `gates` job) |

## Regenerate

Needs macOS with [Vitro](https://github.com/jhao941/Vitro) 0.2.6 mounted or
installed (the CLI is `Vitro.app/Contents/Resources/vitro`). No Xcode is
required for `build.sh`/`evidence`; `vitro verify` and `vitro export car`
(actool) remain unavailable without it.

```sh
design/app-icon/build.sh            # keel.icon, web/icon.png, brand PNGs, keel.icns, favicons, manifest
go run ./scripts/gen-win-icon       # cmd/keel/rsrc_windows_amd64.syso from the new web/icon.png
node scripts/keel-brand.mjs --self-test
node scripts/keel-brand.mjs --check
node scripts/app-icon-vitro-evidence.mjs
go test ./cmd/keel -run 'TestWindowsIconResourceObject|TestEnsureRuntime|TestInstallMacAppStagesLayout' -count=1
```

`build.sh` is deterministic (byte-identical on rerun) and verifies every step
with `vitro check --strict`. `VITRO=/path/to/vitro` overrides CLI discovery.

## How each platform consumes the icon

| Platform | Source | Notes |
|---|---|---|
| macOS NSH window client | `web/nsh.json` `"icon": "icon.png"` → `nsh package --target macos` | NSH converts the PNG to `AppIcon.icns` with `sips`/`iconutil`; keeps alpha. |
| macOS outer `~/Applications/Keel.app` | embedded `cmd/keel/assets/icon.icns` → `Contents/Resources/icon.icns`; `Info.plist` `CFBundleIconFile=icon` | Release copies `web/assets/brand/keel.icns` to `cmd/keel/assets/icon.icns`; `ensureRuntime` extracts it; `stageMacApp` copies it. |
| Windows outer `keel.exe` (Explorer/taskbar/shortcut) | `cmd/keel/rsrc_windows_amd64.syso` from `go run ./scripts/gen-win-icon` reading `web/icon.png` | RT_ICON 256/128 PNG + 64/48/32/24/16 32-bit DIB; alpha and transparent corners preserved, so the macOS squircle shows on Windows. |
| Windows NSH window client | `web/nsh.json` `"icon": "icon.png"` → `nsh package --target windows` | NSH resizes the PNG with premultiplied-alpha Lanczos into `Keel.exe` + `nsh/icon.ico` (16–64 DIB + 256 PNG); the transparent corners flow through. |
| Linux / NSH Linux | `web/nsh.json` `"icon": "icon.png"` | `<id>.png` beside the desktop entry. |
| Web / PWA | `web/nsh.json` `"icon": "icon.png"` | NSH derives favicon 32, apple-touch 180, manifest 192/512. |
| Site (keel.jixoai.com) | `site/docs/public/favicon.svg` (flat vector), `favicon-32.png`, `apple-touch-icon.png` | Flat SVG is the same glyph geometry; the 32 PNG is the Vitro 32 render; touch icon is a `--no-shape` full-bleed render because iOS masks it. |
| In-app brand mark (`KeelMark`) | `web/assets/brand/keel-{light,dark}.svg` | Flat vector copies of the glyph geometry, refreshed to the new rib curves (a raster glass icon does not belong in a 24 px header). `keel-app.svg` is a flat vector illustration of the tile, not the shipped icon. |

`cmd/keel/assets/icon.png` and `cmd/keel/assets/icon.icns` are gitignored
release staging (see `.github/workflows/release.yml`).
