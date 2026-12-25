# Tasks — keel-ui-sg-migration-slice2 (2A pilot)

Issue #519 under #485. Slice 2A only: seven zero-consumer kit files move onto
Solid Glass through the barrel. 2B–2D are direction-only here.

> **State update (2026-12-20, issue #531):** setup/baseline lines below quote the
> Slice 2A `sg-v1.2.0` (`30b40c0`) baseline; the current pin is `sg-v1.5.3`
> (`7f7ddfb`, PR #537).

## 0. Setup

- [x] 0.1 Worktree `keel-slice2a`, branch `feat/sg-slice2a` from `origin/main`
  (`b348fbd0`).
- [x] 0.2 `git submodule update --init third_party/nsh-solid-glass` at the
  pinned `30b40c0` (`sg-v1.2.0`).

## 1. OpenSpec

- [x] 1.1 Add `openspec/changes/keel-ui-sg-migration-slice2/` with
  `proposal.md`, `tasks.md` and the `solid-glass-adoption` spec delta.
- [x] 1.2 Record the 2A treatment matrix (direct / thin adapter / retained) and
  the 2B–2D façade direction (thin compatibility facades, batches, deletions,
  retained composites/table/tokens/no-sg components, Shell in Slice 3).
- [x] 1.3 `pnpm exec openspec validate keel-ui-sg-migration-slice2 --strict` is
  valid.

## 2. 2A implementation

- [x] 2.1 `link.tsx`: explicit re-export of sg `Link`; the old Keel
  `openWith`/`onOpen`/`quiet`/`visited`/`icon` implementation is deleted
  (zero product call sites; removal recorded in the spec/PR).
- [x] 2.2 `toggle.tsx`: `Toggle` is a thin adapter over sg `Toggle` that keeps
  `defaultPressed` / `onPressedChange`, `variant` / `size`, and the
  `TouchTargetContext` 44×44 floor; `ToggleGroup` is sg's data API
  (`options`/`value`/`onChange`/`axis`). The child/multiple group implementation
  is deleted.
- [x] 2.3 `accordion.tsx`: explicit re-export of sg `Accordion` (data API);
  `AccordionItem` / `Trigger` / `Header` / `Panel` are deleted.
- [x] 2.4 `pagination.tsx`: explicit re-export of sg `Pagination` (data API);
  the six compound pager exports are deleted.
- [x] 2.5 `popover.tsx`: explicit re-export of sg `Popover`; the overlay harness
  uses sg's `onOpenChange(open: boolean)`.
- [x] 2.6 `toast.tsx`: `Toast` is an explicit re-export of sg's card;
  `ToastViewport` is a thin adapter that keeps the product's
  `toasts: ToastItem[]`, `ToastTone` (`default | success | warning | danger`)
  and `onDismiss(id)` contract and maps it onto sg's viewport/cards. The old
  danger "copy error" face is deleted (zero product call sites).
- [x] 2.7 `number-input.tsx`: retained unchanged. sg's `GlassNumberInput` lacks
  `defaultValue`, `invalid`, `size`, `split`/`pair`, `prefix`/`suffix`,
  `placeholder`, `onSubmit` and `onFocus`/`onBlur`; this is recorded, not
  claimed as migrated.
- [x] 2.8 `web/kit/kit-manifest.tsx` entries updated: ToggleGroup and Pagination
  become data-API entries; Accordion becomes an `items` entry; Toast tones use
  `info`/`error`; Link drops `openWith`/`onOpen`. Toggle and NumberInput keep
  their shapes.
- [x] 2.9 `web/kit/preview/preview-manifest.tsx`: ToggleGroup variants use
  `axis`, Link variants use sg tones, Toast variants use `info`/`error`, and the
  obsolete AccordionItem composite children are removed.
- [x] 2.10 `web/kit/kit-registry.generated.tsx` regenerated; no `AccordionItem`
  or `Pagination*` imports remain.
- [x] 2.11 Harnesses/tests synchronised: `harness-p0` + `p0.test` (sg
  ToggleGroup/Link), `harness-container` + `container.test` (sg Accordion),
  `harness-overlay` + `overlay.test` (sg Popover, adapter viewport, error toast
  dismiss). `harness-p1-batch2`, `harness-toolbar-followup` and
  `harness-p1-coverage` keep working through the Toggle adapter / retained
  NumberInput.
- [x] 2.12 No product screen changed; `web/App.tsx` still uses
  `ToastViewport`/`ToastItem`/`ToastTone` unchanged.

## 3. Verification

- [x] 3.1 `cd web && nsh check` — exit 0.
- [x] 3.2 `cd web/kit && nsh check` — exit 0; `nsh test` — 61 passed, 0 failed.
- [x] 3.3 `nsh test src/ui/kit/components/{p0,container,overlay,p1-coverage,p1-batch2,toolbar-followup}.test.tsx`
  — all pass.
- [x] 3.4 `node scripts/kit-imports.mjs --web web` — clean.
- [x] 3.5 `node scripts/solid-glass-imports.mjs --self-test && --web web` —
  self-test PASS, scan clean.
- [x] 3.6 `node scripts/table-columns.mjs --web web`,
  `node scripts/ui-alignment.mjs --web web`,
  `node scripts/kit-icon-lint.mjs --web web` — all clean.
- [x] 3.7 `node web/kit/gen-registry.mjs --check` — registry freshness PASS.
- [x] 3.8 `node scripts/pages-coverage.mjs --check` — PASS.
- [x] 3.9 `git diff --check` — clean.
- [x] 3.10 Evidence: build the before/after `web/kit` gallery, capture every
  affected `ComponentsPreview` entry at 1280/390 × light/dark, run the TUI
  assertions, generate `evidence/2a-components/report.html` +
  `report.json` from a script, and record `baseCommit`, `codeCommit`,
  `sourceDirtyAtCapture` and changed-file coverage with `UNCOVERED=0`.

## 4. Delivery

- [x] 4.1 Committed with `🤖jixoai/keel@wedge1⌨️` plus the `🤖 wedge1`
  trailer and pushed `feat/sg-slice2a`:
  `f8e82f03` (code/spec), `e9460688` (evidence).
- [x] 4.2 Opened https://github.com/jixoai/keel/pull/520 with `Refs #519`,
  `Refs #485`, the per-component treatment, the deleted-export list,
  verification numbers, the evidence report and the 2A exclusions
  (NumberInput retained). It is open and not merged.

## Verification record (2026-12-19, worktree `keel-slice2a`)

Baseline: `origin/main` `b348fbd0`; sg submodule `30b40c0` (`sg-v1.2.0`).

- `cd web && nsh check` — exit 0.
- `cd web/kit && nsh check` — exit 0 (the three pre-existing unknown-class
  warnings only).
- `cd web/kit && nsh test` — 61 passed, 0 failed.
- `cd web && nsh test src/ui/kit/components/basic.test.tsx` — 3 passed.
- `cd web && nsh test src/ui/kit/components/p0.test.tsx` — 3 passed.
- `cd web && nsh test src/ui/kit/components/container.test.tsx` — 3 passed.
- `cd web && nsh test src/ui/kit/components/overlay.test.tsx` — 10 passed
  (including the four-way tone mapping test).
- `cd web && nsh test src/ui/kit/components/p1-coverage.test.tsx` — 3 passed.
- `cd web && nsh test src/ui/kit/components/p1-batch2.test.tsx` — 3 passed.
- `cd web && nsh test src/ui/kit/components/toolbar-followup.test.tsx` — 3
  passed (the 44×44 toggle floor still holds through the adapter).
- `node web/kit/gen-registry.mjs --check` — registry freshness PASS.
- `node scripts/pages-coverage.mjs --check` — PASS (42 total, 9 preview, 33
  UNCOVERED page rows unchanged).
- `node scripts/kit-imports.mjs --web web` — clean.
- `node scripts/solid-glass-imports.mjs --self-test` — PASS;
  `--web web` — clean.
- `node scripts/table-columns.mjs --web web` — clean.
- `node scripts/ui-alignment.mjs --web web` — clean.
- `node scripts/kit-icon-lint.mjs --web web` — clean.
- `node scripts/kit-size-vocabulary.mjs --check --require-typings` — current;
  `kit-size-lint --self-test` — PASS; `--web web` — clean.
- `node scripts/preview-boundary.mjs --web web` — SOURCE-PASS.
- `node scripts/web-tests-shards.mjs --check` — 187 files, union matches.
- `pnpm exec openspec validate keel-ui-sg-migration-slice2 --strict` — valid.
- `git diff --check` — clean.

Evidence: `evidence/2026-12-19-2a-components/` — 36 full before/after pairs plus
36 component-region pairs (144 PNGs), 9 entries (8 migrated + the retained
NumberInput control) × 1280/390 × light/dark; 19 changed files, `UNCOVERED=0`,
capture errors 0; six TUI commands recorded with their pass counts;
`report.json` records `baseCommit` `b348fbd0`, `diffBase` `b348fbd0`,
`sourceDirtyAtCapture` (the 19 files) and the `codeCommit` stamped after the
delivery commit.

NumberInput is the control: it is absent from the changed-file list (retained),
and its component-region pairs are asserted pixel-identical. The full-page pairs
may differ in the gallery header because the header reports the kit's public
export counts, which changed when the old compound exports were deleted.

## Review fixes (2026-12-19, NO-MERGE P1s)

- [x] P1-1 `web/kit/preview/components-canvas.tsx`: `PreviewTriggerPopup` and
  `PreviewContextMenu` accept both sg's `onOpenChange(open: boolean)` and the
  old `{ open }` event, so the gallery Popover trigger opens again.
- [x] P1-2 `web/kit/preview/components-canvas.tsx`: the Toast preview passes
  `onClose` to sg's Toast (not `onDismiss`); the product `ToastViewport`
  `toasts[]`/`onDismiss` contract is untouched.
- [x] P1-3 Evidence: Popover/Toast captures force the real overlay open from
  the preview URL, assert the opened entity's text in both phases, and require
  their component-region pair to differ. NumberInput's component region is
  required to be pixel-identical. The report now shows full + component crops
  and an `Open` column.
- [x] P1-4 `toast.tsx` exports `glassToastTone` (excluded as a helper);
  `overlay.test.tsx` asserts `default→info`, `success→success`,
  `warning→warning`, `danger→error`, `undefined→info`. Mutation check:
  changing `danger→success` made the suite fail
  (`9 passed, 1 failed`, `expected "success" to be "error"`); restoring the
  mapping returned `10 passed, 0 failed`.

## 5. 2B-1 — Button / IconButton / Badge facades (2026-12-19)

Issue #519, batch 2B-1. The kit keeps its public component exports and the
53 Button / 47 Badge / 10 IconButton call sites; the old faces are deleted.

- [x] 5.1 Worktree `keel-slice2b`, branch `feat/sg-slice2b` from `origin/main`
  `6dd355b6`; `git submodule update --init third_party/nsh-solid-glass` at
  `30b40c0` (`sg-v1.2.0`).
- [x] 5.2 Read sg `src/sg/kit/base.tsx` (`Button`, `IconButton`, `Badge`) and
  Keel `button.tsx` / `badge.tsx`; inventory the real props used by every call
  site (Button: variant/size/label/icon/iconTrailing/children/disabled/invalid/
  selected/loading/onPress/accessibilityLabel/testID/tooltip/style/hoverStyle/
  activeStyle/focusStyle; Badge adds onPress/truncate; IconButton adds size).
- [x] 5.3 `button.tsx`: `Button` is a thin facade over `sg.Button`;
  `IconButton` is a square `sg.Button` (the vendor `sg.IconButton`'s 26/32/38
  box, 14/16 glyph and selected glass fill did not match the Keel top bar). The
  old face table, `NativeButton` face wiring, Spinner swap and 28px square math
  are deleted; only the disabled face keeps `nsh/base`'s Button for the 0.5
  fade. `ButtonGroup` stays the kit's row (sg has no group). `buttonFace` is
  deleted and dropped from the preview exclusion map; `mergeStyle` is the new
  style-boundary helper (excluded as a helper).
- [x] 5.4 `badge.tsx`: `Badge` is a thin facade over `sg.Badge`; the old
  `badgeTint` / `badgeFinish` tables are deleted. `variant→tone` maps
  default/secondary/destructive/outline/success/warning directly; `info` and
  `ghost` ride sg `secondary` with the kit's repaint/ink fallbacks. `onPress`
  keeps a pressable wrapper (sg Badge is not pressable); `truncate`, `disabled`,
  `accessibilityLabel`, `testID` and `style` are preserved.
- [x] 5.5 Prop reactivity: NSH updates bindings instead of re-running a child
  component, so every prop-derived value in the facades is an accessor read in
  JSX and the values sg snapshots at mount (`variant`/`size`/`icon`) key an
  `Each` that remounts the sg control when they change. A TUI reproducer
  (dynamic provider status) caught the first draft's cached `variant`; after the
  fix the same scenario reports `success`, not `destructive`.
- [x] 5.6 Icons: `icon-alias.ts` maps the two Keel names with an identical sg glyph
  (`dots`→`ellipsis`, `external`→`external-link`) and keeps the other 27 names
  with no sg equivalent on Keel's `Icon`; every existing `IconName` still
  renders with its shipped shape. No direct vendor import was added.
- [x] 5.7 `web/kit/preview/preview-manifest.tsx` exclusion map updated
  (`buttonFace` removed, `mergeStyle` added); `web/kit/kit-registry.generated.tsx`
  regenerated.
- [x] 5.8 `cd web && nsh check` — exit 0.
- [x] 5.9 `cd web/kit && nsh check` — exit 0 (the three pre-existing unknown
  class warnings); `nsh test` — 61 passed, 0 failed.
- [x] 5.10 `cd web && nsh test` for basic / p0 / container / overlay /
  p1-coverage / p1-batch2 / p1-batch3 / toolbar-followup / alignment — all
  pass (3/3/3/10/3/3/8/3/4).
- [x] 5.11 Gates: `gen-registry --check`, `pages-coverage --check`,
  `kit-imports`, `solid-glass-imports` (self-test + scan), `table-columns`,
  `ui-alignment`, `kit-icon-lint`, `kit-size-vocabulary` + `kit-size-lint`,
  `preview-boundary`, `web-tests-shards --check` — all clean.
- [x] 5.12 `openspec validate keel-ui-sg-migration-slice2 --strict` — valid;
  `git diff --check` — clean.
- [x] 5.13 Evidence: script-generated before/after matrix for Button,
  IconButton and Badge (variant × size × state) plus the affected main screens
  (Board, Records, Teams, Settings/Models, Plugins, Login) at 1280/390 ×
  light/dark; assertions cover light/dark luminance, real before/after
  differences, every icon rendering, and `UNCOVERED=0`; `baseCommit`,
  `codeCommit`, `diffBase` and `sourceDirtyAtCapture` are recorded.

## 2B-1 verification record (2026-12-19, worktree `keel-slice2b`)

Baseline: `origin/main` `6dd355b6`; sg submodule `30b40c0` (`sg-v1.2.0`).

- `cd web && nsh check` — exit 0.
- `cd web/kit && nsh check` — exit 0 (the three pre-existing unknown-class
  warnings); `cd web/kit && nsh test` — 61 passed, 0 failed.
- `cd web && nsh test` — basic 3, p0 3, container 3, overlay 10, p1-coverage 3,
  p1-batch2 3, p1-batch3 8, toolbar-followup 3, alignment 4: 40 passed.
- `cd web && nsh test --target web src/screens/board/board.web.test.tsx` — 15
  passed. The first size mapping grew `default` buttons to 34px and this gate
  caught it (`expected 34 to be 28`); the final mapping is by height
  (`sm/default → sg sm`, `field/lg → sg md`) and the 34/38/28 role ladder holds.
- `cd web && nsh test --target tui src/screens/settings-about.tui.test.tsx` —
  3 passed. The CI shard caught the Badge facade's first wrapper: a call site's
  `alignSelf: "flex-start"` stayed on the inner pill, so the accessible outer
  wrapper stretched to 696px. The facade now copies layout keys
  (`alignSelf`/`flexShrink`/margins/box) to the wrapper and keeps visual keys on
  the pill; the build badge is back under 200px.
- `node web/kit/gen-registry.mjs --check` — PASS; `node
  scripts/pages-coverage.mjs --check` — PASS.
- `node scripts/kit-imports.mjs --web web` — clean;
  `node scripts/solid-glass-imports.mjs --self-test && --web web` — PASS/clean;
  `node scripts/table-columns.mjs --web web` — clean;
  `node scripts/ui-alignment.mjs --web web` — clean;
  `node scripts/kit-icon-lint.mjs --web web` — clean;
  `node scripts/kit-size-vocabulary.mjs --check --require-typings` — current;
  `node scripts/kit-size-lint.mjs --self-test && --web web` — PASS/clean;
  `node scripts/preview-boundary.mjs --web web` — SOURCE-PASS;
  `node scripts/web-tests-shards.mjs --check` — 187 files, union matches.
- `pnpm exec openspec validate keel-ui-sg-migration-slice2 --strict` — valid;
  `git diff --check` — clean.
- Evidence: `evidence/2026-12-19-2b1-buttons/` — 216 kit pairs (Button 9
  variants/sizes × 3 states, Badge 8 variants × 3 states, IconButton × 3
  states), 24 main-screen pairs (Board, Records, Teams, Settings/Models,
  Plugins, Login × 1280/390 × light/dark) and 2 icon-matrix captures (56 names
  × Button/Badge/IconButton, 1280/390 dark); 482 PNGs, 9 changed files,
  `UNCOVERED=0`, capture errors 0. `report.json` records `baseCommit`
  `6dd355b6`, `diffBase` `6dd355b6`, `sourceDirtyAtCapture` (the nine source
  files) and the `codeCommit` stamped after the delivery commit.
- Reactivity reproducer: a temporary TUI test rendered a Badge whose
  `variant` signal changed after mount. The first facade draft kept the old
  tone (`destructive` after the provider resolved to `success`); after moving
  every prop-derived value into JSX bindings and keying the sg mount on
  `variant`/`size`/`icon`, the same reproducer reports `success`. The temp
  fixtures were deleted before delivery; the Settings/Models evidence shows the
  provider pills green in the final build.

## 6. 2B-1 delivery

- [x] 6.1 Committed the code/spec as `b5a4f201` (the 2B-1 facade, the
  height-based size fix and the Badge wrapper layout fix) and the evidence as
  `580732b9`, with the `🤖jixoai/keel@wedge1⌨️` subject and `🤖 wedge1`
  trailer; pushed `feat/sg-slice2b`.
- [x] 6.2 Opened https://github.com/jixoai/keel/pull/521 with `Refs #519`,
  `Refs #485`, the API/icon mapping, the deleted-export list, the behavior
  differences, the verification numbers and the evidence report. It is open
  and not merged.

## 7. 2B-1 independent review fixes (2026-12-19, round 2)

Two independent reviews (delivery-gate A/B/C and vision) returned NO-MERGE:
one P1 light-theme contrast cluster plus five vision P1 regressions from
inheriting sg's surface/selected/size, and a batch of P2 metrics/evidence
gaps. The fix keeps the facade but restores Keel's visual contract.

- [x] 7.1 Contrast (P1). Badge status labels now use `foreground` instead of
  the hue: light success 2.77, warning 2.46, info 3.38, destructive 3.85
  before → measured on the actual tint 13.63 (success), 13.89 (warning), 13.17
  (info), 12.25 (destructive); dark 15.61/15.58/15.53/15.77. Badge
  default/secondary/ghost ink keeps `primaryForeground`/`secondaryForeground`/
  `mutedForeground` (17.34/12.37/5.44 light; 15.71/14.65/7.8 dark).
  Destructive Button is a solid `destructive` pane with `primaryForeground` ink
  (4.57 light / 6.49 dark). Measured minimum across all Badge/Button variants is
  4.57 light and 6.49 dark.
- [x] 7.2 Badge margin double-apply (P2). `splitStyle` sends layout keys
  (`alignSelf`, `flexShrink`, margins, box) to the accessible wrapper and keeps
  visual keys on the pill; the border is a single 1px frame, so a call site's
  `borderColor` still wins and the About build badge is under 200px, not 696.
- [x] 7.3 Badge surface and info pill (vision P1). The old `FALLBACK`/`BORDER`
  module snapshots were removed; `surfaceOf`/`borderOf` read tokens inside
  render, so the info pill survives a theme switch and the app build. The pill
  keeps Keel's 20px box, 12px padding, 4px gap and 12px label
  (`justifyContent: "center"` for a stretched parent).
- [x] 7.4 Primary/selected demotion (vision P1). Button keeps Keel's
  `glassPrimary`/`glassControl` resting face; `selected` is accessibility state
  only. Measured: default and selected-primary backgrounds are identical
  (`rgb(22,22,22)` light, `rgb(235,235,235)` dark), so sg's selected grey glass
  cannot demote a primary button.
- [x] 7.5 IconButton regression (vision P1). It is a square `sg.Button`, not
  `sg.IconButton`: box 24/28/32/34px, 16px glyph, selected face transparent;
  the top-bar sound control no longer paints a grey block or shrinks its glyph
  from 14 to 16.
- [x] 7.6 Button/Badge metrics (vision P2). Button label 15px medium, gap 4px,
  horizontal padding 8/12px, heights 24/28/32/34; Badge 20px box / 4px
  horizontal padding / 1px frame / 12px label; disabled opacity 0.5 on both
  Button and IconButton. The probe reads the 15px label font size and the
  Button width from the packaged build.
- [x] 7.7 Hover/active/focus and remount (P2). Hover/active wrapper copies the
  call site's `borderRadius`/`borderCurve`/layout keys, focus is merged into
  the sg style, and an icon-only change remounts the keyed glyph instead of the
  press target, so focus survives `file→check`/volume switches.
- [x] 7.8 Icons (P2). `icon-alias.ts` is an exhaustive `Record<IconName, …>`
  over all 56 names (`dots`→`ellipsis`, `external`→`external-link`); 27 names
  fall back to Keel's `Icon`. `icon-alias.test.ts` pins the aliases and the
  fallback count; no vendor import was added.
- [x] 7.9 Proposal (P2). `proposal.md` now records slice 2B-1 (scope, facade
  contract, icon table, gates, evidence) instead of only 2A.
- [x] 7.10 Evidence (P2). The capture now uses a fixed clock, component-region
  crops for every screen and state, an enabled Login (both native fields
  filled), Teams detail (captain badge), Settings/About (build badge), the
  destructive confirm dialog, tooltip-wrapped buttons and every interaction
  state (selected, selected-primary, loading, disabled, disabled icon+label,
  disabled IconButton, hover, destructive hover/press, press, focus,
  focus-inset, tooltip). It asserts contrast, sizes, disabled 0.5,
  primary-selected parity, IconButton-selected transparency, the 15px label
  from the packaged build, and `UNCOVERED=0`, and records `baseCommit`,
  `codeCommit` (from `HEAD`), `diffBase`, the real
  `sourceDirtyAtCapture`/`gitStatusAtCapture`, `changedFilesAtCapture` and both
  builds' bundle hashes.
- [x] 7.11 Pixel-identical pairs are parity evidence, not failure: 216 kit
  pairs = 60 changed + 156 identical (Keel's restored destructive/solid faces,
  Button resting faces, Badge light/dark halves); 32 screen pairs = 28 changed
  + 4 identical (Login at 1280/390 × light/dark, whose only changed controls are
  pixel-identical Buttons). The freshness proof is the before/after bundle hash
  pair, not a forced pixel difference.
- [x] 7.12 Disabled icon+label (P1). `styleOf()` now states
  `flexDirection:"row"`/`alignItems:"center"`/`justifyContent:"center"` for both
  faces; the disabled `nsh/base` face no longer stacks the glyph above the
  label or overflows the pill. Evidence adds disabled `icon+label` Button and
  disabled IconButton at 1280/390 × light/dark, and asserts the icon and label
  are on one line, the label is single-line and inside the button box, the row
  stays 28px, and the IconButton glyph is 16px and centered.
- [x] 7.13 Tooltip crop (P2). The tooltip state clip is the union of the
  anchored control and the `Tooltip body` leaf; the capture asserts the clip is
  at least 100×60 and still reads the tooltip body, instead of the old 132×44
  button-only crop.
- [x] 7.14 Press isolation (P2). Press is captured before focus, with
  `document.activeElement.blur()` and the mouse moved away before pressing;
  the release and another blur happen after the shot, so the focus ring cannot
  leak into the press image.
- [x] 7.15 Probe truth (P2). `FACADE_PROBE` now measures the Button label
  `fontSize` (asserted 15px), the Button width (>0), and the disabled geometry,
  so the 7.6/7.10 claims about the packaged build are backed by assertions.
- [x] 7.16 Destructive hover/press (P1). Destructive runs on `nsh/base` with a
  facade-owned state face: hover mixes the destructive token 88% toward the
  theme foreground, press 82% (darker in light, lighter in dark), so the
  `primaryForeground` ink keeps its contrast instead of sg's glass-state wash
  (~1.1–1.4:1). Evidence adds destructive hover/press at 1280/390 × light/dark
  and asserts the live composited contrast ≥4.5. Mutation check: swapping the
  face back to `glassState` measured 1.40 (light) / 1.12 (dark) and failed the
  assertion, so the gate is not vacuous.
- [x] 7.17 focusStyle semantics (P2). `focusStyle` is no longer merged into the
  resting style; any control with a call-site `focusStyle` (including the eight
  `focusRingInset()` sites) runs on `nsh/base` with
  `focusVisibleStyle={mergeStyle(focusRing(), focusStyle)}`, so the inset
  `outlineOffset: -2` survives keyboard focus instead of sg's `1`. Evidence
  adds a focused inset control and asserts `outlineOffset === "-2px"` and a 2px
  outline.
- [x] 7.18 Contrast probe (P2). The probe resolves `color(srgb …)`/resolved
  `color-mix()` through a 1×1 canvas instead of the rgb-only regex, so Badge
  tint contrast is measured against the actual pill; the info/status tint
  assertions now read the tint, not the page.
- [x] 7.19 Docs. Spec corrected to Badge 4px horizontal padding, variant-only
  pill remount (icon remounts the glyph), and disabled switching/remounting;
  `icon-alias.test.ts` adds a uniqueness/length check on its 56-name list while
  the `Record<IconName, …>` remains the exhaustive compile-time gate; evidence
  `codeCommit` is derived from `HEAD` (no hand-written hash).

### Round-2 verification record

- `cd web && nsh check` — exit 0. `cd web/kit && nsh check` — exit 0;
  `cd web/kit && nsh test` — 61 passed, 0 failed.
- `cd web && nsh test` — 1427 tests: 1384 passed, 41 failed, 2 skipped. Forty
  failures are the same set `origin/main` `6dd355b6` produces (1426 tests: 1384
  passed, 40 failed, 2 skipped); the extra is the conversation TUI case
  "运行中的队列、引导与停止保留明确状态", which passes on its own rerun (5.4s)
  and is a parallel-load flake.
- `node web/kit/gen-registry.mjs --check` — PASS; `pages-coverage --check` —
  PASS; kit-imports, solid-glass-imports (self-test + scan), table-columns,
  ui-alignment, kit-icon-lint — clean.
- `openspec validate keel-ui-sg-migration-slice2 --strict` — valid;
  `git diff --check` — clean.
- Evidence: `evidence/2026-12-19-2b1-buttons/` — 216 kit pairs, 32 screen pairs
  (Board, Records, Teams, TeamsDetail, SettingsModels, SettingsAbout, Plugins,
  Login × 1280/390 × light/dark), 4 icon captures (56 names × 3 controls), 56
  after-only state captures (13 states × 2 viewports × 2 themes + destructive
  dialog × 4), `UNCOVERED=0`, capture errors 0. Bundle identity differs
  before/after for both kit and app (freshness proof).
