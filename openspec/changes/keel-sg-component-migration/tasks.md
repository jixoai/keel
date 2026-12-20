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
  / 7 retained. Recorded naming/API facts (`sg.Field`/`GlassField` are text
  inputs, Keel `Field` maps to sg `FormField`; sg's only InputGroup is the AI
  composer variant; `number-input` has 0 product kit call sites; sg's post
  sg-v1.7.0 component names/aliases).
- [x] 0.4 Wrote `proposal.md`, `design.md`, this `tasks.md` and
  `specs/solid-glass-component-migration/spec.md`, including B0–B4 batch
  coverage of all 32, the retained-7 interface table, the upstream
  contribution/communication section (§9 of `design.md`) and the
  `open-intelligent` follow-up note.
- [x] 0.5 Ran `openspec validate keel-sg-component-migration --strict` and
  `git diff --check`.
- [x] 0.6 Recorded upstream release update for planning: `sg-v1.7.1` published
  (PR #80, tag `d1f1645`; #79 reactive Badge/Dot/Button appearance props, #78
  Badge `info` tone + NativeShell collapseSidebar label + Tabs/CardTitle/
  CardDescription testIDs, #76 icons) as separate bump benefits/acceptance
  after S2-A; `sg-v1.8.0` Batch 1 component families in development with
  unknown scope → per-batch waiting gate, no assumption of coverage, no
  unreleased pin. Did not bump the pin or open upstream actions.
- [x] 0.7 Committed only the planning files with title
  `docs(sg): plan S3 component migration (#528) 🤖jixoai/keel@wedge1⌨️` and
  trailer `🤖 wedge1`; pushed `docs/s3-sg-component-plan` and opened the PR with
  body marker `🤖jixoai/keel@wedge1⌨️`, `Refs #528 #485 #519`, planning-only
  note, 32/7 inventory, batch list, upstream wait/bump notes, acceptance and
  review request; not merged.

## B0. Shared prerequisites (subagent `s3-b0-prereq`)

- [ ] B0.0 由子代理 `s3-b0-prereq` 执行：先完整阅读本 change 的
  `proposal.md`/`design.md`/`spec.md`/`tasks.md` 与 S2-A 结果；只改 B0 文件清单
  内文件；完成后在本 `tasks.md` tick 对应项并 commit（标题带
  `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [ ] B0.1 As-is consumer lint: run
  `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --self-test`
  and record the baseline `--root web` hits (known: Keel `select.tsx`,
  `combobox.tsx` and `open-intelligent/ui/menus.tsx` `standard-select` hits).
  Wire the S3 gate to run `--root web/src/ui/kit` plus affected screens; keep
  the full `--root web` limitation explicitly recorded until the
  open-intelligent follow-up (do not edit that layer or silently treat it
  clean).
- [ ] B0.2 Add/activate a no-style-override guard for migrated kit components
  (script or kit test scanning migrated files for Keel surface/ink/geometry/
  style helpers passed to sg components; layout-only wrappers allowed only
  without paint); run `scripts/solid-glass-imports.mjs --self-test --web web`,
  `scripts/kit-imports.mjs --web web`, and the dual-export/47-module inventory
  check (8/32/7; no stale compound exports) in CI/kit gate.
- [ ] B0.3 Selector/a11y/touch contract: document and add shared test helpers
  for sg parts with/without testID (Label/Checkbox/Switch/Separator/etc.):
  preserve roles/accessible names/expanded/selected/disabled/invalid state,
  use no-paint layout wrapper testID only if needed or migrate selectors to
  localized label/text/role; do not paint/scale sg controls for touch; record
  accepted touch deltas and require phone verification.
- [ ] B0.4 Form contract matrix (for B2): map Keel Field/FieldGroup/Input/
  Textarea/Select/Combobox/Switch/Checkbox/RadioGroup/NumberInput props/events/
  state/error/a11y to sg-v1.7.0, list unsupported props and the call-site
  migration/accepted-delta decision for each (Input height/touch, multiline/
  readonly/autoFocus/submitBehavior, Select/Combobox flags, Field orientation,
  NumberInput API, Checkbox/Switch row semantics); add/extend shared form
  harness fixtures without painting.
- [ ] B0.5 Per-batch file ownership and merge protocol: produce the call-site
  file lock list for B1–B4 from the inventory; assign shared kit test/harness
  owners; record shared aggregator protocol (`kit-manifest.tsx`,
  `preview-manifest.tsx`, generated registry/pages coverage: only one
  registry-touching PR merges at a time, serialized B0→B1→B2→B3→B4, rebase +
  regenerate after every merge); coordinate with S2-A/B/C/D and forbid
  cross-batch edits.
- [ ] B0.6 Evidence/review runbook: add the script-generated HTML/JSON
  evidence template, changed-file coverage definition (`UNCOVERED=0`),
  390/768/1024/1440 × light/dark (plus TUI) matrix, `sourceDirtyAtCapture`,
  A/B/C axis checklists, fresh-context vision criteria and exact gate commands
  from `design.md` §7; no `/tmp` paths or production writes.
- [ ] B0.7 Retained-7 + upstream register: confirm the §9 table against source
  and land the register (no migrations, no upstream actions). Include the
  ready-to-send `#NSH-Solid-Glass` briefing and the “wait for upstream
  version/tag; do not pin unreleased commit” wording; no upstream repo/issue/
  PR/session changes until Owner confirmation.
- [ ] B0.8 Upstream release gate and waiting register: record current tags
  (`sg-v1.7.0` pinned; `sg-v1.7.1` published tag `d1f1645` → separate bump
  after S2-A; `sg-v1.8.0` Batch 1 families in development, scope unverified)
  and the check to run before each batch (upstream tags/releases +
  `#NSH-Solid-Glass` confirmation of v1.8.0 coverage of the 32 components and
  7 retained items). Any component family under active upstream work goes to
  the waiting list with task wording “等上游版本/标签后再接，不 pin 未发布
  commit”; do not duplicate upstream work. Do not bump the pin or open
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
- [ ] B1.4 `empty.tsx`: delete compound `EmptyMedia`/`EmptyTitle`/
  `EmptyDescription`/`EmptyContent`; export sg `Empty` (DR) and migrate 20-file
  call sites to `icon`/`title`/`description`/`action`/`children`; record
  `tone` brand/danger→sg muted delta; update selectors/tests/gallery.
- [ ] B1.5 `separator.tsx`: DR sg `Separator`; migrate label/orientation;
  drop decorative/accessibilityLabel/children (record a11y delta) and handle
  testID gap (no-paint wrapper or selector migration); delete old hairline
  paint.
- [ ] B1.6 `skeleton.tsx`: thin adapter for `lines` (stacked sg `Skeleton`s in
  gap-only layout wrapper) or call-site migration; preserve
  width/height/radius/testID, record sg's no accessibilityLabel/hidden AT
  delta; delete old pulse paint.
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
- [ ] B1.12 Upstream wait gate (`sg-v1.8.0`): before starting/merging, check
  upstream tags/releases and `#NSH-Solid-Glass` scope for B1's 10 components
  (and use `sg-v1.7.1` Tabs/CardTitle/CardDescription testIDs only after the
  separate bump is pinned). Any component family under active upstream
  development moves to waiting — do not migrate it against sg-v1.7.0, do not
  duplicate upstream work, do not pin unreleased; record “等上游版本/标签后再接，
  不 pin 未发布 commit”.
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
  `default`/`field`/`lg`→`md` and `sm`→`sm`, forward supported props/testID;
  migrate/drop `height` (44px touch, record delta), `multiline` (→Textarea),
  `readonly`, `autoFocus`, `submitBehavior`, `focusStyle`; never pass Keel
  height/style override; update 23-file call sites and `form` tests.
- [ ] B2.3 `textarea.tsx`: DR sg `Textarea`; forward compatible props, delete
  old field frame; update tests/harness.
- [ ] B2.4 `checkbox.tsx`: thin adapter over sg `Checkbox`/`GlassCheckbox`
  (label/detail/checked/indeterminate/disabled/onChange); map rich
  `children`/testID gaps via call-site migration/no-paint wrapper; record sg
  row layout/34px/divider delta; delete old box paint; update 7-file call
  sites and `form` TUI tests.
- [ ] B2.5 `switch.tsx`: thin adapter over sg `Switch`/`GlassSwitch`; map
  label/detail/checked/onChange/disabled; drop size/children via call-site
  migration; testID wrapper/selector; record 34×20 row delta; delete old
  track/thumb paint; update tests.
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
  input props, button sizes, addon alignment, focus/invalid/disabled,
  controlled/uncontrolled); record recommendation (upstream generic form
  parity vs Owner-approved Keel business composite), draft issue/PR title/
  contract/acceptance/tests and session brief; keep current implementation
  frozen; state “等上游版本/标签后再接，不 pin 未发布 commit”.
- [ ] B2.11 `password-input` dependency: confirm it stays retained/frozen
  pending the InputGroup decision; record upstream generic candidate and no
  local restyle/fork; update B3 retained interface note if needed.
- [ ] B2.12 Update B2 manifest/preview/registry/pages entries; update form
  harness/tests (`form`, `p1-coverage`, affected TUI/web suites); verify
  retained input-group tests still pass.
- [ ] B2.13 Upstream wait gate (`sg-v1.8.0`): before starting/merging, check
  upstream tags/releases and `#NSH-Solid-Glass` scope for B2's 9 components
  and the 7 retained items; any component family under active upstream work
  moves to waiting — no migration against sg-v1.7.0, no duplicate upstream
  work, no unreleased pin; record “等上游版本/标签后再接，不 pin 未发布 commit”.
- [ ] B2.14 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; independent A/B/C +
  fresh vision PASS, P0/P1 zero; all §7 gates; commit/PR open for review (no
  merge).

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
  children; delete `CollapsibleTrigger` and old header/panel paint; update
  5-file/30-ref call sites and tests.
- [ ] B3.3 `scroll-area.tsx`: DR sg `ScrollArea` after call-site cleanup;
  confirm no product horizontal usage (grep/audit); migrate/drop scrollbar/
  fade/unsupported props; preserve maxHeight/contentStyle/testID; verify
  height/fill-parent scroll behavior in 22-file call sites and web/TUI tests.
- [ ] B3.4 `segmented.tsx`: DR sg `Segmented`/data API; migrate `onSelect`→
  `onChange`, item count/accessibility label, drop size/height/fullWidth/
  itemAccessibilityPrefix; delete old tray/indicator paint; update 9-file
  call sites/tests.
- [ ] B3.5 `tabs.tsx`: DR sg `Tabs`/`Tab` data API; migrate `Tabs`/`Tab`/
  `TabsContent` (29-file/55-ref call sites) to items + conditional panels;
  delete `TabsContent` and old indicator/tab paint; update TUI/web tests and
  gallery entries.
- [ ] B3.6 `table.tsx`: spike sg Table vs Keel `columns`/`bare`/table parts;
  prefer DR + call-site migration to sg Table/TableHead/TableCell widths/flex,
  or retain only a documented no-paint business layout wrapper translating
  `columns` tracks (no `glassCard` paint, no Keel surface override); update
  `table-layout.test.tsx`, `table-geometry`, `table-columns`, books/board
  tables; record any unresolvable `bare`/template residual for Owner.
- [ ] B3.7 Retained-7 interface verification: re-read
  `design.md` §4 against `input-group`, `item`, `listbox`, `nav-stack`,
  `password-input`, `status`, `toolbar`; ensure their interfaces/tests are
  green, no migration claim, no new styling/variants; record any drift in the
  batch PR (do not modify those implementations except a note/test if B0
  assigned one).
- [ ] B3.8 Update B3 manifest/preview/registry/pages entries; update
  `p1-batch3*`, `table-layout`, `toolbar`-unrelated tests and affected TUI/web
  suites; ensure no stale compound refs.
- [ ] B3.9 Upstream wait gate (`sg-v1.8.0`): before starting/merging, check
  upstream tags/releases and `#NSH-Solid-Glass` scope for B3's 6 components
  (Tabs/CardTitle/CardDescription testIDs come from the separate sg-v1.7.1
  bump, not an unreleased pin); any family under active upstream work moves to
  waiting — no migration against sg-v1.7.0, no duplicate upstream work, no
  unreleased pin; record “等上游版本/标签后再接，不 pin 未发布 commit”.
- [ ] B3.10 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; independent A/B/C +
  fresh vision PASS, P0/P1 zero; all §7 gates; commit/PR open for review (no
  merge).

## B4. Overlay components (subagent `s3-b4-overlays`)

- [ ] B4.0 由子代理 `s3-b4-overlays` 执行：先读本 change 计划；只改 B4 批内文件
  （下列 7 个组件、它们的测试/harness、对应 call-site 屏幕、B4 manifest/
  preview/registry/pages 条目）；开始前执行 §9.5 上游等待 gate；完成后 tick
  本批 tasks 并 commit（标题带 `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [ ] B4.1 `dialog.tsx`: thin adapter over sg `Dialog`; map size default→md,
  onOpenChange event→boolean, title/description/footer/maxHeight/testID; no
  product nav/fill usage found → migrate/drop `nav/navWidth/fill/showClose/
  closeOnEscape/closeOnBackdropPress` (record gaps); **spike** `command-palette`
  titleless/no-close/zero-padding Dialog vs sg Dialog header/close (accept sg
  native or record Owner residual; no Keel modal paint); update 15-file call
  sites/tests.
- [ ] B4.2 `alert-dialog.tsx`: thin adapter over sg `AlertDialog`/
  `ConfirmDialog`; map `destructive`→`tone="destructive"`, size→DialogSize,
  confirm/cancel labels/onConfirm/onCancel and `testID-*` parts; record close
  flag gaps; delete old dialog/card paint; update 15-file call sites/tests.
- [ ] B4.3 `sheet.tsx`: thin adapter over sg `Sheet`; map side/title/
  description/footer/width/fullscreen/testID and event→boolean; migrate/drop
  close flags/showClose; delete old sheet/backdrop paint; update 15-file call
  sites/tests.
- [ ] B4.4 `dropdown-menu.tsx`: thin adapter over sg `DropdownMenu` + exported
  `MenuItem`/`MenuSeparator`; pass `MenuAction[]`/children; map
  `DropdownMenuItem` (`danger`→`destructive`, checked/shortcut/disabled)/label;
  event→boolean; delete old popup/menu-row paint; update 5-file call sites/
  tests.
- [ ] B4.5 `context-menu.tsx`: thin adapter over sg `ContextMenu`; map
  `menu`→children/`items`, trigger/disabled, event→boolean; delete old popup
  paint; update 2-file call sites/tests.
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
  harness/tests (`overlay`, `p1-*`, `command-palette`, TUI/web/affected
  screens); no stale compound refs.
- [ ] B4.9 Upstream wait gate (`sg-v1.8.0`): before starting/merging, check
  upstream tags/releases and `#NSH-Solid-Glass` scope for B4's 7 components;
  any family under active upstream work moves to waiting — no migration
  against sg-v1.7.0, no duplicate upstream work, no unreleased pin; record
  “等上游版本/标签后再接，不 pin 未发布 commit”.
- [ ] B4.10 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; independent A/B/C +
  fresh vision PASS, P0/P1 zero; all §7 gates; commit/PR open for review (no
  merge).

## Cross-batch / follow-up (unchecked; future work)

- [ ] X.1 Merge protocol verified: B0 → B1 → B2 → B3 → B4 serialized for
  registry-touching PRs; each PR rebased and regenerated; no two
  registry-touching PRs merged concurrently; no cross-batch component edits.
- [ ] X.2 S2 coordination: S2-A PR #547 merged before B1/B4 screen work starts;
  B1/B2 settings edits after S2-B; B1/B3 workspace/work-navigation edits after
  S2-C; preview/gallery regenerations after/reconciled with S2-D; no S2/S4
  shell/resizable files touched in S3 batches.
- [ ] X.3 Retained-7 and S2 upstream items: after Owner confirmation, subagent
  may open the §9 issues/PRs or send the `#NSH-Solid-Glass` briefing; Keel
  waits for upstream version/tag before integrating; **never pin an unreleased
  commit**; if upstream declines, record Owner decision before changing Keel.
  For `sg-v1.8.0` Batch 1, ask which of the 32 components and 7 retained items
  are covered; do not assume coverage, and move confirmed/active upstream
  families to the waiting register instead of duplicating work.
- [ ] X.4 `web/src/open-intelligent/**` follow-up: decide separately whether
  to re-vendor `open-intelligent-nsh` against sg or replace with sg; not part
  of S3; do not fold into the 32/7 inventory.
- [ ] X.5 S4 follow-up: delete remaining unused `tokens.ts`/`styles.tsx`/
  layout preview legacy only after S2/S3; update base specs (`ui-kit`,
  `component-sizing`, `ui-alignment`, `ui-craft`, `localization`,
  `web-test-baseline`) in each batch PR that changes their contracts.
- [ ] X.6 `sg-v1.7.1` dependency bump (separate PR after S2-A; not this
  planning change): pin the released tag `d1f1645` (never untagged main),
  update NOTICE/smoke `SG_VERSION`, re-run web/kit gates and
  theme-stock-equivalence, and verify the bump acceptance in `design.md` §9.4
  (#79 reactive Badge/Dot/Button appearance, #78 Badge info tone +
  NativeShell collapseSidebar label + Tabs/CardTitle/CardDescription testIDs,
  #76 monitor/arrow-up-right/log-out icons). S3 batches run after this bump
  may rely on those testIDs; before it, record selector workarounds.
