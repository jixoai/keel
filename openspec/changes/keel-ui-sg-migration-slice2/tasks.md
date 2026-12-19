# Tasks — keel-ui-sg-migration-slice2 (2A pilot)

Issue #519 under #485. Slice 2A only: seven zero-consumer kit files move onto
Solid Glass through the barrel. 2B–2D are direction-only here.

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
