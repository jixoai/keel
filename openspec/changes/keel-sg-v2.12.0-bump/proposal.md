# Proposal: keel-sg-v2.12.0-bump

## Why

Upstream `jixoai/nsh-solid-glass` released **`sg-v2.12.0`** (PR #193
release, tag `sg-v2.12.0` → commit
`fd32d9d7fefdae4096f728d504c0e00458bce9db4`, annotated tag object
`88ed0b9cc0a36e8656052305aae4533211626601`, published 2026-12-30T12:08:33Z):
an additive minor bump on top of the pinned `sg-v2.11.0` (delta 9 commits /
47 files +3166/−214; no breaking change, no theme/motion/runtime change;
`theme/` and `scripts/lint-solid-glass.mjs` diffs empty; `SG_VERSION`
`"2.11.0"` → `"2.12.0"`). It carries two upstream changes:

1. **PR #191 (`fix-sg-preview-bay-scroll-and-scoped-dialog`, issue #189)** —
   the deliverable Keel consumer issue jixoai/keel#737 is waiting on:
   - `PreviewPanel`'s specimen bay is a bounded scroll: `BAY_MIN_HEIGHT = 170`
     / `BAY_MAX_HEIGHT = 420`, `well()` View `overflow: "hidden"` around an
     inner `Scroll` (`${prefix}-bay-scroll`, content `minHeight: 170`, padding
     24), root/mid-row/right-column bounded flex chain (`flexGrow: 1,
     flexShrink: 1, minHeight: 0`), wide rail keeps its natural height up to
     `RAIL_MAX_HEIGHT = 540` (no stretch).
   - `Dialog`, `ConfirmDialog`/`AlertDialog` and `Sheet` gain the additive
     optional `layer?: DialogLayer` (`"window" | "container"`, default
     `"window"` unchanged; `DialogLayer` exported through the barrel).
     `"container"` renders `ScopedDialog`/`ScopedSheet` in-tree as an absolute
     layer filling the nearest positioned ancestor (`position: "relative"` on
     the host container): same glass pane/backdrop/role/name/description,
     header Close/Cancel focus, Escape keymap while open, backdrop press and
     close controls report `onOpenChange(false)`, `ScopedSheet` keeps no desktop
     title-bar band (`insetWindow={false}`), and the container layer ignores
     `animation`.
   - **Boundary (nsh 0.11.1, not faked):** nsh has no scoped modal host — only
     its native modal window layer gets focus scope, focus restore, Tab trap,
     Escape/back routing and `aria-modal` inerting; JS has no focused-node
     accessor. The container layer therefore does not trap Tab, restore focus
     on close, or keep Escape from controls outside the layer (a window-level
     keymap binding). A real scoped dialog host is the upstream
     `longbridge/nsh` follow-up tracked on nsh-solid-glass#189 (no issue filed
     there yet).
2. **PR #192 (`feat-sg-chart-stat-card`, issue #190)** — the 39th public
   module `src/sg/kit/stats.tsx`: `ChartStatCard` + pure
   `utcDayStartMs`/`utcDayKey`/`usagePointsFromSeries`/`buildUsageSeriesWindow`
   + types `ChartStatCardProps`/`ChartStatCardLabels`/`UsageSeriesBucket`/
   `UsageSeriesPoint`. No Keel product call site yet; the smoke test asserts
   the barrel exports and the pure UTC-day window helpers.

Upstream counts at the tag: 731 tests / 78 files, contract gate 782
self-checks (rule (z) 32 probes + 25 self-test cases → 749; rule (aa) 46
probes + 33 cases → 782), 140 Preview entries / 280 components / 39 modules,
state matrix 61/99/160.

Keel's pinned gitlink was still `sg-v2.11.0` (`84603cc7…`), so the
ComponentsPreview (1) could not scroll the specimen bay of tall pages and (2)
opened `Dialog`/`AlertDialog`/`Sheet` on the global `.nsh-modal` window layer,
outside the canvas viewport/card (jixoai/keel#737).

## What Changes

- Bump `third_party/nsh-solid-glass` gitlink `84603cc7…` (`sg-v2.11.0`) →
  `fd32d9d7fefdae4096f728d504c0e00458bce9db4` (`sg-v2.12.0`, annotated tag
  object `88ed0b9c…`).
- **Keel adapters pass the additive `layer` through**: `web/src/ui/kit/components/dialog.tsx`,
  `alert-dialog.tsx`, `sheet.tsx` accept `layer?: DialogLayer` (type imported
  from `../../solid-glass`) and forward it to the sg component; default
  `"window"` unchanged. `DialogLayer` re-export is via the existing sg barrel
  wildcard (no new Keel barrel door).
- **ComponentsPreview canvas modal wiring (issue #737 problem 2)**:
  - `web/kit/preview/components-canvas.tsx` `PreviewWindowOverlay` (Dialog /
    AlertDialog / Sheet) renders the real adapter with `layer="container"`
    inside the card's own positioned, bounded 220 pt stage
    (`canvas-overlay-stage-<entry>`, `position: "relative"`, `overflow:
    "hidden"`; zero-height while closed so closed cards keep their previous
    height) **only when the canvas card asks for it** (`EntryScenarioOptions.modalLayer = "container"`, set by `CanvasCard`). The legacy
    `windowPopupRequest` callback is still reported by the canvas card. Every
    other host — the default `PreviewPanel` single-item review and the isolated
    Presentation World — keeps `modalLayer = "window"` (the sg default), so it
    opens the real native window-layer modal at the real layer, with its
    normal focus trap/Escape/back. A Sheet keeps its own width, capped to the
    stage.
  - A forced `?overlay=Dialog|AlertDialog|Sheet:open` on first paint (and the
    toolbar 打开 action) focuses the owning card so the contained layer is in
    view: `centerOnCard` gains a modal mode that aligns the card's bottom when
    the card is taller than the viewport, and re-centers through a bounded timer
    schedule (`0/80/200/450/900 ms`, cleared on manual camera moves, pinch,
    scale, fit and reset) while the stage grows the card. First-paint focus is
    triggered from the layout callbacks (not a reactive effect) so the camera
    write cannot feed back into an nsh reactive-update loop. Manual camera moves
    are preserved after that.
  - `web/kit/preview/canvas/layer-specimens.tsx` (main canvas cards in the
    canonical World player) replaces the hand-drawn `dialogCard` look-alikes
    for Dialog / AlertDialog / Sheet with the real Keel adapters rendered with
    `layer="container"` in a positioned 220 pt stage
    (`layer-specimen-{dialog,alert,sheet}-stage`), matching the canvas overlay
    stage so the full 290×218 role pane/footer is never clipped; the remaining
    menu/toast entries keep result specimens.
  - `web/kit/preview/components-canvas.tsx` `CanvasCard` wraps its body in a
    bounded `Scroll` (`canvas-card-body-<entry>`, `maxHeight:
    CANVAS_CARD_BODY_MAX_HEIGHT = 420`) so tall page cards scroll inside the
    card instead of overflowing the world card.
- **ComponentsPreview default review scroll (issue #737 problem 1)**: the sg
  `PreviewPanel` bay now owns its specimen overflow (`preview-panel-bay-scroll`,
  420 pt cap / 170 pt floor). The host's outer `preview-panel-scroll` in
  `web/kit/ComponentsPreview.tsx` stays: it still scrolls the panel + metadata
  block (and the narrow/compact pickers at 390), while the bay scrolls tall
  specimens inside the well. Both scroll owners are measured in the evidence
  capture.
- **Pin text + smoke test**: `NOTICE`, `design/PRODUCT-DESIGN.md`,
  `web/README.md`, `scripts/kit-disposition.mjs`, kit component comment
  headers, `s3-b0-form-contract.ts`, `openspec/specs/app-shell/spec.md`
  (current pin line), `web/src/ui/solid-glass.smoke.test.tsx`
  (`SG_VERSION`/`sgVersion` → `2.12.0`; sg-v2.12.0 pin comment; `ChartStatCard`
  + pure helper assertions). Historical release notes (`docs/releases/*`) and
  archived changes untouched.
- **OpenSpec current-pin text**: `keel-sg-component-migration` (design header,
  proposal, tasks X.30, s3-b0-* docs, spec), `keel-native-header-actions/design.md`.
- **Evidence**: `openspec/changes/keel-sg-v2.12.0-bump/evidence/capture.mjs` +
  `evidence/20261230-sg-v2.12.0/` (report.json/report.html + 36 screenshots):
  188 checks on the packaged `web/preview-app.tsx`, the canonical World player
  and the canonical five-player page at 1280×800 and 390×844, dark/light —
  capsule bay bounded/scrollable (tall entries overflow, SettingsScreen natural
  no-overflow control), outer scroll scrolls, every Dialog/AlertDialog/Sheet
  role node is inside its canvas card 220 pt stage and viewport and not in
  `.nsh-modal` (canvas modal checks scoped to `section=components`; the full
  eight-group world hits a pre-existing base nsh reactive-update limit, not
  introduced here), the canonical World player layer-specimen stages are 220 pt
  with role+panel inside (no clipping, no `.nsh-modal`), the Presentation World
  opens the real `.nsh-modal` window layer with no `canvas-overlay-stage-*`,
  and canvas card bodies scroll.

## Known boundaries / residual

- nsh 0.11.1 has no scoped modal host: contained layers have no Tab trap,
  focus restore or `aria-modal` inerting, and Escape uses a window-level keymap
  binding while open (the same documented upstream boundary as sg-v2.12.0).
  The upstream follow-up is tracked on jixoai/nsh-solid-glass#189; no issue has
  been filed in `longbridge/nsh`.
- `ChartStatCard` has no Keel product call site; only the barrel export and
  pure helpers are asserted.
- Page-level production modal wrappers (`DeleteDialog`, `FreezeDialog`,
  `ShareDialog`, `CommandPalette`, `SessionModelPicker`) still use the kit's
  default `"window"` layer; only the ComponentsPreview overlay cards and the
  main canvas modal specimens opt into `"container"`.
- The desktop native shell and other product screens keep the `"window"`
  default; no product call-site change.

## Impact

- Affected specs: `ui-kit` (PreviewPanel bay scroll contract, container-layer
  modal contract, canvas modal card contract).
- Affected code: `third_party/nsh-solid-glass` gitlink,
  `web/src/ui/kit/components/{dialog,alert-dialog,sheet}.tsx`,
  `web/kit/preview/components-canvas.tsx`,
  `web/kit/preview/canvas/layer-specimens.tsx`,
  `web/kit/{ComponentsCanvas,preview/overlay-control,preview/canvas/layer-specimens,preview/canvas/world-app}.test.tsx`,
  `web/src/ui/kit/components/{overlay.test.tsx,harness-overlay.tsx}`,
  `web/src/ui/solid-glass.smoke.test.tsx`, pin text files listed above.
- No backend/API/CLI change; no theme/nsh pin/version bump (`web/nsh.lock`
  restored; nsh runtime stays 0.11.x as required).
