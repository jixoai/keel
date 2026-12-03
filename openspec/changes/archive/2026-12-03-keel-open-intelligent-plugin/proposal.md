# Proposal: keel-open-intelligent-plugin

## Why

`open-intelligent-nsh` now ships 52 ported NSH components in the solid-glass
visual language, with 3 explicitly blocked entries, real packaged-build
screenshots and a public MIT repository at commit `bd86b38`. It is a component
library, not a product surface: nothing in Keel renders it, no client code can
import it, and the `open-intelligent-ui` `<IntelligentUI>` adapter still has no
NSH component map to resolve `Button`, `Input`, `Dialog`, `Tabs` or
`DataTable` against.

This change makes the library a **default-enabled built-in UI plugin** in
Keel's web client: the same TSX, vendored with provenance, browsable from the
Plugins page on every target, and addressable through an exported
`components` map. It does not replace the existing shadcn-based kit; it adds a
second, independently versioned component vocabulary that later IUI markup can
resolve to.

## What Changes

### 1. Vendored library (`web/src/open-intelligent/`)

- Vendor upstream `src/ui/` (tokens, styles, icons, primitives, selection,
  overlays, navigation, menus, forms, media, data, layout) at commit
  `bd86b38`, with `LICENSE`, `NOTICE` and `UPSTREAM.md`.
- Keep upstream comments and file boundaries. No `node_modules`, `dist`,
  demo app or second `theme.json` enters the tree: every component reads the
  host's `web/theme.json` through `token()` and the same token names the kit
  uses.
- Minimal adaptations only, each recorded in `UPSTREAM.md`: dialog backdrops
  use the host's `glass-shade` token and the color-picker ring uses `knob`;
  `MediaImage.src` also accepts `ImageAsset` so the packager copies an imported
  asset; `BlockedEntry` wraps long text at a numeric measure. No component is
  forked and no second theme or palette is introduced.

### 2. Default-enabled built-in plugin

- Register `keel.open-intelligent` in `web/src/plugins/` the same way the OAR
  renderer is registered: a built-in client contribution, installed by
  `installPluginRuntime()` before the first render, with one
  `keel.ui.route` chunk contribution on `web`, `native` and `tui`.
- No server manifest and no sidecar. The plugin is pure UI: it has no tools,
  hooks, triggers or process state, so adding an inventory manifest would force
  a `webview`/`sidecar` kind or an artificial in-process tool for no gain. The
  boundary is recorded in `design.md`; if a later change needs the plugin
  discoverable through `GET /v1/plugins`, a manifest-only built-in can be added
  without moving the runtime.
- Add a default-visible card on the Plugins page (outside the server
  inventory gate) that opens the catalog. On the terminal the same card and
  route render the catalog's explicit TUI view instead of handing an address to
  a browser.

### 3. Browsable catalog

- Vendor the upstream demo sections as catalog sections inside
  `web/src/open-intelligent/catalog/` and add a Keel-native shell: section rail,
  real component search, per-component cards with the meaningful states, the
  three blocked entries with reasons and alternatives, and a five-state
  overview (loading / empty / error / permission / success).
- All 52 ported entries, the 15 layout primitives and the 6 content widgets are
  listed and demonstrable; blocked entries are not rendered as if they worked.
- TUI is an explicit degraded view: the full inventory plus live examples of
  the five key components, the same five-state vocabulary, no crash and no
  silent blank region.

### 4. IUI components map

- Export `intelligentComponents` (IUI PascalCase name -> NSH component) plus
  the blocked-entry facts from `web/src/open-intelligent/components.ts`.
  `Button`, `Input`, `Dialog`, `Tabs`, `DataTable` are the first five entries;
  every other upstream export with a stable name is mapped alongside them.
  This is a projection, not an adapter: a future `open-intelligent-ui` NSH
  renderer still owns prop translation and event semantics.

## Capabilities

### New Capabilities

- `open-intelligent-components`: vendored component library, default-enabled
  built-in UI plugin, browsable catalog, TUI degradation and IUI name map.

### Modified Capabilities

None. The plugin slot vocabulary, registry, kit and server plugins are
unchanged.

## Impact

- `web/src/open-intelligent/**` (new vendored library and catalog)
- `web/src/plugins/index.ts`, `web/src/plugins/bundled.ts`,
  `web/src/plugins/open-intelligent.ts` (built-in registration)
- `web/src/screens/plugins.tsx` (built-in card and route opening)
- `web/src/open-intelligent/catalog/*.test.tsx` (targeted TUI coverage)
- `docs/WEBUI.md` (one paragraph on the catalog entry) and the change evidence
- No identity, account, Bot, permission, settings, session or Composer change.
- No new npm dependency and no second design-token file.
