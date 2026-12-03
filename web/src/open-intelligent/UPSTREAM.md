# Upstream provenance

This directory vendors the component library of **open-intelligent-nsh** as
NSH TSX source. It is not a dependency and there is no build step between the
two trees.

| Field | Value |
|---|---|
| Repository | https://github.com/jixoai/open-intelligent-nsh (public) |
| Pinned commit | `bd86b38` (`docs: note state coverage per control`) |
| Vendored source | upstream `src/ui/` (13 files), `LICENSE`, `NOTICE` |
| Vendored on | 2026-12-03 |
| Upstream license | MIT (see `LICENSE`; component inventory from Open Intelligent UI, MIT; Lucide path data, ISC) |
| Library version | `0.1.0` (`nsh.json` at the pinned commit) |
| Inventory | 55 UI SDK entries addressed; 52 ported; 3 blocked (File Input, Image Cropper, Preferences) |

## What is not vendored

- upstream `src/demo/` (the demo app shell) and `App.tsx`;
- upstream `theme.json` — Keel's `web/theme.json` is the only token source;
- `node_modules/`, `dist/`, `.nsh/` caches and screenshots.

The catalog in `catalog/` is Keel-owned. It reuses upstream demo section
content but renders inside Keel's Plugins route and its own shell.

## Local adaptations

Every local change is listed here. There is no second theme, palette or
component fork; the library still reads the host's tokens and keeps upstream's
props and behavior except where a rendering or typing fix required a minimal
extension.

| File | Change |
|---|---|
| `ui/overlays.tsx` | Dialog / AlertDialog / Drawer backdrops use `color.glassShade` instead of `alpha("#000000", …)`. |
| `ui/media.tsx` | Color-picker thumb rings use `color.knob` instead of `"#ffffff"`. `BlockedEntry` uses a numeric text measure (760 px at desktop, shrinking with the window) and a 900 px card cap so long reasons wrap inside the card instead of clipping at its right edge (the upstream screenshot shows the clip). |
| `ui/layout.tsx` | `MediaImage.src` is widened from `string` to `string \| ImageAsset`, so an imported packaged asset reaches `Image` and the web packager copies it. |
| `ui/index.ts` | Added the provenance header comment. |

Color-picker presets remain literal hex values because they are user-selectable
color data, not theme roles.

## Re-vendor procedure

1. Check out the new upstream commit and record its hash.
2. Diff `src/ui/` against the previous hash and review behavior changes.
3. Copy the 13 files over `ui/`, then re-apply the local adaptations above.
4. Update this file's commit, date, version and inventory counts.
5. Run `cd web && nsh check`, the TUI catalog tests and the visual evidence
   script; inspect every screenshot again.

Do not upgrade automatically: the vendored copy is deliberately pinned.
