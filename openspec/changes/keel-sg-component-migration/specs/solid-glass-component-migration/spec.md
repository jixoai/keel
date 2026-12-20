# solid-glass-component-migration Specification

## Purpose

Define S3 of Keel's Solid Glass adoption: migrate the remaining kit components
that have a `sg-v1.7.0` counterpart as-is in independent reviewable batches,
keep the 6 retained interfaces (plus `toolbar` wait/consume) explicit, and
record the upstream contribution path without changing upstream or the sg pin.
Refs #528, #485, #519.

## ADDED Requirements

### Requirement: S3 inventory and scope are exact

The change MUST record the 47-component inventory as 8 already consuming sg,
32 to migrate, 6 retained and `toolbar` wait/consume (upstream PR #81). The 32
MUST cover every component Keel self-maintains while `sg-v1.7.0` exports a
counterpart; the 6 retained MUST stay frozen, and `toolbar` MUST wait for the
upstream tag without a duplicate local family.

#### Scenario: the 47-module split is verified

- **WHEN** the S3 plan is reviewed against `origin/main` `e8ee0d1d` and the
  pinned `sg-v1.7.0` source
- **THEN** the 8 already-consuming modules are `accordion`, `badge`, `button`,
  `link`, `pagination`, `popover`, `toast`, `toggle`
- **AND** the 32 migration modules are `alert`, `alert-dialog`, `avatar`,
  `breadcrumb`, `card`, `checkbox`, `collapsible`, `combobox`, `command`,
  `context-menu`, `dialog`, `dropdown-menu`, `empty`, `field`, `input`, `kbd`,
  `label`, `number-input`, `progress`, `radio-group`, `scroll-area`,
  `segmented`, `select`, `separator`, `sheet`, `skeleton`, `spinner`, `switch`,
  `table`, `tabs`, `textarea`, `tooltip`
- **AND** the 6 retained modules are `input-group`, `item`, `listbox`,
  `nav-stack`, `password-input`, `status`; `toolbar` is wait/consume because
  upstream PR #81 (OPEN, no tag) adds `Toolbar`/`ToolbarGroup`/
  `ToolbarSeparator` in `src/sg/kit/toolbar.tsx`
- **AND** `styles.tsx`, tests, fixtures and harness files are not counted as
  component modules

#### Scenario: the CI disposition guard is evolvable

- **WHEN** B0 adds its kit inventory/dual-export guard
- **THEN** it asserts exactly 47 component modules, every module has a
  disposition (consumed / migrating / retained / waiting), and no dual export
  or stale compound export exists
- **AND** it does NOT freeze the current 8/32/6+1 partition as a permanent CI
  constant; after B1/B2/B3/B4 land, modules move between dispositions while the
  47 total and the classification requirement stay true
- **AND** the planning snapshot remains documentation, not a frozen count
  assertion

#### Scenario: scope boundaries stay out

- **WHEN** the S3 diff or plan is read
- **THEN** it modifies no S2 shell files, no `web/src/ui/kit/layout/**`
  (`resizable*`, workspace/sidebar/settings-shell/materials), no
  `web/src/open-intelligent/**`, no sg pin, no theme file and no issue
- **AND** the plan records that `web/src/open-intelligent/ui` has 13 component
  `.tsx` files plus 4 helper files and is a separately vendored
  `open-intelligent-nsh` layer, not Keel's old kit

### Requirement: Migrated components consume sg as-is without style overrides

Every migrated component MUST render the pinned sg component from
`web/src/ui/solid-glass.ts` without Keel visual overrides. Keel may only adapt
props/events/data/icons/labels/a11y/testID/behaviour. An API that cannot be
expressed without paint MUST migrate its call sites to sg's native API and
delete the old facade.

#### Scenario: migrated files contain no Keel visual layer

- **WHEN** a batch's component files are inspected
- **THEN** each imports sg components only through `web/src/ui/solid-glass.ts`
  and renders them without Keel colour/surface/geometry style tables or
  `glassCard`/`glassPanel`/`glassPrimary`/`glassGroove` painting
- **AND** no migrated file passes a Keel style override to an sg component's
  `style`/`popupStyle`/`trackStyle`/`indicatorStyle` to imitate the old look
- **AND** `web/theme.solid-glass.json` remains the stock theme and contrast is
  measured on sg's palette rather than fixed with a Keel colour
- **AND** icons use sg `IconName` (adapters map through `glassIconName`; no
  Keel glyph fallback)

#### Scenario: adapters and wrappers stay data/behaviour only

- **WHEN** an adapter or business wrapper is reviewed
- **THEN** its mapping table/header names the Keel legacy API, the sg target
  and each unsupported/gap prop
- **AND** its code only maps variants/tones/sizes, converts values/events,
  translates data lists, forwards labels/a11y/testID, or composes sg parts for
  layout; it does not restyle them
- **AND** any gap that would require a style override is either migrated at
  the call site to sg's native contract (visual delta recorded) or recorded
  as an explicit Owner residual, not implemented as a local restyle

#### Scenario: each disposition is explicit

- **WHEN** a component is migrated in B1, B2, B3 or B4
- **THEN** `design.md` records its disposition as direct re-export, thin
  adapter, or business layout wrapper, with its Keel → sg mapping
- **AND** direct re-exports use explicit named exports (no `export *` from a
  private path); thin adapters/business wrappers state the exact legacy
  props/behaviour they preserve; retained components are not claimed migrated

### Requirement: A11y and testIDs are preserved without paint

Keel MUST preserve accessible names, roles, state and call-site testIDs for
migrated components. Where sg v1.7.0 lacks a prop, the batch MUST use a
no-paint wrapper, migrate selectors to localized label/text/role, or record an
explicit Owner residual; silent a11y/testID loss is forbidden. `Empty` MUST be
a thin adapter, not a direct re-export, because sg `Empty` has no
`accessibilityLabel` and product call sites pass one.

#### Scenario: Empty keeps its accessible labels

- **WHEN** B1 migrates `empty`
- **THEN** the 46 product `<Empty accessibilityLabel>` call sites keep an
  accessible label via a no-paint wrapper/thin adapter (or an explicit Owner
  residual if wrapper semantics are wrong), and `EmptyMedia/Title/Description/
  Content` testIDs are migrated or explicitly recorded
- **AND** compound parts are removed from the barrel/manifests/registries; no
  Keel visual styling is added to reproduce them

#### Scenario: other a11y pressure points are handled per batch

- **WHEN** a batch touches Skeleton, Checkbox, Switch, Dialog, DropdownMenu or
  ContextMenu
- **THEN** it records and handles the audit pressure points (Skeleton 57,
  Checkbox 3, Switch 5, Dialog 2, DropdownMenu 5, ContextMenu 2 custom
  `accessibilityLabel`/testID call sites) with a no-paint wrapper, selector
  migration, or explicit Owner residual
- **AND** the no-paint wrapper carries only layout/a11y attributes/testID; it
  adds no colour, surface, ink, border, radius, shadow, typography or geometry
  override on sg
- **AND** A/B/C + vision review verifies no accessible-name/role/testID
  regression in its product screens

### Requirement: No dual exports and old implementations are deleted

Each batch MUST delete the old Keel implementation(s) it replaces in the same
PR, keep a single public export path through the kit barrel, and remove
compound exports that the sg API does not keep. There MUST NOT be an old
implementation kept beside the sg component for fallback, and there is **no
frozen-toolbar exception**: B4 MUST migrate `toolbar.tsx`'s overflow-menu
dependency in the same PR so no legacy `DropdownMenu` export remains.

#### Scenario: old implementation and deleted exports are gone

- **WHEN** a batch's diff is inspected
- **THEN** the replaced component's old rendering/style code is deleted and
  the file exports exactly one implementation (the sg re-export or its thin
  adapter/business wrapper)
- **AND** obsolete compound exports are removed from the barrel, types,
  `kit-manifest.tsx`, preview manifest, generated registry and tests
- **AND** no `export *` in a component file and no direct
  `third_party/nsh-solid-glass` import exists; `solid-glass-imports.mjs` and
  `kit-imports.mjs` pass

#### Scenario: gallery and registry stay synchronized

- **WHEN** a batch is verified
- **THEN** `kit-manifest.tsx`, `preview/preview-manifest.tsx`,
  `kit-registry.generated.tsx`, preview registry and pages coverage are
  updated for the batch's entries
- **AND** `gen-registry --check`, `pages-coverage --check`, preview-boundary
  and ComponentsCanvas/preview tests pass with no stale symbol references

### Requirement: S3 is delivered as four independent component batches plus B0

The 32 components MUST be assigned to four batches of 6–10 components:
B1 display/static (10), B2 forms (9 plus `input-group` evaluation), B3
navigation/layout (6), B4 overlays (7). Each batch MUST be an independently
shippable PR with its own scope, tests, script-generated evidence, independent
three-axis review and fresh-context vision review; no batch is a single giant
rewrite, and no batch edits another batch's components or shell files.

#### Scenario: all 32 are covered exactly once

- **WHEN** the batch assignments are read
- **THEN** B1 covers `alert`, `avatar`, `card`, `empty`, `separator`,
  `skeleton`, `spinner`, `progress`, `kbd`, `label` (10)
- **AND** B2 covers `checkbox`, `combobox`, `field`, `input`, `number-input`,
  `radio-group`, `select`, `switch`, `textarea` (9) plus the `input-group`
  evaluation
- **AND** B3 covers `breadcrumb`, `collapsible`, `scroll-area`, `segmented`,
  `tabs`, `table` (6) plus retained/waiting-interface verification
- **AND** B4 covers `alert-dialog`, `command`, `context-menu`, `dialog`,
  `dropdown-menu`, `sheet`, `tooltip` (7)
- **AND** B0 shared prerequisites land first and cover the advisory as-is lint
  baseline, evolvable inventory/dual-export guard, selector/a11y/touch
  contract, form contract matrix, intra-kit/shared-screen ownership and merge
  protocol, evidence/review runbook and retained/waiting/upstream register
- **AND** B4 may merge before B3 (B4 does not depend on B3; B3 waits for S2-C),
  while B4's settings call sites remain gated by S2-B

#### Scenario: a batch is independently reviewable

- **WHEN** a batch PR is ready for review
- **THEN** the PR lists only its batch's component files, tests/harnesses,
  call-site migrations and manifest/registry updates, follows the B0 ownership
  table, and states it read `keel-sg-component-migration` first
- **AND** shared screens use B0 block-level owners plus one merge coordinator
  (`settings.tsx`: B2 form blocks / B1 display blocks / B4 dialog-sheet blocks;
  `command-palette.tsx`: B4; `work-navigation.tsx`: B3;
  `session-status-pane.tsx`: B1; system-bar/root overlay: B4); a batch edits
  only its blocks, and B4's bounded `toolbar.tsx` overflow-menu migration is
  the documented cross-component exception
- **AND** every changed file has before/after evidence or an allowed
  exemption with `UNCOVERED=0` by the project's changed-file definition,
  script-generated HTML/JSON, real packaged builds, `sourceDirtyAtCapture`
  recorded and no `/tmp` paths or production writes
- **AND** independent A (security), B (functional/link) and C
  (visual/device) reviews plus fresh-context vision review PASS with P0/P1
  zero before "done" wording
- **AND** each batch runs `nsh check` web+kit, affected TUI/web/kit suites,
  import/registry/pages/theme/size/icon/alignment/table/preview/shards gates
  and `git diff --check`
- **AND** consumer lint is scoped correctly: B0 is advisory with 2 expected kit
  hits; B2's exit gate makes `--root web/src/ui/kit` clean; `--root web` then
  shows only the 2 recorded open-intelligent hits until the follow-up. Because
  `--root` takes one root, the commands run as separate invocations.

#### Scenario: B4 migrates toolbar's overflow dependency, not a legacy export

- **WHEN** B4 migrates `dropdown-menu` before toolbar consumes upstream
  PR #81
- **THEN** B4 edits only `toolbar.tsx`'s overflow-menu block and migrates its
  usage from the legacy `DropdownMenu`/`DropdownMenuLabel`/
  `DropdownMenuSeparator` + event-shaped `onOpenChange`/`margin`/
  `accessibilityLabel` to the new sg-based `DropdownMenu` API
- **AND** **headings/group labels** are non-interactive `Text` children of sg
  `DropdownMenu` using sg `text.muted()`/`text.faint()` text roles plus
  explicit literal `fontSize`/`fontWeight` (e.g. 11/600); they must not use
  Keel `typeScale`/`weight` or become a `MenuItem`, including every folded
  section heading. This is the allowed **"sg text role + literal type values"
  no-paint composition exception**: owner = B4 toolbar overflow; sg has no
  `MenuSectionHeading` today, so it is recorded as an upstream request;
  deletion condition = replace the `Text` composition when upstream exports
  that primitive and Keel pins the tag
- **AND** **`margin`** is **removed** (no prop/export); per call site it maps
  to sg `DropdownMenu.offset` / `popupStyle` or trigger-wrapper spacing;
  `ToolbarOverflow` keeps `offset={sideOffset ?? 6}` and does not pass the old
  `margin`
- **AND** **menu-level `accessibilityLabel`** has no sg prop: keep the name on
  the trigger/IconButton and item labels; a product-level need becomes an
  accepted residual/upstream request (non-blocking B4), not a "preserve all"
  claim
- **AND** **`onOpenChange.reason`** is an **accepted residual**, not preserved:
  sg's boolean can only approximate `"trigger"`/`"dismiss"` and cannot recover
  escape/outside/selection; B4's single adapter maps it or the call site drops
  `reason`, and the adapter is deleted when callers use boolean or toolbar
  consumes PR #81's Toolbar
- **AND** the old `DropdownMenuLabel` visual implementation and the legacy
  exports are deleted; no dual export/compatibility branch remains
- **AND** the Toolbar family itself stays frozen/migrated later; only its
  overflow dependency is changed, and `toolbar-followup` tests are updated and
  green; B0 records the intra-kit dependency owner so no later batch can break
  it silently

#### Scenario: high-density component gaps are recorded per batch

- **WHEN** a component's sg API differs structurally from Keel's API
- **THEN** the batch records the exact gap and migration choice (call-site
  migration or accepted delta/residual) for at least: Empty compound→data +
  missing `accessibilityLabel` (46 call sites → TA/no-paint wrapper);
  Tabs/Breadcrumb/Collapsible/DropdownMenu/ContextMenu compound→data;
  Command missing `autoFocus`/`loading`/`searchSuffix`/`maxHeight`/`empty`
  JSX; Dialog required title/always-visible close vs command-palette; Card
  `size="sm"`/header props; Table `columns`/`bare` vs PR #81 `DataTable`;
  Progress 0–1 vs 0–100; Skeleton `lines`/a11y; Checkbox/Switch row semantics
  + a11y; Select/Combobox/Input/NumberInput prop gaps (`icon`/`trailing` are
  sg additions, not gaps); ScrollArea vertical-only vs PR #81 `Scrollbar`;
  Sheet vs PR #81 `Drawer`; ContextMenu missing `disabled`/`accessibilityLabel`
- **AND** table is not omitted: B3 includes a Table/DataTable spike and either
  migrates call sites to sg Table parts or keeps only a documented no-paint
  business layout wrapper, with `table-columns`/`table-geometry` tests updated

### Requirement: Retained components keep explicit interfaces and are not force-migrated

The 6 retained components MUST stay implemented as-is (frozen: no new styles
or variants, no migration claim) and MUST each have a documented interface
contract, consumer usage and upstream-vs-Keel decision. `toolbar` MUST be
wait/consume on upstream PR #81, not a retained/upstream-draft item. B3
verifies the interfaces and tests without migrating them; B4's bounded
overflow-menu dependency edit is the only toolbar change and is not a
Toolbar-family migration.

#### Scenario: retained interfaces are documented and guarded

- **WHEN** the retained/waiting table or batch B3 evidence is read
- **THEN** `input-group`, `item`, `listbox`, `nav-stack`, `password-input`,
  `status` each have their current exported interface, real usage,
  sg-v1.7.0 absence/difference and decision recorded
- **AND** `toolbar` is recorded as wait/consume (upstream PR #81 adds
  `Toolbar`/`ToolbarGroup`/`ToolbarSeparator`; no tag yet) with no duplicate
  family draft and no branch/commit pin
- **AND** B3 does not delete or restyle them and no batch claims they are
  migrated
- **AND** existing retained-tests remain green (`p1-batch2`, `input-group`,
  `toolbar-followup`, etc.)

### Requirement: Upstream contribution is planned, not executed here

The 32 upstream-existing components MUST be consumption-only (no upstream
PRs). The 6 retained components, `toolbar` wait/consume and S2 NativeShell gaps
MUST be evaluated as upstream candidates; the planning PR MUST NOT modify
upstream, open issues/PRs or send session messages. Accepted items wait for a
released tag; no unreleased pin or parallel local replacement.

#### Scenario: the upstream list is actionable and correctly scoped

- **WHEN** `design.md` §9 is read
- **THEN** it states the 32 are consumption-only (no upstream PRs)
- **AND** it lists the 6 retained items with priority, title, minimal
  contract, acceptance and Keel usage/tests, plus the S2 NativeShell P0 gaps
  (`onCollapsedChange`/controlled collapse; TUI-readable/replaceable/hide
  collapse-appearance controls) and the optional draft-bottom-bar request
- **AND** it records `toolbar` as wait/consume because upstream PR #81 already
  adds `Toolbar`/`ToolbarGroup`/`ToolbarSeparator`, with no duplicate family
  draft; only a priority/folding/overflow extension may be proposed if the
  released family lacks it
- **AND** it records PR #81's `DataTable`/`Scrollbar`/`Drawer` intersections
  with `table`/`scroll-area`/`sheet` and the earliest-tag policy
- **AND** it includes a ready-to-send `#NSH-Solid-Glass` briefing and the
  process "Owner confirms → subagent opens issues/PRs or sends session
  briefing → wait for upstream version/tag → separate pin bump → migrate"
- **AND** coverage columns for the 6 remaining retained items and the 32
  components say 待确认/不假设; only PR #81's named exports are treated as
  verified (not yet tagged)

#### Scenario: no upstream action happens in this planning change

- **WHEN** this change's PR is inspected
- **THEN** it contains only OpenSpec planning files under
  `openspec/changes/keel-sg-component-migration/`
- **AND** it does not change `third_party/nsh-solid-glass`, create upstream
  issues/PRs, send session messages, modify issues #528/#485/#519, change
  production code/theme, or merge to main
- **AND** Keel-side waiting tasks explicitly say “等上游版本/标签后再接，不 pin
  未发布 commit”

### Requirement: Upstream releases are consumed by tagged bumps and waiting items

The plan MUST consume tagged upstream releases by separate dependency-bump PRs
and keep waiting items tagged-only. Each batch MUST check upstream status; an
active family becomes a waiting item. No duplicate work, no assumed coverage
beyond verified exports, no untagged pin.

#### Scenario: sg-v1.7.2 is the latest separate bump with acceptance

- **WHEN** the plan and a future dependency PR are reviewed
- **THEN** the plan records `sg-v1.7.2` (PR #82, merged; tag `sg-v1.7.2`, annotated object `77eeaa8`, peeled commit `90f4233`) NativeShell/
  AppShell left-nav scroll + brand/search overlay header + sidebarBlur top
  ramp as the latest baseline change, plus the included v1.7.1 fixes (#79
  reactive Badge/Dot/Button appearance props, #78 Badge `info` tone +
  NativeShell `collapseSidebar` label + Tabs/CardTitle/CardDescription
  `testID`s, #76 icons)
- **AND** the executed bump pinned the released tag `sg-v1.8.1` (annotated
  tag object `5ff83383…`, peeled commit
  `312ad02599cc486fdbc4d2ead32b1a26c0c2de0b`; never untagged main/branch),
  updated NOTICE/smoke `SG_VERSION`/family representative assertions, re-ran
  web/kit/theme gates, and verified the v1.7.2 shell changes + v1.7.1 fixes
  (inherited) as acceptance
- **AND** after S2-A (`f41775ca`) the executed sequence is bump
  `sg-v1.8.1` → post-bump NativeShell visual baseline review
  (`openspec/changes/keel-s2-sg-shell/evidence/2026-12-20-sg-v1.8.1/`: nav
  scroll top = panel top, brand/search overlay, top/bottom sidebarBlur ramp,
  drawer/collapsed/mobile) → only then B0 shell-based evidence; the
  pre-v1.7.2 shell is not the S3 baseline
- **AND** this planning change does not bump the pin

#### Scenario: sg-v1.8.0/PR #81 activates the waiting gate, not assumptions

- **WHEN** a B1–B4 batch is about to start or merge
- **THEN** the batch checks upstream tags/releases and asks the
  `#NSH-Solid-Glass` session whether its component family (or any of the 6
  remaining retained items) is planned; at planning time `toolbar` was already
  wait/consume on PR #81, and **post-planning PR #81 merged and was tagged
  `sg-v1.8.0` (`3d9a8ee0`) / pinned in `sg-v1.8.1`**
- **AND** `toolbar`, `DataTable`, `Tree`, `Scrollbar`, `Drawer` and the other
  Batch 1 families are **available on the pinned `sg-v1.8.1`** (no pre-tag wait
  wording remains; Keel never pinned `feat/sg-kit-batch1` or an untagged
  commit); B3/B4 evaluate the released `DataTable`/`Scrollbar`/`Drawer`
  surfaces rather than old-pin APIs
- **AND** the 6 retained items (`input-group`, `item`, `listbox`, `nav-stack`,
  `password-input`, `status`) are **not** covered by `sg-v1.8.1` (no matching
  exports in `src/sg/index.ts`); they remain drafts/retained and any *other*
  active upstream family still moves to the waiting register with “等上游版本/
  标签后再接，不 pin 未发布 commit”
- **AND** no coverage is assumed beyond `sg-v1.8.1`'s verified exports and no
  waiting item is integrated before its tag

### Requirement: Planning change validates cleanly

The planning change MUST pass strict OpenSpec validation and repository diff
checks, and its PR MUST be open for independent review without merging.

#### Scenario: validation and review handoff

- **WHEN** the planning PR is prepared
- **THEN** `openspec validate keel-sg-component-migration --strict` passes and
  `git diff --check` is clean
- **AND** the PR body starts with `🤖jixoai/keel@wedge1⌨️`, includes
  `Refs #528 #485 #519`, states planning-only, the 32/6+1 split, batches,
  acceptance gates and waits for independent review, and is not merged
