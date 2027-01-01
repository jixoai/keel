# Proposal: keel-preview-738-residual (#738 vision recheck residual)

> Vision recheck of #738 (comment 8265040040, 2026-12-31, alpha build
> `c2b787986`) left three items open in the ComponentsPreview surface:
> P1-5 (Variant selector → bay state out of sync), P1-6 (canvas keyboard focus
> needs a background click first), and P2-10 (390 first-screen anchor covers
> the stage lower half). P0-1/P0-2/P1-3/P1-7/P2-8/P2-9/P2-11/P2-12 are already
> FIXED on main; this change closes the three residual items in Keel code
> without bumping the sg pin or editing `third_party/nsh-solid-glass`.

## Why

- **P1-5**: the sg `PreviewPanel` Variant picker only moves `variantId` and
  leaves `stateId` on the previous tab (still true at `sg-v2.13.1` and
  `sg-v2.14.0`; upstream issue `jixoai/nsh-solid-glass#215`). Keel's
  `resolveWeightMachineState(meta, variant, state)` made the tab win unless
  the variant happens to map to it, so picking `loading → loading` on
  `settings.about` (State tab `default`) kept rendering `online → default`
  and picking `submitting → loading` on `example.status-card` kept `ready`.
- **P1-6**: the canvas camera surface was focused on first layout, but a page
  card mounted asynchronously afterward stole focus: `BoardSurface` takes
  keyboard focus on mount (`board-page`), so after load `document.activeElement`
  was `board-page` and `+`/arrows did nothing until the background was
  clicked. A raw `onKeyDown` on the surface also loses to page cards' global
  `notEditing` arrow bindings (e.g. `RecordsChapter`).
- **P2-10**: at 390×844 the host fixed `SelectedEntryAnchor` strip sat at
  y=668..836 (168px) while the panel scroll ended at 668, so the anchor's
  bounding box overlapped the bay (y=443..863) by 168px and the bay/card by
  106px on the first screen; the reviewer's hit test at y=670/700 landed on
  the anchor.

## What Changes

1. **Variant→state sync (P1-5, Keel renderer)**:
   `web/kit/preview/weight-catalog.tsx` adds `isVariantOnlyChange` and
   `resolveWeightSelection(meta, previous, current)`: a Variant-only pick
   (variant changed, state tab unchanged) renders that variant's machine
   state with its mapped PreviewPanel state as the effective face state; a
   State pick (or a both-axis change such as a URL deep link / entry switch)
   keeps tab priority; first paint keeps tab priority. The renderer closure in
   `weightRendererFor` remembers the last `(variantId, state)` pair it saw.
   `GenericWeightFace` receives the effective panel state (Skeleton/Empty/
   Alert reflect the rendered machine state) and the real example adapter
   receives the resolved machine state. No test assertions were weakened:
   the existing State-picker tests keep passing unchanged.
2. **Canvas keyboard (P1-6)**:
   - `BoardSurfaceProps` gains `focusOnMount?: boolean` (default true): the
     app route and embed keep auto-focus; `BoardPage` threads it and the
     canvas preview wrapper (`web/kit/preview/pages/app-pages-preview.tsx`)
     passes `false` when `previewStage === "canvas"`, so the 10 page cards no
     longer steal the camera surface's focus after async mount.
   - `components-canvas.tsx` binds the camera keys app-level
     (`keymap.bind(..., { when: "notEditing", repeat: true })`, newest) while
     the canvas is mounted, re-arming at bounded retries (0/250/700/1500 ms)
     and on a section switch so asynchronously mounted page cards' global
     bindings cannot outrank it; text inputs keep their keys, focused
     controls keep Return/Space and their own view bindings, Escape stays on
     the surface's raw `onKeyUp`, and the raw `onKeyDown` fallback stays.
3. **Narrow layout (P2-10)**:
   `ComponentsPreview.tsx` splits `SelectedEntryAnchor` into an inline block
   variant: below 520px (the sg picker compact breakpoint) it renders as
   `preview-review-anchor` inside `preview-panel-scroll` after the panel with
   the same bottom dock clearance and no fixed max-height; at ≥520 the fixed
   168px `preview-review-scroll` strip is unchanged. The first 390 screen
   belongs to the stage (host 141..836 = 695px vs 527px before), the anchor
   bounding box starts after the panel (zero overlap with bay/card) and stays
   reachable by scrolling.
4. **Tests**: pure `resolveWeightSelection` cases
   (`weight-catalog.test.ts`); live TUI Variant-only tests for the generic
   face (`settings.about`) and the real adapter (`example.status-card`), plus
   the URL deep-link harness (`WeightPreview.test.tsx`,
   `WeightAboutSyncHarness.tsx`, `WeightUrlSyncHarness.tsx`) and an
   entry-switch reset assertion (switching entries resets the remembered
   pair); narrow layout 390 assertions in `ComponentsPreviewShell.test.tsx`
   (host meets dock, no fixed anchor, disjoint anchor/bay boxes, scrolled card
   above ramp); new `preview/preview-canvas-keyboard.test.tsx` (initial focus
   survives the async page-card mount, `+`/arrows/Reset work without a click,
   card-focus then Reset still works, a focused input keeps its keys); new
   `preview/preview-canvas-overlay-keys.test.tsx` (a forced `Dialog:open`
   holds `=`/`Escape`/`ArrowDown` at 100% and closing re-arms `=`, `0`, and
   `Escape`→fit; layer holds are counted and nested releases are safe; the
   key-up case runs on targets that deliver raw key input and skips on the
   headless phone engine).
5. **Evidence**: `evidence/report.json` + `evidence/capture.mjs` + 22
   before/after PNGs on the real packaged `web/preview-app.tsx` (before =
   clean origin/main `0707e65c7` = `beforeCommit`, the rebased branch base
   including the sg-v2.14.0 pin bump; after = PR #776 code commit `92abd792c`
   = `codeCommit`; bundles `app.817a57ba10.js` and `app.4cc9e6e8cc.js` recorded
   in the report), Chromium 1259: 23/23 checks pass (16 from the first round +
   5 modal-isolation + 2 Escape-fit checks). **Evidence is a local before/after
   comparison of the packaged `web/preview-app.tsx` on Chromium 1259; no alpha
   deploy and no re-run of the #738 vision script against a deployed bundle was
   done.** Later commits on the PR touch only this evidence/OpenSpec folder,
   never `web/`.
6. **Review round (independent reviewer NO-MERGE on `2a5996c26`)**:
   - **P1 (CI `web-tests (b)` red, pre-existing flake, NOT caused by this PR)**:
     the timeout was `preview-canvas-full.test.tsx` step `app.layoutTree()`
     over the unfiltered overview (~5.5k nodes). Evidence: base `308ad37c6`
     fails identically at the same step under CPU load (58.8 s, "the host did
     not take the step in 30 s"), base idle 3× 23–33 s; CI attempt 2 passed
     32.1 s; locally branch layoutTree 5.9 s vs base 6.0 s. The check now
     walks the layout tree on the Composites section (415 nodes) while the
     overview counts stay asserted on the unfiltered overview: 5.1–5.3 s idle,
     11.0 s under 10 CPU burners, all assertions kept.
   - **P2-1 modal isolation**: app-level `notEditing` camera keys now check
     `previewLayerOpen()` (`web/kit/preview/preview-layer.ts`): explicit
     holds from forced overlay, contained card modals, anchored popup bay,
     canvas overlay control and page-wrapper canvas modals (`useCanvasModal`),
     plus a web-host DOM fallback (live dialog/alertdialog/.nsh-modal/
     dialog[open], popup listbox/menu outside `canvas-root`). The keymap effect
     re-arms when the last layer closes. Confirmed by TUI test, headless
     probe (`=` 100% under `Dialog:open`, 120% after close) and Playwright
     evidence (round-1 head `2a5996c26` zoomed 120% under the same overlay).
   - **P2-2 evidence binding**: `report.json` records `codeCommit`
     (`92abd792c…`), `beforeCommit` (`0707e65c7…`) and the served bundle names;
     screenshots/proposal/tasks counts aligned to 22 PNG / 23/23 checks.
   - **P3**: `weight-catalog.tsx` documents the Variant-only detection limit
     for re-selecting the same machine state (upstream
     `jixoai/nsh-solid-glass#215`); entry-switch reset covered by a TUI
     assertion.
7. **Delta review round (NO-MERGE on `948cb7cec`, one P2 remaining)**:
   - **P2-1 Escape→fit path**: `onKeyUp`'s `Escape` handler bypassed the layer
     gate (the review caught a forced `Dialog:open` + Escape fitting 100% → 4%
     and dropping the focused card). `components-canvas.tsx` routes `onKeyUp`
     through `onCameraKeyUp`, which checks `previewLayerOpen()` before `fit()`;
     `preview-canvas-overlay-keys.test.tsx` gains a key-up case (Escape keeps
     100% / focused Dialog while open; after close Escape→fit runs; the case
     fails on the ungated code with `expected "4%" to be "100%"` and is
     skipped on the headless phone engine that delivers no key-up).
   - **Rebase**: branch rebased onto `origin/main` `0707e65c7` (sg-v2.14.0 pin
     bump; no conflicts), submodule updated to sg-v2.14.0 (`b28e166`), affected
     suites and packages re-run at the new base.
   - **P3 note**: evidence is explicitly a local packaged `preview-app.tsx`
     before/after on Chromium 1259, not an alpha deploy (stated above).
8. **Upstream**: filed `jixoai/nsh-solid-glass#215` (PreviewPanel Variant
   picker should sync the State tab to the variant's mapped state); Keel's
   fix does not depend on it and needs no sg pin bump. The branch now sits on
   main's sg-v2.14.0 pin (`0707e65c7`) and still does not edit the submodule.
   **Follow-up `chore-sg-v2.14.1-bump` (#770, PR with the pin bump to
   `sg-v2.14.1`, PR #216 / issue #215):** sg now ships the additive
   `syncStateToVariant?: boolean` (default `false`) + `previewVariantState`;
   `ComponentsPreview.tsx` passes `syncStateToVariant`, so a Weight Variant
   pick sets `variantId` and `stateId` to the mapped tab in one update and
   `WeightPreview.test.tsx` asserts the synced State tab. Keel's
   `resolveWeightSelection`/`isVariantOnlyChange` stay as the fallback for
   unmapped/undeclared states and pins without the sync; the
   re-select-the-same-variant limit remains because nsh's Select reports
   `onChange` only for a value change.

## Capabilities

### Modified Capabilities

- `ui-composition`: the preview-panel requirements gain (a) Variant-only pick
  rendering the variant's machine state while a State pick keeps tab
  priority, (b) canvas camera keys working from load without a background
  click, (c) an open modal/sheet/popup layer holding the camera keys and
  re-arming them on close, and (d) the narrow-width anchor living inside the
  panel scroll instead of pinning a fixed strip over the stage.
