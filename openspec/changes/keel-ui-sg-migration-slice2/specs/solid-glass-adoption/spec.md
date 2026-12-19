# solid-glass-adoption delta (keel-ui-sg-migration-slice2)

## ADDED Requirements

### Requirement: The 2A pilot moves seven zero-consumer kit files onto Solid Glass

The seven 2A kit files (`link`, `toggle`, `accordion`, `pagination`, `popover`,
`toast`, `number-input`) MUST consume Solid Glass through
`web/src/ui/solid-glass.ts` with explicit named exports, and each MUST be
classified as a direct re-export, a thin Keel adapter, or retained, exactly as
the scenario matrix records.

#### Scenario: the 2A treatment matrix

- **WHEN** the seven files are inspected
- **THEN** `link`, `accordion`, `pagination`, `popover` and `toast`'s `Toast`
  are sg's exports, and the gallery/test fixtures use sg's API
- **AND** `toggle` and `toast`'s `ToastViewport` are thin adapters: `Toggle`
  keeps `defaultPressed` / `onPressedChange` and the `TouchTargetContext` 44×44
  floor, while `ToastViewport` keeps `toasts: ToastItem[]`, `onDismiss(id)` and
  the `default | success | warning | danger` tone names fed by `web/App.tsx`
  (mapped to sg's `info | success | warning | error`)
- **AND** `number-input` is retained because sg's `GlassNumberInput` lacks
  `defaultValue`, `invalid`, `size`, `split`/`pair`, `prefix`/`suffix`,
  `placeholder`, `onSubmit` and `onFocus`/`onBlur`, and is not described as
  replaced

#### Scenario: the pilot exports only through the barrel

- **WHEN** the seven migrated files are inspected
- **THEN** each exports its public symbols by name from `../../solid-glass`
- **AND** no file contains `export *` or a direct `third_party` import
- **AND** `node scripts/solid-glass-imports.mjs --web web` exits 0

#### Scenario: the two adapters state their reason

- **WHEN** the pilot is reviewed
- **THEN** `toggle.tsx` and `toast.tsx` name the sg gap they absorb
  (touch floor + uncontrolled toggle; `toasts[]`/tone list)
- **AND** `number-input.tsx` is unchanged and the change spec/PR record that it
  is retained, not replaced

#### Scenario: no product call site changes

- **WHEN** the branch diff is read
- **THEN** no file under `web/src/screens`, `web/src/embed` or `web/App.tsx`
  changes its kit call
- **AND** the product's `ToastViewport` notice path still type-checks unchanged

### Requirement: Replaced Keel implementations are deleted

The old Keel implementations of every directly re-exported piece MUST be deleted
in the same batch, not kept beside sg, and the removed exports MUST be recorded
in this spec and the PR body.

#### Scenario: the old implementations are gone

- **WHEN** the kit barrel is inspected after the change
- **THEN** `AccordionItem`, `AccordionTrigger`, `AccordionHeader`,
  `AccordionPanel`, `PaginationContent`, `PaginationItem`, `PaginationLink`,
  `PaginationPrevious`, `PaginationNext` and `PaginationEllipsis` are absent
- **AND** `gen-registry --check` reports no stale manifest/composite reference

### Requirement: The gallery, registries and tests stay in sync

Every migrated component MUST have its `web/kit/kit-manifest.tsx` entry and
`web/kit/preview/preview-manifest.tsx` variants updated to the new API, the
generated `web/kit/kit-registry.generated.tsx` MUST be regenerated, and the
kit's P0/container/overlay harnesses and tests MUST assert the migrated
behaviour. `web/kit/preview/pages-coverage.md` and its generated summary MUST
stay valid.

#### Scenario: the deterministic gallery gates pass

- **WHEN** `node web/kit/gen-registry.mjs --check` runs
- **THEN** registry freshness is PASS and every public kit export is classified
- **AND** `node scripts/pages-coverage.mjs --check` reports PASS

#### Scenario: the migrated behaviour is tested

- **WHEN** the affected kit suites run
- **THEN** Toggle (uncontrolled/controlled/group), Link press/disabled,
  Accordion open, Popover trigger, and Toast render/dismiss assertions pass
- **AND** the toolbar 44×44 touch-floor test still passes through the Toggle
  adapter

### Requirement: 2B–2D use thin compatibility facades, in batches

Slices 2B, 2C and 2D MUST keep the existing Keel kit export names and API,
render Solid Glass inside with explicit variant/size/prop/event mapping, delete
the old implementation in the same batch, and MUST NOT rewrite 150+ caller sites
onto sg's raw API. This change MUST NOT implement those batches.

#### Scenario: the 2B–2D batch matrix

- **WHEN** a 2B/2C/2D change is reviewed
- **THEN** 2B is display/feedback (Button, IconButton, Badge, Card, Empty,
  Alert, Avatar, Separator, Skeleton, Spinner, Progress, Kbd), 2C is forms
  (Input, Textarea, Select, Combobox, Switch, Checkbox, RadioGroup, Field,
  Label; `FieldGroup` stays), and 2D is overlays/navigation (Dialog,
  AlertDialog, Sheet, Tooltip, DropdownMenu, ContextMenu, Command, Tabs,
  Segmented, Collapsible, Breadcrumb, ScrollArea)
- **AND** its kit exports and props still match the pre-change Keel API
- **AND** the old implementation is deleted in that batch
- **AND** product screens need no call-site rewrite

### Requirement: Business composites, wrappers and the shell stay Keel-owned

The migration MUST keep the business composites, the DataTable column-template
wrapper and `table-layout`, the token/style modules, and every component with no
sg counterpart. The shell MUST move only in Slice 3.

#### Scenario: nothing business-level is deleted

- **WHEN** the pilot diff is filtered to deleted files
- **THEN** no composer dock, conversation column, workspace/settings shell,
  sidebar/resizable, table wrapper, `tokens.ts` / `styles.tsx`, InputGroup, Item,
  Listbox, NavStack, PasswordInput, Status, Toolbar, FieldGroup, KbdCap or
  ButtonGroup file is deleted
- **AND** `NativeShell` / `AppShell` are untouched

### Requirement: 2A ships visual and TUI evidence

The change MUST ship a script-generated HTML report, full-page plus
component-region before/after screenshots of every affected `ComponentsPreview`
entry at 1280 and 390 widths in light and dark, TUI assertions, changed-file
coverage with `UNCOVERED=0`, and the `base`/`code` commits plus
`sourceDirtyAtCapture`. Nothing may be hand-written.

#### Scenario: the evidence report is reproducible

- **WHEN** the evidence capture script runs against the before and after
  gallery builds
- **THEN** it writes `report.html` / `report.json` and the before/after PNGs
  under the change's `evidence/` directory
- **AND** `report.json` records `baseCommit`, `codeCommit`,
  `sourceDirtyAtCapture` and a coverage row per changed file
- **AND** the coverage table reports `UNCOVERED=0`

#### Scenario: overlay entries prove the real entity, not the trigger

- **WHEN** the script captures `Popover` and `Toast`
- **THEN** it forces the real overlay open from the preview URL
- **AND** it asserts the opened entity's text is visible in both the before and
  after phases
- **AND** the before/after component-region pair differs
- **AND** the retained `NumberInput` control's component-region pair is
  pixel-identical

### Requirement: 2B-1 migrates Button, IconButton and Badge behind compatibility facades

`web/src/ui/kit/components/button.tsx` and `badge.tsx` MUST keep their public
export names, prop shapes and product call sites unchanged while implementing
them with `sg.Button`, `sg.IconButton` and `sg.Badge`. The old Keel face
functions (`buttonFace`, `badgeTint`, `badgeFinish`) and the `nsh/base` Button
wiring MUST be deleted in the same batch. `ButtonGroup` MUST stay in the kit
because sg has no group primitive.

#### Scenario: the Button API mapping

- **WHEN** `Button` is rendered through the facade
- **THEN** `default → sg primary`, `secondary/ghost/outline/destructive → the
  same-named sg variant`, and `link → sg ghost` with the kit's `primary` ink and
  an underline (sg has no link variant)
- **AND** `size` maps `sm/default → sg sm` (28px), `field/lg → sg md`
  (34px), and `icon` is the kit's 28px square
- **AND** `icon`/`iconTrailing` map to the leading/trailing composed slots,
  `invalid` adds the kit's destructive ring, `loading` uses sg's Spinner,
  `selected`/`disabled`/`onPress`/`accessibilityLabel`/`testID` pass through
- **AND** `tooltip`, `hoverStyle` and `activeStyle` (which sg does not expose)
  are carried by wrapper Views, and `focusStyle` is merged into the sg style
- **AND** `IconButton` maps `label → accessibilityLabel`, its size ladder onto
  sg's, and uses `sg.IconButton` when the icon has an sg glyph
- **AND** because sg snapshots `variant`/`size`/`icon` at mount, a change to one
  of them remounts the sg control (selected/disabled/loading stay in-place
  bindings); NSH updates bindings rather than re-running child components

#### Scenario: every Keel icon name still renders

- **WHEN** any Keel `IconName` is passed as `icon`/`iconTrailing` to Button,
  Badge or IconButton
- **THEN** `dots` draws sg `ellipsis` and `external` draws sg `external-link`
  (stroke 1.8), the two names with an identical sg glyph
- **AND** the other 27 names with no equivalent (`alert`, `bot`, `brain`,
  `chevron-down`, `chevron-up`, `command`, `eye`, `eye-off`, `file`, `filter`,
  `key`, `keyboard`, `message`, `panel`, `paperclip`, `refresh`, `shield`,
  `spark`, `square`, `stop`, `terminal`, `tool`, `users`, `volume`,
  `volume-off`, `wifi`, `wifi-off`) draw Keel's `Icon`
- **AND** no direct `third_party` import is introduced

#### Scenario: the Badge mapping and its fallbacks

- **WHEN** `Badge` is rendered through the facade
- **THEN** `default/secondary/destructive/outline/success/warning` map to the
  same-named sg tone, and `label`/`icon`/`children`/`testID`/`truncate`/`style`
  keep their meaning
- **AND** `info` and `ghost` (no sg tone) ride `secondary` and repaint the
  surface/ink: `info` uses the link tint + foreground, `ghost` is transparent
  with muted ink; both fallbacks are recorded, not silently dropped
- **AND** `onPress` keeps a pressable outer View (role/button, disabled,
  accessibility state, hover/focus), because sg's Badge is not pressable
- **AND** the pill's padding/height and a clickable badge's hover wash are sg's,
  and that visual difference is recorded
- **AND** a `variant`/`icon` change remounts the sg pill (sg snapshots its tone
  at mount), so a provider status that resolves after first paint shows its
  final tone

#### Scenario: deletions and the untouched batch

- **WHEN** the 2B-1 diff is inspected
- **THEN** no file under `web/src/screens`, `web/src/embed` or `web/App.tsx`
  changes its kit call
- **AND** Card, Empty, Alert, Avatar, Separator, Skeleton, Spinner, Progress,
  Kbd, business composites, table wrappers, tokens and the shell are unchanged
- **AND** the kit barrel still exports `Button`, `IconButton`, `Badge`,
  `ButtonGroup`, `ButtonVariant`, `ButtonSize` and `BadgeVariant`

#### Scenario: 2B-1 evidence

- **WHEN** the evidence capture script runs
- **THEN** it writes a script-generated report with the Button/IconButton/Badge
  variant × size × state matrix and the affected main screens (Board, Records,
  Teams, Settings/Models, Plugins, Login) at 1280/390 × light/dark, before and
  after
- **AND** it asserts light/dark luminance, a real before/after difference, every
  icon rendering, and changed-file coverage with `UNCOVERED=0`
- **AND** `report.json` records `baseCommit`, `codeCommit`, `diffBase` and
  `sourceDirtyAtCapture`
