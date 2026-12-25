# Design

## Owner direction and design authority (2026-12-16)

The Owner's verbatim brief is recorded in `proposal.md`. The long-term architecture is three coupled tracks: **shell + component + lint** — a low-cognitive-load responsive shell with layers and layer rules, container-query-aware component specimens and global preview of all components/variants, and quantified UI acceptance lint over an identified wireframe representation.

Delivery order is agile and page-first: get a viewable ComponentsPreview quickly, refine what is useful to developers and designers, publish a public alpha preview, then build the preview Shell with reference to `../openspecui` (learn the approach, never copy), then continue wireframe/lint exploration with the Owner. The previous GPT implementation is not design authority: the current agent leads visual and product direction, keeps only useful infrastructure, and uses evidence in service of delivery rather than as a gate that prevents delivery. ComponentsPreview presentation should serve real design/development work — clear spatial overview, readable component specimens, meaningful grouping/navigation, and eventually complete variant/state inspection — rather than expose internal debug prose.

### Theme parity, spacing, and inspectable overlays (2026-12-16)

- Every preview component and specimen must render correctly in both light and dark schemes: surface, text, icon, border, and status color come from theme tokens (no unthemed default black text that disappears in dark mode), with normal text meeting WCAG AA contrast on its effective surface.
- Spacing is tokenized on a 4px base and assigned by semantic/gestalt relationship and nesting (tight label/control pairing, grouped fields, separated sections, layer insets), starting with popup/overlay layers.
- Overlay/popup preview visibility is controllable from code/URL (default closed) in addition to the real trigger, so the Owner and implementer can inspect open layouts and states directly without bypassing component APIs.

### Three-player canvas architecture (canonical, 2026-12-16)

NSH's web host computes anchored popup coordinates from untransformed layout frames; an ancestor CSS transform inside a single NSH root therefore misplaces native Select/Combobox/Popover/DropdownMenu/Command/Tooltip popups, and `overlays: "viewport"` only lifts them to the top layer without fixing the anchor. Experiments confirmed a workable intuitive architecture: apply the camera transform to the **player container outside** the NSH root. Then trigger and popup share the same CSS transform and stay aligned at every zoom/pan, and interaction works. The canonical standalone canvas is built as a no-iframe three-player page from `web/kit/preview/canvas/` via `scripts/preview-canvas-build.mjs`:

- **Chrome player**: untransformed docked shell (left Layers panel with search, multi-tags, groups and component list, overlay control, top toolbar, right Inspector, mobile drawers/bottom sheet). It posts a measured layout rectangle so the canvas viewport shrinks around docked panels instead of being covered.
- **World player**: card world only; the outer page applies the camera CSS transform to the entire player container. Select/Combobox anchored popups therefore open inside the card at the correct anchor; overlay/navigation layer-only entries render lightweight result-layer specimen cards instead of polluting the viewport.
- **Presentation World player**: lazily loaded top-layer isolated NSH player for one component at a time (see below).

The outer page owns camera gestures at the viewport: ordinary wheel pans, Cmd/Ctrl+wheel zooms with cursor anchoring, pointer drag pans, two-finger pinch pans/zooms, while interactive controls and scroll owners retain their events. Deep links (`?entry=`, `variant=`, `state=`, `theme=`, `overlay=`) restore focus/overlay state; focus updates keep URLs readable and preserve overlay directives.

The main canvas Chrome uses a compact Figma-like workbench layout: 208px Layers panel, slim top toolbar with search/zoom/Fit/Reset/prev-next/theme, 280px Inspector when focused, mobile top bar plus overlay indexes/bottom Inspector sheet. The canvas viewport is reserved between panels and recentered on focused cards when layout changes. The former single-root `ComponentsCanvas` remains only as a legacy capture/test harness for historical evidence; new delivery builds and local preview use the three-player canonical page.

### TopLayer Presentation World (Owner clarification, 2026-12-16)

The **TopLayer Presentation World** is an isolated **World Player** intended for **all components**, not a viewport inside the canvas and not a replacement Chrome. It has no Canvas Chrome Player and no pan/zoom: it is a dedicated NSH player root mounted in the top layer that focuses on presenting one component's variants, states, result-style layers, and live overlay behavior. Every component can be entered in this isolated world; entering it loads that component's real presentation: a hero live stage with variant/state selectors, all variants grid, supported states grid, tag pills, and component notes. Overlay/navigation layer-only entries also get a one-click “打开真实浮层” replay plus automatic real open when entered via `overlay=Name:open`; the real Dialog/AlertDialog/Sheet/Popover/Tooltip/DropdownMenu/ContextMenu/Toast opens with its normal close flow. Closing the Presentation World returns to the canvas at the same camera/focus state. The canvas Chrome owns navigation/inspection; the Presentation World only carries the minimal controls needed for its own component presentation and exit. Select/Combobox/Command keep their multi-tags `form + overlay`; their anchored inline popups remain within their own card in the transformed World player (no viewport pollution), while their Present button also opens the isolated Presentation World.

### Composite page-body list and Shell/MultiLayers preview (2026-12-17)

Two preview-only composites join the canonical manifest (`COMPONENTS_MANIFEST` = 53 kit entries + `ContainerProof` + `ListPreview` + `ShellPreview` = 56 entries; still one inventory, derived dynamically):

- **`ListPreview`** (`web/kit/preview/list-preview.tsx`): a real page-body list built from kit primitives (`Avatar`, `Badge`, `Button`, `Checkbox`, `Empty`, `Separator`, `Skeleton`, `Spinner`). Variants `comfortable` / `compact`; states `default`, `loading` (skeleton rows), `empty` (create action creates a draft row), `error` (retry restores rows), `permission-denied` (request access shows confirmation). Rows have real controlled selection and density differences.
- **`ShellPreview`** (`web/kit/preview/shell-preview.tsx` + shared `shell-layers.ts` model): the preview-only Shell/MultiLayers composition with fixed layer kinds `system`, `primary`, `context`, `action`, `overlay`; intended marker strings derive from the shared TS constants, while actual packaged-DOM semantic-class collection remains BLOCKED/UNCOVERED. Variants `auto` / `desktop` / `mobile`; states `default`, `loading`, `empty`, `error`, `permission-denied`. Desktop shows sidebar + primary + parallel context panel; mobile uses a focused context overlay while keeping primary mounted. `open-context`/`close` restore focus to the exact invoking Button (kit Button now forwards an optional `ref`), and primary `Scroll` position is preserved across context transitions. The blocking overlay covers the shell, takes focus, closes on Escape/Cancel/Confirm, and restores focus to its invoking action. Document scroll stays zero and layers own their internal scroll. A `层` toggle shows the live intended layer model without claiming semantic-class transport.
- **Full-screen Shell route**: the canonical build gains a fourth lazily selectable player `shell` (`?mode=shell`, plus `layout=desktop|mobile`, `state=...`, `theme=...`), while the regular canvas exposes a `Shell` toolbar button and registers `ShellPreview` as a wide manifest card/Presentation entry. `返回画布` returns to `?mode=canvas&theme=...`. Browser-verified at 1440×900 and 390×844 dark/light with no horizontal or document overflow.

### UI audit pass #2 (2026-12-17)

All 56 canonical entries now render live: layout/block components receive `persist: false` (device storage disabled), `ResizablePane` accepts a preview `viewportWidthPx`, and `WorkspaceShell` accepts `autoCollapse: false` + per-render `compose` demo content so the preview shows real parallel structure without writing production storage. Overlay entries keep lightweight result-layer specimen cards in the World (visual Dialog/AlertDialog/Sheet/Popover/Tooltip/menu/Toast surfaces, responsive to variant selection) and route real interaction to Presentation World. TooltipText gets a real hover/focus trigger. Sidebar/Chrome fixes: overlay-target Select popup receives pointer events inside the `pointer-events:none` Chrome root; Layers list reveals the active item on focus/deep link/drawer open; overlay URL copy writes the absolute URL with copied feedback; copy/metadata/labels no longer expose `live`/`blocked`/debug notes.

## Scope and sequencing

This change has a hard checkpoint:

1. **ComponentsPreview** — extend the standalone `web/kit` app and its generated registry. This slice must pass its own tests/evidence and independent review before Shell work starts.
2. **Shell/MultiLayers preview** — add a preview-only composition under `web/kit/preview/`, register it through the same manifest/registry, and expose it in ComponentsPreview. It does not replace production Shells.

The implementation owner works in the isolated task worktree from baseline `27448863`. The main change directory is the specification source; changes made in the task worktree must be synchronized back explicitly. Existing reserved worktrees are read-only to this task.

The external `/Users/admin/Development/GitHub/jixoai/openspecui` checkout is pinned at `7f841158`. It is read-only research input. The evidence records its `git rev-parse HEAD` and before/after `git status --porcelain`; no source, test, asset, brand, or business code is copied.

## Existing seams and host choice

The Owner-facing surface is the standalone `web/kit` ComponentsPreview app, not the developer-only `/kit` product route. The existing `/kit` route is intentionally absent from product navigation and remains guarded by the dev fixture route resolver. `scripts/kit-gate.sh` serves the standalone app in compatibility mode `/?mode=kit` to preserve the gallery's 390/768/1280 contract; a separate packaged product-app capture starts at `/?fixture=1`, then directly opens `/kit?fixture=1` (the route has no visible product link by design) and verifies the dev-only route guard at 390/768/1280. A production launch without fixture must continue to resolve `/kit` to workspace.

Reuse:

- `web/kit/kit-manifest.tsx` as the single inventory;
- `web/kit/gen-registry.mjs` and generated registry outputs as the source-to-registry path;
- `web/kit/KitGallery.tsx` as the **kit-only** rendering host used by the existing product `/kit` route;
- a separate standalone `web/kit/ComponentsPreview.tsx` host used only by `web/kit/App.tsx`, which may resolve both kit and preview registries and supports a `?mode=kit` compatibility view for the existing gallery gate;
- `web/src/ui/kit/index.ts` and `web/src/ui/kit/layout/index.ts` for production kit primitives;
- `web/theme.json`, `web/src/ui/kit/tokens.ts`, and shared style helpers as token sources;
- existing `scripts/kit-gate.sh` for the standalone `web/kit` app's legacy 390/768/1280 contract;
- preview-specific import-graph, size, icon, alignment, marker, and z-index checks that scan `web/kit/preview/**` (excluding tests and generated evidence), with negative controls;
- packaged-build evidence/report patterns.

The registry manifest gains an explicit source kind:

```ts
type PreviewSource = 'kit' | 'preview'
```

`kit` entries resolve from the generated `web/src/ui/kit` registry. `preview` entries resolve from a generated preview registry rooted at `web/kit/preview/`. Both sources are declared in one manifest, but they do **not** share an implicit host import: `KitGallery` receives kit entries/registry only, while standalone `ComponentsPreview` receives kit plus preview entries/registries. The manifest may identify preview entry ids but MUST NOT import preview renderer modules; any kit-specific composition functions remain unchanged and MUST NOT reference `web/kit/preview/**`. The product `/kit` bundle therefore cannot transitively import `web/kit/preview/**`. A negative-control import-graph test and bundle scan prove this boundary.

## ComponentsPreview contract

Each entry declares:

- `id`, display name, category (`primitive` or `composite`), and source kind;
- a source component or render function;
- `variants`, each with a stable id and render props;
- `states`, each marked supported or unsupported for that entry;
- scenario metadata for content pressure, theme, and container width;
- source/preview notes and evidence coverage.

The preview inventory must account for every public renderable kit export as an entry, alias, or declared composite child; each non-renderable export must have a named exclusion reason. Unclassified exports fail the registry gate. The preview has an explicit entry selector and per-entry variant/state controls. The state control exposes the known state union (`default`, `loading`, `empty`, `error`, `permission-denied`, `disabled`, `expired`, `success`, `press`); unsupported states render a visible explanation and never render the component as if the state were supported; `ui-preview-support-unsupported` semantic-class evidence remains UNCOVERED under the NSH transport blocker below. Existing `KitEntry` fields (`name`, `aliases`, `group`, `base`, `compose`, `wide`, `states`, `note`) and name/alias coverage keys remain backward compatible. Entries with no meaningful visual variant declare `no-variants`; the registry does not invent variants.

The preview uses the exact preview-local API `setColorScheme(scheme)` held in standalone ComponentsPreview state. It never calls production `applyAppearance` or writes `keel:appearance` storage. Evidence records the selected and resolved scheme, checks computed surface/card/foreground values against `theme.json`, and asserts `keel:appearance` is unchanged.

The deterministic container demonstration is a preview-only responsive composite with two named container widths, 320px and 720px, inside one fixed viewport. Its concrete assertion is a one-column to two-column layout change identified by a stable marker and measured child rectangles while `window.innerWidth` remains unchanged. Components that are not container-sensitive are declared `container-insensitive` and are not used to claim container-query support.

Historical evidence remains under `evidence/preview/` (`report.json`, `report.html`, `screenshots/`) and is immutable; canvas capture MUST NOT overwrite those paths. Before and after each canvas run, record the deterministic sorted-path + bytes SHA-256 over the enumerated historical immutable file set: root `report.json`, root `report.html`, files under historical `screenshots/`, and any other explicitly listed pre-existing evidence paths. Exclude all new `evidence/preview/canvas/**` run files and `canvas-rollup.json` from this hash set to avoid self-reference; equality of the enumerated set's pre/post hashes is required. The new capture scripts MUST target only `evidence/preview/canvas/<run-id>/`; inspect/guard their resolved output paths and prohibit legacy scripts that write the root from running in this run. Each fresh canvas run writes script-generated JSON/HTML, screenshots and hashes under `evidence/preview/canvas/<run-id>/`. If a canonical rollup is needed it is separately named `canvas-rollup.json`, write-once, and contains run paths, immutable source/package/script SHA-256 values, and each run report's SHA-256; it never replaces root history. Canvas coverage is layered: (1) functional camera/live-or-explicit-card results, (2) host-specific measurements, (3) NSH semantic-class transport. Each gate reports PASS/FAIL/BLOCKED/UNCOVERED independently. Canvas and Shell behavior checkpoints require no failed supported functional assertions, every canonical id accounted, required supported-host evidence, unchanged historical reports, and residual BLOCKED/UNCOVERED items listed with owner/dependency/disposition. They MUST NOT require global `UNCOVERED=0` while NSH marker transport remains blocked. Shell behavior may be reviewed/accepted on non-marker evidence; only the semantic-marker requirement, collector gate, and any aggregate release/archive claiming semantic-marker completion stay blocked until independently packaged upstream transport proof passes. Other explicitly unmeasurable paths remain uncovered and prevent claims that their capability passed, but do not falsely mark independent measured canvas capabilities as failed.

## Live all-components canvas

### Inventory, rendering, and boundaries

`?mode=canvas` opts into an additional standalone ComponentsPreview mode; no mode keeps the current single-item inspector, and `?mode=kit` keeps the legacy gallery. The canonical preview inventory is `web/kit/preview/preview-manifest.tsx`'s `COMPONENTS_MANIFEST`, assembled from `KIT_MANIFEST.map((entry) => previewEntry(entry))` plus `PREVIEW_MANIFEST`. Read-only source enumeration on 2026-12-17 finds 53 unique kit entries and three preview entries (`ContainerProof`, `ListPreview`, `ShellPreview`), hence 56 cards. Runtime/capture must derive ids/count from the actual manifest and assert exact set equality and uniqueness, never freeze a literal count as the inventory or expand runtime exports/helpers/types into cards. The canvas is app chrome and MUST NOT register itself as an entry.

Represent every canonical id once. Safe live entries mount one default real card; an entry that cannot be safely mounted must still have an explicit BLOCKED/UNCOVERED or read-only card with rationale and evidence—never omit it or substitute a fake renderer. Report `canonicalCount`, `liveCount`, `blockedCount`, and `readOnlyCount`, requiring `liveCount + blockedCount + readOnlyCount = canonicalCount` and exact id-set equality. `blockedCount` includes both BLOCKED and UNCOVERED cards; report those statuses separately within that count. Reuse/adapt KitGallery `EntryCard`/`DemoCell` presentation through a kit-only seam; preserve `?mode=kit` as its historical independent gallery. Single-item and canvas modes MUST share the actual entry-scenario renderer (alias resolution, base/variant/support/state props, provider composition, unsupported explanation and preview dispatch), enforced by an import/structural gate proving both callers use that renderer and neither duplicates scenario composition. `InputGroupPreview` is an intentional provider-safe adapter: its compound children are lexically nested under the real InputGroup provider rather than independently mounted as isolated cards. Preserve control/renderer state during camera changes. Controls must have actual outcomes, not inert callbacks.

Use NSH `View` transforms and supported wheel/responder lifecycle, following the read-only `web/src/open-intelligent/ui/cropper.tsx` pattern for grant/move/release/terminate, coordinate normalization, and cleanup. Do not copy its image drawing/export path: neither drawing Canvas/OffscreenCanvas nor screenshot/bitmap replacement can host child components. No new pan/zoom dependency, `openspecui` copy, NSH patch, or production `web/src/**` edit is allowed.

Overlay entries start closed with their real trigger; only an explicit user interaction opens a menu/dialog/sheet/tooltip/toast surface. Dismissal restores its invoking control. Preview-only default prop overrides are shared renderer policy, not mutations of kit defaults. Storage-affecting layout demos use public controlled/non-persisting APIs. If no isolated API exists, render the real layout read-only, suppress persistence-triggering actions, and visibly identify the limitation; do not pretend its resize/persistence interaction passed. If even mounting writes production storage and cannot be isolated via a public API, report that entry BLOCKED/UNCOVERED rather than mount unsafely or fake a live substitute. Never clear/restore production storage to hide a write. Camera and theme state are local to the preview mount; theme uses `setColorScheme`, not production appearance APIs.

### Concrete layout and navigation

```text
Fixed toolbar: Components Preview | Canvas / Single item / Kit
               Search / jump to component | Theme | -  scale%  + | Fit | Reset
Clipped viewport (toolbar/status never transformed)
  Finite world, generous outer gutter
    Group heading + count
      [EntryCard: name/source | real default DemoCell | notes/limitations] ...
    Next group ...
Fixed status: rendered unique / canonical count | selected card | zoom | gesture hints
```

Order sections by `KIT_GROUPS` (base/form/container/overlay/layout/block), keeping manifest order within each section. Normal cards use 360 world-pixel content width, wide/composite cards 760, with tokenized padding/gaps and content-measured heights; wider measured content expands its card rather than clipping controls. Lay sections into a stable four-column world grid, with wide cards spanning two columns; mobile changes the camera/toolbar wrapping, not the canonical inventory. Group headings remain inside world bounds. Compute the finite world as the union of measured section/card bounds plus a 160 world-pixel gutter on each side, updating after content layout changes without resetting a user-controlled camera. No arbitrary infinite extent or viewport-size-only world.

Initial layout settles into Fit with a 32 CSS-pixel viewport inset. Readable scale means 1 CSS px per world CSS px (`scale=1`), not a font-size guarantee; the focused card heading and demo must have a measured, non-clipped viewport rect after navigation. Keyboard focus entering an offscreen card reveals it at scale>=1 (unless bounds clamp, which is recorded) and reports failure/UNCOVERED if it cannot. Fit is overview only. Search lists every id/name/group and jumps without filtering/unmounting; no-results recovery keeps the world intact. Reset centers the first card at scale=1; Fit recomputes from bounds. Resize captures the pre-resize world point at old viewport center, then preserves it at new viewport center (Fit mode refits); record before/after center and report UNCOVERED if the host does not expose stable geometry. Fixed toolbar/status remain untransformed; test search no-results, 375px wrapping/reachability, each action, resize while fitted/panned/zoomed, and card-local renderer error/retry. Any case not included in the run report is explicitly UNCOVERED, not silently assumed by design prose.

### Camera mathematics and interaction ownership

Camera is `{scale, panX, panY}` in preview-local state. For viewport-local point `v` and world point `w`, `v = pan + scale * w`; use top-left transform origin and verify NSH transform order empirically. Zoom limits are `[min(0.1, fitScale), 2]`, with fitScale recomputed from actual bounds and positive measured viewport size. Zoom at anchor `a` keeps `w=(a-pan)/scale` fixed via `pan'=a-scale'*w`. Ctrl/Meta-wheel zoom anchors at the pointer; pinch uses the two-touch centroid and distance ratio (trackpad pinch's modifier-wheel path must not double-apply). +/- changes scale by 1.2 about viewport center. Normalize wheel deltaMode before applying two-axis pan (`pan -= delta`). Clamp camera only at the generous finite world edges, center a smaller-than-viewport world, and expose any clamp in evidence; anchor tolerance excludes deliberate edge clamping. Resize preserves the current world center unless Fit is explicitly active.

Unmodified wheel on world background pans both axes. Primary mouse drag or one-finger touch drag beginning on background/card chrome pans; middle-button drag and Space-drag are additional mouse affordances only from noninteractive canvas targets. Two-finger touch beginning on the canvas background pinches/pans. Capture only after an eligible gesture starts; release/cancel/terminate clears capture and held-key state. Explicitly test release outside the viewport using the supported responder/capture path; if NSH does not deliver outside release or terminate, report it UNCOVERED and do not claim drag cleanup. For wheel input, record `deltaMode`, raw deltaX/deltaY, measured line-height/page-height conversion, normalized CSS-pixel deltas and resulting camera displacement; unknown host delta semantics are UNCOVERED. Do not install a blanket event-catching overlay across controls. Inputs, textareas, editable text, selects, sliders, resize handles, buttons, selectable demo text, nested scroll owners, and open overlay contents retain pointer/touch/wheel/key behavior; a gesture beginning there never becomes a camera drag/pinch. Child scroll is not chained to camera at its boundary. Modifier-wheel over an interactive child retains host/child behavior rather than being intercepted by the canvas.

The focusable canvas background supports arrow-key pan (48 screen CSS pixels), +/- zoom, F=Fit, 0=Reset, Home/End and next/previous-card navigation; search Enter jumps to a result, Escape closes search or the active demo overlay first. The keyboard matrix separately proves focus ownership, arrow pan, +/- zoom, Fit, Reset, Home/End, next/previous card, offscreen focus reveal, and no camera movement while input/toolbar/child control/overlay owns focus. Unsupported key/focus observation is UNCOVERED. Tab follows real controls with visible focus. Camera key handlers run only while canvas navigation owns focus, never globally while an input, child control, text selection, toolbar control, or overlay owns it. Keyboard focus entering an offscreen card reveals it at readable scale without remounting its renderer. Capture focused input value/selection and focused control identity before/after camera attempts to prove shortcuts, typing, arrows, space, and scroll were not stolen.

### Fresh evidence contract and phase gate

Phase 1 changes only proposal/design/components-preview spec/Shell spec/tasks in the task and main change copies; preserve existing dirty source, references, other lanes and evidence. Run strict OpenSpec validation from both repository roots, `git diff --check`, and five-document byte consistency, then STOP for independent documentation review. All product changes, builds, browser/capture runs, and commit/freeze operations are later work; a commit requires explicit user authorization.

Keep old matrix/source hashes/results immutable and labeled historical relative to the canvas revision. Later capture must create a new packaged build and new canvas capture/assertion scripts, recording their source hashes and package hashes (dirty source identity included), in a new run directory `evidence/preview/canvas/<run-id>/` with script-generated JSON/HTML and per-step screenshots. Do not overwrite or relabel historical reports as fresh. New visual source files use `before: N/A (new)` and a real after screenshot; existing changed visual files require before/after. No automatic visual-file exemptions; uncovered mappings fail coverage.

The canvas run report records `mode`, camera scale/pan/limits, viewport rect/origin/insets, world bounds, each card's world/screen bounds and classification, canonical/rendered ids, live/read-only/blocked counts, selected/search target, observed transform matrix, input samples, `keyboardMatrix` (`key`, expected action, actual action, status, focus owner; including Home/End), focused control/value/selection, storage/theme before/after, screenshot and script/package hashes. Measurement uses settled frame boundaries (two consecutive frames <=1 CSS px rect change) and samples gesture intermediates/endpoints. Coordinate requirements are conditional on measured host semantics: declare screen/client/viewport/world coordinate spaces and origin; convert deltas to CSS pixels using viewport scale; normalize wheel `deltaMode` as pixels/line/page using measured line and viewport dimensions, recording raw and normalized values. Measure pointer client coordinates then derive viewport-local anchor by subtracting the viewport rect origin. Pinch records both pointer ids, start/current positions, centroid and distance in the same coordinate space. For verified paths, rect-transform, unclamped anchor drift and normalized pan error are each <=1 CSS px and visible controls actually hit at two scales/nonzero pan. If NSH uses a different transform order/coordinate convention, or omits deltaMode/touch identity, adapt only from observed packaged behavior; otherwise that path is UNCOVERED, never inferred or left as an ambiguous MUST.

Required new scenarios: exact all-entry set/one card each and closed overlays on load; Fit containment of all card bounds within the usable viewport (+/-1px); search/jump/Reset/readable scale; both pan axes, mouse/touch release/cancel, modifier-wheel and pinch anchored zoom with min/max/edge clamps; transformed input/button/checkbox/select interaction; focused input typing/selection/arrows/space and nested scrolling without camera changes; overlay open/dismiss/focus return; storage-isolated/read-only limitations; 375x667, 390x844, 768x1024, 1440x900 dark/light overview and readable target captures; preview-local theme/computed tokens/storage; unchanged single-item and kit modes. Missing actual touch/pinch/host measurements are UNCOVERED, not inferred from handlers. Unsupported TUI geometry remains N/A, not browser coverage.

The NSH blocker applies only to Shell semantic marker DOM class application/transport/collection/acceptance; shared TypeScript constants/model metadata are permitted, as are independent Shell behavior implementation and non-marker evidence. Measurement/test locators may collect geometry and behavior, but cannot prove semantic class transport; testID, data-* or DOM mutation are never semantic-class PASS. Keep marker assertions UNCOVERED and the marker gate BLOCKED until independently packaged upstream proof. Canvas/Shell behavior gates may report their measured results separately.

## Shell/MultiLayers contract

The preview-only Shell uses this fixed v0 marker taxonomy:

```text
system   persistent system/navigation chrome
primary  primary work surface
context  contextual or secondary surface
action   persistent action surface
overlay  blocking overlay
```

Semantic marker identifiers/metadata are modeled in a shared TypeScript union/constant map and are permitted in Keel. Applying them as DOM classes, NSH transport and marker collector acceptance are BLOCKED/UNCOVERED: installed NSH types these props but does not serialize semantic classes. This requires independently packaged upstream proof; no `data-*`, testID or DOM mutation substitute. Stable semantic tokens remain the target contract:

```text
ui-contract-shell
ui-contract-layer-system | ui-contract-layer-primary | ui-contract-layer-context | ui-contract-layer-action | ui-contract-layer-overlay
ui-contract-layer-state-mounted | -visible | -hidden | -collapsed | -transformed
ui-contract-state-<state>
ui-contract-subject
ui-contract-focus
ui-contract-scroll-owner-self | ui-contract-scroll-owner-none
ui-contract-action-primary | -open-context | -back | -close
ui-contract-blocking-true | ui-contract-blocking-false
ui-preview-support-unsupported
```

When NSH semantic-class passthrough is available, the TypeScript marker map is the only source of these classes; values are applied through `classList` and are not handwritten string fragments at call sites. They are design-contract metadata, not test selectors and not arbitrary z-indexes. Semantic marker browser evidence remains BLOCKED/UNCOVERED until packaged transport is verified; TUI model state is not DOM marker coverage and DOM-only assertions there are `N/A`. Layer order uses existing kit z-index tokens; preview code has a negative-control lint against raw numeric z-index values.

Shell behavior slice (2.2–2.6) is implementable, testable and reviewable independently of the marker transport gate; a behavior checkpoint does not claim semantic-marker completion. It demonstrates desktop parallel/mobile focused surfaces; context open/back/close; focus entering and returning to the invoking control; inner scroll with document scroll zero; blocking overlay behavior and accessible dismissal; primary scroll preservation within 1px; mobile subject/action reachability with tokenized safe area; and loading/empty/error/permission-denied/success states. Browser evidence measures behavior/geometry using behavioral locators, not semantic class markers. TUI records DOM-only focus/scroll/hit-testing/geometry as `N/A`, not browser coverage. The semantic class map/collector/DOM-marker acceptance is a separate gate, BLOCKED/UNCOVERED until packaged NSH transport proof; no substitute locator may be reported as marker PASS.

## Production boundary

Preview-only modules under `web/kit/preview/` MUST NOT be imported by `web/src/**` or `web/App.tsx`. Apart from the one touch-floor adaptation recorded in the scope correction below, this change MUST NOT modify `web/src/screens/**`, production route selection, production appearance/storage keys, production interaction behavior, or production call-site defaults. Scope correction (2026-12-17 review): 12 production files are explicitly in scope — 11 shared kit/theme files (`web/src/ui/kit/**`, `web/theme.json`) for the Owner's 4px spacing/color alignment, controlled-open pass-through, and preview-only opt-out flags (`persist`, `viewportWidthPx`, `autoCollapse`), plus the 390 state sub-chip `touchTargetStyle` 44×44 minimum in `web/src/screens/board/queue.tsx` required because the `sm 6→4` padding alone can measure 42px under Linux font metrics. The five overlay-spacing files (dialog, popover, context-menu, dropdown-menu, tooltip) are split out to a separate change/PR with real open-state evidence and are not part of this change. The 4px ladder maps the old 2/3/6px steps to 4px (`xxs 2→4`, `dense 3→4`, `sm 6→4`) so compact layouts stay within their geometry gates. These are additive/opt-in, token alignment, or that one touch-floor adaptation; production callers omit the opt-in props. They require the production before/after regression capture (`evidence/preview/canvas/<run-id>/production-regression.json/html`) and a per-file before/after or explicit exemption audit.

The implementation MUST run a production-route regression capture at 1440×900, 1280×800, 768×1024 and 390×844 in dark/light for workspace, settings, plugins, board, `/kit?fixture=1`, and `/kit` without fixture where the current fixture makes them reachable. The script records before (3de8f831) / after package screenshots, route markers, console/HTTP errors, overflow, storage keys, and workspace geometry; it asserts unchanged `keel:appearance` and pane-width storage keys plus per-file audit for the 12 production files (11 shared kit/theme + the board state-chip touch floor). Evidence: `evidence/preview/canvas/<run-id>/production-regression.json/html` and `production/` screenshots.

## Future lint seam

This slice records facts for a later Wireframe IR and Experience Lint compiler; it does not introduce universal subject-area thresholds. It does define stable marker names and evidence fields now. Page-archetype area ratios, denominators, occlusion semantics, and grid anchors remain future specs rather than hidden implementation constants.
