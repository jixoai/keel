# solid-glass-component-migration Specification

## Purpose

Define S3 of Keel's Solid Glass adoption: migrate the remaining kit components
that have a `sg-v1.7.0` counterpart as-is in independent reviewable batches,
keep the 7 retained interfaces explicit, and record the upstream contribution
path without changing upstream or the sg pin. Refs #528, #485, #519.

## ADDED Requirements

### Requirement: S3 inventory and scope are exact

The change MUST record the verified 47-component kit inventory as 8 already
consuming sg, 32 to migrate, and 7 retained. The 32 MUST cover every component
Keel still self-maintains while `sg-v1.7.0` exports a counterpart; the 7
retained MUST keep their current implementations and MUST NOT be forced into
migration. Shell work stays in `keel-s2-sg-shell`, `resizable*`/legacy shell
files stay in S2/S4, and `web/src/open-intelligent/**` is a follow-up outside
this inventory.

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
- **AND** the 7 retained modules are `input-group`, `item`, `listbox`,
  `nav-stack`, `password-input`, `status`, `toolbar`
- **AND** `styles.tsx`, tests, fixtures and harness files are not counted as
  component modules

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

### Requirement: No dual exports and old implementations are deleted

Each batch MUST delete the old Keel implementation(s) it replaces in the same
PR, keep a single public export path through the kit barrel, and remove
compound exports that the sg API does not keep. There MUST NOT be an old
implementation kept beside the sg component for fallback.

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
  `tabs`, `table` (6) plus retained-interface verification
- **AND** B4 covers `alert-dialog`, `command`, `context-menu`, `dialog`,
  `dropdown-menu`, `sheet`, `tooltip` (7)
- **AND** B0 shared prerequisites land first and cover as-is lint/inventory
  guard, selector/a11y/touch contract, form contract matrix, ownership/merge
  protocol, evidence/review runbook and retained/upstream register

#### Scenario: a batch is independently reviewable

- **WHEN** a batch PR is ready for review
- **THEN** the PR lists only its batch's component files, tests/harnesses,
  call-site migrations and manifest/registry updates, follows the B0 ownership
  table, and states it read `keel-sg-component-migration` first
- **AND** every changed file has before/after evidence or an allowed
  exemption with `UNCOVERED=0` by the project's changed-file definition,
  script-generated HTML/JSON, real packaged builds, `sourceDirtyAtCapture`
  recorded and no `/tmp` paths or production writes
- **AND** independent A (security), B (functional/link) and C
  (visual/device) reviews plus fresh-context vision review PASS with P0/P1
  zero before "done" wording
- **AND** each batch runs `nsh check` web+kit, affected TUI/web/kit suites,
  sg consumer lint self-test plus `--root web/src/ui/kit` (full `--root web`
  has known open-intelligent hits recorded, not silently claimed clean),
  import/registry/pages/theme/size/icon/alignment/table/preview/shards gates
  and `git diff --check`

#### Scenario: high-density component gaps are recorded per batch

- **WHEN** a component's sg API differs structurally from Keel's API
- **THEN** the batch records the exact gap and migration choice (call-site
  migration or accepted delta/residual) for at least: Empty compound→data
  props; Tabs/Breadcrumb/Collapsible/DropdownMenu/ContextMenu compound→data;
  Command missing `autoFocus`/`loading`/`searchSuffix`/`maxHeight`/`empty`
  JSX; Dialog required title/always-visible close vs command-palette;
  Card `size="sm"`/header props; Table `columns`/`bare`; Progress 0–1 vs
  0–100; Skeleton `lines`/a11y; Checkbox/Switch row semantics; Select/
  Combobox/Input/NumberInput prop gaps; ScrollArea vertical-only
- **AND** table is not omitted: B3 includes a Table spike and either migrates
  call sites to sg Table parts or keeps only a documented no-paint business
  layout wrapper, with `table-columns`/`table-geometry` tests updated

### Requirement: Retained components keep explicit interfaces and are not force-migrated

The 7 retained components MUST stay implemented as-is (frozen: no new styles
or variants, no migration claim) and MUST each have a documented interface
contract, consumer usage and upstream-vs-Keel decision. B3 verifies the
interfaces and tests without migrating them.

#### Scenario: retained interfaces are documented and guarded

- **WHEN** the retained table or batch B3 evidence is read
- **THEN** `input-group`, `item`, `listbox`, `nav-stack`, `password-input`,
  `status`, `toolbar` each have their current exported interface, real usage,
  sg-v1.7.0 absence/difference and decision recorded
- **AND** B3 does not delete or restyle them and no batch claims they are
  migrated
- **AND** existing retained-tests remain green (`p1-batch2`, `input-group`,
  `toolbar-followup`, etc.)

### Requirement: Upstream contribution is planned, not executed here

The 32 upstream-existing components MUST be consumption-only (no upstream
PRs). The 7 retained components and S2 NativeShell gaps MUST be evaluated as
upstream candidates; the planning PR MUST NOT modify upstream, open issues/PRs
or send session messages. Accepted items wait for a released tag; no
unreleased pin or parallel local replacement.

#### Scenario: the upstream list is actionable and correctly scoped

- **WHEN** `design.md` §9 is read
- **THEN** it states the 32 are consumption-only (no upstream PRs)
- **AND** it lists all 7 retained items with priority, title, minimal
  contract, acceptance and Keel usage/tests, plus the S2 NativeShell P0 gaps
  (`onCollapsedChange`/controlled collapse; TUI-readable/replaceable/hide
  collapse-appearance controls) and the optional draft-bottom-bar request
- **AND** it includes a ready-to-send `#NSH-Solid-Glass` briefing and the
  process "Owner confirms → subagent opens issues/PRs or sends session
  briefing → wait for upstream version/tag → separate pin bump → migrate"
- **AND** the `sg-v1.8.0` Batch 1 coverage column says 待确认/不假设 for every
  item; no retained item or 32 component is claimed covered before upstream
  confirms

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

The plan MUST record `sg-v1.7.1` as a separate tagged dependency bump after
S2-A with named benefits/acceptance, and treat `sg-v1.8.0` Batch 1 component
families as unverified. Each batch MUST check upstream status; an active
upstream family becomes a waiting item. No duplicate upstream work, no assumed
v1.8.0 coverage, no unreleased pin.

#### Scenario: sg-v1.7.1 is a separate bump with acceptance

- **WHEN** the plan and a future dependency PR are reviewed
- **THEN** the plan records #79 reactive Badge/Dot/Button appearance props,
  #78 Badge `info` tone + NativeShell `collapseSidebar` label +
  Tabs/CardTitle/CardDescription `testID`s, and #76
  monitor/arrow-up-right/log-out icons as v1.7.1 benefits
- **AND** the future bump pins the released tag `d1f1645` (never untagged
  main), updates NOTICE/smoke `SG_VERSION`, re-runs web/kit/theme gates, and
  verifies those fixes as acceptance (light/dark appearance, contrast,
  NativeShell label, Tabs/Card title testIDs, icon lint)
- **AND** this planning change does not bump the pin

#### Scenario: sg-v1.8.0 activates the waiting gate, not assumptions

- **WHEN** a B1–B4 batch is about to start or merge
- **THEN** the batch checks upstream tags/releases and asks the
  `#NSH-Solid-Glass` session whether its component family (or any of the 7
  retained items) is in `sg-v1.8.0` Batch 1
- **AND** a confirmed/active upstream family is moved to the waiting register
  with “等上游版本/标签后再接，不 pin 未发布 commit”; Keel does not migrate it
  against the old pin, does not duplicate upstream work and does not pin an
  unreleased commit
- **AND** unconfirmed items remain only as drafts; no v1.8.0 coverage is
  assumed from the “component families in development” note alone

### Requirement: Planning change validates cleanly

The planning change MUST pass strict OpenSpec validation and repository diff
checks, and its PR MUST be open for independent review without merging.

#### Scenario: validation and review handoff

- **WHEN** the planning PR is prepared
- **THEN** `openspec validate keel-sg-component-migration --strict` passes and
  `git diff --check` is clean
- **AND** the PR body starts with `🤖jixoai/keel@wedge1⌨️`, includes
  `Refs #528 #485 #519`, states planning-only, the 32/7 split, batches,
  acceptance gates and waits for independent review, and is not merged
