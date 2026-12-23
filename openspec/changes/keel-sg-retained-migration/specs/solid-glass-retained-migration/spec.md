# solid-glass-retained-migration Specification

## Purpose

Define the S3 follow-up migration PR that moves the five retained kit modules and
the `nav-stack` `PageHeader` residual onto the upstream counterparts shipped in
`sg-v2.2.0` (issue #135), and adopts the shipped `MenuSectionHeading` for the
hand-rolled menu section heading. Pinned surface: `sg-v2.2.0`
(`8aab89aa…` → `731782b0…`); no pin bump; refs #528.

## ADDED Requirements

### Requirement: The 5 retained modules and nav-stack PageHeader consume sg as-is

Every migrated module MUST render the pinned sg component from
`web/src/ui/solid-glass.ts` without Keel visual overrides, dual exports or
compatibility facades where a direct sg export exists. Old local
implementations and legacy compound exports MUST be deleted in the same PR;
uncovered Keel-only capabilities MUST be recorded as gaps, not re-added as
paint or local forks.

#### Scenario: status consumes sg Status

- **WHEN** `web/src/ui/kit/components/status.tsx` is inspected
- **THEN** it explicitly re-exports sg `Status` (and `StatusProps`/`StatusTone`
  types) from `../../solid-glass`; the Keel dot/label tint tables,
  `dotStyle`/`labelStyle` overrides and tone alias set are deleted
- **AND** kit harness/gallery/preview use sg tones (`ok`, `warn`, `bad`,
  `muted`, `busy`) and `detail`; no product screen imports `Status` (0 sites)
- **AND** `kit-disposition` reports the module `consumed`; the registry
  classifies its public type-only exports against
  `third_party/nsh-solid-glass/src/sg/kit/consumer.tsx`

#### Scenario: password-input consumes sg PasswordInput

- **WHEN** `password-input.tsx` is inspected
- **THEN** it re-exports sg `PasswordInput` (plus `PasswordInputLabels`/
  `PasswordInputProps`), with `testID` on the field and `${testID}-reveal` on
  the eye toggle; `PasswordInputToggle` and Keel legacy props are deleted
- **AND** the kit harness drives controlled `value`/`onChange`, asserts masked
  default, reveal label flip (`Show password`/`Hide password` or localized
  labels), selected state, disabled refusal and invalid usability, and the test
  fails on the old implementation

#### Scenario: listbox consumes sg Listbox

- **WHEN** `listbox.tsx` is inspected
- **THEN** it re-exports sg `Listbox`, `ListboxItem`, `ListboxProps`; the
  compound components (`ListboxGroup`, `ListboxGroupLabel`,
  `ListboxItemIndicator`, `ListboxSeparator`) and the Keel selection model are
  deleted; legacy compound table lists the removed value exports
- **AND** kit harness/tests use the sg data `items` array and assert single /
  multiple selection, disabled option refusal/skip, clamped arrows, Home/End,
  Enter/Space, group headings, empty state and disabled list, with assertions
  that fail on the old component
- **AND** Keel-only gaps (loop/wrap, readOnly, deselectable, horizontal,
  automatic activation, typeahead, Shift/Cmd+A, per-part testIDs) are recorded
  in design/evidence/PR, not implemented locally

#### Scenario: item consumes sg Item/ItemGroup/ItemSeparator

- **WHEN** `item.tsx` is inspected
- **THEN** it re-exports sg `Item`, `ItemGroup`, `ItemSeparator` and their prop
  types; `ItemMedia`, `ItemContent`, `ItemTitle`, `ItemDescription`,
  `ItemActions`, `ItemHeader`, `ItemFooter`, variants/sizes and row paint are
  deleted and listed as legacy compound exports
- **AND** kit harness/tests assert the sg row (`role="button"`, accessible name
  = title/accessibilityLabel, selected/disabled state, press, leading/trailing
  slots, icon tile), `ItemGroup` `role="group"` heading and `ItemSeparator`,
  failing on the old list-only family
- **AND** 0 product call sites remain (audited)

#### Scenario: input-group consumes sg InputGroup inline form

- **WHEN** `input-group.tsx` is inspected
- **THEN** it re-exports sg `InputGroup`, `InputGroupAddon`,
  `InputGroupButton`, `InputGroupInput`, `InputGroupText`,
  `InputGroupTextarea` and their types; the Keel `size`/`height`/`invalid`
  frame, input/textarea shell styles, addon geometry and
  `InputGroupButtonSize` are deleted
- **AND** product call sites (settings-credential, settings.tsx ×3,
  books/bots, books/accounts ×4) are migrated: form rows use sg
  `InputGroup orientation="inline"` + `InputGroupInput/Addon` and sg `Button`
  where the call site needs a visible label; masked/invalid/maxLength
  credential field and readonly plaintext key fields use the sg-backed kit
  `Input` (sg `Input` with `masked`/`invalid`/`readonly`/`trailing`); search
  field preserves `autoFocus` via sg `Input` `icon="search"`
- **AND** no `fieldHeightProp()`, `size="field"`, `height`, `invalid` on
  `InputGroup` remains at those sites; testIDs, accessible labels,
  disabled/loading/readonly/copy/preview/regenerate behavior are preserved and
  pinned by the affected suites
- **AND** kit harness/preview/canvas InputGroup demos render the sg inline
  contract; gaps (`size`/`height`/`invalid`/group `accessibilityLabel`,
  icon-only `InputGroupButton`, `InputGroupInput` strict controlled,
  `InputGroupText` JSX-only) are recorded

#### Scenario: nav-stack + PageHeader consume sg NavStack/NavPage/PageHeader

- **WHEN** `nav-stack.tsx` is inspected
- **THEN** it re-exports sg `NavStack`, `NavPage`, `createNavStack` and
  `PageHeader`; Keel's NavStack/NavPage adapters, `NavPageSlot` context,
  `NavPageHeader` type and the 48px painted header bar are deleted
- **AND** the kit harness/manifest/preview build page headers with sg
  `PageHeader` (`title`/`description`/`eyebrow`/`leading`/`actions`) and pass
  them as `NavPage.header`; tests assert routes, `onChange` event `.routes`,
  PageHeader title/role level 1, leading back button and actions, failing on
  the old adapter
- **AND** `PageHeader` is classified in the kit manifest/preview (own entry)
  and `KIT_COMPOSITE_CHILDREN` no longer claims `NavPage → PageHeader`
- **AND** 0 product call sites remain (audited)

#### Scenario: MenuSectionHeading replaces the hand-rolled menu heading

- **WHEN** `toolbar.tsx` overflow menu headings are inspected
- **THEN** the hand-rolled `OverflowHeading` `Text` (B4 §3.1 exception) is
  replaced by sg `MenuSectionHeading` from the pinned barrel; no Keel font
  sizes/colors remain in that block
- **AND** `toolbar-followup`/gallery tests assert the heading is a non-item
  `role="header"` row inside the open overflow menu (not a menuitem) and the
  deletion condition from B4 is recorded as satisfied

### Requirement: Disposition and register stay truthful

`scripts/kit-disposition.mjs` MUST remove the five `RETAINED` entries (empty
`RETAINED` remains an evolvable registry), `nav-stack` MUST become `consumed`
via its sg import, and the live partition MUST report consumed=46,
migrating=1 (`combobox`), retained=0, waiting=0. The
`keel-sg-component-migration` register §2.1 and tasks/design current-state
notes MUST record the migration and the new counts; no pin bump, theme edit or
upstream action.

#### Scenario: guards and manifests prove the migration

- **WHEN** the gates run on the PR head
- **THEN** `kit-disposition --self-test` and `--web web` pass with the 46/1/0/0
  partition and no dual/stale export; `sg-no-style-override`,
  `solid-glass-imports`, `kit-imports`, `gen-registry --check`,
  `pages-coverage --check`, `ui-alignment`, size/icon lint, `theme-stock-
  equivalence`, `preview-boundary`, `web-tests-shards --check` and
  `git diff --check` pass
- **AND** `nsh check` (web, kit) and `nsh test` (kit + affected web shards)
  pass; `site/scripts/check-citations.mjs` reports 1506 and `site/scripts/
  parity.mjs` reports PARITY OK

### Requirement: Script-generated before/after evidence with UNCOVERED=0

The migration PR MUST ship `capture.mjs`-generated `report.json`/
`coverage.json`/`report.html` under
`openspec/changes/keel-sg-retained-migration/evidence/<date>-retained-migration/`
with before/after packaged builds (base `96bf32d1` vs PR head), 390/768/1024/
1440 × light/dark captures for each migrated kit component and affected
product screens, assertions that fail on old behavior, `UNCOVERED=0`,
`sourceDirtyAtCapture=[]`, and an `s3-evidence-template --check` PASS bound to
the PR's real base..head.

#### Scenario: evidence template accepts the migration report

- **WHEN** `node scripts/s3-evidence-template.mjs --base <base> --head <head>
  --coverage <evidence>/coverage.json --dir <evidence> --check` runs
- **THEN** it prints PASS with all changed files covered (visual pair or
  explicit exemption, no `/tmp` paths) and clean capture
- **AND** report assertions show changed component/screen pairs differ
  before/after while untouched screens may stay identical; the report records
  `codeCommit`, `baseCommit`, package hashes and matrix facts
