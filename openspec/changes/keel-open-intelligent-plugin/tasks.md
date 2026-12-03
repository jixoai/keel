# Tasks: keel-open-intelligent-plugin

> Every task is checkable from the tree or from a named command. Evidence for
> the visual tasks lives in `evidence/` under this change.

## 1. Vendored library and provenance

- [x] 1.1 Copy upstream `src/ui/` (13 files) to `web/src/open-intelligent/ui/`
      at commit `bd86b38`; keep file comments and exports byte-compatible
      except the token adaptations in 1.3.
- [x] 1.2 Add `web/src/open-intelligent/LICENSE`, `NOTICE` and `UPSTREAM.md`
      recording the public repository, commit, inventory counts (55 addressed /
      52 ported / 3 blocked), vendoring date and re-vendor procedure.
- [x] 1.3 Adapt only raw colors that are theme roles: dialog/alert/drawer
      backdrops use `color.glassShade`, color-picker thumb rings use
      `color.knob`. No `theme.json`, palette, node_modules or dist enters the
      vendored directory.
- [x] 1.4 Add `web/src/open-intelligent/index.ts` re-exporting the library and
      `components.ts`; `nsh check` resolves the whole vendored surface.

## 2. Built-in plugin registration

- [x] 2.1 Add `web/src/plugins/open-intelligent.ts`: plugin id
      `keel.open-intelligent`, one chunk route contribution
      `keel.open-intelligent:route` to `keel.ui.route` targeting `web`,
      `native`, `tui`, capabilities `state` only.
- [x] 2.2 Register it from `installPluginRuntime()` exactly once; add the
      bundled chunk factory to `BUNDLED_CHUNKS`; no server manifest, no
      sidecar, no new inventory field.
- [x] 2.3 Fix `PluginsScreen.openPlugin()` to open a contributed native route
      before the terminal browser hand-off, and keep the browser hand-off for
      plugins without a route.
- [x] 2.4 Add a default-visible built-in card on the Plugins page, outside the
      `plugin.read` inventory gate, that opens the catalog on every target;
      keep the server inventory's loading/empty/error/permission states
      unchanged.

## 3. Catalog and five states

- [x] 3.1 Vendor the upstream demo sections into
      `web/src/open-intelligent/catalog/` with the shell helpers
      (`SectionHeader`, `DemoCard`, `StateRow`) adapted to the Keel page.
- [x] 3.2 Add `catalog/inventory.ts` listing every ported component, every
      layout primitive, every content widget and the three blocked entries;
      the catalog's visible inventory matches the list.
- [x] 3.3 Add a Keel-native catalog shell: section rail on wide screens,
      category `Select` below 900 px, real component search whose no-match
      answer is the empty state, and a five-state overview card
      (loading/empty/error/permission/success).
- [x] 3.4 Add per-component state coverage for the five key components:
      Button (variants/sizes/loading/disabled/invalid), Input
      (default/invalid/disabled), Dialog (closed/open), Tabs (default/line/
      disabled tab), DataTable (rows/loading/empty).
- [x] 3.5 Add the TUI view: full inventory, five-state vocabulary and live
      Button/Input/Tabs/DataTable examples; graphical-only entries are named
      with an explicit note. No crash, no blank region.

## 4. IUI components map

- [x] 4.1 Export `intelligentComponents` from
      `web/src/open-intelligent/components.ts`, mapping IUI PascalCase names to
      NSH components; the first five are Button/Input/Dialog/Tabs/DataTable.
- [x] 4.2 Export the blocked-entry facts (`name`, `reason`, `alternative`) and
      the ported-name list; document that prop/event translation belongs to the
      future IUI renderer, not this map.
- [x] 4.3 A test asserts the five high-frequency names resolve to functions and
      every blocked name is absent from the map.

## 5. Verification

- [x] 5.1 `cd web && nsh check` passes with no new errors.
- [x] 5.2 Targeted TUI tests prove: the Plugins page shows the built-in card by
      default; pressing it opens the catalog; Button/Input/Tabs/DataTable
      render; the empty search state and the error/blocked text render; the
      server inventory test still passes.
- [x] 5.3 Existing plugin/registry tests (`src/plugins/*.test.*`,
      `src/screens/plugins-page.test.ts`) pass unchanged.
- [x] 5.4 Package the web target; capture real screenshots of the catalog
      (default, dialog open, narrow 390 px) and the five key components; inspect
      every image one by one with vision; fix every visual defect found.
- [x] 5.5 Write `evidence/` with the screenshot paths, what each proves, the
      vision findings and the fixed defects. Link it from `docs/WEBUI.md`.
- [x] 5.6 Commit with the `🤖` marker; report hash, file list, commands,
      screenshots and remaining risks. Do not push or merge.

## 6. Independent-review fixes

- [x] 6.1 P1-1: only a runnable `chunk`/`iframe` route on the current target is
      an in-app native route; `data`, target-unavailable and failed server
      routes keep the browser/PluginPage fallback. Cover the pure decision and
      the three TUI fixture cases.
- [x] 6.2 P1-2: add visible CardFooter, FieldSet/FieldGroup and MediaImage
      examples; refresh the affected screenshots.
- [x] 6.3 P1-3: derive every section count from its visible entries; remove
      duplicated section-header counts; add the inventory equality test.
- [x] 6.4 P2: namespace the builtin contribution id; render the builtin card's
      real registry state with a retry face; correct `UPSTREAM.md`, proposal,
      design and spec wording.
- [x] 6.5 P2: filter navigation-time wasm/js aborts in the evidence report,
      check 390 px overflow on catalog data/media/layout, and regenerate
      `report.json`.
- [x] 6.6 P2: TUI blocked list carries one reason and alternative; the
      components-map test asserts every value is a real library export.
- [x] 6.7 Share one selector (`plugins/routes.ts`) between the Plugins entry and
      `PluginRouteSurface`; `[data, chunk]` selects the chunk, and a
      `declared`/`loading` route shows the route host's loading face. Cover
      both the pure decision and the TUI fixture.
- [x] 6.8 Re-run `nsh check`, the targeted tests, the packaged web build and the
      screenshots; commit with the `🤖` marker.

## 7. Accepted follow-ups (non-blocking)

- [x] 7.1 The five-state matrix stays an inspectable state card, not a router
      that can force real page-level failures; the catalog's real faces are the
      registry loading face, search empty and chunk failure.
- [x] 7.2 No startup prefetch is added for the bundled route chunk; a
      `declared`/`loading` route opens in-app and the route host draws its
      loading face.
- [x] 7.3 The components-map test asserts identity with real library exports;
      prop/event translation remains the future IUI renderer's job.
- [x] 7.4 AppKit screenshots are a native release gate, not a web/TUI merge
      blocker for this change.
