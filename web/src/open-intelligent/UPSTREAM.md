# Upstream provenance

This directory vendors the component library of **open-intelligent-nsh** as
NSH TSX source. It is not a dependency and there is no build step between the
two trees.

| Field | Value |
|---|---|
| Repository | https://github.com/jixoai/open-intelligent-nsh (public) |
| Pinned commit | `c728eba` (`feat(stat): add JSON-safe Stat face for Keel chat rendering (#5)`) |
| Vendored source | upstream `src/ui/` (17 files), `LICENSE`, `NOTICE` |
| Vendored on | 2026-12-13 |
| Upstream license | MIT (see `LICENSE`; component inventory from Open Intelligent UI, MIT; Lucide path data, ISC) |
| Library version | `0.1.0` (`nsh.json` at the pinned commit) |
| Inventory | 55 UI SDK entries addressed; 55 ported; 0 blocked |

`ui/data.tsx` carries upstream's `parseStatJson` / `StatFromJson` (issue #241
P3). Keel's chat tool renderer uses that JSON-safe face; it is upstream source,
not a local component fork.

## What is not vendored

- upstream `src/demo/` (the demo app shell) and `App.tsx`;
- upstream `theme.json` — Keel's `web/theme.solid-glass.json` is the only token source;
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
| `ui/media.tsx` | Color-picker thumb rings use `color.knob` instead of `"#ffffff"`. |
| `ui/layout.tsx` | `MediaImage.src` is widened from `string` to `string \| ImageAsset`, so an imported packaged asset reaches `Image` and the web packager copies it. |
| `ui/index.ts` | Added the provenance header comment. |

Color-picker presets remain literal hex values because they are user-selectable
color data, not theme roles.

## Re-vendor procedure

1. Check out the new upstream commit and record its hash.
2. Diff `src/ui/` against the previous hash and review behavior changes.
3. Copy the 17 files over `ui/`, then re-apply the local adaptations above.
4. Update this file's commit, date, version and inventory counts.
5. Run `cd web && nsh check`, the TUI catalog tests and the visual evidence
   script; inspect every screenshot again.

Do not upgrade automatically: the vendored copy is deliberately pinned.
