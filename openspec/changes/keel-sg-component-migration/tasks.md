# Tasks — keel-sg-component-migration (S3 planning + batches)

Refs #528, #485, #519. The planning PR was **planning only**: it records the
S3 component migration batches, mappings, retained interfaces and upstream
contribution plan. **B0 (PR `feat/s3-b0-prereq`, 2026-12-20) landed the shared
prerequisites** listed under B0 below; **the separate `sg-v1.10.1` pin bump
(PR `feat/sg-v1.10.0-bump`, 2026-12-21) pinned the released tag** and moved
`nav-stack` out of retained (5 retained: `input-group`, `item`, `listbox`,
`password-input`, `status`; `nav-stack` is a migration candidate, still frozen,
not migrated); **the separate `sg-v1.11.1` pin bump (PR
`feat/sg-v1.11.0-bump`, 2026-12-21; first targeted `sg-v1.11.0`, retargeted to
its patch `sg-v1.11.1` before merge) pinned `sg-v1.11.1`** (v1.11.0
additive: `PageStack` clone anchor + `cloneTop`/`settleSelection`, `Command`
`onCancel`/`autoFocus`/`loading`/`searchPrefix`/`searchSuffix`, Preview dialog
variant, i18n scanner hardening; v1.11.1 patch: i18n scanner edges, demo
IconButton, docs, no public API change; `design.md` §9.8); **the separate
`chore/sg-v2.1.0-bump` PR (2026-12-22) pins the latest released tag
`sg-v2.1.0`** (annotated tag `0bf89120…` → commit `a5e55c8dd`, published
2026-12-22T08:23:53Z; breaking v2.0.0 shell unification + Windows frameless
captions, HUD primitives, overlay single-construction children, visible
disabled states, Combobox parity; theme refreshed to stock v2.1.0; AppShell
`fullBleed`→`fill` call sites adjusted; 5 retained unchanged; `combobox`
WAITING→migration candidate, NOT migrated; `design.md` §9.9); **the separate
`chore/sg-v2.1.1-bump` PR (2026-12-23) pins the latest released tag
`sg-v2.1.1`** (annotated tag `fe25713b…` → commit `44deada9`, published
2026-12-22T14:07:25Z; patch on v2.1.0: RingMeter HUD primitive #109/#128 +
Windows framed Mica window demo fix #129/#130; theme sha unchanged; no
breaking API; 5 retained unchanged; `design.md` §9.9.1); **the separate
`chore/sg-v2.2.0-bump` PR (2026-12-23) pins the latest released tag
`sg-v2.2.0`** (annotated tag object `8aab89aa…` → commit `731782b0`, published
2026-12-23T00:00:31Z; additive minor on v2.1.1: `SmallWindow` layout #133 +
consumer components issue #135/PR #136 — `Item`/`ItemGroup`/`ItemSeparator`,
`Listbox`, `Status`, `PasswordInput`, `PageHeader`, `InputGroup` inline
orientation, `MenuSectionHeading`; theme sha unchanged; nsh 0.10.1 unchanged;
no breaking API; the 5 retained counterparts are now available upstream but
stay retained/frozen until the separate migration PR; `design.md` §9.9.2).
B1–B4 are
tracked in their batch PRs (the B4 overlay PR #561 was rebased onto `sg-v2.1.0`
at main `6544183a`, consumes its `Command` props, migrated the harness
Breadcrumb to the B3 `items` API, and closed the `#111` blocker fixed upstream;
B4 merged as #561 on main `889b6321`).
No product component is migrated in a pin bump and no issue/upstream is edited
in this change. Historical entries (B0/planning snapshots on `sg-v1.8.1`/
`sg-v1.7.0`) keep their then-current wording.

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
  `onOpenChange.reason` as an **accepted residual** (the boolean maps
  `false`→`"cancel"`, `true`→`"triggerPress"` in the toolbar block only and
  cannot recover escape/outside/selection reasons) with one B4 adapter and
  deletion condition. Spec scenario and B4.4 list the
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
  code is not implemented by the bump. The historical 0.6–0.11 entries keep
  their then-current wording. **0.13 (B0 check, 2026-12-20):** upstream's
  latest *released* tag was **`sg-v1.10.0`** (annotated tag `c22f7d11…` →
  commit `5b017d8d108476f764db5d58203d48ac4062392c`, GitHub release published;
  additive Editors, SplitView/DockArea/NavStack/NavPage/createNavStack/
  TitleBar, Accordion parts, Menu, Input/Textarea host-prop fixes; nsh 0.10.1
  and theme unchanged). `sg-v1.9.0` (`fb2e2dad…` → `f5f47d0c…`) exists as a tag;
  B0 checked and found no separate GitHub release object for it at that time
  (the v1.10.0 notes record v1.9.0's PRs #93–#95 merged on it). **Pin stayed
  `sg-v1.8.1` in B0**; the separate `feat/sg-v1.10.0-bump` PR pinned
  `sg-v1.10.0` and then retargeted to its patch **`sg-v1.10.1`** (annotated
  tag `a2c4f8e8…` → commit `825d6e92…`, published 2026-12-20T20:32:55Z). On
  the pinned `sg-v1.10.1` surface **5 retained** (`input-group`, `item`,
  `listbox`, `password-input`, `status`), `toolbar` published/consumable;
  `nav-stack` left the retained list (`NavStack`/`NavPage`/`createNavStack`
  exported, `PageHeader` not). Register:
  `s3-b0-retained-upstream-register.md`.

## B0. Shared prerequisites (subagent `s3-b0-prereq`)

- [x] B0.0 由子代理 `s3-b0-prereq` 执行（worktree `/private/tmp/keel-s3-b0`，
  branch `feat/s3-b0-prereq`，base `origin/main` `82616bbc`）：完整阅读本 change
  的 `proposal.md`/`design.md`/`spec.md`/`tasks.md`、S2-A 结果与相关上游源码；
  只改 B0 文件清单内文件；使用 post-bump pin **`sg-v1.8.1`**（`312ad02`）与
  视觉复核基线（`openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`）。
  **上游更新（2026-12-20 B0 检查）：** latest *released* 为 **`sg-v1.10.0`**
  （annotated tag `c22f7d11…` → commit `5b017d8d…`，release 已发布，additive：
  Editors、SplitView/DockArea/NavStack/NavPage/createNavStack/TitleBar、
  Accordion parts、Menu、Input/Textarea host-prop 修复）；`sg-v1.9.0`
  （`fb2e2dad…` → `f5f47d0c…`）有 tag、B0 检查时无独立 release object。**B0 pin 仍为
  `sg-v1.8.1`，不在此 PR bump**；`nav-stack` 因此在 B0 pin 仍 retained，待单独
  bump 后移出（后续 `feat/sg-v1.10.0-bump` 已 pin `sg-v1.10.1` 并移出 retained；
  再后续 `feat/sg-v1.11.0-bump` 已 pin `sg-v1.11.1`，retained 仍为 5）。
  未 merge；未打开 upstream 动作。
- [x] B0.1 As-is consumer lint baseline and scoping (NOT a green gate in B0):
  ran `--self-test` (7 checks PASS), `--root web/src/ui/kit` (exit 0; base
  `82616bbc`: 79 consumer files; B0 head: 83) and `--root web` (exit 0; base:
  425 consumer files; B0 head: 429). **Measured fact:** S2-A (`f41775ca`)
  added whole-file `// solid-glass-lint-ignore standard-select` comments to
  `select.tsx:1`, `combobox.tsx:1` and `open-intelligent/ui/menus.tsx:1`, so the
  script's file-level ignore masks the 4 raw hits (2 kit: raw imports now at
  `select.tsx:32`, `combobox.tsx:33` after the 2 comment lines S2-A added;
  pre-S2-A planning lines 30/31; 2 open-intelligent `menus.tsx:8` Select+
  Combobox). Recorded B0 as **advisory/allowlisted** until B2; `s3-b0-lint-
  baseline.md` records the evidence and the **B2 exit gate**: remove the 2 kit
  opt-out comments and make `--root web/src/ui/kit` clean; `--root web` then
  shows only the 2 open-intelligent hits until the follow-up. `--root` accepts
  one root; separate invocations; no full-clean claim.
- [x] B0.2 Added `scripts/sg-no-style-override.mjs` (`--self-test` + `--web web`:
  Keel paint helpers + (for post-baseline modules) Keel token/style helpers and
  raw paint keys/classes on sg components; layout-only wrapper style allowed;
  the 8 S1/S2-A modules keep recorded exceptions — only `button.invalidRing`),
  and the **evolvable disposition guard** `scripts/kit-disposition.mjs`
  (`--self-test` + `--web web`): exactly 47 component modules, one disposition
  (consumed/migrating/retained/waiting; `consumed` derived from the
  `../../solid-glass` import, `retained`/`waiting` from keyed registries, no
  frozen 8/32/6+1 count), no dual-export symbol across modules, barrel lists
  every module once, no `export *`, no stale legacy compound export on a
  consumed module. Ran `solid-glass-imports --self-test --web web` and
  `kit-imports --web web` (both clean). Live partition on `82616bbc`:
  consumed=8, migrating=32, retained=6, waiting=1 (`toolbar`). (*Historical
  B0 snapshot; on pinned `sg-v1.10.1` the live partition is consumed=8,
  migrating=33, retained=5, waiting=1 — `nav-stack` left `RETAINED` with the
  pin bump; on pinned `sg-v1.11.1` the partition is unchanged (5 retained).*)
  Both guards are
  wired into `scripts/kit-gate.sh` and the CI `kit hygiene lint` step (review
  fix); the style guard also scans namespace imports, recurses component
  files, fails if a baseline consumer disappears, and treats
  `height`/`minHeight`/`maxHeight` as geometry overrides.
- [x] B0.3 Wrote `s3-b0-selector-a11y-touch.md` (sg-v1.8.1 testID/role/a11y
  table, touch rule, pressure-point re-audit, per-batch strategy) and shared
  helpers `web/src/ui/kit/test/sg-test-helpers.ts` (`sgId`/`sgLabel`/
  `sgRole`/`sgText`/`sgWithin`/`sgA11y`/`sgName`/`sgRoles`/`sgChildByRole`/
  `sgStateOf`/`sgStateSummary`/`sgPressFirst`) + `s3-b0-prereq.test.tsx` /
  `harness-s3-b0-prereq.tsx` (mounted pinned sg primitives; proves with/without
  testID roles, names, expanded/selected/checked/disabled state, Select choose,
  menu menuitem names). **B0 re-audit on `82616bbc`** (planning snapshot in
  parentheses): `Empty` 48 (46) a11y sites / 48 tags / 20 files; `Skeleton` 59
  (57) a11y / 85 tags / 19 files; `Checkbox` 9 a11y, 8 custom (3); `Switch` 9
  a11y, 8 custom (5); `Dialog` 3 (2); `DropdownMenu` 5; `ContextMenu` 6 (2);
  `EmptyMedia/Title/Description/Content` 172 refs / 22 files (157) and 3 child
  part testIDs. Exact site lists and per-batch strategy (no-paint wrapper /
  selector migration / explicit Owner residual) are in the contract doc.
  **Review fix:** Select a11y assertions resolve via `role:combobox[<name>]`
  (Linux TUI does not expose the Select node through `accessibility(id:...)`);
  `s3-b0-prereq.test.tsx` pins that and the disabled-row claim was removed from
  the title rather than implied without a press.
- [x] B0.4 Wrote the form contract matrix as data
  `web/src/ui/kit/test/s3-b0-form-contract.ts` + `s3-b0-forms.test.tsx`
  (contract shape checks + TUI test on the shared no-paint fixture
  `harness-s3-b0-forms.tsx`): Field/FieldGroup/Input/Textarea/Select/Combobox/
  Checkbox/Switch/RadioGroup/NumberInput, each with Keel legacy API, pinned
  sg-v1.8.1 target, disposition, audited call-site count/files and a classified
  decision (map/forward/migrate/delta/residual) for every differing prop
  (Input height 59, Select height 39, Select searchable 7, triggerLeading/
  renderItemLeading 2, Combobox query/prefix/invalid, Field orientation 2,
  Checkbox/Switch row + custom a11y 8/8, NumberInput 0 product sites, etc.).
- [x] B0.5 Wrote `s3-b0-ownership.md`: block-level owners + B0 merge coordinator,
  per-batch call-site file lock lists from the `82616bbc` audit (B1 45 files/
  33 shared, B2 30/29, B3 27/27, B4 32/27), intra-kit dependency table
  (`toolbar→dropdown-menu`/`button`, `field→label`, `password-input→
  input-group`, `listbox→item`, `table→table-layout`, `empty parts→empty`,
  `menus→menu item parts`, `alert-dialog→button`, `nav-stack→button`,
  `input-group→button`), and the serialized registry/aggregator protocol
  (one registry-touching PR at a time; merge order B0→B1→B4→B2→B3; B4 may
  precede B3; B3 waits S2-C; settings blocks wait S2-B; S2-D preview
  coordination).
- [x] B0.6 Wrote `s3-b0-evidence-runbook.md` (baseline facts incl. S2-A→
  v1.8.1→post-bump review sequence; changed-file `UNCOVERED=0` definition;
  matrices 390/768/1024/1440 × light/dark + TUI; `sourceDirtyAtCapture`;
  A/B/C checklists; fresh-context vision; exact gate commands) and the
  deterministic template `scripts/s3-evidence-template.mjs` (`--self-test`:
  changed-file coverage requires visual pair or exemption; missing coverage/
  images fail; a dirty `sourceDirtyAtCapture` exits 1; renders
  report.json/report.html; no `/tmp` paths in reports).
- [x] B0.7 Wrote `s3-b0-retained-upstream-register.md` (source-confirmed on
  `sg-v1.8.1` and `sg-v1.10.0`/`sg-v1.10.1`): the **6 retained** (`input-group`, `item`,
  `listbox`, `nav-stack`, `password-input`, `status`) confirmed absent from the
  pinned `src/sg/index.ts` (only AI composer InputGroup), **`toolbar` published
  in `sg-v1.8.0`/`sg-v1.8.1` and consumable** (no duplicate family draft; B4
  only migrates overflow dependency), updated ready-to-send `#NSH-Solid-Glass`
  briefing with current facts and the “wait for upstream version/tag; do not
  pin unreleased commit” wording. **`sg-v1.10.0`/`sg-v1.10.1` update:** `NavStack`/`NavPage`/
  `createNavStack` are now exported (no `PageHeader`), so `nav-stack` moves out
  of retained on the pin bump (5 retained: `input-group`, `item`, `listbox`,
  `password-input`, `status`); recorded conditionally ("on pinned v1.8.1" vs
  "after sg-v1.10.0/v1.10.1 pin bump"), no claim that `nav-stack` is still missing in
  the latest release. `sg-v1.11.1` adds no export for any of the 5 retained
  (still 5). No upstream repo/issue/PR/session change.
- [x] B0.8 Upstream release gate and waiting register recorded in
  `s3-b0-retained-upstream-register.md` §1/§4: **pinned `sg-v1.8.1`** (`5ff83383…`
  → `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b` at B0); **latest released
  `sg-v1.10.0`** (`c22f7d11…` → `5b017d8d108476f764db5d58203d48ac4062392c`,
  release published 2026-12-20T16:26:42Z, 3 assets; later retargeted by the
  bump PR to `sg-v1.10.1` `a2c4f8e8…` → `825d6e92…`); `sg-v1.8.0` (`857d4e4c…` → `3d9a8ee0`) with Batch 1
  families; `sg-v1.9.0` (`fb2e2dad…` → `f5f47d0c…`) tag-only/no release object
  at check; `sg-v1.7.2`/`v1.7.1`/`v1.7.0` historical. Intersections `toolbar`,
  `table`, `scroll-area`, `sheet` recorded as available on the pinned surface
  (no pre-tag wait); per-batch check commands (`git ls-remote`, `gh release
  list`, `#NSH-Solid-Glass`) and waiting wording recorded. Do not bump the pin
  or open upstream actions in B0.
- [x] B0.9 Verification (all recorded in the PR body): `nsh check` web+kit;
  new guards `--self-test` + live runs; new TUI/Node tests
  (`s3-b0-prereq.test.tsx`, `s3-b0-forms.test.tsx`); existing kit/import/theme/
  alignment/pages/registry/shards/preview gates green; both B0 guards wired
  into `scripts/kit-gate.sh` + CI; `openspec validate --strict`;
  `git diff --check`; commit/PR with marker + trailer, only B0 files, open for
  review (not merged).

## B1. Display/static components (subagent `s3-b1-display`)

- [x] B1.0 由子代理 `s3-b1-display` 执行：先读本 change 计划；只改 B1 批内文件
  （下列 10 个组件、它们的测试/harness、对应 call-site 屏幕、B1 的
  manifest/preview/registry/pages 条目）；开始前执行 §9.5 上游等待 gate；
  完成后 tick 本批 tasks 并 commit（标题带 `🤖jixoai/keel@wedge1⌨️` + trailer
  `🤖 wedge1`）。
- [x] B1.1 `alert.tsx`: thin adapter over sg `Alert`; map
  `variant`→`tone` (`default`/`destructive`), `title ?? ""` (never promote
  `accessibilityLabel` into the visible title; sg forwards its own label), forward
  description/icon/action/children/a11y/testID; delete old alert surface paint
  and `AlertTitle`/`AlertDescription` (migrate callers); update
  `basic`/`p1-*`/screen tests and selectors.
- [x] B1.2 `avatar.tsx`: thin adapter over sg `Avatar`; map `default`→`md`,
  numeric size→nearest token (`sm`/`md`/`lg`/`xl`) or migrate call sites;
  forward src/name/fallback/accessibilityLabel/children/testID; delete
  `initialsOf` if no callers and old avatar paint; update tests
  (`basic`, screens, gallery).
- [x] B1.3 `card.tsx`: thin adapter over sg `Card`/`CardHeader`/`CardTitle`/
  `CardDescription`/`CardContent`/`CardFooter`; map header leading/title/
  description/action/children/testIDs; drop `size="sm"` and unsupported
  hover/active/focus/focusable props via call-site migration (record accepted
  padding/interaction delta); delete `glassCard` paint; update the B0-listed
  Card call sites (16 product/kit files touched in this batch — 14 `web/src`
  screens/surfaces + 2 `web/kit` generated/preview files — plus the
  `card.tsx` adapter; `size="sm"` 14 tags / 10 files removed; an earlier
  call-site-only count said 14).
- [x] B1.4 `empty.tsx`: **TA, not DR** — sg `Empty` has no
  `accessibilityLabel` and **48** product call sites pass one (B0 re-audit on
  `82616bbc`: 48 a11y sites across 20 files, and 172 compound refs across 22
  files; planning snapshot said 46 / 157). Keep a Keel `Empty`
  thin adapter with a **no-paint a11y/testID wrapper** around sg `Empty`, map
  `icon`/`title`/`description`/`action`/`children`, and migrate the 22-file
  call sites (22 files for the 172 compound refs; 48 a11y sites across 20 files;
  42 media/47 title/51 description/32 content; planning snapshot 157) from `EmptyMedia`/`EmptyTitle`/
  `EmptyDescription`/`EmptyContent` to data props. `image-config-reason` is
  preserved; `unsupported-title`/`unsupported-reason` are dropped (sg `Empty`
  exposes no per-part testID and no consumer reads them; accepted delta).
  Record `tone` brand/danger→sg muted delta; if a11y
  review finds double announcement, record an explicit Owner residual instead
  of a styled local copy. Update selectors/tests/gallery.
- [x] B1.5 `separator.tsx`: DR sg `Separator`; migrate label/orientation;
  drop decorative/accessibilityLabel/children (record a11y delta) and handle
  testID gap (no-paint wrapper or selector migration); delete old hairline
  paint.
- [x] B1.6 `skeleton.tsx`: thin adapter for `lines` (stacked sg `Skeleton`s in
  gap-only layout wrapper; 29 tags / 10 files) and for the **59 product
  `accessibilityLabel` call sites** (85 tags / 19 files; B0 re-audit;
  planning snapshot 57): sg has no label prop and hides skeletons from AT, so
  use a no-paint wrapper carrying the label/testID or migrate selectors, or
  record an explicit Owner residual; delete old pulse paint.
- [x] B1.7 `spinner.tsx`: thin adapter over sg `Spinner`; map numeric size to
  `sm`/`md`/`lg` buckets (record 14/16 delta), preserve tint/a11y/testID; delete
  old ring paint.
- [x] B1.8 `progress.tsx`: thin adapter scaling `value*100`; preserve
  label/height/testID; drop `tone="danger"` (no sg counterpart; record
  residual) and delete old track/indicator paint; verify 2 product call sites.
- [x] B1.9 `kbd.tsx`: thin adapter over sg `Kbd` (label→single cap; multi-key
  compose sg `Kbd`s with plain `+` or migrate to joined label); migrate/delete
  `KbdCap`; update `settings`/`composer`/basic tests.
- [x] B1.10 `label.tsx`: thin adapter over sg `Label` (label→text,
  invalid→error); testID gap handled by no-paint wrapper or selector
  migration; delete old text style; update Field dependency/tests.
- [x] B1.11 Update B1 `web/kit/kit-manifest.tsx` entries,
  `web/kit/preview/preview-manifest.tsx` variants/tags/composites, regenerate
  `kit-registry.generated.tsx` and preview registries/pages coverage; update
  B1 harnesses/tests (`basic`, `container`, `p1-*`, `alignment` as affected).
- [x] B1.12 Upstream wait gate (`sg-v1.11.1` pinned and latest released):
  before starting/merging, run
  `s3-b0-retained-upstream-register.md` §4 (tags/releases + `#NSH-Solid-Glass`
  scope) for B1's 10 components. `sg-v1.7.2`/`sg-v1.8.0`/`sg-v1.8.1`/`sg-v1.10.1`/
  `sg-v1.11.1` are published, and `sg-v1.11.1` is pinned (Tabs/CardTitle/CardDescription
  testIDs available; B1's 10 components are not in the v1.8.0 Batch 1 families
  or `sg-v1.10.0`/`sg-v1.11.1`'s new families). Any component family under active upstream
  development moves to waiting — do not migrate it against an older pin, do not
  duplicate upstream work, do not pin an untagged commit; record “等上游版本/
  标签后再接，不 pin 未发布 commit”.
- [x] B1.13 Evidence + review: script-generated before/after report per
  changed file at 390/768/1024/1440 × light/dark (+ TUI where reachable),
  changed-file coverage `UNCOVERED=0`, `sourceDirtyAtCapture` recorded; no
  Keel style overrides; independent A/B/C + non-vision fallback PASS (vision model unavailable,
  fde2e #130), P0/P1 zero; run all gates in `design.md` §7; commit/PR open for review (do not
  merge).

## B2. Form components (subagent `s3-b2-forms`)

- [x] B2.0 由子代理 `s3-b2-forms` 执行：先读本 change 计划与 B0 表单契约矩阵；
  只改 B2 批内文件（下列 9 个组件、**不改** `input-group` 实现、对应 call-site
  屏幕、B2 manifest/preview/registry/pages 条目、评估文档）；开始前执行 §9.5
  上游等待 gate；完成后 tick 本批 tasks 并 commit（标题带
  `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [x] B2.1 `field.tsx`: thin adapter `Field`→sg `FormField` (NOT `sg.Field`/
  `GlassField`), map label/hint/error/required/disabled/children/testID;
  `orientation="horizontal"` gap migrate/record; `FieldGroup` remains only a
  no-paint layout wrapper or migrates callers; delete old label/error paint;
  update 15-file call sites/tests.
- [x] B2.2 `input.tsx`: thin adapter over sg `Input`; map size
  `default`/`field`/`lg`→`md` and `sm`→`sm`, forward supported props/testID
  (`icon`/`trailing` are sg additions, use them instead of treating them as
  gaps); migrate/drop `height` (44px touch, record delta), `multiline`
  (→Textarea), `readonly`, `autoFocus`, `submitBehavior`, `focusStyle`; never
  pass Keel height/style override; update 22-file call sites and `form` tests.
- [x] B2.3 `textarea.tsx`: DR sg `Textarea`; forward compatible props, delete
  old field frame; update tests/harness.
- [x] B2.4 `checkbox.tsx`: thin adapter over sg `Checkbox`/`GlassCheckbox`
  (label/detail/checked/indeterminate/disabled/onChange); preserve the 9
  `accessibilityLabel` sites by migrating to the **visible label as the
  accessible name** (custom a11y names dropped; no wrapper a11y — testID-only
  no-paint wrapper; upstream `accessibilityLabel` parity request noted), and
  testIDs (12 sites / 7 files) via the wrapper/`role:checkbox[label]`; map
  rich `children` via call-site migration; record sg row layout/34px/divider
  delta; delete old box paint; update 7-file call sites and `form` TUI tests.
  Upstream #118 (disabled invisible) recorded as blocking residual. Decision
  table: `s3-b0-form-contract.ts` (Checkbox row).
- [x] B2.5 `switch.tsx`: thin adapter over sg `Switch`/`GlassSwitch`; map
  label/detail/checked/onChange/disabled/first; migrate the 9
  `accessibilityLabel` sites (8 custom; B0-re-audited 9 sites / 6 files) to the
  **visible label as the accessible name** (custom a11y names dropped; testID-only no-paint wrapper,
  no wrapper a11y — no duplicate announcement; upstream `accessibilityLabel`
  parity request noted); label-less product switches (board/automation
  watcher/schedule, board/sync) gained visible labels from existing i18n and
  pass `first` (no 46px divider stub; board/sync now one labeled Switch row);
  drop size/children via call-site migration (2 product `size="sm"` sites);
  record 34×20 track hit-target delta + upstream #118 disabled label residual;
  delete old track/thumb paint; update tests. Decision table:
  `s3-b0-form-contract.ts` (Switch row).
- [x] B2.6 `radio-group.tsx`: thin adapter composing sg `RadioGroup` + sg
  `Radio` per option; map value/options/onChange/disabled/orientation→axis;
  drop optionStyle; testID wrapper; delete old nsh/base render; update 3-file
  call sites/tests.
- [x] B2.7 `select.tsx`: thin adapter over sg `Select`; map items/value/
  onChange/placeholder/disabled/size/width/open/onOpenChange event→bool/
  a11y(required)/testID/style; map invalid/error where possible; migrate/drop
  defaultValue/defaultOpen/searchable/ghost/height/triggerLeading/
  renderItemLeading/placement/align; delete old trigger/popup paint; map
  invalid-only to sg's edge-only space sentinel (`error=" "`) so the edge
  paints without any hardcoded English error text (sg Select renders no error
  text row); update 17-file call sites and TUI/web tests.
- [x] B2.8 `combobox.tsx`: **moved to WAITING on upstream
  `jixoai/nsh-solid-glass#115`** (Owner decision: Option 1 upstream waiting,
  issue opened by Owner — “Combobox: forward controlled query/filterable,
  free-text commit and a prefix slot (generic form parity)”). The pinned
  sg-v1.11.1 `Combobox` keeps `items → {value,title,disabled}`, owns filtering
  (no `query`/`onQueryChange`/`filterable`), has no free-text commit and
  hardcodes `prefix` to value chips (no prefix/suffix slot), so the Keel
  adapter cannot express the credential-reference free-text entry or the
  inline kind slot. `combobox.tsx` stays **frozen unchanged** (current
  nsh/base implementation + its S2-A `solid-glass-lint-ignore standard-select`
  opt-out), no dual export, no paint; recorded in
  `s3-b0-retained-upstream-register.md` §2 and §4 and in `design.md` §4;
  `scripts/kit-disposition.mjs` `WAITING` carries the issue link. Acceptance
  after a tagged upstream release: separate pin bump, then migrate
  `combobox.tsx` to sg `Combobox` with controlled query/free-text/prefix
  slots (contract in register §2); wording “等上游版本/标签后再接，不 pin 未发布
  commit”. **Update 2026-12-21 (historical):** upstream accepted #115 — additive
  pass-throughs implemented on the `sg-v2.0.0` worktree, targeted tag
  `sg-v2.1.0` (unreleased at that time); B2 ran on the pinned `sg-v1.11.1`
  and kept `combobox.tsx` frozen. **Current state (2026-12-22):** `sg-v2.1.0`
  is released and is the pinned tag on main (`6544183a`); `combobox` is a
  migration candidate (not migrated by the bump or B4), and `combobox.tsx`
  stays frozen until a separate B2 follow-up. Other 8 B2 components migrated
  independently.
- [x] B2.9 `number-input.tsx`: DR sg `NumberInput`; migrate gallery/harness to
  sg's API (0 product kit call sites verified in B0; record superseding 2A's
  retained status and dropped legacy props); delete old implementation; update
  manifest/preview/tests.
- [x] B2.10 `input-group` evaluation (no implementation change yet): compare
  Keel form InputGroup contract with sg AI InputGroup (frame padding/gap,
  input props: it lacks `defaultValue`/`invalid`/`size` and has `disabled`;
  button sizes, addon alignment, focus/invalid/disabled, controlled/
  uncontrolled); record recommendation (upstream generic form parity vs
  Owner-approved Keel business composite), draft issue/PR title/contract/
  acceptance/tests and session brief; keep current implementation frozen;
  state “等上游版本/标签后再接，不 pin 未发布 commit”.
- [x] B2.11 `password-input` dependency: confirm it stays retained/frozen
  pending the InputGroup decision; record upstream generic candidate and no
  local restyle/fork; update B3 retained/waiting interface note if needed.
- [x] B2.12 Update B2 manifest/preview/registry/pages entries; update form
  harness/tests (`form`, `p1-coverage`, affected TUI/web suites); verify
  retained input-group tests still pass.
- [x] B2.13 Upstream wait gate (`sg-v1.11.1` pinned and latest released at B2 time; current pin at B2 review was `sg-v2.1.0` on main `6544183a`; now `sg-v2.2.0` per X.11/X.12):
  before starting/merging, run
  `s3-b0-retained-upstream-register.md` §4 for B2's 9 components and the 5
  retained items on the pinned surface (none of the 5 is covered; v1.11.1 adds
  none; `toolbar` is published and consumable since v1.8.0; `nav-stack` left
  the retained list with the `sg-v1.10.1` pin); any component
  family under active upstream work moves to waiting — no migration against an
  older pin, no duplicate upstream work, no untagged pin; record “等上游版本/
  标签后再接，不 pin 未发布 commit”.
- [x] B2.14 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; **lint exit gate
  (adjusted per Owner decision — combobox is waiting/frozen):**
  `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs --root
  web/src/ui/kit` is clean after `select` migrates (its opt-out comment is
  removed); `combobox.tsx`'s S2-A opt-out remains masked as the single waiting
  exception on the pinned sg surface (listed in the gate output/register), and
  `--root web` shows only the 2 recorded open-intelligent hits (local output:
  `clean — 83 consumer files` / `clean — 431 consumer files`); evidence
  recaptured on the final code head with `sourceDirtyAtCapture=[]` and every
  visual row showing its own differing pair (or truthful exemption), covering
  login required-stage form, provider-add credential reference composition,
  settings-general, devices/skills/storage harness states, board
  sync/automation switch rows and board sheets, and kit-select; upstream
  **#118** recorded as blocking residual for disabled visuals; independent
  A/B/C + non-vision fallback PASS (vision model unavailable, fde2e #130),
  P0/P1 zero on pinned sg apart from #118 upstream residual; all §7 gates; commit/PR open for review (no merge).

## B3. Navigation/layout components (subagent `s3-b3-navigation`)

- [x] B3.0 由子代理 `s3-b3-navigation` 执行：先读本 change 计划；只改 B3 批内
  文件（下列 6 个组件、它们的测试/harness、对应 call-site 屏幕、B3 manifest/
  preview/registry/pages 条目、保留项接口核对）；不从 `resizable*` 或旧 shell
  取文件；开始前执行 §9.5 上游等待 gate；完成后 tick 本批 tasks 并 commit
  （标题带 `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [x] B3.1 `breadcrumb.tsx`: DR sg `Breadcrumb` data API (`items`); migrate
  compound `BreadcrumbList/Item/Link/Page/Separator/Ellipsis` call sites (2
  files/file refs) to items; delete old compound exports/paint; update
  tests/TUI.
- [x] B3.2 `collapsible.tsx`: DR sg `Collapsible`; migrate `Collapsible` +
  `CollapsibleTrigger` call sites to open/onOpenChange/title/description/icon/
  children; delete `CollapsibleTrigger` and old header/panel paint; update the
  26 product trigger refs / 37 total (**planning snapshot; actual B3 audit: 15 `CollapsibleTrigger` tags across 6 product files + kit harness**) and tests.
- [x] B3.3 `scroll-area.tsx`: DR sg `ScrollArea` after call-site cleanup;
  **use the released `Scrollbar`** (pinned `sg-v1.11.1`, `src/sg/kit/layout-parts.tsx`)
  when evaluating the v1.7.0 vertical-only API; confirm no product horizontal
  usage (grep/audit); migrate/drop scrollbar/fade/unsupported props; preserve
  maxHeight/contentStyle/testID; verify height/fill-parent scroll behavior in
  22-file call sites and web/TUI tests.
- [x] B3.4 `segmented.tsx`: DR sg `Segmented`/data API; migrate `onSelect`→
  `onChange`, item count/accessibility label, drop size/height/fullWidth/
  itemAccessibilityPrefix; delete old tray/indicator paint; update 9-file
  call sites/tests.
- [x] B3.5 `tabs.tsx`: DR sg `Tabs`/`Tab` data API; migrate `Tabs`/`Tab`/
  `TabsContent` (**8 product files**; 133 Tabs/Tab symbols is the planning snapshot; actual call sites migrated) to items +
  conditional panels; delete `TabsContent` and old indicator/tab paint; update
  TUI/web tests and gallery entries; the pinned `sg-v1.11.1` (includes v1.7.2)
  carries the Tabs item/testID behavior; the testIDs are available now.
- [x] B3.6 `table.tsx`: **evaluate the released `DataTable`/`Tree`** (pinned
  `sg-v1.11.1`, `src/sg/kit/data.tsx`); spike sg Table vs Keel `columns`/`bare`/
  table parts and the released DataTable direction. Prefer DR + call-site
  migration to sg Table/TableHead/TableCell widths/flex, or retain only a
  documented no-paint business layout wrapper translating `columns` tracks
  (no `glassCard` paint, no Keel surface override). If DataTable is the future
  family, record the DataTable direction instead of locking into Table; update
  `table-layout.test.tsx`, `table-geometry`, `table-columns`, books/board
  tables; record any unresolvable `bare`/template residual for Owner.
- [x] B3.7 Retained/waiting interface verification: re-read `design.md` §4
  against the **5 retained** (`input-group`, `item`, `listbox`,
  `password-input`, `status`) and **`toolbar` (published/consumable since
  `sg-v1.8.0`, pinned in `sg-v1.10.1`/`sg-v1.11.1`)**; `nav-stack` left the retained list with the
  `sg-v1.10.1` pin (candidate, still frozen, not migrated by B3); ensure their
  interfaces/tests are green, no
  migration claim, no new styling/variants, no duplicate Toolbar draft; record
  any drift in the batch PR (do not modify those implementations except a
  note/test if B0 assigned one).
- [x] B3.8 Update B3 manifest/preview/registry/pages entries; update
  `p1-batch3*`, `table-layout`, affected TUI/web suites; ensure no stale
  compound refs; `toolbar-followup` remains green — toolbar's overflow
  dependency is migrated by B4, and B3 does not change that implementation.
- [x] B3.9 Upstream wait gate (`sg-v1.11.1` pinned and latest released):
  before starting/merging, run
  `s3-b0-retained-upstream-register.md` §4 for B3's 6 components.
  DataTable/Scrollbar intersections with `table`/`scroll-area` and
  Tabs/CardTitle/CardDescription testIDs are **released on the pinned
  `sg-v1.11.1`** (v1.8.0/v1.7.2; v1.11.1 adds no change to them); B3 evaluates the tagged surface. Any family
  under active upstream work moves to waiting — no migration against an older
  pin, no duplicate upstream work, no untagged pin; record “等上游版本/标签后
  再接，不 pin 未发布 commit”.
- [x] B3.10 Evidence + review: script-generated before/after per changed file
  at 390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture` recorded; no style overrides; independent A/B/C +
  **non-vision fallback PASS (vision model disabled, fde2e #130)**, P0/P1
  zero; all §7 gates; commit/PR open for review (no merge).
- B3 follow-up (fixed in the post-merge P2 cleanup #575):
  `scripts/s3-evidence-template.mjs --check --report` no longer writes the
  reduced report.

## B4. Overlay components (subagent `s3-b4-overlays`)

- [x] B4.0 由子代理 `s3-b4-overlays` 执行：先读本 change 计划；只改 B4 批内文件
  （下列 7 个组件、它们的测试/harness、对应 call-site 屏幕、B4 manifest/
  preview/registry/pages 条目，以及 **`toolbar.tsx` 仅 overflow-menu block**
  的 DropdownMenu 依赖迁移）；B4 **可先于 B3 merge**，但其 settings 调用点
  受 S2-B 门控；开始前执行 §9.5/§9.6 上游等待 gate；完成后 tick 本批 tasks 并
  commit（标题带 `🤖jixoai/keel@wedge1⌨️` + trailer `🤖 wedge1`）。
- [x] B4.1 `dialog.tsx`: thin adapter over sg `Dialog`; map size default→md,
  onOpenChange event→boolean, title/description/footer/maxHeight/testID; no
  product nav/fill usage found → migrate/drop `nav/navWidth/fill/showClose` (record gaps);
  `closeOnEscape`/`closeOnBackdropPress` have no sg prop, so the one guard
  caller (provider-add busy flow) uses the adapter's `closeGuard` (refused
  close re-opens the controlled sg layer; see design §3.2); **a11y:** sg uses `title`
  as the accessible name and has no `accessibilityLabel` prop — preserve the
  **3 custom a11y call sites** (command-palette.tsx:336, model-picker.tsx:496,
  surfaces/mcp-app/view.tsx:786; B0 re-audit; planning snapshot 2) via
  title/description migration, a safe no-paint wrapper, or explicit Owner
  residual; **spike** `command-palette` (the one titleless Dialog, 1 of 37
  Dialog tags / 15 files) vs sg Dialog header/close (accept sg native or
  record Owner residual; no Keel modal paint); update 15-file call sites/
  tests.
- [x] B4.2 `alert-dialog.tsx`: thin adapter over sg `AlertDialog`/
  `ConfirmDialog`; map `destructive`→`tone="destructive"`, size→DialogSize,
  confirm/cancel labels/onConfirm/onCancel and `testID-*` parts; record close
  flag gaps; delete old dialog/card paint; update 15-file call sites/tests.
- [x] B4.3 `sheet.tsx`: thin adapter over sg `Sheet`; map side/title/
  description/footer/width/fullscreen/testID and event→boolean; migrate/drop
  close flags/showClose; **use the released `Drawer` (Sheet right-edge
  composition, pinned `sg-v1.11.1`, `src/sg/kit/layout-parts.tsx`)** — keep
  Sheet migration, evaluate `Drawer` only where it replaces a Keel use case,
  do not duplicate it; delete old sheet/backdrop paint; update 15-file call
  sites/tests.
- [x] B4.4 `dropdown-menu.tsx`: thin adapter over sg `DropdownMenu` + exported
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
  - `onOpenChange.reason`: **accepted residual** (the boolean maps
    `false`→`"cancel"`, `true`→`"triggerPress"` in the toolbar block only;
    escape/outside/selection cannot be recovered); every other call site drops
    `reason`; the mapping lives only in B4's toolbar block, deleted when callers
    use the boolean API or toolbar consumes the published Toolbar family
    (pinned `sg-v1.11.1`).
  Delete the legacy `DropdownMenu`/`DropdownMenuLabel`/`DropdownMenuSeparator`
  exports (no dual export/compatibility exception). Update 5-file call sites,
  `toolbar-followup` and tests.
- [x] B4.5 `context-menu.tsx`: thin adapter over sg `ContextMenu`; map
  `menu`→children/`items`, event→boolean; sg has **no `disabled`/
  `accessibilityLabel`**, so handle `disabled` in the adapter or migrate and
  preserve the **6 custom a11y call sites** (B0 re-audit; 6 tags / 2 files;
  planning snapshot 2) via no-paint wrapper/selector or explicit Owner
  residual; `ContextMenuItem` testID/a11y forwarded (9 items with testID today);
  delete old popup paint; update 2-file call sites/tests.
- [x] B4.6 `command.tsx`: thin adapter/spike over sg `Command`; map items→
  `CommandAction[]`, query/onQueryChange, `onSelect(id)`→item, placeholder/
  a11y/footer/testID; evaluate/document gaps (`autoFocus`, `loading`,
  `searchSuffix`, `maxHeight`, JSX `empty`, `header`, `searchable/filterable`,
  `onCancel`, `onHighlightChange`) in `command-palette`; migrate to sg native
  contract or record Owner residual (no style injection/local palette fork);
  update tests/gallery. **Resolved by the pinned sg-v1.11.1 (upstream
  nsh-solid-glass#100 closed) and consumed here:** `Command.onCancel` (Escape
  with an empty query closes the palette), `autoFocus` (the field takes the
  keys on open), `loading` (busy list, empty state hidden) and `searchSuffix`
  (catalog spinner) are forwarded by the adapter and wired in
  `command-palette`. The JSX `empty` slot remains sg's localized `emptyText`;
  `header`/`searchable`/`filterable` stay sg-side. No local fork or style
  injection.
- [x] B4.7 `tooltip.tsx`: thin adapter over sg `Tooltip`; map label→content,
  event→boolean, forward placement/align/delay/offset/disabled/a11y/testID;
  migrate `TooltipText`; delete old bubble paint; update 5-file call sites/
  tests.
- [x] B4.8 Update B4 manifest/preview/registry/pages entries; update overlay
  harness/tests (`overlay`, `p1-*`, `command-palette`, `toolbar-followup`,
  TUI/web/affected screens); no stale compound refs; toolbar's overflow menu
  uses the new API and no legacy DropdownMenu export remains.
- [x] B4.9 Upstream wait gate (`sg-v2.1.0` pinned and latest released; B4
  rebased onto main `6544183a`): before starting/merging, run
  `s3-b0-retained-upstream-register.md` §4 for B4's 7 components; the
  released `Drawer` (Sheet composition, `sg-v1.8.0` onward, pinned in
  `sg-v2.1.0`)
  is not a new Sheet/overlay contract — do not duplicate it. Upstream
  `#111` (Dialog/Sheet children constructed twice) is fixed and shipped in
  `sg-v2.1.0` (#114), so the B4 rebase drops the blocker and pins single
  construction. Any family under active upstream work moves to waiting — no
  migration against an older pin, no duplicate upstream work, no untagged pin;
  record “等上游版本/标签后再接，不 pin 未发布 commit”.
- [x] B4.10a Evidence: script-generated before/after per changed file at
  390/768/1024/1440 × light/dark (+ TUI), `UNCOVERED=0`,
  `sourceDirtyAtCapture=[]`, no style overrides; all §7 gates; commit/PR open
  for review (no merge).
- [x] B4.10b Independent A/B/C + fresh vision review rounds executed; B4's own
  code P0/P1 zero (previous findings fixed and re-verified); recorded review
  was non-vision fallback — vision model unavailable, fde2e #130.
- [x] B4.10c Final "P0/P1 zero on the pinned sg" gate — **closed on the
  `sg-v2.1.0` pin** (main `6544183a`; upstream `#111/#114` shipped the
  single-construction `computed()` body/footer memos): B4 rebased onto that
  pin, dropped the `#111` blocker wording, and re-verified the affected call
  sites. Pinned by `overlay.test.tsx` (kit harness Dialog/Sheet mount counters
  construct once per open: 1, then 2 on reopen, never 4) and
  `sandbox-grants.tui.test.tsx` (`bot-sheet`: the real Bot grant Sheet's
  `BotSandboxesPanel` reads the Bot list and device list once per open:
  `bot=1 device=1`, `bot=2 device=2` on reopen). Also migrated the kit
  `harness-overlay.tsx` Breadcrumb to the B3 `items` API (`label:首页` press) so
  B4 no longer imports the deleted B3 compound parts. Evidence regenerated on
  `6544183a`; `UNCOVERED=0`, `sourceDirtyAtCapture=[]`. B4's own P0/P1 are
  zero and there is no remaining P1-class upstream residual on the pinned sg.

## Cross-batch / follow-up (unchecked; future work)

- [ ] X.1 Merge protocol verified: B0 → B1 → B4 → B2 → B3 recommended (B4 may
  precede B3; B3 waits for S2-C) and serialized for registry-touching PRs;
  each PR rebased and regenerated; no two registry-touching PRs merged
  concurrently; shared screens follow B0 block-level ownership + merge
  coordinator (no batch rewrites another's block; B4's bounded toolbar
  overflow-menu migration is the documented exception).
- [ ] X.2 S2 coordination: S2-A PR #547 merged (`f41775ca`) before B1/B4
  screen work starts; all settings blocks (B1/B2/B4) wait for S2-B, B3
  workspace/work-navigation edits wait for S2-C; preview/gallery regenerations
  after/reconciled with S2-D; no S2/S4 shell/resizable files touched in S3
  batches.
- [ ] X.3 Retained/waiting and S2 upstream items: after Owner confirmation,
  subagent may open the §9 issues/PRs or send the `#NSH-Solid-Glass` briefing
  (current briefing in `s3-b0-retained-upstream-register.md` §3); Keel waits
  for upstream version/tag before integrating; **never pin an untagged
  commit**; if upstream declines, record Owner decision before changing Keel.
  `toolbar` was published in `sg-v1.8.0` and is **pinned in `sg-v1.10.1`/`sg-v1.11.1`/`sg-v2.1.0`**
  (consumable; no duplicate draft); the **5 retained items** (`input-group`,
  `item`, `listbox`, `password-input`, `status`) remain retained on the pinned
  `sg-v2.1.0` (no matching exports; v2.1.0 adds none); `nav-stack` left the retained list with the
  `sg-v1.10.1` pin bump (`NavStack`/`NavPage`/`createNavStack` exported, no
  `PageHeader`); DataTable/Scrollbar/Drawer are available on the pinned
  surface. Ask upstream about the 5 remaining retained items; do not
  assume coverage or pin an untagged commit.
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
  retained items remain retained on the pinned surface (no matching exports in
  v1.8.1). No duplicate local family; any further upstream family still waits
  for a tag before pin.
- [x] X.8 `sg-v1.10.0`/`sg-v1.10.1` dependency bump (separate PR
  `feat/sg-v1.10.0-bump`, NOT in B0): pinned the released tag `sg-v1.10.1`
  (annotated tag `a2c4f8e8…` → commit
  `825d6e928934f9496af0bc0b786034c8a40939cf`, patch on `sg-v1.10.0`
  `c22f7d11…` → `5b017d8d…`, published 2026-12-20T20:32:55Z, 3 assets) — v1.10.0
  additive (`Editor`/`RichEditor`/`TextView`, `SplitView`/`DockArea`/`NavStack`/
  `NavPage`/`createNavStack`/`TitleBar`, Accordion parts, `Menu`, Input/Textarea
  host-prop fixes, `DataTable` sort opacity fix, v1.9.0 Windows 11 Mica
  NativeShell path) + v1.10.1 contrast/platform-layout follow-ups (Link opacity,
  selected/checked accents, focus-line edges, DataTable/Editor brand marks,
  AppShell defaultCollapsed/onCollapsedChange, sidebarBlurMode dock/phone ramps,
  side safe areas, demo Layout 840pt threshold); theme/nsh unchanged.
  NOTICE/README/design/smoke `SG_VERSION=1.10.1` + Batch 2 family assertions;
  no product component migrated; compatibility/visual-risk inventory in
  `design.md` §9.7; the post-bump visual smoke is
  `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.10.1/`
  (390/768/1024/1440 × light/dark; Windows Mica unverified; parity asserted per
  pair). With the bump `nav-stack` left the `scripts/kit-disposition.mjs`
  `RETAINED` registry (now `migrating`; `PageHeader` stays Keel-owned no-paint
  wrapper or residual), leaving **5 retained** (`input-group`, `item`,
  `listbox`, `password-input`, `status`). Not part of B1–B4.
- [x] X.9 `sg-v1.11.0`/`sg-v1.11.1` dependency bump (separate PR
  `feat/sg-v1.11.0-bump`): first pinned the released tag `sg-v1.11.0`
  (annotated tag `c6fd2ed5…` → commit `a12dd900…`), then retargeted before
  merge to its patch `sg-v1.11.1` (annotated tag `f204efcb…` → commit
  `fa024ff69518d48e874895f877ec5c42d827245e`; GitHub release published
  2026-12-21T05:30:39Z, 3 assets; upstream issue #100 closed/accepted) —
  v1.11.0 additive: i18n scanner hardening (#32), `PageStack` outgoing-clone
  scroll anchor (`PageStackProps.scrollY` fed by all three shells; exported
  `cloneTop`/`settleSelection`, #33), `Command` props `onCancel`/`autoFocus`/
  `loading`/`searchPrefix`/`searchSuffix` (#100), Preview `Command` dialog
  variant, Overview/Kit/zh demo polish; v1.11.1 patch: i18n scanner edge
  hardening (`scripts/check-i18n.mjs`), demo `IconButton` replacements,
  docs/Kit evidence, `src/sg/**` only `version.ts`; no breaking change; theme
  sha unchanged; nsh 0.10.1 unchanged. NOTICE/README/design/smoke `SG_VERSION=
  1.11.1` + `cloneTop`/`settleSelection` assertions; `scripts/kit-disposition.mjs`
  pin wording -> `sg-v1.11.1`; 5 retained unchanged; no product component
  migrated. Compatibility/visual-risk inventory: `design.md` §9.8; visual
  smoke: `openspec/changes/keel-sg-component-migration/evidence/2026-12-21-sg-v1.11.1/`.
  B4 follow-up (not in this bump): PR #561's recorded `Command` residual
  (Escape with an empty query, `autoFocus`, `loading`, `searchSuffix`) and
  overlay single-construction blocker (#111/#114) are shipped in `sg-v2.1.0`
  (pinned by X.10); B4 PR #561 can rebase on the new pin.

- [x] X.10 `sg-v2.1.0` dependency bump (separate PR `chore/sg-v2.1.0-bump`,
  2026-12-22): pinned the released tag `sg-v2.1.0` (annotated tag object
  `0bf89120460c623131703974059213f8b465a3c7` → commit
  `a5e55c8de29d9b78e6f7f03eb5c353fa698156ce`; GitHub release published
  2026-12-22T08:23:53Z with 3 assets; upstream main same commit) from
  `sg-v1.11.1` (`fa024ff6…`). Upstream 27 commits / 137 files, no `D` rows:
  **breaking** v2.0.0 shell unification (shared `shell-core.tsx`;
  `contentMode: "padded"|"fill"` replacing `fullBleed`/`scroll`;
  `sg-shell-fullbleed`→`sg-shell-fill`; `showStatusDock`→`showStatusBar`;
  `NativeShell.statusBar`→`statusLeft`/`statusRight`; edge-ramp clipping
  #112; scroll gutter #113) + v2.1.0 additive (Windows frameless caption
  buttons #126 + `appWindowControls`/`WINDOW_CAPTION_*`;
  `ShellLabels` caption keys; HUD primitives #104–#108/#123 + `hudSurface`/
  `hudBackdrop`/`hudWindow`/`HUD_BLUR` + theme tokens `signal*`/`hud-fill`/
  `hud-edge`; overlay single-construction children #111/#114; visible disabled
  states #118/#120/#124 + `GlassSwitch.accessibilityLabel`; Combobox parity
  #119; SmallWindow design #121). Keel call-site adjustments: AppShell
  `contentMode="fullBleed"`→`"fill"` in KitGallery/ComponentsPreview + tests/
  `gen-registry.mjs` `sg-shell-fullbleed`→`sg-shell-fill`; `ShellLabels`
  caption keys in `app-chrome.tsx`/locales/`KIT_SHELL_LABELS`;
  `web/theme.solid-glass.json` refreshed to stock v2.1.0 (`theme-stock-
  equivalence` passes). Product `NativeShell` stays `contentMode="fill"`;
  no `statusBar`/removed props used; other shell harnesses unchanged.
  `combobox` moved WAITING→migration candidate (#115 shipped) but NOT
  migrated; 5 retained unchanged; disposition consumed=32/migrating=9/
  retained=5/waiting=1. NOTICE/PRODUCT-DESIGN/README/design/smoke
  `SG_VERSION=2.1.0` + v2.1.0-only assertions (HUD exports, caption helpers,
  `GlassSwitch accessibilityLabel`). Compatibility inventory `design.md`
  §9.9; visual smoke
  `openspec/changes/keel-sg-component-migration/evidence/2026-12-22-sg-v2.1.0/`.
  B4 #561 unblocked (upstream #111 residual now shipped) for rebase.
- [x] X.11 `sg-v2.1.1` dependency bump (separate PR `chore/sg-v2.1.1-bump`,
  2026-12-23, batch-bump on merged B4 #561 / main `889b6321`): pinned the
  released patch tag `sg-v2.1.1` (annotated tag object
  `fe25713bd8d9ec61f18f18fa7051282521f6d361` → commit
  `44deada93e88096a3183708f6f9c1eef051b2448`; GitHub release `Solid Glass v2.1.1`
  published 2026-12-22T14:07:25Z with 3 assets) from `sg-v2.1.0` (`a5e55c8d…`).
  Upstream 6 commits / 56 files, no `D` rows: RingMeter direction-B HUD
  primitive (#109/#128: `RingMeter`, `ringMeterTicks`, `RING_METER_TICKS` 60,
  `RING_METER_SIZES` [96,196], `RING_METER_MARK_ALPHA` 1, Preview hud entry)
  + Windows framed Mica demo window fix (#129/#130: demo App `<Window
  transparent={false} backdrop="window">` on Windows, `windowBackdrop="window"`
  on the three demo wrappers, `nsh.json` `capabilities.windows`/
  `capabilities.application` + `application.quitMode: "lastWindowClosed"`).
  Theme sha unchanged (`75ee5453…`); nsh 0.10.1 unchanged; no breaking API; no
  new retained export; `windowBackdrop` optional prop already existed in
  v2.1.0 and Keel does not pass it; Keel `web/nsh.json` window config
  (hidden titleBar 44 + controls system) unchanged. Version refs ->
  `sg-v2.1.1`: NOTICE, PRODUCT-DESIGN, README, smoke `SG_VERSION=2.1.1` +
  v2.1.1-only RingMeter assertions, `scripts/kit-disposition.mjs` pin wording.
  Compatibility inventory `design.md` §9.9.1. No product component migrated;
  no new evidence dir (patch, no visual change); retained stays 5;
  disposition partition unchanged. Not merged; independent review follows.
- [x] X.12 `sg-v2.2.0` dependency bump (separate PR `chore/sg-v2.2.0-bump`,
  2026-12-23, additive minor on main `5a528eef` / merged B4 #561): pinned the
  released tag `sg-v2.2.0` (annotated tag object
  `8aab89aa137ffd1789b74cc0176bdafb0c1d79e6`, `git cat-file -t` = tag →
  commit `731782b05e6abdec38ca6fd8d95dec727470655e`; GitHub release `Solid
  Glass v2.2.0` published 2026-12-23T00:00:31Z with 3 assets) from
  `sg-v2.1.1` (`44deada9…`); upstream `main` is the same commit (0 post-tag
  commits). Upstream 8 commits / 74 files (+5309/−285), no `D` rows:
  `SmallWindow` layout (#133, PR `7881629`: `SmallWindow`,
  `smallWindowTier`/`Material`/`Wash`/`Tint`/`Window`/`Band`/`Label`,
  `SMALL_WINDOW_TOP_BAND` 44/`BOTTOM_BAND` 64/`FACE_INSET` 4,
  `DEFAULT_SMALL_WINDOW_LABELS`, surface recipes) + consumer components
  (issue #135 / PR #136, `kit/consumer.tsx`: `Item`/`ItemGroup`/`ItemSeparator`,
  `Listbox`, `Status`, `PasswordInput`, `PageHeader`; `InputGroup`
  `orientation: "stacked"|"inline"`; `MenuSectionHeading`). Theme sha
  unchanged (`75ee5453…`, blob `ec6f7d3a…`); nsh 0.10.1 unchanged; no breaking
  API, no removed/renamed export (only `SG_VERSION` value); no Keel-used
  symbol missing. Version refs -> `sg-v2.2.0`: NOTICE, PRODUCT-DESIGN, README,
  smoke `SG_VERSION=2.2.0` + v2.2.0-only export/constant/smallWindowTier
  assertions, `scripts/kit-disposition.mjs` pin wording + retained rationale
  (now available upstream), kit comment current-pin wording, OpenSpec
  current-pin text; compatibility inventory `design.md` §9.9.2. The 5 retained
  components are AVAILABLE upstream but NOT migrated here (disposition
  partition unchanged consumed=40/migrating=2/retained=5/waiting=0); no new
  evidence dir (theme unchanged, no product visual change). Not merged;
  independent review follows.

- [x] X.13 `sg-v2.3.0` + nsh 0.11.0 dependency bump (separate PR
  `chore/sg-v2.3.0-bump`, 2026-12-23, on `origin/main` `fa8cca5db`): pinned the
  released tag `sg-v2.3.0` (annotated tag object
  `053c229876fcda17df902060a3dae86a2f458d42`, `git cat-file -t` = tag → commit
  `eaa9a6746e241d6dd32e055e3b82da3f87d625b0`; GitHub release `Solid Glass
  v2.3.0` published 2026-12-23T13:29:33Z with 3 assets) from `sg-v2.2.0`
  (`731782b0…`); upstream `main` is the same commit (0 post-tag commits).
  Upstream 17 commits / 116 files (+4577/−331), no `D` rows: runtime pin nsh
  0.11.0 (`02c8f4f`, nsh-extra 0.11.0 checksum `sha256-be71f8d9…`),
  `GradientText` + `gradientTextStyle` (`kit/base.tsx`; tones brand/signal/
  foreground/shimmer), `TurnStatus`/`Reasoning` shimmer, native TitleBar
  height snapshot (issue #141 / PR #144), Batch 3 a11y/state-matrix tests;
  catalog 271 components / 35 modules / 133 Preview / 523 tests in 58 files.
  Theme sha unchanged (`75ee5453…`); no breaking/renamed export (only
  `SG_VERSION` value); Keel call sites unchanged; `web/nsh.json`,
  `web/kit/nsh.json`, both `nsh.lock` files, CI/release `setup-nsh` v0.11.0
  + assertions + cache keys + `NSH_VERSION`, packaging gates and `web/README`
  / `docs/WEBUI.md` nsh current-pin text updated. Version refs -> `sg-v2.3.0`:
  NOTICE, PRODUCT-DESIGN, README, smoke `SG_VERSION=2.3.0` + `GradientText`/
  `gradientTextStyle`/shimmer assertions, `scripts/kit-disposition.mjs` pin
  wording, kit comment current-pin wording, OpenSpec current-pin text;
  compatibility inventory `design.md` §9.9.3. No component migrated; no new
  evidence dir (theme unchanged). `native-header.test.tsx` (`--target macos`)
  is green at this pin (1/1, 13.2 s) — #603's upstream blocker is resolved
  (issue stays open for MainAgent record; PR cites `Refs #603`). Not merged;
  independent review follows.

- [x] X.14 `sg-v2.4.0` dependency bump (separate PR `chore/sg-v2.4.0-bump`,
  2026-12-24, on `origin/main` `8d1056988`): pinned the released tag
  `sg-v2.4.0` (annotated tag object
  `772aa15de71cadc842c08b94f61c7decb0d02ea8`, `git cat-file -t` = tag → commit
  `ea1dc514e63bfaac99f35026b5d2cea13dcdcd72`; GitHub release `Solid Glass
  v2.4.0 — AI Chat View public module + Preview entry` published
  2026-12-23T23:25:37Z with 3 assets) from `sg-v2.3.0` (`eaa9a674…`); upstream
  `main` is the same commit (0 post-tag commits). Upstream 22 commits / 65
  files (+9845/−333), no `D` rows; runtime pin nsh 0.11.0 (`02c8f4f`)
  unchanged: 36th public module `src/sg/views/ai-chat/` barrel-exported
  `AIChatView`/`AIChatProvider`/`useAIChat`/`createAIChat`/
  `DEFAULT_AI_CHAT_LABELS`/`resolveAIChatLabels` + public types, Preview entry
  `ai`/`AIChatView`, AI-elements consumer asks (`Suggestion` rows +
  per-item `description`/`testID`, `AttachmentMedia` image `children`,
  `MessageHeader`/`MessageFooter` `testID`), NativeShell + UnifiedShell lazy
  bar-frame styles (#141 follow-ups), AI a11y follow-up (#33); catalog 273
  components / 36 modules / 134 Preview / 583 tests in 62 files; contract gate
  248 self-checks. Theme sha unchanged (`75ee5453…`); lint script unchanged;
  no breaking/renamed export (only `SG_VERSION` value); `floatingCanvas`
  unchanged across the delta; Keel call sites unchanged; `web/nsh.json`,
  `web/kit/nsh.json`, both `nsh.lock` files, CI/release and app version 0.33.0
  untouched. Version refs -> `sg-v2.4.0`: NOTICE, PRODUCT-DESIGN, README,
  smoke `SG_VERSION=2.4.0` + `AIChatView`/provider/hook/factory/labels
  assertions, `scripts/kit-disposition.mjs` pin wording, kit comment
  current-pin wording, OpenSpec current-pin text; compatibility inventory
  `design.md` §9.9.4. No component migrated; no new evidence dir (theme
  unchanged). Held for the v0.33.0 release: merge after PR #620 is released.
  Not merged; independent review follows.

- [x] X.15 `sg-v2.4.1` dependency bump (separate PR `chore/sg-v2.4.1-bump`,
  2026-12-24, on `origin/main` `f29168067`): pinned the released tag
  `sg-v2.4.1` (annotated tag object
  `c7b50fd3501798681fab14849ac1f180a8ae9bb8`, `git cat-file -t` = tag → commit
  `aa85fcdb0c7fccd965fd637b6813daf62c6aa3d8`; GitHub release `Solid Glass
  v2.4.1 — AI Chat View default attachment thumbnails` published
  2026-12-24T02:28:22Z with 3 assets) from `sg-v2.4.0` (`ea1dc514…`); upstream
  `main` is the same commit (0 post-tag commits). Upstream 4 commits / 27
  files (+619/−87), no `D` rows; runtime pin nsh 0.11.0 (`02c8f4f`) unchanged:
  AI Chat View default attachment thumbnails (`AIChatAttachmentCard` renders
  `thumbnailUri` / image-mime `uri` through kit `AttachmentMedia variant="image"`
  + nsh `Image`, cover 28pt, uploading spinner precedence, missing
  URI/`onError` icon fallback, `renderAttachment` still overrides;
  `attachmentThumbnailSource` module-only helper, no barrel change); Preview
  default variant now shows a thumbnail attachment; upstream OpenSpec archived
  `feat-sg-ai-chat-attachment-thumbnails`. Catalog 273 components / 36 modules
  / 134 Preview / 585 tests in 62 files; contract gate 262 self-checks. Theme
  sha unchanged (`75ee5453…`); lint script unchanged; `src/sg/index.ts`
  unchanged; no breaking/renamed export (only `SG_VERSION` value);
  `floatingCanvas` unchanged across the delta; Keel has no `AIChatView` call
  site yet (upstream-only change) — no Keel product changes; `web/nsh.json`,
  `web/kit/nsh.json`, both `nsh.lock` files, CI/release and app version 0.33.0
  untouched. Version refs -> `sg-v2.4.1`: NOTICE, PRODUCT-DESIGN, README,
  smoke `SG_VERSION=2.4.1` + `sgVersion=2.4.1` (existing AIChatView assertions
  kept; no barrel assertion for the module-only helper),
  `scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
  OpenSpec current-pin text; compatibility inventory `design.md` §9.9.5. No
  component migrated; no new evidence dir (theme unchanged). Not merged;
  independent review follows.

- [x] X.16 `sg-v2.4.2` dependency bump (separate PR `chore/sg-v2.4.2-bump`,
  2026-12-24, on `origin/main` `bccd2aff3`): pinned the released tag
  `sg-v2.4.2` (annotated tag object
  `51996799218d59f204d7c6aa2a4de21b91c6a5c2`, `git cat-file -t` = tag → commit
  `8a4b6b5f656f1f7121ad5060454b34cdaa5ef54d`; GitHub release `Solid Glass
  v2.4.2 — IME composition gating for composers` published
  2026-12-24T08:36:12Z with 3 assets: `nsh-solid-glass-web.zip` 18377224
  sha256 `278778b14869cdc0da965b4340e40093b0c80cb9bae6c2fe9b05dbf292f1a1d9`,
  `nsh-solid-glass-macos-arm64.zip` 20418207 sha256
  `51f5d511534c82a4b3a1009ef5e9284338cf81fbcada9ae5cd13d5f824cb417f`,
  `SHA256SUMS.txt` 188 sha256
  `d4a983270f0a9c42f16a719b25e3eaad189cb4af8603985c7d7be2d28599c770`) from
  `sg-v2.4.1` (`aa85fcdb…`); upstream `main` is the same commit (0 post-tag
  commits). Upstream 7 commits / 33 files (+795/−96), 1 `D` row (9 `A` +
  22 `M` + 1 `R100` + 1 `D`); runtime pin nsh 0.11.0 (`02c8f4f`) unchanged:
  IME/CJK composition gating for composers — internal `compositionGate()`
  (`src/sg/kit/composition.ts`, not barrel-exported); `Composer` and
  `PromptInput` refuse submit while composing or in the turn a composition
  ends (one-macrotask hold); additive `onCompositionChange?: (composing:
  boolean) => void` on `ComposerProps`/`PromptInputProps` plus forwarding on
  `InputGroupInput`/`InputGroupTextarea`; `AIChatView` default composer
  inherits the gate; tests `composer-ime.test.tsx` (3) + `ai-chat/ime.test.tsx`
  (1). Catalog 273 components / 36 modules / 134 Preview / 589 tests in 64
  files; contract gate 282 self-checks (rule (k), 20 IME cases). Theme sha
  unchanged (`75ee5453…`); lint script unchanged; `src/sg/index.ts` unchanged;
  no breaking/renamed export (only `SG_VERSION` value plus additive
  `onCompositionChange`); `floatingCanvas` unchanged across the delta; Keel has
  no `Composer`/`PromptInput`/`AIChatView` call site yet (upstream-only
  change) — no Keel product changes; `web/nsh.json`, `web/kit/nsh.json`, both
  `nsh.lock` files, CI/release and app version 0.33.0 untouched. Version refs
  -> `sg-v2.4.2`: NOTICE, PRODUCT-DESIGN, README, smoke `SG_VERSION=2.4.2` +
  `sgVersion=2.4.2` (existing AIChatView assertions kept; no barrel assertion
  for module-only `compositionGate`), `scripts/kit-disposition.mjs` pin
  wording, kit comment current-pin wording, OpenSpec current-pin text;
  compatibility inventory `design.md` §9.9.6. No component migrated; no new
  evidence dir (theme unchanged). Not merged; independent review follows.

- [x] X.17 `sg-v2.9.1` 7-tag dependency bump (separate PR `chore/sg-v2.9.1-bump`,
  2026-12-25, on `origin/main` `9c5a42593`): pinned the released tag
  `sg-v2.9.1` (annotated tag object
  `d5b0e4d8290a2b9f1551db2ac864ede1b5cf2e2f`, `git cat-file -t` = tag → commit
  `0f81a895f291e80035dde23b0dcf1e4405307335`; GitHub release `Solid Glass
  v2.9.1 — ConfirmDialog initial focus on Cancel` published
  2026-12-25T08:25:18Z with 3 assets: `nsh-solid-glass-web.zip` 18510727
  sha256 `333cb6715aa78421e4e7f7284294d2b215434402a989a41566e62d5bacde9d5b`,
  `nsh-solid-glass-macos-arm64.zip` 20202532 sha256
  `815692ffbf3b4bf8230052727d08698a1f7ae6daaf3d7583a65084dc2194cd08`,
  `SHA256SUMS.txt` 188 sha256
  `637cac4e21eda4c55901df765f3929b0a2a5c68339ffa1ff1e0fe12f5f67ae41`) from
  `sg-v2.4.2` (`8a4b6b5f…`), landing 7 upstream tags at once (`sg-v2.4.3`,
  `sg-v2.5.0`, `sg-v2.6.0`, `sg-v2.7.0`, `sg-v2.8.0`, `sg-v2.9.0`,
  `sg-v2.9.1`). Upstream 28 commits / 72 files (+9178/−260), 35 `A` + 37 `M`;
  runtime pin nsh 0.11.0 (`02c8f4f`) unchanged; `src/sg/version.ts`
  `SG_VERSION = "2.9.1"`. Delta additions (all additive, no breaking/renamed
  export): `DecisionCard` protocol — new 37th public module
  `src/sg/kit/decision.tsx` (+ types) on `sg-v2.9.0`; `AIChatCommandView` +
  `aiChatCommandSlice` (`sg-v2.7.0`); `MessageScroller` virtualized `List` body
  (`sg-v2.8.0`, `MessageScrollerProps<T>` generic + `MessageScrollerScrollFacts`
  exported); `ModelSelector` slots/`renderOption`/controlled open (`sg-v2.6.0`,
  `ModelSelectorSlots`/`ModelSelectorOptionState`); `GlassShortcutInput`
  (`sg-v2.5.0`, plus `ShortcutInput` alias); `ConfirmDialog`/`AlertDialog`
  initial keyboard focus on footer Cancel + `OverlayButton` `ref` (`sg-v2.9.1`);
  `sg-v2.4.3` preview state honesty round 2 (no public API). Catalog 277
  components / 37 modules / 137 Preview / 643 tests in 70 files; contract gate
  474 self-checks (282 → 474, rules (l)–(p)). Theme sha unchanged (`75ee5453…`);
  lint script unchanged; `floatingCanvas` sources unchanged; both `nsh.lock`
  files (`web/nsh.lock`/`web/kit/nsh.lock`), `web/nsh.json`/`web/kit/nsh.json`
  and app version 0.33.0 untouched. No Keel
  call site uses the new symbols (no product call-site migration — `ModelSelector`
  only a negative assertion in `approval-model-ai-elements.tui.test.tsx`);
  `ConfirmDialog` adapter `alert-dialog.tsx` unchanged. Upstream released
  `sg-v2.9.2` (contrast gate script/docs + version metadata 2.9.1→2.9.2)
  after verification — left to a follow-up
  bump. Version refs -> `sg-v2.9.1`: NOTICE, PRODUCT-DESIGN, README, smoke
  `SG_VERSION=2.9.1` + `sgVersion=2.9.1`, `scripts/kit-disposition.mjs` pin
  wording, kit comment current-pin wording, OpenSpec current-pin text;
  compatibility inventory `design.md` §9.9.7. No component migrated; no new
  evidence dir (theme unchanged). Not merged; independent review follows.

- [x] X.18 `sg-v2.9.3` patch dependency bump (separate PR
  `chore/sg-v2.9.3-bump`, 2026-12-26, on `origin/main` `f5c366731`): pinned the
  released tag `sg-v2.9.3` (annotated tag object
  `25e6ec98ae158b4609d73f18ac8e349a04862356`, `git cat-file -t` = tag → commit
  `4ae05404d77a562dd6b88c27178e3ac7173146a9`; GitHub release `sg-v2.9.3 —
  Submenu keyboard verification` published 2026-12-25T16:56:17Z with 3 assets:
  `nsh-solid-glass-web.zip` 18513696 sha256
  `66575cdbdbf679ab18943e4d294f8abee8e0c96bb19360ce6f25abddcfc9f3b7`,
  `nsh-solid-glass-macos-arm64.zip` 20203414 sha256
  `7e1638b73e870b565f1e27c8336ed932d9fd5cf427448af924d64c548a9f317e`,
  `SHA256SUMS.txt` 188 sha256
  `7cd210d7f27b4101522c0b7312f24361d70a244b3752367d42f9569ebc5011c6`) from
  `sg-v2.9.1` (`0f81a895…`), landing 2 upstream patch tags at once:
  `sg-v2.9.2` (annotated tag `e9818f4f…` → commit `53ce9a73…`, published
  2026-12-25T13:41:57Z — field/OTP cell contrast gate, `scripts/check-contrast.mjs`
  `measure()` adds `field foreground`/`field muted`/`field focus edge`/`cell
  foreground` rows, self-tests 80 → 85; gate/test/docs-only) and `sg-v2.9.3`
  (Submenu keyboard verification test/docs-only — new live test in
  `src/sg/kit/overlay-a11y.test.tsx` (+85, file runs 17 tests)),
  `sg-v2.9.3` pinned. Upstream 9 commits / 24 files (+403/−75), 6 `A` + 18 `M`;
  runtime pin nsh 0.11.0 (`02c8f4f`) unchanged; `src/sg/version.ts`
  `SG_VERSION = "2.9.3"`; `src/sg` diff only `src/sg/kit/overlay-a11y.test.tsx`
  (+85) and `src/sg/version.ts`; `scripts/check-contrast.mjs` +24; `nsh.json`
  version `2.9.1` → `2.9.3`; no new barrel export (source modules other than
  `version.ts` unchanged, 0 removed/renamed/added); catalog 277 components /
  37 modules / 137 Preview / 644 tests in 70 files; contract gate 474
  self-checks; contrast gate 85 self-tests. Theme sha unchanged (`75ee5453…`);
  lint script unchanged; `floatingCanvas` sources unchanged; both `nsh.lock`
  files (`web/nsh.lock`/`web/kit/nsh.lock`), `web/nsh.json`/`web/kit/nsh.json`
  and app version untouched. No Keel call site references the contrast script
  or the upstream test; no product call-site migration needed. Version refs ->
  `sg-v2.9.3`: NOTICE, PRODUCT-DESIGN, README, smoke `SG_VERSION=2.9.3` +
  `sgVersion=2.9.3`, `scripts/kit-disposition.mjs` pin wording, kit comment
  current-pin wording, OpenSpec current-pin text; compatibility inventory
  `design.md` §9.9.8. No component migrated; no new evidence dir (theme
  unchanged). Not merged; independent review follows.

- [x] X.19 `sg-v2.9.5` patch dependency bump (separate PR
  `chore/sg-v2.9.5-bump`, 2026-12-26, on `origin/main` `964654419`): pinned the
  released tag `sg-v2.9.5` (annotated tag object
  `47d201a36183d0ac37b178142b083fb4fb42fef4`, `git cat-file -t` = tag → commit
  `0fcff310c90db93b8420e6db174c2292f6986ba4`; GitHub release `sg-v2.9.5 —
  recorded sg-v1.7.0 P3 test gaps closed (test/contract/docs-only)` published
  2026-12-25T21:09:10Z with 3 assets: `nsh-solid-glass-web.zip` 18514320 sha256
  `6687c4c0cab3aa49776ae06ccc8037a165cd2ae7d7ffc607e9b3739e7fa1dbe9`,
  `nsh-solid-glass-macos-arm64.zip` 20203980 sha256
  `2681612ad35b9d7096b8a394bd8c2a8b8a91ac237f31d9c3cca72acc31bed438`,
  `SHA256SUMS.txt` 188 sha256
  `a5a01feacecdf696723dc78c492cce3caf2de56ad39e40c1c9953347f823574d`) from
  `sg-v2.9.3` (`4ae05404…`), landing 2 upstream tags at once:
  `sg-v2.9.4` (annotated tag `952ca89e…` → commit `21eb27ec…`, published
  2026-12-25T19:06:47Z — Segmented radio semantics: `nsh/base` `RadioGroup`/
  `Radio` instead of `Tabs`, root `role="radiogroup"` named by
  `accessibilityLabel`, each segment `role="radio"` named by its label with
  `checked` for `value === id` and `disabled` forwarded; keyboard Tab/Left/
  Right/Space only, no Home/End; same look/API, per-segment checked pane
  replaces the Tabs spring indicator; contract gate rule (q) 474 → 490
  self-checks) and `sg-v2.9.5` (test/contract/docs-only — Dialog centering,
  BlurText stable layout, Spotlight trace, Combobox chevron rule (r) 490 → 492
  self-checks; SpotlightCard inner light derived `-light` testID),
  `sg-v2.9.5` pinned. Upstream 10 commits / 36 files (+704/−91); runtime pin
  nsh 0.11.0 (`02c8f4f`) unchanged; `src/sg/version.ts`
  `SG_VERSION = "2.9.5"`; `src/sg` diff only `src/sg/kit/navigation.tsx`
  (Segmented), `src/sg/kit/effects.tsx` (derived `-light` testID),
  `src/sg/version.ts` and tests/fixtures; `scripts/check-kit-contracts.mjs`
  +192/−2; `nsh.json` version `2.9.3` → `2.9.5`; no new barrel export
  (`src/sg/index.ts`/`controls.tsx`/`views` untouched; `SegmentedProps`
  unchanged); catalog 277 components / 37 modules / 137 Preview / 644 tests in
  70 files; contract gate 492 self-checks; contrast gate 85 self-tests. Theme
  sha unchanged (`e288bd5b…` at Keel); lint script unchanged; both `nsh.lock`
  files (`web/nsh.lock`/`web/kit/nsh.lock`), `web/nsh.json`/`web/kit/nsh.json`
  and app version untouched. No product call-site migration; Keel adapts only
  its Segmented test assertions to the radio role/`checked` vocabulary
  (`web/src/screens/books/bots-teams.tui.test.tsx`: `run-inspector-tab-tools`
  and `team-segment-roster`/`team-segment-records`); no Keel test pressed
  Home/End on a Segmented; `segmented.tsx` contract comment updated to the
  radio contract. Version refs -> `sg-v2.9.5`: NOTICE, PRODUCT-DESIGN,
  README, smoke `SG_VERSION=2.9.5` + `sgVersion=2.9.5`,
  `scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
  OpenSpec current-pin text; compatibility inventory `design.md` §9.9.9. No
  component migrated; no new evidence dir (theme unchanged). Not merged;
  independent review follows.

- [x] X.20 `sg-v2.9.6` patch dependency bump (separate PR
  `chore/sg-v2.9.6-bump`, 2026-12-26, on `origin/main` `e1c4fca0f`): pinned the
  released tag `sg-v2.9.6` (annotated tag object
  `d5a15211bf53770213d3db1657e0e077fccca416`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798242281 +0800` = 2026-12-26T07:44:41+08:00
  / 2026-12-25T23:44:41Z; tag message `sg-v2.9.6 — consumer lint edges
  (lint/docs-only)` → commit
  `b5a73e6fc50ffe1eb0e98e1304d676f85c01cf45`; GitHub release `sg-v2.9.6 —
  consumer lint edges` published 2026-12-25T23:45:29Z with 3 assets:
  `nsh-solid-glass-macos-arm64.zip` 20203923 sha256
  `f5fbbd73ce502b56ae97e3eaa1c2d359582413a1ae7205cea92bf6aabf8adf72`,
  `nsh-solid-glass-web.zip` 18514304 sha256
  `6e9f253a09db07438a971578adb177c8d54ef70b80b08b6002a314ef238eb257`,
  `SHA256SUMS.txt` 188 sha256
  `0eca7370e8062cac3de5b3602aa5c0d66fbdf1d07758a12b97b53693f9b99eab`) from
  `sg-v2.9.5` (`0fcff310…`), landing 1 upstream tag. Upstream delta 4 commits
  (`feff6ea` docs openspec change `2026-12-26-fix-sg-consumer-lint-edges`;
  `e68fd00` + `31c490f` lint-script hardening; `b5a73e6` version pins/counts/
  migration notes) / 20 files (+393/−67); `src/sg` diff only
  `src/sg/version.ts` (`SG_VERSION` `"2.9.5"` → `"2.9.6"`, +2/−2);
  `scripts/lint-solid-glass.mjs` +200/−14 (`standard-select` hardening:
  type-only imports/re-exports skipped; namespace imports/uses flagged;
  named/aliased/multiline + wildcard re-exports flagged; ignore comment still
  opts out the file; manual-review boundary documented; self-tests 7 → 28
  checks); `nsh.json` version `2.9.5` → `2.9.6`; docs `AGENTS.md`,
  `INTEGRATION.md`, README ×12, upstream OpenSpec archived
  `2026-12-26-fix-sg-consumer-lint-edges`; theme diff empty; tests stay 644 in
  70 files; nsh runtime 0.11.0 unchanged; contract gate 492 self-checks;
  contrast gate 85; no new barrel export (`src/sg/index.ts`/`controls.tsx`/
  `views` untouched); no public API prop/theme/motion/runtime change. Theme
  sha unchanged (`e288bd5b…` at Keel); `floatingCanvas` sources unchanged; both
  `nsh.lock` files, `web/nsh.json`/`web/kit/nsh.json`, app version and
  `docs/releases/*` untouched. No product call-site migration; hardened lint
  re-run clean on the Keel tree (`--self-test` 28 checks; `--root
  web/src/ui/kit` 78 files; `--root web` 443 files); `bots-teams.tui.test.tsx`
  needs no change (v2.9.4 radio semantics already adapted in #649). Version
  refs -> `sg-v2.9.6`: NOTICE, PRODUCT-DESIGN, README, smoke `SG_VERSION=2.9.6`
  + `sgVersion=2.9.6`, `scripts/kit-disposition.mjs` pin wording, kit comment
  current-pin wording, OpenSpec current-pin text; compatibility inventory
  `design.md` §9.9.10. No component migrated; no new evidence dir (theme
  unchanged). Not merged; independent review follows.

- [x] X.21 `sg-v2.9.7` additive minor dependency bump (separate PR
  `chore/sg-v2.9.7-bump`, 2026-12-26, on `origin/main` `3aed3119a`): pinned the
  released tag `sg-v2.9.7` (annotated tag object
  `ffff65da87fa9f3fcb23d70a9b96ab6ea5969754`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798278201 +0800` = 2026-12-26T09:43:21Z;
  tag message `sg-v2.9.7 — public PreviewPanel over host-owned private
  catalog` → commit `94b693a398e14bac0a4629041308f394147c25f4`; GitHub
  release `sg-v2.9.7 — public PreviewPanel over host-owned private catalog`
  published 2026-12-26T09:47:06Z with 3 assets:
  `nsh-solid-glass-macos-arm64.zip` 20212072 sha256
  `5ed149dc3a9d43ba36d868e11f17d3fe5260a6df1957594d967c317296b51a2b`,
  `nsh-solid-glass-web.zip` 18817177 sha256
  `cc73afe5a54a026d56f00cdb0ad26bdc0f14a3b8a7452e039b61f000ef6c81a0`,
  `SHA256SUMS.txt` 188 sha256
  `3fb2f953d75db3f3290785cbdad0ba4fd99baa3f58022e5073e19e31561ef381`) from
  `sg-v2.9.6` (`b5a73e6f…`), landing 1 upstream tag. Upstream delta 5 commits
  (`02bc8cc` docs openspec `2026-12-26-feat-sg-preview-panel-public`;
  `35fecf7` feat public PreviewPanel; `fcbe6fb` review fixes; `9058a70`
  follow-up; `94b693a` release) / 47 files 15 A + 32 M (+4039/−727); new 38th
  public module `src/sg/preview/` (`catalog.ts` 331, `panel.tsx` 704,
  `index.ts` 35, tests `catalog.test.ts` 232 + `panel.test.tsx` 260, 6
  fixtures); `src/sg/index.ts` +36 (explicit exports: 15 values
  `DEFAULT_PREVIEW_PANEL_LABELS`, `PREVIEW_OTHER_CATEGORY`, `PREVIEW_STATES`,
  `PreviewPanel`, `previewExplanationFor`, `previewFilterEntries`,
  `previewGroupEntries`, `previewIsStateSupported`, `previewParseSelection`,
  `previewResolveEntry`, `previewResolveState`, `previewResolveVariant`,
  `previewStateOptions`, `previewSupportFor`, `resolvePreviewPanelLabels`;
  11 types `PreviewCatalogCategory`, `PreviewCatalogEntry`,
  `PreviewCatalogGroup`, `PreviewCatalogVariant`, `PreviewPanelLabels`,
  `PreviewPanelProps`, `PreviewRenderer`, `PreviewRendererProps`,
  `PreviewSelection`, `PreviewStateId`, `PreviewStateOption`);
  `src/sg/version.ts` `SG_VERSION` `"2.9.6"` → `"2.9.7"`; `nsh.json` version
  2.9.6→2.9.7; demo `src/preview/*` adapted to the public panel; locales
  `preview-catalog.{en,zh-CN}.yml` +66 each, `preview.{en,zh-CN}.yml` +1;
  `scripts/check-kit-contracts.mjs` +912/−4 (rule (s) public preview boundary
  59 probes + 41 self-test cases → 533 self-checks); `scripts/check-kit-coverage.mjs`
  +4; `scripts/check-contrast.mjs` 85 self-tests unchanged (brand-ink target
  moved to `src/sg/preview/panel.tsx`); `scripts/lint-solid-glass.mjs` diff
  empty; `theme/` diff empty; README ×12, `AGENTS.md`, `INTEGRATION.md`;
  upstream OpenSpec archived `2026-12-26-feat-sg-preview-panel-public`;
  counts 669 tests / 72 files · 138 Preview entries / 278 components / 38
  modules · contract gate 533 self-checks · contrast gate 85 self-tests; nsh
  runtime 0.11.0 unchanged; additive minor, no breaking change, no public API
  prop removal. Keel has no `PreviewPanel` call site (`export *` barrel
  mirrors upstream so the new exports are reachable; smoke assertions added
  for `PreviewPanel`/`DEFAULT_PREVIEW_PANEL_LABELS`/`PREVIEW_STATES`/
  `resolvePreviewPanelLabels`/`previewGroupEntries`). Theme sha unchanged
  (`e288bd5b…` at Keel); both `nsh.lock` files, `web/nsh.json`/`web/kit/nsh.json`,
  app version and `docs/releases/*` untouched. No product call-site migration.
  Version refs -> `sg-v2.9.7`: NOTICE, PRODUCT-DESIGN, README, smoke
  `SG_VERSION=2.9.7` + `sgVersion=2.9.7`, `scripts/kit-disposition.mjs` pin
  wording, kit comment current-pin wording, OpenSpec current-pin text;
  compatibility inventory `design.md` §9.9.11. No component migrated; no new
  evidence dir (theme unchanged). Not merged; independent review follows.

- [x] X.22 `sg-v2.9.8` additive minor dependency bump (separate PR
  `chore/sg-v2.9.8-bump`, 2026-12-26, on `origin/main` `17a818b73`): pinned the
  released tag `sg-v2.9.8` (annotated tag object
  `aef0aa87bce65882852e398ad85516243da0a82f`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798288450 +0800` = 2026-12-26T12:34:10Z;
  tag message `sg-v2.9.8 — lazy page/specimen loading, preload-on-intent and
  Solid Glass boot spinner` → commit
  `05583e6fe746e7c8d4e05b1b526366a4adfcae6b`; GitHub release `sg-v2.9.8 —
  lazy page/specimen loading, preload-on-intent and Solid Glass boot spinner`
  published 2026-12-26T12:36:20Z with 3 assets:
  `nsh-solid-glass-macos-arm64.zip` 20229784 sha256
  `5fb79677d8c8189898157c8f88608d4b0d758d75cd8affb61fba678f42e9614d`,
  `nsh-solid-glass-web.zip` 19934108 sha256
  `492d892f2a2a0fadbe16c7ece428783fd29dd3e4c23e83a73fdb53cdd0a14b08`,
  `SHA256SUMS.txt` 188 sha256
  `855c896edb95fc9084bb9b1c9f2ea4fca137097bf12e15f0862d60635abc00e9`) from
  `sg-v2.9.7` (`94b693a3…`), landing 1 upstream tag. Upstream delta 5 commits
  (`8e7d994` docs openspec `2026-12-26-feat-sg-lazy-page-loading`; `11af3b1`
  feat lazy pages/specimens, preload-on-intent, Solid Glass boot spinner,
  shell `onItemIntent`; `43d516e` follow-up; `75fcc01` P3 follow-ups;
  `05583e6` release) / 52 files +3275/−279. Public surface additive, no new
  barrel export (`src/sg/index.ts` diff empty): `src/sg/version.ts`
  `SG_VERSION` `"2.9.7"` → `"2.9.8"` (only runtime-visible export change);
  new optional props `onItemIntent?: (id: string) => void` on `AppShell`
  (`layout.tsx` +7), `NativeShell` (+11), `UnifiedShell` (+6) — rail/sidebar
  rows, NativeShell Windows strip and phone tabs fired on
  `onMouseEnter`/`onFocusIn`; `Btn` (`ui.tsx` +10) forwards optional
  `onMouseEnter`/`onFocusIn` and adds `testID`; `PreviewPanel`
  (`preview/panel.tsx` +20/−1) `onEntryIntent?: (entryId: string) => void`
  (rail row hover/focus, narrow component picker open, selection change).
  Demo/preview: `src/pages/registry.tsx` (+283; old `registry.ts` −135) over
  `src/lazy.tsx` (+276: `createLazyResource`, `lazyView`, `lazyComponent`,
  `LazyLoading`); all 22 pages via literal `() => import(...)`; 17 preview
  specimen groups lazy in `src/preview/registry.tsx` (+158/−40),
  `specimens/shared` static; loading pane/error face + Retry; preload on
  intent / `nav.go` / idle warm-up; `ComponentsPreviewPanel.tsx` (+2/−2);
  `src/shell/{AppShell,NativeShellDemo,UnifiedShellDemo}.tsx` small passes;
  locales `common.{en,zh-CN}.yml` +3 each, `preview.{en,zh-CN}.yml` +1 each.
  Web package: main wasm 12.23 MB → 4.76 MB (12,230,872 → 4,764,337 B); app
  JS 1.70 MB → 0.75 MB / 60 chunks (1,740,943 → 747,205 B); published site
  boots with Solid Glass spinner (`scripts/web-boot.mjs` +520,
  `scripts/publish-pages.sh` +8, `sg-boot.css` from theme tokens, dark-only
  per appearance); browser-host packaging guard; new
  `scripts/check-lazy-loading.mjs` (+961), `.github/workflows/ci.yml` +6.
  Contract gate: `scripts/check-kit-contracts.mjs` +49/−5 appends 6
  `onEntryIntent` probes + 6 self-test cases to existing rule (s) (the case
  total becomes 45 negatives + 2 positives; 533 → 539 self-checks); the
  separate upstream lazy-loading gate `scripts/check-lazy-loading.mjs` adds
  49 self-tests outside the 539; `web-boot --self-test` 38.
  `scripts/lint-solid-glass.mjs` diff empty; `theme/` diff empty; README ×12,
  `AGENTS.md`, `INTEGRATION.md`; upstream OpenSpec archived
  `2026-12-26-feat-sg-lazy-page-loading`; counts 685 tests / 75 files · 138
  Preview entries / 278 components / 38 modules · contract gate 539
  self-checks · contrast gate 85 self-tests; nsh runtime 0.11.0 unchanged;
  additive minor, no breaking change, no public API prop removal. Keel has no
  `PreviewPanel` call site and passes `onItemIntent`/`onEntryIntent` nowhere
  (`git grep -n 'onItemIntent={' -- web/src` → 0 hits; only the smoke-test note
  names them); no product call-site migration, no style
  override, no product source change; Keel's own screens are not lazy-loaded
  by this bump. Theme sha unchanged (`e288bd5b…` at Keel); both `nsh.lock`
  files, `web/nsh.json`/`web/kit/nsh.json`, app version and `docs/releases/*`
  untouched. Version refs -> `sg-v2.9.8`: NOTICE, PRODUCT-DESIGN, README,
  smoke `SG_VERSION=2.9.8` + `sgVersion=2.9.8` + additive-minor note (no new
  barrel export, so no new barrel assertion; optional props noted, not
  asserted), `scripts/kit-disposition.mjs` pin wording, kit comment
  current-pin wording, OpenSpec current-pin text; compatibility inventory
  `design.md` §9.9.12. No component migrated; no new evidence dir (theme
  unchanged). Not merged; independent review follows.

- [x] X.23 `sg-v2.9.9` test/docs-only patch dependency bump (separate PR
  `chore/sg-v2.9.9-bump`, 2026-12-26, on `origin/main` `d26c4eb03`): pinned the
  released tag `sg-v2.9.9` (annotated tag object
  `5fd1eec967db5c4d21448ffd732f4467255fd3ed`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798296185 +0800` = 2026-12-26T14:43:05Z;
  tag message `sg-v2.9.9 — NativeShell Windows-strip and phone-bottom-bar
  intent tests (test/docs-only)` → commit
  `b12d4e023e272465c45be8b6498aafb63ab1094b`; GitHub release `sg-v2.9.9 —
  NativeShell Windows-strip and phone-bottom-bar intent tests
  (test/docs-only)` published 2026-12-26T15:19:26Z with 3 assets:
  `nsh-solid-glass-macos-arm64.zip` 20229788 sha256
  `4472245dab5e324813205dc4cacbe88caaab8621db6de2c4ccadce0b763c0f36`,
  `nsh-solid-glass-web.zip` 19934097 sha256
  `a60ab332c8e84d71502632123c156a64a8b630c35f58b725b8cb20fe726eeb0e`,
  `SHA256SUMS.txt` 188 sha256
  `4db2d8b7a27165cf39422affd30d0fa8d4fbf8add59339b1b67cbc9c5286d381`) from
  `sg-v2.9.8` (`05583e6f…`), landing 1 upstream tag. Upstream delta 4 commits
  (`a6c1af0` docs/openspec `2026-12-26-test-sg-intent-paths`; `63a92ea` test
  intent paths; `b466561` test appearance toggle first Tab stop; `b12d4e0`
  release pins) / 21 files +247/−79. **Test/docs-only patch — no production
  code, no public API, no new barrel export** (`src/sg/index.ts` diff empty):
  `src/sg/version.ts` `SG_VERSION` `"2.9.8"` → `"2.9.9"` (only
  runtime-visible export change); `nsh.json` version lockstep 2.9.8→2.9.9;
  `scripts/lint-solid-glass.mjs` diff empty; `theme/` diff empty. Tests:
  `src/sg/intent.test.tsx` +109/−4 adds 3 live headless `onItemIntent` tests
  in addition to the existing rail/sidebar rows tests (file 6/6): NativeShell
  Windows nav strip hover + Tab focus + press (first Tab stop is the
  appearance toggle, measured by a Space label flip); phone bottom bar
  hover + Tab focus + press with `forceMobile` on a desktop engine; phone
  idiom press-only navigation (no hover/focus delivered on a touch idiom);
  mutation-checked; `src/sg/intent.fixture.tsx` +15/−2 gains an
  `NSH_SG_INTENT_MOBILE=1` switch that passes `forceMobile`. Docs: README ×12
  (counts 685 → 688), `AGENTS.md`, `INTEGRATION.md`; upstream OpenSpec
  archived `2026-12-26-test-sg-intent-paths`; counts 688 tests / 75 files ·
  138 Preview entries / 278 components / 38 modules · contract gate 539
  self-checks unchanged · contrast gate 85 unchanged; nsh runtime 0.11.0
  unchanged. **This release does NOT contain the #167 Sheet/drawer fix**
  (upstream is working on it; a fix release will follow). Keel has no
  `onItemIntent` production call site (`git grep -n 'onItemIntent={' --
  web/src` → 0 hits; only the smoke-test note names it); no product call-site
  migration, no style override, no product source change; no breaking change,
  no public API prop removal. Theme sha unchanged (`e288bd5b…` at Keel); both
  `nsh.lock` files, `web/nsh.json`/`web/kit/nsh.json`, app version and
  `docs/releases/*` untouched. Version refs -> `sg-v2.9.9`: NOTICE,
  PRODUCT-DESIGN, README, smoke `SG_VERSION=2.9.9` + `sgVersion=2.9.9` +
  test/docs-only note (no new barrel export, so no new barrel assertion),
  `scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
  OpenSpec current-pin text; compatibility inventory `design.md` §9.9.13. No
  component migrated; no new evidence dir (theme unchanged). Not merged;
  independent review follows.

- [x] X.24 `sg-v2.9.10` fix patch dependency bump (separate PR
  `chore/sg-v2.9.10-bump`, 2026-12-26, on `origin/main` `9af76a266`): pinned
  the released tag `sg-v2.9.10` (annotated tag object
  `5964a9591eaf34c2267a876ee2744d19612ea3e3`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798313785 +0800` = 2026-12-26T19:36:25Z;
  tag message `sg-v2.9.10 — BubbleReactions in-flow pill row + Sheet on the
  native Dialog layer (two Owner-reported fixes)` -> commit
  `f489391570e60dddf3bf775f000f484b3807b7fb`; GitHub release `sg-v2.9.10 —
  BubbleReactions in-flow pill row + Sheet on the native Dialog layer`
  published 2026-12-26T19:37:00Z with 3 assets:
  `nsh-solid-glass-macos-arm64.zip` 20230578 sha256
  `ef7098df720a6e938125b9f1dcf7953e0219c8c7f6d77e67658a01574a9bacda`,
  `nsh-solid-glass-web.zip` 19935686 sha256
  `208d47783b94e109131110532d002c4751fbe967038d6a97808dcfd28653ac99`,
  `SHA256SUMS.txt` 188 sha256
  `318894af22b282a6841a81f97ee2351e894353a7650ae0f6e5206ff6b91c8940`) from
  `sg-v2.9.9` (`b12d4e02…`), landing 1 upstream tag. Upstream delta 8 commits
  (`8e3f11a` docs openspec `fix-sg-sheet-native-dialog`; `8fafb44` Sheet on the
  native Dialog layer; `05421d7` Sheet side panels clear the title-bar band;
  `d658bc4` docs openspec `fix-sg-bubble-reactions`; `4bf631b` BubbleReactions
  in-flow pill row; `23b59b1` review follow-ups; `229b1f8` reconcile rule (u)
  counts; `f489391` release pins) / 39 files +1519/−181. **Fix patch for two
  Owner-reported fixes (#167/#657):** `src/sg/version.ts` `SG_VERSION`
  `"2.9.9"` → `"2.9.10"`; `src/sg/window.ts` +29 adds the new named export
  `sheetWindowInset` (re-exported through the existing `export * from
  "./window"` in `src/sg/index.ts`; `index.ts` diff empty — barrel module
  already exported, one new named export); `src/sg/kit/overlays.tsx` Sheet
  renders on `nsh/base` Dialog (`BaseDialog`) with a desktop title-bar band
  inset (`max(44, titleBar().height)` + safe top) for every top-edge panel
  (fullscreen/top/left/right; bottom none), `SheetProps` unchanged (Drawer
  inherits); `src/sg/kit/ai.tsx` BubbleReactions becomes an in-flow flat glass
  pill row (no absolute overlay), BubbleContent alignment defaults from
  Bubble (`BubbleAlignContext`); new tests `src/sg/kit/sheet-native.test.tsx`
  (11) + fixture, `window.test.ts` +1; contract gate 586 self-checks (rule (t)
  Sheet 42 probes + 28 self-test negatives → 567; rule (u) BubbleReactions →
  586); ai-parity 114; counts 701 tests / 76 files · 138 Preview entries / 278
  components / 38 modules; contrast gate 85 unchanged; nsh runtime 0.11.0
  unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs empty. Keel has
  no call-site change (`<Sheet>` API unchanged, no `sheetWindowInset` call
  site, `BubbleReactions` unused; `BubbleContent` in `screens/messages.tsx`
  passes explicit `align="end"`); no product call-site migration, no style
  override, no product source change; no breaking change. #657 evidence:
  upstream headless `sheet-native.test.tsx` (Windows/macOS 44 pt band) +
  `openspec/changes/keel-ui-conversation/evidence/issue-657/` (macOS native
  attempt + web dev host shots labelled no-band-on-web; real Windows native
  acceptance pending Owner). Theme sha unchanged (`e288bd5b…` at Keel); both
  `nsh.lock` files, `web/nsh.json`/`web/kit/nsh.json`, app version and
  `docs/releases/*` untouched. Version refs -> `sg-v2.9.10`: NOTICE,
  PRODUCT-DESIGN, README, smoke `SG_VERSION=2.9.10` + `sgVersion=2.9.10` +
  fix-patch note + `sheetWindowInset` barrel assertion, `scripts/
  kit-disposition.mjs` pin wording, kit comment current-pin wording, OpenSpec
  current-pin text; compatibility inventory `design.md` §9.9.14. No component
  migrated; no new migration evidence dir. Not merged; independent review
  follows.

- [x] X.25 `sg-v2.9.11` docs/CI/chips-only dependency bump (separate PR
  `chore/sg-v2.9.11-bump`, 2026-12-27, on `origin/main` `b68eb1f5b`): pinned
  the released tag `sg-v2.9.11` (annotated tag object
  `8a8f6d24f1a772343cca24c53024f4b4e5fd3397`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798327191 +0800` = 2026-12-26T23:19:51Z;
  tag message `sg-v2.9.11 — nsh 0.11.1 runtime pin bump (docs/CI/chips-only)`
  -> commit `62da121302ab63661b7cd01aef955b597e539438`; GitHub release
  `sg-v2.9.11 — nsh 0.11.1 runtime pin bump (docs/CI/chips-only)` published
  2026-12-26T23:21:42Z with 3 assets: `nsh-solid-glass-macos-arm64.zip`
  22837961 sha256 `9e07ffccd93340e19e66c982581de38866a0f584bc2d9c0ebe09e5cf5370d637`,
  `nsh-solid-glass-web.zip` 20108693 sha256
  `9db2b03b7bb7b89ec66a11375be3a9048842381d5a29ab9cede992299c266369`,
  `SHA256SUMS.txt` 188 sha256
  `b495ccfdcbc8a5cd9bd9c527f167e19dd9e6ed7a20c8fc8ae03c01c87d975750`) from
  `sg-v2.9.10` (`f4893915…`), landing 1 upstream tag. Upstream delta 5 commits
  (`6e90e2d` docs openspec nsh 0.11.1 runtime pin; `6a2c4fa` move the runtime
  pin to nsh 0.11.1 (`9b9260c`); `9b22087` PR #170 review; `ef8b1bb` archive
  nsh-0111-runtime-pin; `62da121` release pins) / 51 files +295/−133.
  **Docs/CI/chips-only patch (no production code, no public API, no
  theme/motion, no test-count change):** the sg tree's runtime pin moves to
  nsh 0.11.1 (`9b9260c`) across `.github/workflows/ci.yml`, README×12, AGENTS,
  INTEGRATION, runtime chips, current-runtime locales, research notes and
  `src/sg/**` comments only; `src/sg/version.ts` `SG_VERSION` `"2.9.10"` →
  `"2.9.11"` is the only runtime-visible export change; `src/sg/index.ts` diff
  empty; no new export (`src/sg/window.ts` diff is a comment-only nsh 0.11.0 →
  0.11.1 line); archived upstream OpenSpec `2026-12-27-nsh-0111-runtime-pin`;
  counts 701 tests / 76 files unchanged · 138 Preview entries / 278 components
  / 38 modules · contract gate 586 unchanged · ai-parity 114 unchanged ·
  contrast gate 85 unchanged; theme/ and `scripts/lint-solid-glass.mjs` diffs
  empty. Keel has no call-site change (`sheetWindowInset` still exported, no
  product call site; `BubbleReactions` unused); no product call-site
  migration, no style override, no product source change; no breaking change.
  **sg's own dev tree now requires nsh 0.11.1+ (CI/README); Keel's consumption
  does not change — Keel's own nsh pin is untouched** (`web/nsh.json`/
  `web/kit/nsh.json` require `nsh-extra ^0.11.0`; both `nsh.lock` files resolve
  `0.11.0`; CI/release setup-nsh `v0.11.0`; local `nsh 0.11.0 (02c8f4f)`).
  Theme sha unchanged
  (`e288bd5b…` at Keel); both `nsh.lock` files, `web/nsh.json`/`web/kit/nsh.json`,
  app version and `docs/releases/*` untouched. Version refs -> `sg-v2.9.11`:
  NOTICE, PRODUCT-DESIGN, README, smoke `SG_VERSION=2.9.11` + `sgVersion=2.9.11`
  + docs/CI/chips-only note (keeps `sheetWindowInset` barrel assertion),
  `scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
  OpenSpec current-pin text; compatibility inventory `design.md` §9.9.15. No
  component migrated; no new evidence dir. Not merged; independent review
  follows.

- [x] X.26 `sg-v2.9.12` SearchField + progressive-blur ramps dependency bump
  (separate PR `chore/sg-v2.9.12-bump`, 2026-12-28, on merged main
  `109070ef1`): pinned the released tag `sg-v2.9.12` (annotated tag object
  `093b77a60d978481c89e8a13c4a542011422f40c`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798399709 +0800` = 2026-12-27T19:28:29Z;
  tag message `Solid Glass sg-v2.9.12: SearchField + progressive-blur ramps`
  -> commit `b3fcc6c1316fd9df9d16ee8d0e1b8d80561cda01`; GitHub release
  `sg-v2.9.12 — SearchField + progressive-blur ramps (band masks,
  scroll-driven reveal, opaque bases)` published 2026-12-27T19:36:04Z with 3
  assets: `nsh-solid-glass-macos-arm64.zip` 20737887 sha256
  `4f5e0e97d473739efb8ab6183be76c4d2037ec74588f049885c3846509b0d6a6`,
  `nsh-solid-glass-web.zip` 20092471 sha256
  `2247b5644aed1523943828fa42903338a1bf052f505e02f7056180722e2be6f8`,
  `SHA256SUMS.txt` 188 sha256
  `3367af050b874b41a4f21faac80636e61dac37ad2e1fef676e5e297351365717`) from
  `sg-v2.9.11` (`62da1213…`), landing 1 upstream tag. Upstream delta 11 commits
  (`b3fcc6c` release pins; `6da5842` archive ramps; `a3a33d6` ramps review
  follow-ups; `19f9511` ramps docs; `b108fa5` progressive blur band masks /
  scroll reveal / opaque base; `aa25b24` + `024cf6e` archive search field;
  `bb2fa55` SearchField; `e3913f4` archive screenshots; `704591f` refresh
  README screenshots; `3abc330` screenshots openspec) / 68 files +2197/−284.
  **SearchField + progressive-blur ramps patch (additive new consumer
  `SearchField` + `SearchFieldLabels`/`SearchFieldProps` types from
  `src/sg/kit/consumer.tsx` via the barrel; progressive-blur rework —
  `buildRows` MagicUI four-stop band masks with last layer `transparent
  (N-1)/N%, black 100%`, `ProgressiveBlur` optional `reveal?: () => number` +
  `dir?` translate reveal with root opacity 1, new pure exports `rampMounted`/
  `rampProgress`/`rampBaseStyle` via existing `export * from
  "./progressive-blur"`, host adaptation in `shell-core.tsx` (`SidebarBlurBase`,
  `SidebarBlurRamps`, `useSidebarBlur` `mounted`/`progress`), `layout.tsx`,
  `native-shell.tsx`, `unified-shell.tsx`, `preview/panel.tsx` — opaque band
  underlay only on token-fill + in-app blur paths, skipped on floating/Mica/
  native/blur-less fallback; fixes the Owner-reported dark-mode ramp white
  haze):** `src/sg/version.ts` `SG_VERSION` `"2.9.11"` → `"2.9.12"`;
  `src/sg/index.ts` adds `SearchField` + its two type exports; counts 715
  tests / 77 files (701/76) · 139 Preview entries / 279 components / 38
  modules (138/278/38) · state matrix 60/98/158 · contract gate **640**
  (rule (v) SearchField 586 → 598; rule (w) ramps 598 → 640) · ai-parity 114
  unchanged · contrast gate 85 unchanged · theme/ and
  `scripts/lint-solid-glass.mjs` diffs empty. Keel has no new call site, no
  product call-site migration, no style override, no product source change;
  existing `NativeShell`/`AppShell`/`UnifiedShell`/`ProgressiveBlur` call sites
  receive the reworked ramp from pinned shell source (smoother band masks,
  scroll-driven reveal, opaque base on token-fill+blur paths — honest
  behaviour-asset note in §9.9.16); no `SearchField`/`ramp*` product hit in
  `web/src`. **sg's dev tree still requires nsh 0.11.1+ (CI/README); Keel's own
  nsh pin is untouched** (`web/nsh.json`/`web/kit/nsh.json` require
  `nsh-extra ^0.11.0`; both `nsh.lock` files resolve `0.11.0`; CI/release
  setup-nsh `v0.11.0`; the local machine `nsh --version` resolved to 0.11.1
  during this bump). Theme sha unchanged (`e288bd5b…` at Keel); both `nsh.lock`
  files, `web/nsh.json`/`web/kit/nsh.json`, app version and `docs/releases/*`
  untouched. Version refs -> `sg-v2.9.12`: NOTICE, PRODUCT-DESIGN, README,
  smoke `SG_VERSION=2.9.12` + `sgVersion=2.9.12` + SearchField/ramp note +
  non-vacuous `SearchField`/`rampMounted`/`rampProgress`/`rampBaseStyle`/band
  mask assertions (keeps `sheetWindowInset` barrel assertion),
  `scripts/kit-disposition.mjs` pin wording, kit comment current-pin wording,
  OpenSpec current-pin text; compatibility inventory `design.md` §9.9.16. No
  component migrated; no new evidence dir. Not merged; independent review
  follows.

- [x] X.27 `sg-v2.9.13` SearchField accessible-name fallback dependency bump
  (separate PR `chore/sg-v2.9.13-bump`, 2026-12-28, on merged main
  `8f4425d49`): pinned the released tag `sg-v2.9.13` (annotated tag object
  `e5c99ee10a55d8d2b36410371c2941534cbc27fd`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798413511 +0800` = 2026-12-27T23:18:31Z;
  tag message `Solid Glass sg-v2.9.13: SearchField accessible-name fallback
  for empty label/placeholder (PR #174)` -> commit
  `9de0132ca0fc5221f29ffa6a5adb12e825d94c00`; GitHub release `sg-v2.9.13 —
  SearchField accessible-name fallback for empty label/placeholder` published
  2026-12-27T23:20:00Z with 3 assets: `nsh-solid-glass-macos-arm64.zip`
  20737952 sha256
  `3d4b84e9d715a428b4b5bbed2db42032cf44de071587f437cefaf0423a056cfd`,
  `nsh-solid-glass-web.zip` 20092514 sha256
  `895fcdf853aa47dff4ab6f321bd5f3570b1b1414416463581de578eae7a62d88`,
  `SHA256SUMS.txt` 188 sha256
  `3c1fe94cad3e3637fba4241c9d922b9a4003a25d50d0a821a2cd335cc2d79d11`) from
  `sg-v2.9.12` (`b3fcc6c1…`), landing 1 upstream tag. Upstream delta 5 commits
  (`9de0132` release pins; `26c5135` review P3 wording — `fieldLabel()` trim
  wording, archive task ticks; `483d812` archive
  `fix-sg-search-label-fallback` after PR #174; `ef7b72c` `SearchField`
  accessible-name fallback; `ed17cb3` fix current-release `SG_VERSION`
  sentences in `AGENTS.md` to `sg-v2.9.12`) / 23 files +138/−56.
  **SearchField accessible-name fallback patch (only production change:
  `src/sg/kit/consumer.tsx` +6/−2 adds `fieldLabel()` = `props.accessibilityLabel?.trim()
  || props.placeholder?.trim() || "Search"` and passes
  `accessibilityLabel={fieldLabel()}`; empty or whitespace-only label or
  placeholder now counts as absent and falls through to `"Search"`, non-empty
  values trimmed at their ends; no new prop, no public API/theme/motion/runtime
  change):** `src/sg/version.ts` `SG_VERSION` `"2.9.12"` → `"2.9.13"`;
  `src/sg/index.ts` diff empty (no new export); delta 5 commits / 23 files
  +138/−56; archived upstream OpenSpec
  `2026-12-28-fix-sg-search-label-fallback`; contract gate rule (v) probe
  tightened to require `fieldLabel()` + the trim chain (`const fieldLabel =
  () => ...` and `accessibilityLabel={fieldLabel()}`) and self-test negative
  extended with an `??` chain (rule (v) stays 12 probes + 12 self-test cases
  → **640** self-checks); new SearchField fixture cases
  `search-empty-placeholder` (`placeholder=""`) / `search-blank-placeholder`
  (`placeholder="   "`) in `src/sg/kit/search-field.fixture.tsx` +2/0 and live
  assertions in `src/sg/kit/search-field.test.tsx` +5/0 (suite stays 715 tests
  / 77 files · 139 Preview entries / 279 components / 38 modules · state
  matrix 60/98/158 · ai-parity 114 unchanged · contrast gate 85 unchanged ·
  theme/ and `scripts/lint-solid-glass.mjs` diffs empty; sg's dev tree still
  requires nsh 0.11.1+). Keel has no new call site, no product call-site
  migration, no style override, no product source change — `SearchField` is
  exported but unused in Keel product code (`grep -rn "SearchField" web/src`
  → only `solid-glass.smoke.test.tsx` comments/`typeof` assertion; product
  hits 0), so the accessible-name fallback changes nothing at existing Keel
  call sites; the `sg-v2.9.12` ramp rework at existing shell call sites
  remains as recorded in §9.9.16. **Keel's own nsh pin is untouched**
  (`web/nsh.json`/`web/kit/nsh.json` require `nsh-extra ^0.11.0`; both
  `nsh.lock` files resolve `0.11.0`; CI/release setup-nsh `v0.11.0`). Theme
  sha unchanged (`e288bd5b…` at Keel); both `nsh.lock` files,
  `web/nsh.json`/`web/kit/nsh.json`, app version and `docs/releases/*`
  untouched. Version refs -> `sg-v2.9.13`: NOTICE, PRODUCT-DESIGN, README,
  smoke `SG_VERSION=2.9.13` + `sgVersion=2.9.13` + fallback note + kept
  `SearchField`/`sheetWindowInset`/ramp assertions, `scripts/kit-disposition.mjs`
  pin wording, kit comment current-pin wording, OpenSpec current-pin text;
  compatibility inventory `design.md` §9.9.17. No component migrated; no new
  evidence dir. Not merged; independent review follows.
- [x] X.28 `sg-v2.10.0` progressive-blur removal (breaking), SmallWindow
  material + drag, Android blur-less + onBack, demo GitHub link minor bump
  (separate PR `chore/sg-v2.10.0-bump`, 2026-12-29, on merged main
  `0a6fb68dc`): pinned the released tag `sg-v2.10.0` (annotated tag object
  `f751dba6abe3f5cb35c5f056757b4bf2b6f9c19e`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798490350 +0800` = 2026-12-28T19:39:10Z;
  tag message `sg-v2.10.0 — progressive-blur regression fix (removes injected
  band-base Views + breaking rampBaseStyle removal), SmallWindow floating-
  canvas material + drag, Android always blur-less + shell onBack, demo GitHub
  link` -> commit `33a7d74ce9ba83cace8c2d49b66b6fcf8abc482c`; GitHub release
  `sg-v2.10.0 — Progressive-blur regression fix, SmallWindow floating-canvas
  material + drag, Android always blur-less + shell onBack, demo GitHub link`
  published 2026-12-28T20:42:18Z with 3 assets: `nsh-solid-glass-macos-
  arm64.zip` 20740730 sha256
  `49cfa68e20fad158f69a9e1c141a2e10922650755d5649815537624b777fc071`, `nsh-
  solid-glass-web.zip` 20117933 sha256
  `6a8b87631dc60b3515db2b54d64ec184e39af54eef8e67171a7c28e413a01a49`,
  `SHA256SUMS.txt` 188 sha256
  `97935f4259efb4cfec98906388dd8849e8833f91a6e915fa8393ea3b3f954ff3`) from
  `sg-v2.9.13` (`9de0132c…`), landing 1 upstream tag. Upstream delta 22
  commits / 113 files +3563/−993 (4 PRs merged since: #181 `fix-sg-
  progressive-blur-regression`, #180 `fix-sg-small-window-material`, #179
  `fix-shell-android-back-fallback`, #178 `feat-sg-github-link`; #177
  `research-macos-blur-sampling` docs). **Breaking (PR #181):** public
  `rampBaseStyle` removed (public in sg-v2.9.12–v2.9.13) with
  `SidebarBlurBase` and all injected band-base overlay Views; host grounding
  via internal `src/sg/ground.tsx` (`groundedFill`/`groundedSurface`,
  `PageGroundProvider`/`pageGround()`, `PageStack.ground`); per-shell
  `railBlurBase`/`sidebarBlurBase` helpers gone;
  `rampMounted`/`rampProgress`/`buildRows` remain; rule (w) 61 probes + 55
  self-test cases → 705 self-checks. **SmallWindow (PR #180):** floating-
  canvas material (macOS `sidebar` behindWindow, Windows Acrylic/Mica 40%, iOS
  `regular` + `BLUR.pane`, web 78% + `BLUR.pane`, opaque fallback) + whole-
  surface `windowDrag` (additive `windowDrag?: boolean`, default `true`); rule
  (h) → 691. **Android/onBack (PR #179):** Android always blur-less in nsh
  0.11.1 (longbridge/nsh#8715), opaque non-native drawer/overlay fallback (web
  included), public type change `SmallWindowTier` narrows and drops
  `"android"` (`smallWindowTier()` → `"fallback"`), additive `onBack?: () =>
  boolean` on AppShell/NativeShell/UnifiedShell; rule (x) 41 probes + 36 self-
  test cases → 676. **Demo GitHub link (PR #178):** demo top-right link +
  `capabilities.openUrl` + additive `IconName` `github`; PR #177 docs-only.
  `src/sg/version.ts` `SG_VERSION` `"2.9.13"` → `"2.10.0"`; `src/sg/index.ts`
  diff empty (no new export); theme/ and `scripts/lint-solid-glass.mjs` diffs
  empty; 715 tests / 77 files · 139 Preview entries / 279 components / 38
  modules · state matrix 60/98/158 · contract gate 705 · ai-parity 114 · sg
  dev tree nsh 0.11.1 (`9b9260c`). Keel has no product call site for
  removed/changed symbols
  (`rampBaseStyle`/`SidebarBlurBase`/`railBlurBase`/`sidebarBlurBase` grep 0
  in `web/src` product; only `solid-glass.smoke.test.tsx` updated —
  `SG_VERSION` `"2.10.0"`, `sgVersion=2.10.0`, removed `rampBaseStyle`
  assertions, added Android tier assertions), no
  `SmallWindowTier`/`SmallWindow` product call site, no `onBack` shell prop,
  no `github` `IconName`; **Keel's own nsh pin is untouched**
  (`web/nsh.json`/`web/kit/nsh.json` require `nsh-extra ^0.11.0`; both
  `nsh.lock` files resolve `0.11.0`; CI/release setup-nsh `v0.11.0`). Theme
  sha unchanged (`e288bd5b…` at Keel); both `nsh.lock` files,
  `web/nsh.json`/`web/kit/nsh.json`, app version and `docs/releases/*`
  untouched. Version refs -> `sg-v2.10.0`: NOTICE, PRODUCT-DESIGN, README,
  smoke, `scripts/kit-disposition.mjs` pin wording, kit comment current-pin
  wording, OpenSpec current-pin text; compatibility inventory `design.md`
  §9.9.18. No component migrated; no new evidence dir. Not merged; independent
  review follows.

- [x] X.29 `sg-v2.11.0` `Collapsible` framed/bare faces minor bump (separate
  PR `chore/sg-v2.11.0-bump`, 2026-12-29, on base `38d57f63e`): pinned the
  released tag `sg-v2.11.0` (annotated tag object
  `d1cde3bec1d0fba44b95d57261a3842a4d49ebfb`, `git cat-file -t` = tag; tagger
  `Gaubee <GaubeeBangeel@Gmail.com> 1798556002 +0800` = 2026-12-29T14:53:22Z;
  tag message `sg-v2.11.0 — Collapsible framed/bare faces (PR #186,
  jixoai/keel#713 Q7): additive optional variant framed|bare, concentric
  single outer face, bare variant for embedding` -> commit
  `84603cc74ee7eaf14e57a190e3c4c388d7f6b813`; GitHub release
  `sg-v2.11.0 — Collapsible framed/bare faces (single outer face + bare
  variant for embedding)` published 2026-12-29T15:06:30Z with 3 assets:
  `nsh-solid-glass-macos-arm64.zip` 20751812 sha256
  `3feaea2b06f740d6e80bed77ac54919c798903f04096d1c9f9cb384cfb3630db`,
  `nsh-solid-glass-web.zip` 20132840 sha256
  `26a816d9b16a1d841db55b6764f73437d07e58291fd996a28483eaff90cb0d96`,
  `SHA256SUMS.txt` 188 sha256
  `e1442909b19e0622ae08b207758ae7972420ade4f4fb05bee5ae39a34815dd73`) from
  `sg-v2.10.0` (`33a7d74c…`), landing 1 upstream tag. Upstream delta 11
  commits / 53 files +884/−154 (PR #186 `fix-sg-collapsible-bare` + upstream
  archive/docs/screenshots). **Additive (no breaking change):** `Collapsible`
  gains optional `variant?: "framed" | "bare"` (type `CollapsibleVariant`,
  barrel-exported via the existing `export * from "./kit/navigation"`; `src/sg
  /index.ts` diff empty): `framed` (default) one `panel()` face + row inset 6
  pt (`COLLAPSIBLE_FRAME_INSET`) + concentric `concentric(R.card, 6)` = 8,
  icon tile 7; `bare` no root panel/padding/ring, row `R.control` = 11 for
  embedding in a caller `Card`/dialog (fixes the nested-frame #713 Q7);
  props/a11y/content mount/motion unchanged; preview variants
  `framed`/`bare`; rule (y) 11 probes + 11 self-test cases → 724
  self-checks; 717 tests / 77 files. `src/sg/version.ts` `SG_VERSION`
  `"2.10.0"` → `"2.11.0"`; theme/ and `scripts/lint-solid-glass.mjs` diffs
  empty; sg dev tree nsh 0.11.1 (`9b9260c`) unchanged. **Keel call-site
  migration:** `web/src/screens/settings.tsx` 4 Card-hosted disclosures
  (`settings-advanced` in `AdvancedCard`, `settings-models-diagnostics` in
  `ModelsDiagnostics`, `settings-plugin-diagnostics` in `PluginDiagnostics`,
  `settings-update-advanced` in `UpdateCard`'s CardContent) pass
  `variant="bare"`; `ModelMetadataDialog`'s `model-advanced` (FieldGroup, no
  outer Card) keeps the default `framed` with a comment; outer `Card`
  unchanged. Smoke test renders `framed` and `bare` (inside a Card) through
  Keel's barrel via `web/src/ui/solid-glass.collapsible.harness.tsx` and
  asserts root/row radii, shadow, corners, host Card face and expanded state;
  `CollapsibleVariant` re-exported by `web/src/ui/kit/components/collapsible.tsx`.
  **Keel's own nsh pin is untouched** (`web/nsh.json`/`web/kit/nsh.json`
  require `nsh-extra ^0.11.0`; both `nsh.lock` files resolve `0.11.0`;
  CI/release setup-nsh `v0.11.0`). Theme sha unchanged (`e288bd5b…` at Keel);
  both `nsh.lock` files, `web/nsh.json`/`web/kit/nsh.json`, app version and
  `docs/releases/*` untouched. Version refs -> `sg-v2.11.0`: NOTICE,
  PRODUCT-DESIGN, README, smoke, kit comment current-pin wording,
  `scripts/kit-disposition.mjs` pin wording, OpenSpec current-pin text;
  compatibility inventory `design.md` §9.9.19. No component migrated (no
  disposition change); no new evidence dir. Not merged; independent review
  follows.
- [x] X.30 `sg-v2.12.0` PreviewPanel bay scroll + container-layer modals +
  `ChartStatCard` minor bump (separate PR `chore/sg-v2.12.0-bump`, 2026-12-30,
  on base `8fddb2c8b`): pinned the released tag `sg-v2.12.0` (annotated tag
  object `88ed0b9cc0a36e8656052305aae4533211626601` → commit
  `fd32d9d7fefdae4096f728d504c0e00458bce9db4`; tagger 2026-12-30T12:02:43Z;
  GitHub release published 2026-12-30T12:08:33Z; assets macos 20753754 sha256
  `00516c48…`, web 20137175 sha256 `3ef1bd16…`, SHA256SUMS 188 sha256
  `78a19dc6…`) from `sg-v2.11.0` (`84603cc7…`), landing 1 upstream tag,
  delta 9 commits / 47 files +3166/−214 (PR #191
  `fix-sg-preview-bay-scroll-and-scoped-dialog` — PreviewPanel bay bounded
  scroll (`BAY_MIN_HEIGHT` 170 / `BAY_MAX_HEIGHT` 420, `${prefix}-bay-scroll`,
  bounded flex chain, natural rail height) + additive `layer?: DialogLayer`
  (`"window" | "container"`, `"container"` in-tree `ScopedDialog`/`ScopedSheet`
  over the nearest positioned ancestor; nsh 0.11.1 has no scoped modal host —
  Tab trap/focus restore/aria-modal inerting stay upstream, tracked on
  nsh-solid-glass#189); PR #192 `feat-sg-chart-stat-card` — 39th module
  `src/sg/kit/stats.tsx` `ChartStatCard` + pure UTC-day window helpers/types).
  **Keel #737 wiring:** kit `Dialog`/`AlertDialog`/`Sheet` adapters add and
  forward `layer?: DialogLayer` (default `"window"` unchanged);
  `web/kit/preview/components-canvas.tsx` renders real Dialog/AlertDialog/Sheet
  with `layer="container"` inside `canvas-overlay-stage-<entry>` (positioned,
  220 pt bounded when open, 0 while closed; forced-open URL/toolbar focuses the
  owning card; taller-than-view modal card aligns bottom), `CanvasCard` body is
  a bounded `Scroll` (`canvas-card-body-<entry>`, 420 pt);
  `web/kit/preview/canvas/layer-specimens.tsx` main-canvas Dialog/AlertDialog/
  Sheet cards render the real adapters (`layer="container"`,
  `layer-specimen-*-stage`) instead of the hand-drawn look-alikes. Default
  review keeps `preview-panel-scroll` for the panel + metadata overflow while
  the sg bay owns specimen overflow. Not in this bump: product page modal
  wrappers (`DeleteDialog`/`FreezeDialog`/`ShareDialog`/`CommandPalette`/
  `SessionModelPicker`) stay on the default window layer; `ChartStatCard` has
  no Keel call site. Tests: smoke (`SG_VERSION`/`sgVersion` 2.12.0,
  `ChartStatCard` + pure helpers), `ComponentsCanvas.test.tsx`,
  `overlay-control.test.ts`, new `layer-specimens.test.tsx` + harness, new
  `world-app.test.tsx`, `overlay.test.tsx` + `harness-overlay.tsx`; evidence
  `openspec/changes/keel-sg-v2.12.0-bump/evidence/20261230-sg-v2.12.0/`
  (138/138 checks, 28 screenshots, 1280/390 dark/light). Version refs ->
  `sg-v2.12.0`: NOTICE, PRODUCT-DESIGN, web/README, smoke, kit comment pin
  wording, `scripts/kit-disposition.mjs`, `s3-b0-form-contract.ts`, OpenSpec
  current-pin text, `openspec/specs/app-shell/spec.md`; inventory `design.md`
  §9.9.20. `web/nsh.lock`/`web/kit/nsh.lock` untouched. Not merged;
  independent review follows.
- [x] X.31 `sg-v2.13.1` consumer test-practice gate + NativeShell Windows
  left-sidebar nav + NavPage back contract patch bump (separate PR
  `chore/sg-v2.13.1-bump`, 2026-12-31, on base `30438c88f`; supersedes the
  `chore/sg-v2.13.0-bump` draft): pinned the released tag `sg-v2.13.1`
  (annotated tag object `df0bbca7f7db6ea6b34206a074eea20312699501` → commit
  `989bed52c954e6d1fd733fc3e087e787440dc866`; tagger 2026-12-30T22:47:28Z;
  GitHub release published 2026-12-30T22:48:34Z; assets macos 20754139 sha256
  `1b3d166a…`, web 20152074 sha256 `7388a31d…`, SHA256SUMS 188 sha256
  `4458720e…`) from `sg-v2.12.0` (`fd32d9d7…`), landing 1 upstream tag on top
  of `sg-v2.13.0` (`379cf1c6…`) — PR #197 `feat-sg-testing-best-practice`
  (issue #196 / longbridge/nsh#9240): `scripts/check-test-practice.mjs`
  (`--self-test` 31 checks; consumer `--root <consumer-root>` mode skipping
  pinned sg copies) enforcing one app per test, upstream suite refactor to
  1001 tests / 79 files, no assertion removed; patch on `sg-v2.13.0`, no
  `src/sg/**` product change except `src/sg/version.ts` + test files — and on
  top of `sg-v2.12.0` PR #199 `fix-native-windows-left-rail` (issue #198 /
  jixoai/keel#746) — NativeShell's Windows desktop windows keep first-level nav
  in the LEFT sidebar (`full` / `collapsed` / `drawer`), `ShellMode` drops
  `"horizontal"`, the `native-nav-strip` strip/testID and
  `stripButton`/`navStrip` are removed, and `nativeToolbarBrandShown` narrows
  its public mode union 5→4 (`"full" | "collapsed" | "drawer" | "mobile"`);
  Windows chrome (frameless caption reserve 138 pt, Mica wash,
  `chromeWindowsBlur(mica())`) unchanged — and PR #195 `refactor-navpage-back`
  (issue #194): the three shells register their `nsh/mobile` `BackHandler`
  listener only while their drawer/overlay is open or `onBack` is passed, and
  the kit `NavPage` passes the official back contract (`popOnBack` /
  `onBackPress` / `onDismiss` / `popOnSwipe`) straight through to `nsh/base` (no
  API change). `SG_VERSION` `"2.12.0"` → `"2.13.1"`; `src/sg/index.ts` diff
  empty; cumulative delta `sg-v2.12.0..sg-v2.13.1` 17 commits / 65 files
  +3296/−558 (`sg-v2.13.0..sg-v2.13.1`: 11 commits / 49 files +2223/−362); 1001
  tests / 79 files; contract gate 804 self-checks (rule (x) 782→800; rule (ab)
  800→804); catalog 140 Preview entries / 280 components / 39 modules; state
  matrix 61/99/160; ai-parity 114 unchanged; contrast gate 85 unchanged;
  theme/ and `scripts/lint-solid-glass.mjs` diffs empty. **Keel impact:** no
  call-site change (no Keel code consumes the narrowed `nativeToolbarBrandShown`
  union or `native-nav-strip`, passes a shell `onBack`, or renders a product
  `NavPage`); new headless `web-extras` test
  `web/src/screens/windows-nav.tui.test.tsx` proves Windows
  `platform: "windows"` → left sidebar at 1280 (`native-sidebar` x 0/192, no
  strip, collapse/expand), narrow drawer at 700 (`chat-view.harness`
  `shell: true`, `Open menu`) and phone 390 bottom bar — it registers an
  explicit skip under `--target tui` (where `platform.os` is forced to
  `"macos"`); smoke test asserts `SG_VERSION` `"2.13.1"` + a NavPage back
  contract harness; the consumer test-practice gate (`--root .`) first reported
  25 problems in 258 test files (multi-open/loop-open in `app-shell-s2a.tui`,
  `KitGallery`, `ComponentsPreviewShell`, `conversation.tui/web`, `settings-ia`,
  `motion`, `alignment`, `board.i18n`, `books.tui`, `bots-teams.tui`,
  `plugin-top-panels`, `speech`, `preview/overlay-control`,
  `preview/preview-canvas-full`), all 25 fixed (per-scenario tests, top-level
  `for (...) test(...)` cases, no assertion removed), now clean, wired into CI
  `gates`. Version refs -> `sg-v2.13.1`: NOTICE, PRODUCT-DESIGN, web/README,
  smoke, kit comment pin wording, `scripts/kit-disposition.mjs`,
  `s3-b0-form-contract.ts`, OpenSpec current-pin text,
  `openspec/specs/app-shell/spec.md`; inventory `design.md` §9.9.21.
  `web/nsh.lock`/`web/kit/nsh.lock` untouched. Not merged; independent review
  follows.

- [x] X.32 `sg-v2.14.0` unified shell header (brandMode, top-bar brand, centered
  page title) + edgeFade + Liquid Glass nsh#9376 tuning + consumer docs minor
  bump (separate PR `chore/sg-v2.14.0-bump`, jixoai/keel#770): pinned the
  released tag `sg-v2.14.0` (annotated tag object
  `04fd313025e90ffc7631ab1e7cc8eb865ad93631` → commit
  `b28e1663d7bff7edcadee96025259c80652b3b0a`; GitHub release published
  2026-12-31T15:17:53Z; assets macos 21880201 sha256 `138e3771…`, web 20165982
  sha256 `111864b7…`, SHA256SUMS 188 sha256 `831ad30c…`) from `sg-v2.13.1`
  (`989bed52…`), landing 12 commits / 37 files +1380/−79 on `sg-v2.13.2` (PR
  #204 test-practice gate follows simple test/describe aliases #203 + README
  screenshots) and 35 commits / 118 files +11524/−645 after `sg-v2.13.1`:
  PR #207 `feat-sg-shell-header-brand` (issue #206) — one header block per
  shell, brand in the top bar (`native-sidebar-brand` full /
  `native-toolbar-brand` otherwise), additive `brandMode?: "none" | "logo" |
  "full"` default `full` (`DEFAULT_BRAND_MODE`, `shellBrandMode()` exported),
  `shellSidebarBrandForm` pure helper, centered page title,
  `nativeToolbarBrandShown` = `mode !== "full"`; PR #210 `feat-sg-edge-fade` —
  additive `edgeFade` default false on the three shells + `PreviewPanel`, pure
  `edgeFadeMask`/`edgeFadeMaskFor`/`edgeFadeViewStyle`, `EdgeFade`; PR #211
  `feat-sg-liquid-glass-9376` — nsh#9376 tint-only Liquid Glass,
  `LIQUID_TINT_TABLE`, `LIQUID_GLASS_TINT_MAX` 0.8,
  `LIQUID_GLASS_TINT_MAIN_MAX` 0.9, `liquidTintFor`, `liquidEdgeShadow`,
  `liquidButtonControl`, `liquidTint` semantic change; PR #208 consumer
  skill/llms docs; PR #209 `docs/ICONS.md` + `assets/icon.icon`.
  `SG_VERSION` `"2.13.1"` → `"2.14.0"`; `src/sg/index.ts` adds
  `DEFAULT_BRAND_MODE` + `shellBrandMode`; theme/ and
  `scripts/lint-solid-glass.mjs` diffs empty; upstream counts 1070 tests / 81
  files; contract gate 950 self-checks (rule (ac) 808→855; rule (ad) 855→923;
  rule (ae) 923→950); contrast gate 97 self-tests; 140 Preview entries / 281
  components / 39 modules; state matrix 61/99/160. **Keel impact:** product
  NativeShell passes `brandMode="logo"` (Owner 2027-01-01: top-bar LOGO only,
  no `Keel` name text; `web/App.tsx` + `web/src/screens/board/harness.tsx`);
  brand leaves the sidebar body and draws the mark only; no `edgeFade`/`liquid*`
  call site; smoke test updates `SG_VERSION`/`sgVersion` `2.14.0`,
  `nativeToolbarBrandShown` (collapsed/drawer open → true), brandMode/
  edgeFade/liquid pure assertions; `header-layout` adds centered title +
  `native-sidebar-brand` in the bar (not body) + no `Keel` text; `windows-nav`
  adds collapse → `native-toolbar-brand`, drawer/phone toolbar brand; pin text
  updated (NOTICE, PRODUCT-DESIGN, web/README, kit-disposition, kit comment
  pin wording, `s3-b0-form-contract.ts`, `s3-b0-*`/proposal/tasks/spec,
  `openspec/specs/app-shell/spec.md`, `keel-native-header-actions/design.md`,
  `design.md` §9.9.22); `#760` header evidence invalid pending recapture;
  sg#214 residuals (brand in main toolbar, Windows left gap, capsule radius)
  wait for a later sg tag (sg-v2.14.1); `web/nsh.lock`/`web/kit/nsh.lock`
  untouched. Not merged; independent review follows.

- [x] X.33 `sg-v2.14.1` NativeShell top-bar brand in the main toolbar, Windows
  adaptive sidebar band, capsule all-pill radius + PreviewPanel
  `syncStateToVariant` patch bump (separate PR `chore/sg-v2.14.1-bump`,
  jixoai/keel#770): pinned the released tag `sg-v2.14.1` (annotated tag object
  `6edba2a987262cc8e00b7a73670aeae487c13e8d` → commit
  `443d92c46aa9dbe7ec414f7f4ca04ba6530dd6d9`; GitHub release published
  2027-01-01T11:23:03Z; assets macos 21882829 sha256 `497dd107…`, web 20167002
  sha256 `15d621c9…`, SHA256SUMS 188 sha256 `c9ceeeec…`) from `sg-v2.14.0`
  (`b28e1663…`), landing 12 commits / 54 files +1859/−419: PR #217
  `feat(sg): NativeShell top-bar brand, Windows adaptive sidebar band,
  capsule ...` (issue #214; Owner 2027-01-01) — brand block
  (`native-toolbar-brand`) in the MAIN toolbar row on every mode (expanded
  `full` included); sidebar `TitleBar` pane keeps only the collapse toggle +
  `sidebarHeader` slot (`native-sidebar-brand` / `sidebarBrandMode` removed);
  `nativeToolbarBrandShown` returns true for every mode (signature unchanged);
  `brandMode`/narrow shrink drive the toolbar brand; `shellSidebarBrandForm`
  stays for `UnifiedShell`; brand wrapper `minWidth: 24` + title region 72 pt
  floor; Windows sidebar top band `native-sidebar-header` `paddingLeft:
  nativePanelPadding(true)` = 8, no `titleBar().left` read (runtime `TitleBar`
  owns `title_bar_insets`); internal `src/sg/capsule.tsx` all-pill radius 996
  for capsule `Btn`/`Button`/`IconButton` (outside stays 11); PR #216
  `fix(sg): PreviewPanel syncStateToVariant` (issue #215) — pure
  `previewVariantState` (barrel-exported) + additive `syncStateToVariant`
  (default false) setting `variantId`/`stateId` in one batch when the mapped
  state is declared; `SG_VERSION` `"2.14.0"` → `"2.14.1"`; 1098 tests / 82
  files; contract gate 985 self-checks; contrast gate 97; i18n 4001 keys; 281
  components / 39 modules; theme/ and `scripts/lint-solid-glass.mjs` diffs
  empty. **Keel impact:** product NativeShell keeps `brandMode="logo"` (Owner
  2027-01-01: top-bar LOGO only; `web/App.tsx` + `web/src/screens/board/harness.tsx`
  comments); `ComponentsPreview` passes `syncStateToVariant` to the public
  `PreviewPanel`; `weight-catalog` keeps its pair-diff fallback; smoke test
  updates `SG_VERSION`/`sgVersion` `2.14.1`, `nativeToolbarBrandShown` all true,
  `previewVariantState` pure assertions; `header-layout` asserts
  `native-toolbar >> native-toolbar-brand` at 1280/768 (no sidebar pane/body
  brand, no `Keel` text); `windows-nav` asserts full-mode toolbar brand and the
  Windows sidebar band toggle x = bar.x + 8; `WeightPreview` asserts the synced
  State tab on Variant picks; pin text updated (NOTICE, PRODUCT-DESIGN,
  web/README, kit-disposition, kit comment pin wording, `s3-b0-form-contract.ts`,
  `s3-b0-*`/proposal/tasks/spec, `openspec/specs/app-shell/spec.md`,
  `keel-native-header-actions/design.md`, `keel-preview-738-residual`,
  `design.md` §9.9.23); `#760` header evidence remains stale pending recapture;
  `web/nsh.lock`/`web/kit/nsh.lock` untouched. Not merged; independent review
  follows.
