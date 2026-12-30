# Tasks: keel-sg-v2.12.0-bump

## 1. Pin bump

- [x] 1.1 `third_party/nsh-solid-glass` gitlink `84603cc7…` (sg-v2.11.0) →
      `fd32d9d7fefdae4096f728d504c0e00458bce9db4` (sg-v2.12.0, annotated tag
      object `88ed0b9cc0a36e8656052305aae4533211626601`, tagger
      `2026-12-30T12:02:43Z`, release `2026-12-30T12:08:33Z`; assets: macos
      20753754 sha256 `00516c48…`, web 20137175 sha256 `3ef1bd16…`,
      SHA256SUMS 188 sha256 `78a19dc6…`). Delta 9 commits / 47 files
      +3166/−214; `SG_VERSION` `"2.11.0"` → `"2.12.0"`; `src/sg/index.ts` adds
      `ChartStatCard` + 4 pure helpers + 4 types (unconditional `export * from
      "./kit/overlays"` already carried `DialogLayer`); theme/ and
      `scripts/lint-solid-glass.mjs` diffs empty; upstream counts 731 tests /
      78 files, contract gate 782, 140 entries / 280 components / 39 modules.
- [x] 1.2 `web/nsh.lock` / `web/kit/nsh.lock` restored unchanged; nsh pin
      untouched (0.11.x).

## 2. Keel #737 wiring (problem 2 — canvas modal containment)

- [x] 2.1 `web/src/ui/kit/components/dialog.tsx`, `alert-dialog.tsx`,
      `sheet.tsx`: additive `layer?: DialogLayer` (type imported from
      `../../solid-glass`, re-exported by the existing sg barrel wildcard)
      forwarded to the sg component; default `"window"` unchanged; docs in
      each header.
- [x] 2.2 `web/kit/preview/components-canvas.tsx` `PreviewWindowOverlay`:
      real Dialog/AlertDialog/Sheet rendered with `layer="container"` inside
      `canvas-overlay-stage-<entry>` (`position: "relative"`, 220 pt bounded
      while open, 0 while closed, `overflow: "hidden"`, Sheet width capped 248)
      **only for the canvas card path** (`EntryScenarioOptions.modalLayer =
      "container"`, passed by `CanvasCard`); the default `PreviewPanel` review
      and the isolated Presentation World keep `modalLayer = "window"` (sg
      default) and open the native window-layer modal; legacy
      `windowPopupRequest` still reported by the canvas card.
- [x] 2.3 `web/kit/preview/components-canvas.tsx` canvas first-paint/toolbar
      forced modal: `centerOnCard(..., modal=true)` aligns a taller-than-view
      modal card's bottom; a bounded timer schedule (`0/80/200/450/900 ms`,
      cleared by manual camera/pinch/scale/fit/reset) re-centers while the stage
      grows the card; first-paint focus is triggered from the layout callbacks
      (no reactive layoutTick/camera loop — avoids the web host's
      reactive-update limit); `applyOverlayState("open")` focuses the modal
      card.
- [x] 2.4 `web/kit/preview/canvas/layer-specimens.tsx`: Dialog / AlertDialog /
      Sheet main-canvas cards now render the real Keel adapters with
      `layer="container"` inside `layer-specimen-{dialog,alert,sheet}-stage`
      (220 pt, matching the canvas overlay stage so the full 290×218 pane/footer
      is never clipped; hand-drawn `dialogCard`/`scrim` removed); non-modal
      entries keep result specimens.
- [x] 2.5 `web/kit/preview/components-canvas.tsx` `CanvasCard` body bounded
      `Scroll` (`canvas-card-body-<entry>`, `CANVAS_CARD_BODY_MAX_HEIGHT =
      420`).
- [x] 2.6 Test wiring: `web/kit/ComponentsCanvas.test.tsx` (all three roles +
      containment in stage + close), `web/kit/preview/overlay-control.test.ts`
      (toolbar open → stage grows, panel inside stage), new
      `web/kit/preview/canvas/layer-specimens.test.tsx` +
      `layer-specimens.harness.tsx`, new
      `web/kit/preview/canvas/world-app.test.tsx`, new
      `web/kit/preview/canvas/presentation-app.test.tsx` (Presentation World
      opens the real window-layer modal, never a canvas container stage),
      `web/src/ui/kit/components/overlay.test.tsx` + `harness-overlay.tsx`
      (Keel adapter `layer="container"` for all three inside a positioned
      host).

## 3. PreviewPanel bay scroll verification (problem 1)

- [x] 3.1 Verified sg-v2.12.0's bounded bay in the packaged full host
      (`web/preview-app.tsx`): `?entry=BoardPage|SettingsScreen|Conversation`
      at 1280/390 dark/light — bay within 170..420, inner bay scroll
      `scrollHeight > clientHeight` for tall pages, wheel scroll moves
      `scrollTop`; the host's outer `preview-panel-scroll` still scrolls the
      panel + metadata (and 390 pickers).
- [x] 3.2 Evidence: `openspec/changes/keel-sg-v2.12.0-bump/evidence/capture.mjs`
      + `evidence/20261230-sg-v2.12.0/{report.json,report.html,screenshots/}`
      re-captured on the clean final head (sourceCommit = HEAD, sourceDirty = [],
      `--world-dist` layer-specimen containment + `--canonical-dist` Presentation
      World window-layer checks): 188/188 checks, 0 page errors, 36 screenshots.

## 4. Pin text, smoke test, OpenSpec migration docs

- [x] 4.1 `NOTICE` (`sg-v2.12.0`, commit `fd32d9d7…`),
      `design/PRODUCT-DESIGN.md`, `web/README.md`, `scripts/kit-disposition.mjs`
      pinned lists, kit comment current-pin headers,
      `s3-b0-form-contract.ts`, `openspec/specs/app-shell/spec.md`.
- [x] 4.2 `web/src/ui/solid-glass.smoke.test.tsx`: `SG_VERSION`/`sgVersion`
      2.12.0; sg-v2.12.0 pin comment; `ChartStatCard` + pure helper assertions
      (no-series undefined, window zero-fill/duplicate sum, failed folds
      deliveryFailed, negative clamps, UTC day key/start).
- [x] 4.3 `keel-sg-component-migration` design §9.9.20, tasks X.30,
      proposal/s3-b0-* current-pin updates; `keel-native-header-actions/design.md`
      current pin; historical `docs/releases/*` and archived changes untouched.

## 5. Gates

- [x] 5.1 `cd web && nsh check` clean.
- [x] 5.2 `nsh test --target tui src/ui/solid-glass.smoke.test.tsx` (3 tests
      pass; negative control: pre-bump 2.11.0 assertion fails on 2.12.0).
- [x] 5.3 Targeted tests: `kit/ComponentsCanvas.test.tsx` 26/26, `kit/preview/overlay-control.test.ts`
      + `kit/preview/canvas/layer-specimens.test.tsx` 9/9,
      `kit/preview/canvas/world-app.test.tsx` 1/1 (TUI+headless),
      `kit/preview/canvas/presentation-app.test.tsx` 2/2 (TUI),
      `src/ui/kit/components/overlay.test.tsx` 10/10, `kit/WeightPreview.test.tsx`
      7/7, `kit/ComponentsPreviewShell.test.tsx` 5/5.
- [x] 5.4 Remaining gates (see PR body): `kit-size-lint`, `kit-icon-lint`,
      `kit-imports`, `solid-glass-imports`, `sg-no-style-override`,
      `theme-stock-equivalence`, `ui-doctrine-lint`, `ui-composition-lint`,
      `i18n-lint`, `gen-weight-registry --check`, `gen-weight-renderers --check`,
      `pages-coverage --check`, `kit-disposition` (+ self-test),
      `site/scripts/check-citations.mjs`, `web-tests-shards --check`,
      `git diff --check`.

## 6. Not covered / follow-ups

- nsh 0.11.1 scoped modal host (Tab trap/focus restore/aria-modal inerting):
  upstream longbridge/nsh; tracked on jixoai/nsh-solid-glass#189.
- Product-level page modal wrappers (`DeleteDialog`/`FreezeDialog`/`ShareDialog`/
  `CommandPalette`/`SessionModelPicker`) stay on the default `"window"` layer;
  product call sites unchanged by design.
- `ChartStatCard` has no Keel product call site yet.
- Presentation World (`web/kit/preview/canvas/presentation/App.tsx`) keeps the
  native window-layer modal (real focus trap/Escape/back); the canvas cards are
  the only `layer="container"` opt-in (nsh 0.11.1 boundary above).
