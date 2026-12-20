# Tasks — keel-sg-component-migration (S3 planning + batches)

Refs #528, #485, #519. This change is **planning only**: it records the S3
component migration batches, mappings, retained interfaces and upstream
contribution plan. It implements no product code, does not change the sg pin,
and does not edit issues or upstream.

## 0. Planning and documentation (this change)

- [x] 0.1 Fetched `origin/main` `e8ee0d1d` (v0.28.0, gitlink
  `third_party/nsh-solid-glass` = `66ab972` `sg-v1.7.0`) in a clean worktree
  `/private/tmp/keel-s3-plan`, branch `docs/s3-sg-component-plan`; did not touch
  the main dirty checkout.
- [x] 0.2 Read `openspec/changes/keel-s2-sg-shell/{proposal,design,tasks,
  specs/solid-glass-shell/spec.md}`, `keel-ui-sg-migration`,
  `keel-ui-sg-migration-slice2`, `keel-ui-sg-as-is` and issues #528/#485/#519;
  inspected PR #547 (`feat/s2a-native-shell`) to avoid duplicating shell work.
- [x] 0.3 Verified `sg-v1.7.0` public exports read-only
  (`/private/tmp/keel-s2a/third_party/nsh-solid-glass/src/sg/**`) and the
  47-module kit inventory: 8 consumed / 32 self-maintained with sg counterpart
  / 6 retained + `toolbar` wait-consume on upstream PR #81. Recorded naming/API
  facts (`sg.Field`/`GlassField` are text inputs, Keel `Field` maps to sg
  `FormField`; sg's only InputGroup is the AI composer variant and lacks
  `defaultValue`/`invalid`/`size` (it has `disabled`); `number-input` has 0
  product kit call sites; sg's pre-v1.8 component names/aliases).
- [x] 0.4 Wrote `proposal.md`, `design.md`, this `tasks.md` and
  `specs/solid-glass-component-migration/spec.md`, including B0–B4 batch
  coverage of all 32, the 6-retained + toolbar wait/consume interface table,
  the upstream contribution/communication section (§9 of `design.md`), PR #81
  wait list/intersections and the `open-intelligent` follow-up note.
- [x] 0.5 Ran `openspec validate keel-sg-component-migration --strict` and
  `git diff --check`.
- [x] 0.6 Recorded upstream release update for planning: latest **`sg-v1.7.2`**
  published (PR #82, merged; tag `sg-v1.7.2`, annotated object `77eeaa8`, commit `90f4233`; NativeShell/AppShell left-nav
  scroll + brand/search overlay header + sidebarBlur ramp; PR #82 also
  changed UnifiedShell layout, which S2 does not select and is outside the
  S2 baseline), including the v1.7.1 fixes (PR #80, tag
  `d1f1645`; #79 reactive appearance props, #78 Badge info tone/NativeShell
  collapseSidebar label/Tabs/CardTitle/CardDescription testIDs, #76 icons).
  The separate bump after S2-A targets **v1.7.2**, then a post-bump
  NativeShell/AppShell visual baseline review. `sg-v1.8.0` Batch 1 is upstream
  **PR #81** (OPEN, still re-review, head `adf750cf`, now based on v1.7.2, no tag) adding
  `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` (+ `MenuBar`/`MenuButton`/
  `Submenu`), `DataTable`/`Tree`/`Scrollbar` and `Drawer` (Sheet composition).
  `toolbar` moved from retained to wait/consume; no duplicate family draft; no
  unreleased pin. Did not bump the pin or open upstream actions.
- [x] 0.7 Committed only the planning files with title
  `docs(sg): plan S3 component migration (#528) 🤖jixoai/keel@wedge1⌨️` and
  trailer `🤖 wedge1`; pushed `docs/s3-sg-component-plan` and opened the PR with
  body marker `🤖jixoai/keel@wedge1⌨️`, `Refs #528 #485 #519`, planning-only
  note, 32/6+1 inventory, batch list, upstream wait/bump notes, acceptance and
  review request; not merged.
- [x] 0.8 Applied independent NO-MERGE review fixes on the same branch:
  `toolbar` moved to wait/consume on upstream PR #81 (no duplicate Toolbar
  family draft; DataTable/Scrollbar/Drawer intersections and earliest-tag
  policy recorded); B4 migrates toolbar's bounded overflow-menu dependency and
  deletes the legacy DropdownMenu exports (no compatibility/dual export) +
  B0 intra-kit/block-level shared-screen ownership; Empty→TA/no-paint a11y
  wrapper and Skeleton/Checkbox/Switch/Dialog/menus a11y pressure points
  recorded with selector/testID migration or residual; B0 lint is advisory
  (2 expected kit hits) and B2 is the first mandatory clean exit gate; the
  inventory guard checks 47 total + evolvable dispositions instead of freezing
  8/32/6+1; P2 counts/API/gate commands corrected. Re-ran
  `openspec validate --strict` and `git diff --check`; pushed the new head,
  did not merge.
- [x] 0.9 Updated the latest-pin plan after `sg-v1.7.2` release: the separate
  bump after S2-A now targets **v1.7.2** (commit `90f4233`, PR #82) instead of
  v1.7.1, records NativeShell/AppShell left-nav scroll/brand-search
  header/sidebarBlur
  ramp as post-bump visual baseline acceptance, and notes S2-A bump/post-bump
  sequencing. `sg-v1.8.0` PR #81 is still re-review/head `adf750cf`, now based
  on v1.7.2/no tag; no unreleased pin. Revalidated strict/diff and pushed same
  branch; not merged.
- [x] 0.10 Final NO-MERGE delta fixes: B4 now **migrates toolbar's bounded
  overflow-menu DropdownMenu dependency in the same PR** and deletes the
  legacy `DropdownMenu`/`DropdownMenuLabel`/`DropdownMenuSeparator` exports
  (no dual-export/compatibility exception); `preview-boundary` command fixed
  to `--web web --kit web/kit`; Card `size="sm"` count corrected to ≥12 tags/
  9 files (+1 open-intelligent); InputGroup disabled contradiction removed;
  proposal lint-hit counts unified; toolbar edge list corrected (IconButton,
  no Toggle) with missing edges added; shared-screen ownership clarified as
  block-level owners + B0 merge coordinator; v1.7.2 tag object/commit and PR
  #81 head `adf750cf` rebased onto `90f4233` recorded. Revalidated strict/diff;
  pushed new head, not merged.
- [x] 0.11 Closed the final B4 toolbar-overflow target contract: design §3.1
  fixes heading/group-label as non-interactive `Text` inside sg `DropdownMenu`
  using sg `text.muted()`/`text.faint()` + explicit literal
  `fontSize`/`fontWeight` (no Keel `typeScale`/`weight`; upstream request for a
  future `MenuSectionHeading`, replace when tagged), `margin` **removed** and
  mapped to `offset`/`popupStyle`/trigger-wrapper, menu-level a11y as
  trigger/item labels + accepted residual/upstream request, and
  `onOpenChange.reason` as an **accepted residual** (boolean approximates
  `dismiss`/`trigger`, cannot recover escape/outside/selection) with one B4
  adapter and deletion condition. Spec scenario and B4.4 list the
  replacements; B3.8 now says toolbar overflow is migrated by B4 and B3 does
  not change it. Revalidated strict/diff; pushed new head, not merged.
- [x] 0.12 Post-S2-A dependency bump consumed the planned wait status (separate
  PR `chore/sg-v1.8.1`, not this planning change): S2-A merged as `f41775ca`,
  then `third_party/nsh-solid-glass` moved `sg-v1.7.0` (`66ab972`) →
  **`sg-v1.8.1`** (annotated tag `5ff83383…` → commit
  `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`, `git ls-remote` verified no newer
  tag). That release contains `sg-v1.7.1`, `sg-v1.7.2` and `sg-v1.8.0` Batch 1
  (`Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/
  `Submenu`, `DataTable`/`Tree`, `Scrollbar`, `Drawer`, Calendar/DatePicker/
  TimeField, color family, EmojiPicker, Carousel, AspectRatio; `sg-v1.8.1`
  itself is demo-only: only `src/sg/version.ts` changes in `src/sg/**`).
  **Status update:** v1.7.2/v1.8.0 are now published and pinned — `toolbar`
  can be consumed (B4's bounded overflow-menu is still the first step, then a
  separate Toolbar-family migration after this pin), `DataTable`/`Scrollbar`/
  `Drawer` are available to B3/B4 spikes (no pre-tag wait wording left), and
  the 6 retained items remain retained (not covered by v1.8.1). Post-bump
  NativeShell visual evidence is under
  `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`; B0–B4
  code is not implemented by the bump. The historical 0.6–0.11 entries below
  keep their then-current wording.

## B0. Shared prerequisites (subagent `s3-b0-prereq`)

- [ ] B0.0 由子代理 `s3-b0-prereq` 执行：先完整阅读本 change 的
  `proposal.md`/`design.md`/`spec.md`/`tasks.md` 与 S2-A 结果；只改 B0 文件清单
  内文件；如果 B0 证据涉及 NativeShell/AppShell 视觉基线，S2-A 已合并
  （`f41775ca`）且 post-bump pin **`sg-v1.8.1`**（`312ad02`）与视觉复核已完成
  （`openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`），
  以新 pin 采集基线（v1.7.2 左导航滚动、brand/search overlay header、
  sidebarBlur ramp 已包含）；`toolbar`/`DataTable`/`Scrollbar`/`Drawer` 已随
  v1.8.0 发布并可消费（不再等 tag）。完成后在本 `tasks.md` tick 对应项并 commit
  （标题带 `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [ ] B0.1 As-is consumer lint baseline and scoping (NOT a green gate in B0):
  run `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs
  --self-test`; `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs
  --root web/src/ui/kit` (expected 2 hits: `select.tsx:30`,
  `combobox.tsx:31`); `node
  third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root web`
  (expected 4 hits: the 2 kit hits + 2 open-intelligent `menus.tsx` hits).
  Record B0 as **advisory/allowlisted** until B2. `--root` accepts one root, so
  run separate invocations; do not claim full `--root web` clean before the
  open-intelligent follow-up. **B2 exit gate** is the first mandatory green
  kit-scoped run after Select/Combobox migrate.
- [ ] B0.2 Add/activate a no-style-override guard for migrated kit components
  (script or kit test scanning migrated files for Keel surface/ink/geometry/
  style helpers passed to sg components; layout-only wrappers allowed only
  without paint); run `scripts/solid-glass-imports.mjs --self-test --web web`,
  `scripts/kit-imports.mjs --web web`, and an **evolvable disposition guard**:
  exactly 47 component modules, every module classified as consumed /
  migrating / retained / waiting, and no dual export/stale compound export.
  Do NOT freeze the current 8/32/6+1 partition as a CI constant; it changes as
  batches land (e.g. after B1 many modules become consumed). The planning
  snapshot is documentation, not a permanent count assertion.
- [ ] B0.3 Selector/a11y/touch contract: document and add shared test helpers
  for sg parts with/without testID (Label/Checkbox/Switch/Separator/Empty
  parts/menu items/etc.): preserve roles/accessible names/expanded/selected/
  disabled/invalid state, use no-paint layout wrapper testID/a11y only if
  needed or migrate selectors to localized label/text/role. Record the review
  audit counts (`Empty` 46, `Skeleton` 57, `Checkbox` 3, `Switch` 5,
  `Dialog` 2, `DropdownMenu` 5, `ContextMenu` 2, Empty child-part testIDs) and
  the per-batch strategy: no-paint wrapper, selector migration, or explicit
  Owner residual. Do not paint/scale sg controls for touch; record accepted
  touch deltas and require phone verification.
- [ ] B0.4 Form contract matrix (for B2): map Keel Field/FieldGroup/Input/
  Textarea/Select/Combobox/Switch/Checkbox/RadioGroup/NumberInput props/events/
  state/error/a11y to sg-v1.7.0, list unsupported props and the call-site
  migration/accepted-delta decision for each (Input height/touch, multiline/
  readonly/autoFocus/submitBehavior — `icon`/`trailing` are sg additions not
  gaps; Select/Combobox flags; Field orientation; NumberInput API;
  Checkbox/Switch row semantics + custom a11y); add/extend shared form harness
  fixtures without painting.
- [ ] B0.5 Per-batch block ownership, intra-kit dependencies and merge protocol:
  produce the call-site file lock list for B1–B4 from the inventory. Shared
  screens use **block-level owners plus a B0 merge coordinator**, not a single
  writer: `command-palette.tsx` → B4; `settings.tsx` → B2 for form blocks, B1
  for display blocks and B4 for dialog/sheet blocks; `work-navigation.tsx` →
  B3; `session-status-pane.tsx` → B1; root/system-bar overlay hosts → B4. The
  coordinator serializes registry-touching merges and no batch rewrites another
  batch's block. Record intra-kit edges (`toolbar → dropdown-menu` with
  `DropdownMenu`/`DropdownMenuLabel`/`DropdownMenuSeparator`/event-shaped
  `onOpenChange`/`margin`/`accessibilityLabel`, `toolbar → button` (IconButton
  only; no Toggle), `field → label`, `password-input → input-group`,
  `listbox → item`, `table → table-layout`, `empty parts → empty`,
  `menus → menu item parts`). B4 owns the **bounded `toolbar.tsx`
  overflow-menu migration** and deletes the legacy DropdownMenu exports; no
  compatibility adapter/dual export. Record shared aggregator protocol
  (`kit-manifest.tsx`, `preview-manifest.tsx`, generated registry/pages
  coverage: only one registry-touching PR merges at a time; serialized merge,
  rebase + regenerate after every merge; **B4 may merge before B3**, B3 waits
  for S2-C and B4's settings blocks wait for S2-B); coordinate with
  S2-A/B/C/D and forbid cross-batch edits.
- [ ] B0.6 Evidence/review runbook: add the script-generated HTML/JSON
  evidence template, changed-file coverage definition (`UNCOVERED=0`),
  390/768/1024/1440 × light/dark (plus TUI) matrix, `sourceDirtyAtCapture`,
  A/B/C axis checklists, fresh-context vision criteria and exact gate commands
  from `design.md` §7 (including `node scripts/kit-size-vocabulary.mjs
  --check` and `node scripts/theme-stock-equivalence.test.mjs`); no `/tmp`
  paths or production writes. If the baseline includes NativeShell/AppShell,
  record that S2-A merged (`f41775ca`) → `sg-v1.8.1` bump (includes v1.7.2
  shell changes) → post-bump visual review (`evidence/2026-12-20-sg-v1.8.1/`)
  happened before capture; do not use the pre-v1.7.2 shell as the S3 baseline.
- [ ] B0.7 Retained/waiting + upstream register: confirm the §9 table against
  source and land the register (no migrations, no upstream actions). Cover the
  **6 retained** (`input-group`, `item`, `listbox`, `nav-stack`,
  `password-input`, `status` — none of them is covered by `sg-v1.8.1`: checked
  the public `src/sg/index.ts`, no `Item`/`Listbox`/`Status`/`PasswordInput`/
  `NavStack` exports; the only `InputGroup` is the AI composer family) and
  **`toolbar` is published in `sg-v1.8.0`/`sg-v1.8.1` and consumable** (pin is
  `sg-v1.8.1`; no duplicate family draft). Include the ready-to-send
  `#NSH-Solid-Glass` briefing and the “wait for upstream version/tag; do not
  pin unreleased commit” wording for items still unpublished; no upstream
  repo/issue/PR/session changes until Owner confirmation.
- [ ] B0.8 Upstream release gate and waiting register: record current tags
  (**`sg-v1.8.1` is pinned** — annotated tag `5ff83383…`, commit
  `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`; latest published, verified by
  `git ls-remote` — superseding the earlier plan text: `sg-v1.7.2` `77eeaa8`/
  `90f4233` → v1.8.0 PR #81 merged/tagged `3d9a8ee0` → v1.8.1 demo patch
  `312ad02`). `sg-v1.8.0` Batch 1 is released and tagged; it adds
  `Toolbar`/`ToolbarGroup`/`ToolbarSeparator` + `MenuBar`/`MenuButton`/
  `Submenu`, `DataTable`/`Tree`/`Scrollbar`, `Drawer` (Sheet composition);
  record intersections with `toolbar`, `table`, `scroll-area`, `sheet` as
  **available on the pinned surface** (no pre-tag wait wording remains).
  Before each batch check upstream tags/releases + `#NSH-Solid-Glass`
  confirmation of coverage for the 32 and the 6 retained items. Any family
  under active upstream work goes to the waiting list with task wording
  “等上游版本/标签后再接，不 pin 未发布 commit”; do not pin an untagged
  commit and do not duplicate upstream work. Do not bump the pin or open
  upstream actions in B0.
- [ ] B0.9 Verification: `nsh check` web+kit where applicable; new guards/tests
  pass; existing kit/import/theme/alignment gates stay green; `git diff
  --check`; commit/PR with marker + trailer, only B0 files, open for review
  (do not merge).

## B1. Display/static components (subagent `s3-b1-display`)

- [ ] B1.0 由子代理 `s3-b1-display` 执行：先读本 change 计划；只改 B1 批内文件
  （下列 10 个组件、它们的测试/harness、对应 call-site 屏幕、B1 的
  manifest/preview/registry/pages 条目）；开始前执行 §9.5 上游等待 gate；
  完成后 tick 本批 tasks 并 commit（标题带 `🤖jixoai/keel@wedge1⌨️` + trailer
  `🤖 wedge1`）。
- [ ] B1.1 `alert.tsx`: thin adapter over sg `Alert`; map
  `variant`→`tone` (`default`/`destructive`), `title ?? ""`, forward
  description/icon/action/children/a11y/testID; delete old alert surface paint
  and `AlertTitle`/`AlertDescription` (migrate callers); update
  `basic`/`p1-*`/screen tests and selectors.
- [ ] B1.2 `avatar.tsx`: thin adapter over sg `Avatar`; map `default`→`md`,
  numeric size→nearest token (`sm`/`md`/`lg`/`xl`) or migrate call sites;
  forward src/name/fallback/accessibilityLabel/children/testID; delete
  `initialsOf` if no callers and old avatar paint; update tests
  (`basic`, screens, gallery).
- [ ] B1.3 `card.tsx`: thin adapter over sg `Card`/`CardHeader`/`CardTitle`/
  `CardDescription`/`CardContent`/`CardFooter`; map header leading/title/
  description/action/children/testIDs; drop `size="sm"` and unsupported
  hover/active/focus/focusable props via call-site migration (record accepted
  padding/interaction delta); delete `glassCard` paint; update 25-file call
  sites as owned by B0.
- [ ] B1.4 `empty.tsx`: **TA, not DR** — sg v1.7.0 `Empty` has no
  `accessibilityLabel` and 46 product call sites pass one. Keep a Keel `Empty`
  thin adapter with a **no-paint a11y/testID wrapper** around sg `Empty`, map
  `icon`/`title`/`description`/`action`/`children`, and migrate the 20-file
  call sites / 157 compound refs from `EmptyMedia`/`EmptyTitle`/
  `EmptyDescription`/`EmptyContent` to data props. Preserve/migrate child-part
  testIDs; record `tone` brand/danger→sg muted delta; if a11y review finds
  double announcement, record an explicit Owner residual instead of a styled
  local copy. Update selectors/tests/gallery.
- [ ] B1.5 `separator.tsx`: DR sg `Separator`; migrate label/orientation;
  drop decorative/accessibilityLabel/children (record a11y delta) and handle
  testID gap (no-paint wrapper or selector migration); delete old hairline
  paint.
- [ ] B1.6 `skeleton.tsx`: thin adapter for `lines` (stacked sg `Skeleton`s in
  gap-only layout wrapper) and for the **57 product `accessibilityLabel`
  call sites**: sg has no label prop and hides skeletons from AT, so use a
  no-paint wrapper carrying the label/testID or migrate selectors, or record
  an explicit Owner residual; delete old pulse paint.
- [ ] B1.7 `spinner.tsx`: thin adapter over sg `Spinner`; map numeric size to
  `sm`/`md`/`lg` buckets (record 14/16 delta), preserve tint/a11y/testID; delete
  old ring paint.
- [ ] B1.8 `progress.tsx`: thin adapter scaling `value*100`; preserve
  label/height/testID; drop `tone="danger"` (no sg counterpart; record
  residual) and delete old track/indicator paint; verify 2 product call sites.
- [ ] B1.9 `kbd.tsx`: thin adapter over sg `Kbd` (label→single cap; multi-key
  compose sg `Kbd`s with plain `+` or migrate to joined label); migrate/delete
  `KbdCap`; update `settings`/`composer`/basic tests.
- [ ] B1.10 `label.tsx`: thin adapter over sg `Label` (label→text,
  invalid→error); testID gap handled by no-paint wrapper or selector
  migration; delete old text style; update Field dependency/tests.
- [ ] B1.11 Update B1 `web/kit/kit-manifest.tsx` entries,
  `web/kit/preview/preview-manifest.tsx` variants/tags/composites, regenerate
  `kit-registry.generated.tsx` and preview registries/pages coverage; update
  B1 harnesses/tests (`basic`, `container`, `p1-*`, `alignment` as affected).
- [ ] B1.12 Upstream wait gate (`sg-v1.8.1` pinned): before starting/merging,
  check upstream tags/releases and `#NSH-Solid-Glass` scope for B1's 10
  components. `sg-v1.7.2` and `sg-v1.8.0` are published and pinned (Tabs/
  CardTitle/CardDescription testIDs are available now; B1's 10 components are
  not in the v1.8.0 Batch 1 families). Any component family under active
  upstream development moves to waiting — do not migrate it against an older
  pin, do not duplicate upstream work, do not pin an untagged commit; record
  “等上游版本/标签后再接，不 pin 未发布 commit”.
- [ ] B1.13 Evidence + review: script-generated before/after report per
  changed file at 390/768/1024/1440 × light/dark (+ TUI where reachable),
  changed-file coverage `UNCOVERED=0`, `sourceDirtyAtCapture` recorded; no
  Keel style overrides; independent A/B/C + fresh vision PASS with P0/P1 zero;
  run all gates in `design.md` §7; commit/PR open for review (do not merge).

## B2. Form components (subagent `s3-b2-forms`)

- [ ] B2.0 由子代理 `s3-b2-forms` 执行：先读本 change 计划与 B0 表单契约矩阵；
  只改 B2 批内文件（下列 9 个组件、**不改** `input-group` 实现、对应 call-site
  屏幕、B2 manifest/preview/registry/pages 条目、评估文档）；开始前执行 §9.5
  上游等待 gate；完成后 tick 本批 tasks 并 commit（标题带
  `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [ ] B2.1 `field.tsx`: thin adapter `Field`→sg `FormField` (NOT `sg.Field`/
  `GlassField`), map label/hint/error/required/disabled/children/testID;
  `orientation="horizontal"` gap migrate/record; `FieldGroup` remains only a
  no-paint layout wrapper or migrates callers; delete old label/error paint;
  update 15-file call sites/tests.
- [ ] B2.2 `input.tsx`: thin adapter over sg `Input`; map size
  `default`/`field`/`lg`→`md` and `sm`→`sm`, forward supported props/testID
  (`icon`/`trailing` are sg additions, use them instead of treating them as
  gaps); migrate/drop `height` (44px touch, record delta), `multiline`
  (→Textarea), `readonly`, `autoFocus`, `submitBehavior`, `focusStyle`; never
  pass Keel height/style override; update 22-file call sites and `form` tests.
- [ ] B2.3 `textarea.tsx`: DR sg `Textarea`; forward compatible props, delete
  old field frame; update tests/harness.
- [ ] B2.4 `checkbox.tsx`: thin adapter over sg `Checkbox`/`GlassCheckbox`
  (label/detail/checked/indeterminate/disabled/onChange); preserve the
  **3 custom `accessibilityLabel` call sites** and testIDs via no-paint
  wrapper/selector or explicit Owner residual; map rich `children` via
  call-site migration; record sg row layout/34px/divider delta; delete old box
  paint; update 7-file call sites and `form` TUI tests.
- [ ] B2.5 `switch.tsx`: thin adapter over sg `Switch`/`GlassSwitch`; map
  label/detail/checked/onChange/disabled; preserve the **5 custom
  `accessibilityLabel` call sites** and testIDs via no-paint wrapper/selector
  or explicit Owner residual; drop size/children via call-site migration;
  record 34×20 row delta; delete old track/thumb paint; update tests.
- [ ] B2.6 `radio-group.tsx`: thin adapter composing sg `RadioGroup` + sg
  `Radio` per option; map value/options/onChange/disabled/orientation→axis;
  drop optionStyle; testID wrapper; delete old nsh/base render; update 3-file
  call sites/tests.
- [ ] B2.7 `select.tsx`: thin adapter over sg `Select`; map items/value/
  onChange/placeholder/disabled/size/width/open/onOpenChange event→bool/
  a11y(required)/testID/style; map invalid/error where possible; migrate/drop
  defaultValue/defaultOpen/searchable/ghost/height/triggerLeading/
  renderItemLeading/placement/align; delete old trigger/popup paint; update
  17-file call sites and TUI/web tests.
- [ ] B2.8 `combobox.tsx`: thin adapter over sg `Combobox`; forward items/
  value/multiple/cleanable/error/disabled/size/width/emptyLabel/placeholder/
  testID/inputTestID; migrate/drop query control/defaultOpen/height/invalid/
  prefix/suffix/empty JSX/event-shaped onOpenChange; delete old field/popup
  paint; update call sites/tests.
- [ ] B2.9 `number-input.tsx`: DR sg `NumberInput`; migrate gallery/harness to
  sg's API (0 product kit call sites verified in B0; record superseding 2A's
  retained status and dropped legacy props); delete old implementation; update
  manifest/preview/tests.
- [ ] B2.10 `input-group` evaluation (no implementation change yet): compare
  Keel form InputGroup contract with sg AI InputGroup (frame padding/gap,
  input props: it lacks `defaultValue`/`invalid`/`size` and has `disabled`;
  button sizes, addon alignment, focus/invalid/disabled, controlled/
  uncontrolled); record recommendation (upstream generic form parity vs
  Owner-approved Keel business composite), draft issue/PR title/contract/
  acceptance/tests and session brief; keep current implementation frozen;
  state “等上游版本/标签后再接，不 pin 未发布 commit”.
- [ ] B2.11 `password-input` dependency: confirm it stays retained/frozen
  pending the InputGroup decision; record upstream generic candidate and no
  local restyle/fork; update B3 retained/waiting interface note if needed.
- [ ] B2.12 Update B2 manifest/preview/registry/pages entries; update form
  harness/tests (`form`, `p1-coverage`, affected TUI/web suites); verify
  retained input-group tests still pass.
- [ ] B2.13 Upstream wait gate (`sg-v1.8.1` pinned): before starting/merging,
  check upstream tags/releases and `#NSH-Solid-Glass` scope for B2's 9
  components and the 6 retained items (none of the 6 is in v1.8.1;
  `toolbar` is published and consumable in v1.8.0/v1.8.1); any component
  family under active upstream work moves to waiting — no migration against an
  older pin, no duplicate upstream work, no untagged pin; record “等上游版本/
  标签后再接，不 pin 未发布 commit”.
- [ ] B2.14 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; **lint exit gate:**
  `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root
  web/src/ui/kit` is clean after select/combobox migrate, and `--root web`
  shows only the 2 recorded open-intelligent hits; independent A/B/C + fresh
  vision PASS, P0/P1 zero; all §7 gates; commit/PR open for review (no merge).

## B3. Navigation/layout components (subagent `s3-b3-navigation`)

- [ ] B3.0 由子代理 `s3-b3-navigation` 执行：先读本 change 计划；只改 B3 批内
  文件（下列 6 个组件、它们的测试/harness、对应 call-site 屏幕、B3 manifest/
  preview/registry/pages 条目、保留项接口核对）；不从 `resizable*` 或旧 shell
  取文件；开始前执行 §9.5 上游等待 gate；完成后 tick 本批 tasks 并 commit
  （标题带 `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [ ] B3.1 `breadcrumb.tsx`: DR sg `Breadcrumb` data API (`items`); migrate
  compound `BreadcrumbList/Item/Link/Page/Separator/Ellipsis` call sites (2
  files/file refs) to items; delete old compound exports/paint; update
  tests/TUI.
- [ ] B3.2 `collapsible.tsx`: DR sg `Collapsible`; migrate `Collapsible` +
  `CollapsibleTrigger` call sites to open/onOpenChange/title/description/icon/
  children; delete `CollapsibleTrigger` and old header/panel paint; update the
  **26 product trigger refs (37 total including kit/gallery)** and tests.
- [ ] B3.3 `scroll-area.tsx`: DR sg `ScrollArea` after call-site cleanup;
  **use the released `Scrollbar`** (pinned `sg-v1.8.1`, `src/sg/kit/layout-parts.tsx`)
  when evaluating the v1.7.0 vertical-only API; confirm no product horizontal
  usage (grep/audit); migrate/drop scrollbar/fade/unsupported props; preserve
  maxHeight/contentStyle/testID; verify height/fill-parent scroll behavior in
  22-file call sites and web/TUI tests.
- [ ] B3.4 `segmented.tsx`: DR sg `Segmented`/data API; migrate `onSelect`→
  `onChange`, item count/accessibility label, drop size/height/fullWidth/
  itemAccessibilityPrefix; delete old tray/indicator paint; update 9-file
  call sites/tests.
- [ ] B3.5 `tabs.tsx`: DR sg `Tabs`/`Tab` data API; migrate `Tabs`/`Tab`/
  `TabsContent` (**8 product files / 133 Tabs/Tab symbols**) to items +
  conditional panels; delete `TabsContent` and old indicator/tab paint; update
  TUI/web tests and gallery entries; the pinned `sg-v1.8.1` (includes v1.7.2)
  carries the Tabs item/testID behavior; the testIDs are available now.
- [ ] B3.6 `table.tsx`: **evaluate the released `DataTable`/`Tree`** (pinned
  `sg-v1.8.1`, `src/sg/kit/data.tsx`); spike sg Table vs Keel `columns`/`bare`/
  table parts and the released DataTable direction. Prefer DR + call-site
  migration to sg Table/TableHead/TableCell widths/flex, or retain only a
  documented no-paint business layout wrapper translating `columns` tracks
  (no `glassCard` paint, no Keel surface override). If DataTable is the future
  family, record the DataTable direction instead of locking into Table; update
  `table-layout.test.tsx`, `table-geometry`, `table-columns`, books/board
  tables; record any unresolvable `bare`/template residual for Owner.
- [ ] B3.7 Retained/waiting interface verification: re-read `design.md` §4
  against the **6 retained** (`input-group`, `item`, `listbox`, `nav-stack`,
  `password-input`, `status`) and **`toolbar` (published/consumable in
  `sg-v1.8.0`/`sg-v1.8.1`)**; ensure their interfaces/tests are green, no
  migration claim, no new styling/variants, no duplicate Toolbar draft; record
  any drift in the batch PR (do not modify those implementations except a
  note/test if B0 assigned one).
- [ ] B3.8 Update B3 manifest/preview/registry/pages entries; update
  `p1-batch3*`, `table-layout`, affected TUI/web suites; ensure no stale
  compound refs; `toolbar-followup` remains green — toolbar's overflow
  dependency is migrated by B4, and B3 does not change that implementation.
- [ ] B3.9 Upstream wait gate (`sg-v1.8.1` pinned): before starting/merging,
  check upstream tags/releases and `#NSH-Solid-Glass` scope for B3's 6
  components. DataTable/Scrollbar intersections with `table`/`scroll-area`
  and Tabs/CardTitle/CardDescription testIDs are **released on the pinned
  `sg-v1.8.1`** (v1.8.0/v1.7.2); B3 evaluates the tagged surface. Any family
  under active upstream work moves to waiting — no migration against an older
  pin, no duplicate upstream work, no untagged pin; record “等上游版本/标签后
  再接，不 pin 未发布 commit”.
- [ ] B3.10 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; independent A/B/C +
  fresh vision PASS, P0/P1 zero; all §7 gates; commit/PR open for review (no
  merge).

## B4. Overlay components (subagent `s3-b4-overlays`)

- [ ] B4.0 由子代理 `s3-b4-overlays` 执行：先读本 change 计划；只改 B4 批内文件
  （下列 7 个组件、它们的测试/harness、对应 call-site 屏幕、B4 manifest/
  preview/registry/pages 条目，以及 **`toolbar.tsx` 仅 overflow-menu block**
  的 DropdownMenu 依赖迁移）；B4 **可先于 B3 merge**，但其 settings 调用点
  受 S2-B 门控；开始前执行 §9.5/§9.6 上游等待 gate；完成后 tick 本批 tasks 并
  commit（标题带 `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [ ] B4.1 `dialog.tsx`: thin adapter over sg `Dialog`; map size default→md,
  onOpenChange event→boolean, title/description/footer/maxHeight/testID; no
  product nav/fill usage found → migrate/drop `nav/navWidth/fill/showClose/
  closeOnEscape/closeOnBackdropPress` (record gaps); **a11y:** sg uses `title`
  as the accessible name and has no `accessibilityLabel` prop — preserve the
  **2 custom a11y call sites** via title/description migration, a safe
  no-paint wrapper, or explicit Owner residual; **spike** `command-palette`
  titleless/no-close/zero-padding Dialog vs sg Dialog header/close (accept sg
  native or record Owner residual; no Keel modal paint); update 15-file call
  sites/tests.
- [ ] B4.2 `alert-dialog.tsx`: thin adapter over sg `AlertDialog`/
  `ConfirmDialog`; map `destructive`→`tone="destructive"`, size→DialogSize,
  confirm/cancel labels/onConfirm/onCancel and `testID-*` parts; record close
  flag gaps; delete old dialog/card paint; update 15-file call sites/tests.
- [ ] B4.3 `sheet.tsx`: thin adapter over sg `Sheet`; map side/title/
  description/footer/width/fullscreen/testID and event→boolean; migrate/drop
  close flags/showClose; **use the released `Drawer` (Sheet right-edge
  composition, pinned `sg-v1.8.1`, `src/sg/kit/layout-parts.tsx`)** — keep
  Sheet migration, evaluate `Drawer` only where it replaces a Keel use case,
  do not duplicate it; delete old sheet/backdrop paint; update 15-file call
  sites/tests.
- [ ] B4.4 `dropdown-menu.tsx`: thin adapter over sg `DropdownMenu` + exported
  `MenuItem`/`MenuSeparator`; pass `MenuAction[]`/children; map
  `DropdownMenuItem` (`danger`→`destructive`, checked/shortcut/disabled)/label
  and preserve item `testID`/a11y. **Migrate toolbar's overflow dependency in
  the same PR (contract: design §3.1):** edit only `toolbar.tsx`'s
  overflow-menu block and apply these replacements:
  - heading/group label: non-interactive `Text` inside sg `DropdownMenu`
    children using sg `text.muted()`/`text.faint()` text roles plus explicit
    literal `fontSize`/`fontWeight` (e.g. 11/600) in that Text; never a
    `MenuItem`; do not use Keel `typeScale`/`weight`; same for every folded
    section heading; no old `DropdownMenuLabel` visual API. Allowed no-paint
    exception: owner B4, upstream request for `MenuSectionHeading`, replace
    when that primitive ships;
  - `margin`: **removed** (no prop/export); map per call site to sg
    `DropdownMenu.offset`/`popupStyle` or trigger-wrapper spacing;
    `ToolbarOverflow` keeps `offset={sideOffset ?? 6}` and does not pass the
    old `margin`;
  - menu-level `accessibilityLabel`: no sg prop → keep on trigger/IconButton
    and item labels; product-level need = accepted residual/upstream request,
    non-blocking B4; do not claim "preserve all";
  - `onOpenChange.reason`: **accepted residual** (sg boolean approximates
    `"trigger"`/`"dismiss"`; escape/outside/selection cannot be recovered);
    adapter maps boolean→old signature or the call site drops `reason`;
    compatibility layer lives only in B4's adapter/toolbar block, deleted when
    callers use the boolean API or toolbar consumes PR #81's Toolbar.
  Delete the legacy `DropdownMenu`/`DropdownMenuLabel`/`DropdownMenuSeparator`
  exports (no dual export/compatibility exception). Update 5-file call sites,
  `toolbar-followup` and tests.
- [ ] B4.5 `context-menu.tsx`: thin adapter over sg `ContextMenu`; map
  `menu`→children/`items`, event→boolean; sg has **no `disabled`/
  `accessibilityLabel`**, so handle `disabled` in the adapter or migrate and
  preserve the **2 custom a11y/testID call sites** via no-paint wrapper/
  selector or explicit Owner residual; `ContextMenuItem` testID/a11y
  forwarded; delete old popup paint; update 2-file call sites/tests.
- [ ] B4.6 `command.tsx`: thin adapter/spike over sg `Command`; map items→
  `CommandAction[]`, query/onQueryChange, `onSelect(id)`→item, placeholder/
  a11y/footer/testID; evaluate/document gaps (`autoFocus`, `loading`,
  `searchSuffix`, `maxHeight`, JSX `empty`, `header`, `searchable/filterable`,
  `onCancel`, `onHighlightChange`) in `command-palette`; migrate to sg native
  contract or record Owner residual (no style injection/local palette fork);
  update tests/gallery.
- [ ] B4.7 `tooltip.tsx`: thin adapter over sg `Tooltip`; map label→content,
  event→boolean, forward placement/align/delay/offset/disabled/a11y/testID;
  migrate `TooltipText`; delete old bubble paint; update 5-file call sites/
  tests.
- [ ] B4.8 Update B4 manifest/preview/registry/pages entries; update overlay
  harness/tests (`overlay`, `p1-*`, `command-palette`, `toolbar-followup`,
  TUI/web/affected screens); no stale compound refs; toolbar's overflow menu
  uses the new API and no legacy DropdownMenu export remains.
- [ ] B4.9 Upstream wait gate (`sg-v1.8.1` pinned): before starting/merging,
  check upstream tags/releases and `#NSH-Solid-Glass` scope for B4's 7
  components; the released `Drawer` (Sheet composition, `sg-v1.8.0`/`v1.8.1`)
  is not a new Sheet/overlay contract — do not duplicate it. Any family under
  active upstream work moves to waiting — no migration against an older pin,
  no duplicate upstream work, no untagged pin; record “等上游版本/标签后再接，
  不 pin 未发布 commit”.
- [ ] B4.10 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; independent A/B/C +
  fresh vision PASS, P0/P1 zero; all §7 gates; commit/PR open for review (no
  merge).

## Cross-batch / follow-up (unchecked; future work)

- [ ] X.1 Merge protocol verified: B0 → B1 → B4 → B2 → B3 recommended (B4 may
  precede B3; B3 waits for S2-C) and serialized for registry-touching PRs;
  each PR rebased and regenerated; no two registry-touching PRs merged
  concurrently; shared screens follow B0 block-level ownership + merge
  coordinator (no batch rewrites another's block; B4's bounded toolbar
  overflow-menu migration is the documented exception).
- [ ] X.2 S2 coordination: S2-A PR #547 merged before B1/B4 screen work starts;
  all settings blocks (B1/B2/B4) wait for S2-B, B3 workspace/work-navigation
  edits wait for S2-C; preview/gallery regenerations after/reconciled with
  S2-D; no S2/S4 shell/resizable files
  touched in S3 batches.
- [ ] X.3 Retained/waiting and S2 upstream items: after Owner confirmation,
  subagent may open the §9 issues/PRs or send the `#NSH-Solid-Glass` briefing;
  Keel waits for upstream version/tag before integrating; **never pin an
  untagged commit**; if upstream declines, record Owner decision before
  changing Keel. `toolbar` was published in `sg-v1.8.0` and is **pinned in
  `sg-v1.8.1`** (consumable; no duplicate draft); the 6 retained items remain
  retained (no matching exports in v1.8.1) and DataTable/Scrollbar/Drawer are
  available on the pinned surface. Ask upstream about the 6 remaining retained
  items; do not assume coverage or pin an untagged commit.
- [ ] X.4 `web/src/open-intelligent/**` follow-up: decide separately whether
  to re-vendor `open-intelligent-nsh` against sg or replace with sg; not part
  of S3; do not fold into the 32/6+1 inventory.
- [ ] X.5 S4 follow-up: delete remaining unused `tokens.ts`/`styles.tsx`/
  layout preview legacy only after S2/S3; update base specs (`ui-kit`,
  `component-sizing`, `ui-alignment`, `ui-craft`, `localization`,
  `web-test-baseline`) in each batch PR that changes their contracts.
- [x] X.6 `sg-v1.8.1` dependency bump (separate PR `chore/sg-v1.8.1`, post
  S2-A `f41775ca`; not this planning change): pinned the released commit
  **`312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`** (annotated tag `sg-v1.8.1`,
  object `5ff83383…`, verified via `git ls-remote`; never untagged main). The
  release includes **v1.7.2** (left-nav scroll, brand/search overlay header,
  sidebarBlur top ramp; v1.7.1 fixes: #79 reactive Badge/Dot/Button
  appearance, #78 Badge info tone + NativeShell collapseSidebar label +
  Tabs/CardTitle/CardDescription testIDs, #76 icons), **v1.8.0** Batch 1
  families (`Calendar`/`DatePicker`/`TimeField`, color picker family,
  `EmojiPicker`, `Carousel`, `DataTable`/`Tree`/`Scrollbar`, `Toolbar`/
  `ToolbarGroup`/`ToolbarSeparator`/`MenuBar`/`MenuButton`/`Submenu`,
  `AspectRatio`, `Drawer`) and **v1.8.1** (demo-only; `src/sg/**` only
  `version.ts`). NOTICE/smoke `SG_VERSION=1.8.1` + representative family
  assertions, README/design pin text, `nativeGlass={false}` for the opaque
  window, web/kit gates + `theme-stock-equivalence` (theme unchanged, sha256
  `3b0eb72b…`) were run in that PR; **post-bump NativeShell visual evidence**
  is `openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`.
  S3 batches may rely on the v1.7.2/v1.8.0 testIDs and families now.
- [x] X.7 `sg-v1.8.0` / PR #81 follow-up: PR #81 merged and **`sg-v1.8.1` is
  pinned** (see X.6), superseding the earlier “wait until PR #81 merges” text.
  `toolbar` is published/consumable (`Toolbar`/`ToolbarGroup`/
  `ToolbarSeparator` + `MenuBar`/`MenuButton`/`Submenu`), and `DataTable`/
  `Tree`/`Scrollbar`/`Drawer` are available for B3/B4 evaluation; the 6
  retained items remain retained (no matching exports in v1.8.1). No duplicate
  local family; any further upstream family still waits for a tag before pin.
