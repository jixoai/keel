# Design: keel-open-intelligent-plugin

## 1. Why a client built-in, not a server manifest

Keel's plugin model distinguishes **what ships in the client** from **what the
server inventory reports**:

- `keel.ui`'s base slots are declared in the client (`web/src/plugins/base.ts`)
  and installed before the first render.
- `keel.oar`'s external-run card is a **builtin contribution**
  (`web/src/plugins/oar.ts` + `BUNDLED_CHUNKS`): a deployment whose inventory
  never names `keel.oar` still renders it because the renderer ships with the
  build.
- `GET /v1/plugins` is the truth for installed/disabled **server** plugins. A
  contribution from the inventory is synced into the same registry.

`keel.open-intelligent` is pure UI. It has no tools, hooks, triggers, process
state or secret. A server manifest could only be:

- `kind: webview, layer: ui` — a hosted page, which would be a webview
  implementation and violate the native-TSX requirement; or
- `kind: in-process` with artificial tools — a fake executable surface for a
  component library; or
- `kind: sidecar` — an external process with no work to do.

All three are worse than the existing builtin-contribution seam. The minimal
correct wiring is therefore:

```
installPluginRuntime()
  ├─ slots.registerBaseSlots()            // keel.ui
  ├─ registerOarToolRenderer(slots)       // keel.oar builtin (existing)
  └─ registerOpenIntelligentPlugin(slots) // keel.open-intelligent (new)
       └─ contributes: keel.ui.route / chunk / entry keel.open-intelligent:route
```

The contribution is default-enabled because it is installed unconditionally;
there is no enable switch to miss and no inventory race. It is a UI plugin
(`layer: ui` by intent) and targets `web`, `native` and `tui`. A later change
that needs `/v1/plugins` visibility can add a manifest-only builtin without
changing this seam.

## 2. Route and entry

The catalog is a `keel.ui.route` chunk contribution. `PluginsScreen` already
renders `PluginRouteSurface` when a plugin contributes a route; the new builtin
card opens that route. One fix is required for the terminal: `openPlugin()`
currently hands every terminal plugin press to the system browser before
checking routes. It will check a strict in-app route first — only a runnable
`chunk`/`iframe` contribution on the current target counts. `data`,
target-unavailable and failed contributions keep the existing browser or
PluginPage fallback, so a server plugin is never turned into a broken in-app
surface. This is the spec's "chunk works in TUI" rule.

The entry decision and the route host share one selector
(`web/src/plugins/routes.ts`): it walks the registry's runnable contributions,
skips `data`, and returns the first `chunk`/`iframe`. A `[data, chunk]`
declaration therefore selects the chunk in both places instead of saying
"in-app" and then drawing a data failure. Loading policy: `declared`/`loading`
is in-app, and `PluginRouteSurface` draws an explicit loading face until the
chunk is `ready`; opening the browser mid-import would be a worse regression
than a spinner. `failed`/`unavailable` never enter the selector.

The Plugins page gets one built-in card **outside** the server inventory's
`plugin.read` gate. The card is a local fact ("ships with this build"), not a
server row; it must remain visible while the inventory loads, errors or is
forbidden. Its badge reads the registry's actual route state; a rejected
registration, a chunk load failure and a target-unavailable route have separate
labels, a code and a retry instead of claiming "enabled". The server inventory
above/below it keeps its existing five states.

## 3. Token strategy

`web/theme.json` is the only token source. The upstream `theme.json` is
byte-identical to Keel's except for its display name, and every upstream
component reads `token("<name>")` through `web/src/open-intelligent/ui/tokens.ts`.
The vendored directory therefore contains **no theme file**. The catalog and
components import `color`, `space`, `typeScale`, `radius` and the glass style
helpers from the vendored module, which resolve to the host's tokens.

Three raw colors in upstream `overlays.tsx` / `media.tsx` are adapted:

- dialog/alert/drawer backdrops: `alpha("#000000", 0.55|0.6)` →
  `color.glassShade` (the kit's own backdrop token);
- color-picker thumb rings: `"#ffffff"` → `color.knob`.

Two non-color fixes are also recorded in `UPSTREAM.md`: `MediaImage.src` is
widened to `string | ImageAsset` so an imported asset reaches the packager's
asset map, and `BlockedEntry` uses a numeric text measure so a long reason
wraps inside its card instead of clipping at the rounded edge. Neither changes
another component's behavior.

Color-picker presets stay literal hex values: they are user-selectable color
data, not design tokens.

## 4. Catalog architecture

```
web/src/open-intelligent/
  ui/                     vendored upstream library (commit bd86b38)
  catalog/
    chunk.tsx             PluginChunkModule.render -> CatalogScreen
    screen.tsx            browser/TUI switch, search, section state
    shell.tsx             CatalogShell, SectionHeader, DemoCard, StateRow
    inventory.ts          every entry: name, section, ported|blocked
    sections-*.tsx        upstream demo sections (adapted imports only)
    section-layout.tsx    layout primitives + five-state matrix
  components.ts           IUI name -> NSH component map + blocked facts
  index.ts                library barrel and map re-export
  LICENSE / NOTICE / UPSTREAM.md
```

The browser view uses a left section rail at ≥900 px, a category `Select`
below it, and a search field that switches to a result list. An unmatched query
is the page's empty state. The five-state matrix card renders loading, empty,
error, permission-denied and success examples with the library's own
vocabulary. The TUI view is a single scroll: full inventory, five-state
vocabulary, and live Button/Input/Tabs/DataTable examples; graphical-only
components are named with a "需要图形窗口" note rather than rendered blank.

## 5. IUI map boundary

`components.ts` maps **names to components**, not IUI props to NSH props. The
five high-frequency entries are the contract this change proves:

| IUI name | NSH component |
|---|---|
| `Button` | `Button` |
| `Input` | `Input` |
| `Dialog` | `Dialog` |
| `Tabs` | `Tabs` |
| `DataTable` | `DataTable` |

The rest are same-name or documented aliases (`RadioGroup`, `ToastStack`, …).
`IntelligentUI` remains a React/Vue/Solid/Svelte renderer today; an NSH
renderer will consume this map and own prop translation, controlled state and
event naming. The map is exported from the library barrel so it can be imported
without instantiating the catalog.

## 6. Risks and non-goals

- **Double vocabulary**: the library duplicates control names with the kit.
  Mitigation: it is a separate namespace (`web/src/open-intelligent`), no
  screen outside the catalog imports it, and no kit component is replaced.
- **Upstream drift**: the vendored copy is pinned; `UPSTREAM.md` records the
  commit and a re-vendor procedure. No automatic upgrade.
- **TUI fidelity**: the terminal gets text and native NSH controls, not the
  full glass finish. The degradation is explicit.
- **Not in scope**: replacing the kit, an IUI parser/runtime, a server plugin
  manifest, appearance switching beyond Keel's own, or publishing the library
  as npm.
- **Accepted follow-ups**: the five-state matrix is an inspectable state card,
  not a router that forces real page-level failures; no startup prefetch is
  added (the in-app loading face covers chunk import); the components map is a
  name/identity projection until an IUI renderer owns prop translation; AppKit
  screenshots are a native release gate, not a web/TUI merge blocker.
