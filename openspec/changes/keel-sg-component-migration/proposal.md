# Proposal — Keel UI on nsh-solid-glass: S3, migrate remaining kit components in batches

Refs: #528, #485, #519. Planning only; no product code, no sg pin change, no
issue edit, no upstream issue/PR.

## Why

Issue #528 records the Owner's 2026-12-19 direction: `jixoai/nsh-solid-glass`
is the fde2e product line's only UI library. Keel must consume sg components
and shells directly and must not redraw or override their styles:

> 直接用它们提供的 AppShell 去实现项目就好……不建议在组件样式上去做任何改动

S1 and S2 have moved the boundary:

- S1 (`keel-ui-sg-as-is`, PR #533; v0.28.0) deleted the 2B-1 visual overrides
  for Button/IconButton/Badge; 56/56 icons map directly to sg.
- `sg-v1.7.0` (`66ab972`) is pinned on `origin/main` `e8ee0d1d` (v0.28.0).
  Upstream has since published **`sg-v1.7.1`** (PR #80, tag `d1f1645`) with
  fixes that benefit later Keel work: #79 reactive Badge/Dot/Button appearance
  props; #78 Badge `info` tone, `NativeShell` collapseSidebar label,
  Tabs/CardTitle/CardDescription `testID`s; #76
  monitor/arrow-up-right/log-out icons. This planning change does **not** bump
  the pin; `sg-v1.7.1` is a separate dependency-bump PR after S2-A with its
  own benefits/acceptance in `design.md` §9.4.
- Upstream is also developing **`sg-v1.8.0` Batch 1 component families** (no
  verified release notes/scope yet). S3 treats any component family under
  active upstream development as a wait item: check upstream status before
  starting a batch, do not duplicate upstream work and do not pin an unreleased
  commit (`design.md` §9.5).
- S2 planning (`keel-s2-sg-shell`, PR #544) selected `NativeShell`/`AppShell`
  and split implementation into S2-A/B/C/D. S2-A is open in PR #547
  (`feat/s2a-native-shell`) and is working on shell chrome; this change does
  not duplicate shell work.

What remains is the component kit. On `origin/main` `e8ee0d1d`, the 47 kit
component modules (excluding `styles.tsx` and harness/test files) split as:

- **8 already consume sg** (`accordion`, `badge`, `button`, `link`,
  `pagination`, `popover`, `toast`, `toggle`): four are direct re-exports and
  four are thin adapters.
- **32 still self-maintain a second visual implementation even though
  `sg-v1.7.0` exports a component**: `alert`, `alert-dialog`, `avatar`,
  `breadcrumb`, `card`, `checkbox`, `collapsible`, `combobox`, `command`,
  `context-menu`, `dialog`, `dropdown-menu`, `empty`, `field`, `input`, `kbd`,
  `label`, `number-input`, `progress`, `radio-group`, `scroll-area`,
  `segmented`, `select`, `separator`, `sheet`, `skeleton`, `spinner`, `switch`,
  `table`, `tabs`, `textarea`, `tooltip`.
- **7 have no direct sg counterpart** and are retained for now:
  `input-group`, `item`, `listbox`, `nav-stack`, `password-input`, `status`,
  `toolbar`.

Keeping 32 components (and their tokens, cards, focus rings, sizes and tests)
in Keel duplicates the design system, drifts from sg releases, and makes every
UI fix a two-place change. The Owner's direction is to consume sg as-is, and
`sg-v1.7.0` is a published tag, so S3 can delete the second implementation in
reviewable batches without waiting for S4's token/style cleanup.

## What Changes

- **Inventory and disposition (recorded in `design.md`):** verify the 47
  modules and the 8/32/7 split; classify every one of the 32 as a direct
  re-export, a thin prop/behaviour adapter, or a business layout wrapper, with
  its Keel → sg API mapping, deletions, known gaps and call-site migration.
  Retained components keep their current implementation and receive an explicit
  interface contract; they are not force-migrated.
- **Four parallel implementation batches + shared batch 0:** every batch is an
  independent PR with its own component scope, tests, script-generated evidence,
  independent three-axis review (security / functional-link / visual-device)
  plus fresh-context vision review, and `UNCOVERED=0` by the project's
  changed-file definition. Batches cover all 32 components:
  - **B0 shared prerequisites:** as-is consumer lint, dual-export/inventory
    guard, selector/a11y/touch contract, form contract matrix, per-batch file
    ownership and merge protocol, evidence/review runbook, retained/upstream
    register.
  - **B1 display/static (10):** `alert`, `avatar`, `card`, `empty`, `separator`,
    `skeleton`, `spinner`, `progress`, `kbd`, `label`.
  - **B2 forms (9 + evaluation):** `checkbox`, `combobox`, `field`, `input`,
    `number-input`, `radio-group`, `select`, `switch`, `textarea`; plus the
    `input-group` evaluation (and the `password-input` dependency note).
  - **B3 navigation/layout (6):** `breadcrumb`, `collapsible`, `scroll-area`,
    `segmented`, `tabs`, `table`; plus retained-7 interface verification.
  - **B4 overlays (7):** `alert-dialog`, `command`, `context-menu`, `dialog`,
    `dropdown-menu`, `sheet`, `tooltip`.
- **Owner as-is rule for S3:** migrated components render pinned sg components
  directly. Keel may translate props, variants, events, data lists, labels,
  accessibility, test IDs and behaviour, but MUST NOT add Keel colours,
  surfaces, ink, borders, radii, shadows, typography, motion or geometry
  overrides on sg components. When a Keel compound API cannot be expressed
  without repainting sg, call sites migrate to sg's native API and the old
  facade is deleted; it is not kept as a second visual layer.
- **No dual exports:** each batch deletes the old implementation in the same
  PR, exports each symbol once through the kit barrel, updates the kit/preview
  manifests and generated registry/pages coverage, and migrates tests to sg
  parts or layout-only wrappers (no paint).
- **Upstream contribution/communication plan (new section in `design.md`):**
  - the 32 upstream-existing components are consumption-only: Keel does not
    open upstream PRs for them;
  - the 7 retained components are each judged generic-upstream vs Keel
    business composite. All 7 are recommended as generic upstream candidates
    with a suggested issue/PR title, minimal contract, acceptance and Keel real
    usage/tests; until an upstream version/tag ships, Keel keeps them frozen
    and MUST NOT pin an unreleased commit or hard-build a new local replacement;
  - S2's recorded NativeShell API gaps (`onCollapsedChange`/controlled
    collapse; TUI-readable/replaceable/hide collapse-appearance controls) are
    listed as P0 upstream requests; optional mobile bottom-bar-hide request is
    P2. A ready-to-send `#NSH-Solid-Glass` session briefing is included.
  - **`sg-v1.7.1` benefits** (reactive appearance props, Badge `info` tone,
    `NativeShell` collapseSidebar label, Tabs/CardTitle/CardDescription
    `testID`s, new icons) are recorded as acceptance for a separate dependency
    bump after S2-A, not implemented here.
  - **`sg-v1.8.0` Batch 1 component families**: no verified scope is assumed.
    Each batch must check upstream status first; components under active
    upstream family work become wait items (no local duplicate, no unreleased
    pin). Which of the 7 retained items v1.8.0 might cover is a question for
    the `#NSH-Solid-Glass` session, not an assumption.
  - No upstream issue/PR is opened and no session message is sent by this
    planning change; after Owner confirmation a subagent may open them.

## Goals

- One reviewable plan that covers all 32 self-maintained components, splits
  them into independently shippable PR batches (6–10 components per batch), and
  leaves shell (`S2`) and old-kit/token deletion (`S4`) out of scope.
- Every migrated component has a precise Keel → sg mapping and disposition,
  so a subagent can implement one batch without re-deciding design.
- Keep the Owner's as-is rule testable: no style override, no dual export, no
  unreleased upstream pin, and honest evidence/review per batch.
- Make the upstream-vs-Keel boundary explicit for the 7 retained items and S2
  shell gaps instead of defaulting everything to local maintenance.

## Non-goals

- **No shell work:** S2-A PR #547, S2-B (settings secondaryNav/settings shell),
  S2-C (workspace fill/WorkspaceShell/Sidebar), S2-D (KitGallery/preview
  AppShell) stay in `keel-s2-sg-shell`. They may run in parallel only per the
  conflict/merge protocol in `design.md`.
- **No `resizable*` or legacy shell migration:** `web/src/ui/kit/layout/**`
  (`workspace-shell`, `sidebar`, `settings-shell`, `resizable`,
  `resizable-pane`, `materials`) is S2/S4. This change does not delete or
  restyle it.
- **No token/styles deletion:** `web/src/ui/kit/tokens.ts` and
  `web/src/ui/kit/components/styles.tsx` reduction is S4; only helpers proven
  unused by a batch may be removed in that batch (and recorded).
- **No `web/src/open-intelligent/**` migration:** its 13 component `.tsx`
  files (+ 4 helper files: `index.ts`, `file-size.ts`, `styles.ts`,
  `tokens.ts`) belong to the separately vendored `open-intelligent-nsh` layer.
  It is a follow-up, not Keel's old kit; see `design.md` §1.
- No product feature/route/API/schema/permission changes; no new component
  variants invented; no theme override; no sg pin change; no issue #528/#485/
  #519 edits; no upstream repository change, issue/PR or session message in
  this planning change; no merge to main.

## Risks

- **API gaps are real, not cosmetic.** Some sg components are structurally
  different from Keel's compound or rich APIs: `Empty` (compound → data props),
  `Tabs`/`Breadcrumb`/`Collapsible`/`DropdownMenu`/`ContextMenu` (compound →
  data/items), `Command` (missing `autoFocus`/`loading`/`searchSuffix`/
  `maxHeight`/`empty` JSX), `Dialog` (required title/always-visible close vs
  `command-palette`'s titleless/no-close/zero-padding use), `Card`
  (`size="sm"`/header props), `Table` (`columns` template/`bare`),
  `Progress` (0–1 vs 0–100), `Skeleton` (`lines`), `Checkbox`/`Switch` row
  layout, `Select`/`Combobox`/`Input`/`NumberInput` prop gaps, and
  `ScrollArea` (vertical-only). Each mapping/table entry and batch task records
  whether to adapt or migrate call sites; a gap that cannot be expressed without
  a Keel style override becomes a documented residual for Owner, not a local
  restyle.
- **Large batch surface.** B1/B2 touch many screens through high-density kit
  components (Card 25, Empty 20, Input 23, Select 17, Switch/Checkbox 7 each).
  Batch 0's audit, file ownership and per-batch gates bound the work.
- **Shared aggregator conflicts.** `web/kit/kit-manifest.tsx`,
  `web/kit/preview/preview-manifest.tsx`, generated registries and pages
  coverage are touched by every batch. PRs are developed in parallel but
  merged serially with rebase + regeneration; only one registry-touching PR
  merges at a time.
- **Overlap with S2-B/C/D.** Screens and kit manifest/preview files also move
  in S2. Batch 0 records the ownership; B1/B2 settings edits wait for S2-B, B3
  navigation/Tabs edits and B1 workspace edits wait for S2-C, and preview
  regenerations coordinate with S2-D. Component-level work for B4 can start
  after S2-A.
- **Evidence cost.** Each batch needs before/after packaged builds,
  script-generated HTML/JSON with per-changed-file coverage and independent
  review. This is required per batch, not deferred to S4.
- **Upstream waits.** For the 7 retained items and S2 NativeShell gaps, the
  plan may intentionally wait for an upstream tag. Batch tasks must say so and
  must not pin an unreleased commit or create a parallel local implementation.
- **Upstream churn (`sg-v1.7.1` / `sg-v1.8.0`).** `sg-v1.7.1` is already
  published, so its fixes should be consumed via a separate bump PR (after
  S2-A) before/while S3 lands; `sg-v1.8.0` Batch 1 component families are in
  development, so starting a migration whose sg counterpart is being reworked
  would duplicate upstream work or lock in soon-changed APIs. B0 defines the
  per-batch upstream check and wait list; no unpinned commit is allowed.

## Capabilities

### New Capabilities

- `solid-glass-component-migration`: S3's component migration contract — the
  47-module inventory (8 consumed / 32 migrated / 7 retained), as-is
  consumption rules, disposition/adapter/wrapper limits, no-dual-export rule,
  batch boundaries/acceptance/evidence, retained-interface rules, upstream
  contribution process and S2/S4 boundaries.

### Modified Capabilities

None in this planning change. Future batch PRs update the existing base specs
where their requirements name migrated kit behavior (`ui-kit`,
`component-sizing`, `ui-alignment`, `ui-craft`, `localization`,
`web-test-baseline`); this planning change does not edit them.

## Impact

- **This change:** only adds
  `openspec/changes/keel-sg-component-migration/{proposal.md,design.md,
  tasks.md,specs/solid-glass-component-migration/spec.md}`.
  No production code, no `third_party/nsh-solid-glass` pin change, no
  `web/theme.solid-glass.json` change, no evidence regeneration, no issue
  edit and no upstream repository change.
- **Future S3 batches:** `web/src/ui/kit/components/**`, their tests and
  harnesses, `web/kit/{kit-manifest.tsx,kit-registry.generated.tsx,preview/**,
  ComponentsCanvas.test.tsx}` and `page-coverage` generated files, `web/kit`
  tests, affected product screens importing the migrated components, and
  related api/spec clauses. No Go/API/schema/route/permission scope.
- **Gates per batch:** `nsh check` in `web` and `web/kit`; affected kit/TUI/web
  suites; `node third_party/nsh-solid-glass/scripts/lint-solid-glass.mjs
  --self-test` and `--root web/src/ui/kit` (full `--root web` still has the 4
  known open-intelligent hits until the follow-up; recorded, not silently
  passed); `scripts/solid-glass-imports.mjs --self-test --web web`;
  `scripts/kit-imports.mjs`; `gen-registry --check`; `pages-coverage --check`;
  `kit-size-vocabulary`, `kit-size-lint`, `kit-icon-lint`, `ui-alignment`,
  `theme-stock-equivalence`, `table-columns`, `preview-boundary`,
  `web-tests-shards --check`; `git diff --check`.
- **Evidence per batch:** script-generated HTML/JSON report, before/after
  packaged builds, `UNCOVERED=0` by the changed-file definition,
  `sourceDirtyAtCapture` recorded, no `/tmp` paths or production writes,
  390/768/1024/1440 × light/dark (plus TUI where the component is reachable),
  independent A/B/C axes and fresh-context vision PASS, P0/P1 zero.

## Acceptance

- `openspec validate keel-sg-component-migration --strict` passes and
  `git diff --check` is clean.
- `design.md` contains the verified inventory (8/32/7, including the
  `number-input` and `open-intelligent` reality checks), the full 32-component
  mapping table, the retained-7 interface table, the B0–B4 batch plan with
  files/tests/evidence/acceptance, conflict/order rules, and the
  upstream-contribution/communication section with issue/PR titles, minimal
  contracts, acceptance and session briefing, plus the `sg-v1.7.1` bump
  benefits/acceptance and the `sg-v1.8.0` Batch 1 wait policy.
- `tasks.md` has actionable, assignable tasks per batch (including the
  "由子代理 X 执行 / only batch files / read plan / tick tasks & commit"
  instruction), covering all 32 components, the `input-group` evaluation, the
  retained-7 documentation and the shared B0 prerequisites.
- This PR is planning-only, stays open for independent review and does not
  merge; it does not change production code, the sg pin, issues, or upstream.
