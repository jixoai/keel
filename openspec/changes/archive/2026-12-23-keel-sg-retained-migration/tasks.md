# Tasks — keel-sg-retained-migration

Refs: #528. Pin: `sg-v2.2.0` (`8aab89aa…` → `731782b0…`), no pin bump.

## 0. Change and baseline

- [x] 0.1 Worktree `/private/tmp/keel-retained-migration` from `origin/main`
  `96bf32d1` on branch `feat/sg-v2.22-retained-migration`; submodule init at
  pinned `sg-v2.2.0` (`731782b0`). Did not touch the main worktree or other
  agents' worktrees.
- [x] 0.2 Read `keel-sg-component-migration` `design.md`, `tasks.md`,
  `s3-b0-retained-upstream-register.md` §2.1, `s3-b2-input-group-password-evaluation.md`,
  the pinned sg consumer/ai/overlays sources, and B1–B4 PR patterns/evidence.
- [x] 0.3 Wrote `proposal.md`, `design.md`, this `tasks.md` and
  `specs/solid-glass-retained-migration/spec.md`.
- [x] 0.4 Committed the OpenSpec change before implementation (durable start;
  `f7fa5d47`).

## 1. Status (module 1)

- [x] 1.1 `web/src/ui/kit/components/status.tsx` → direct re-export of sg
  `Status` (+ `StatusProps`, `StatusTone` types); delete Keel tone aliases,
  dot/label style overrides and paint.
- [x] 1.2 Migrate `harness-p1-coverage.tsx`, `p1-coverage.test.tsx`,
  `kit-manifest.tsx`, `preview/preview-manifest.tsx` to sg tones
  (`ok/warn/bad/muted/busy`) and `detail`; remove old variants/notes.
- [x] 1.3 Update `EXCLUDED_KIT_EXPORTS` for `StatusTone`/`StatusProps`
  (sg consumer.tsx declarations) and remove obsolete entries; regenerate
  registry; run web/kit check + p1-coverage test.

## 2. PasswordInput (module 2)

- [x] 2.1 `password-input.tsx` → direct re-export of sg `PasswordInput`
  (+ `PasswordInputLabels`, `PasswordInputProps`); delete `PasswordInputToggle`
  and legacy props/paint; add legacy compound entry.
- [x] 2.2 Migrate harness/kit-manifest/preview to controlled `value`/`onChange`
  and `testID` + `-reveal`; tests pin masked default, reveal label flip,
  disabled/invalid/error.
- [x] 2.3 Update exclusions, manifests/registry; run tests.

## 3. Listbox (module 3)

- [x] 3.1 `listbox.tsx` → direct re-export of sg `Listbox` (+ `ListboxItem`,
  `ListboxProps`); delete compound parts, selection model, paint and
  keyboard extras; add legacy compound entries; record gaps in design/PR.
- [x] 3.2 Rewrite `harness-p1-batch3*.tsx` and `p1-batch3.test.tsx` against sg
  data `items` contract (single/multiple, disabled skip, Home/End, clamped
  arrows, groups, empty, disabled list, dynamic items) — non-vacuous assertions
  that fail on old behavior.
- [x] 3.3 Migrate kit-manifest Listbox entry & preview variants; update
  exclusions; regenerate registry; run tests.

## 4. Item (module 4)

- [x] 4.1 `item.tsx` → direct re-export of sg `Item`, `ItemGroup`,
  `ItemSeparator` (+ `ItemProps`, `ItemGroupProps`, `ItemSeparatorProps`);
  delete compound parts `ItemMedia/Content/Title/Description/Actions/Header/
  Footer`, variants/sizes/paint; add legacy compound entries.
- [x] 4.2 Rewrite `harness-p1-batch2.tsx` and `p1-batch2.test.tsx` Item
  assertions to sg row (title/description/leading/trailing/icon/selected/
  disabled/press, ItemGroup heading, ItemSeparator) and keep Toolbar tests
  green.
- [x] 4.3 Migrate kit-manifest Item/ItemGroup entries & preview variants; update
  exclusions; regenerate registry; run tests.

## 5. InputGroup (module 5)

- [x] 5.1 `input-group.tsx` → direct re-export of sg `InputGroup`,
  `InputGroupAddon`, `InputGroupButton`, `InputGroupInput`, `InputGroupText`,
  `InputGroupTextarea` (+ types); delete Keel frame/size/height/invalid paint,
  input/textarea styles, addon/button geometry, `InputGroupButtonSize`.
- [x] 5.2 Audit + migrate all product call sites (settings-credential,
  settings.tsx 3 sites, books/bots, books/accounts 4 sites): use sg `InputGroup`
  `orientation="inline"` or sg-backed kit `Input`/`Button` per gap; remove
  `fieldHeightProp()`/size/height usages and unused imports; preserve testIDs,
  labels, disabled/loading, read-only/copy/preview/regenerate semantics.
- [x] 5.3 Migrate `harness-input-group.tsx`, `input-group.test.tsx`,
  `kit-manifest.tsx`, `preview/preview-manifest.tsx`,
  `ComponentsPreview.tsx`, `preview/components-canvas.tsx` InputGroup demos to
  sg API and assert inline 36pt frame, prefix audio, button press, disabled,
  no Keel style override.
- [x] 5.4 Update `ui-alignment` rules/self-tests where they encode the old
  InputGroup `size="field"`/height contract; update exclusions/registry; run
  tests (kit + settings + books).

## 6. nav-stack + PageHeader + MenuSectionHeading (module 6)

- [x] 6.1 `nav-stack.tsx` → direct re-export of sg `NavStack`, `NavPage`,
  `createNavStack`, `PageHeader` (+ types); delete Keel NavStack/NavPage
  adapters, 48px header paint, `NavPageSlot`/`NavPageHeader`.
- [x] 6.2 Rewrite `harness-p0.tsx` and `p0.test.tsx` to sg NavStack `state` +
  `onChange(event.routes)` and explicit `header={<PageHeader .../>}` with back
  `IconButton`; migrate `kit-manifest` NavStack entry (`createNavStack`),
  add `PageHeader` manifest/preview entry and variants, update
  `KIT_COMPOSITE_CHILDREN`/`EXCLUDED_KIT_EXPORTS`.
- [x] 6.3 `toolbar.tsx`: replace hand-rolled `OverflowHeading` with sg
  `MenuSectionHeading` (delete exception + unused sgText import); update
  `toolbar-followup`/gallery assertions if needed and docs deletion condition.
- [x] 6.4 Regenerate registry; run p0/toolbar tests and typecheck.

## 7. Disposition, register and OpenSpec docs

- [x] 7.1 `scripts/kit-disposition.mjs`: empty `RETAINED` (keep evolvable),
  extend `LEGACY_COMPOUND_EXPORTS`, update comments; live counts after
  consumed=46/migrating=1/retained=0/waiting=0; `--self-test` + `--web web`.
- [x] 7.2 Update `s3-b0-retained-upstream-register.md` §2.1 (migrated
  disposition table, counts) and `keel-sg-component-migration` tasks/design
  current-state note; update this change's tasks.
- [x] 7.3 `openspec validate` (if CLI available) / strict checks; `git diff --check`.

## 8. Evidence + review

- [x] 8.1 Package before (`origin/main` `8dc2df917`, rebased from `4b2d5efc`
  after v0.32.1 landed) and after (head `438d08048`) web builds; wrote
  `capture.mjs` under
  `openspec/changes/keel-sg-retained-migration/evidence/2026-12-23-retained-migration/`
  and captured kit cards (Status, PasswordInput, Listbox, Item, ItemGroup,
  InputGroup, NavStack, NavPage, PageHeader, Toolbar) + Toolbar overflow popup
  (MenuSectionHeading) + full kit page at 390/768/1024/1440 × light/dark, ten
  affected product dialog states at the same matrix, and the six kit harness
  states at 1024 dark; non-vacuous before/after diff, luma/theme pairs,
  identical-cell disclosure, coverage (`UNCOVERED=0`),
  `sourceDirtyAtCapture=[]`; generated report.json/report.html/coverage.json
  (`350 captures, 1992 assertions, 0 failed, 0 uncovered, 45 changed files
  = 19 visual + 26 exemptions (23 type 1, 3 type 2)` after the #610 rebase
  recompute; original PR base `8dc2df917` had 44/19/25).
- [x] 8.2 Run gates on the rebased head: `nsh check` web+kit, kit `nsh test`
  (68/68), affected web TUI/web suites (input-group 5/5, p0 3/3, p1-batch2
  3/3, p1-batch3 5/5, p1-coverage 3/3, toolbar-followup 3/3, input-group web
  5/5, settings-models.web 10/10, settings-credential 2/2, settings-secrets
  7/7, books 新建服务账号 1/1, bots 密钥列表 1/1; settings-models 28/30 and
  settings-provider-add 32/37 are the same failures as base `8dc2df917`),
  `gen-registry --check`, `pages-coverage --check`, `kit-disposition`
  (`--self-test` + `--web web` clean 46/1/0/0), `sg-no-style-override`,
  `solid-glass-imports`, `kit-imports`, `ui-alignment`, size/icon lint,
  `theme-stock-equivalence`, `preview-boundary` (SOURCE-PASS),
  `web-tests-shards --check` (196 files), `site/check-citations` (1506),
  `site/parity`, `git diff --check`, `s3-evidence-template.mjs --check`
  bound to PR base..head (`8dc2df917..438d08048` original capture PASS — 44
  changed files; rebased final `2b92874fc..688bf1732` PASS — 45 changed
  files, UNCOVERED=0, clean capture).
- [x] 8.3 Commit(s) with `🤖jixoai/keel@<alias>⌨️` marker/trailer, push branch,
  open PR against `main` (PR #611, head `e59d6235`, base `2b92874fc` after the
  #610 rebase) with base/head/review/evidence sections, `Refs #528`, change
  name; no merge/tag. CI-red round fixed the 5 TUI-target assertions (probe-
  gated), P2/P3 review items, and recomputed the evidence coverage for the
  new base (45 changed files).
