# Proposal — Keel UI on nsh-solid-glass: Slice 2A pilot

## Why

Issue #519 (under #485) continues the migration started by slice 1
(`keel-ui-sg-migration`, v0.27.0). Slice 1 pinned `nsh-solid-glass` (`sg-v1.2.0`,
commit `30b40c0`) and proved one import door; the kit still carries its own copy of
every component. Slice 2 makes Keel consume sg's base primitives and generic
composites and deletes Keel's duplicate implementations, in safe batches.

Slice 2A is the pilot: seven kit files with **zero product call sites** (the
only consumer is the kit gallery / TUI harnesses) move onto sg first. That
proves the migration mechanics — explicit re-exports, gallery/registry sync,
test rewrites, evidence — without touching a product screen. The higher-density
components (Button/Badge/Input/Dialog/…) stay for 2B–2D behind thin
compatibility facades.

## What Changes

- Migrate the seven 2A files in `web/src/ui/kit/components/` to Solid Glass
  through the existing `web/src/ui/solid-glass.ts` barrel, with explicit named
  re-exports (never `export *`):
  - **Direct re-export (sg API is the kit API)**: `link`, `accordion`,
    `pagination`, `popover`, and `toast` (`Toast` only).
  - **Thin Keel adapter over sg**: `toggle` (`Toggle` keeps the kit's
    uncontrolled `defaultPressed`/`onPressedChange` shape and the toolbar 44×44
    touch floor, which sg's controlled-only Toggle does not read; `ToggleGroup`
    is sg's data API), and `toast` (`ToastViewport` keeps the product's
    `toasts: ToastItem[]` / `ToastTone` contract that `web/App.tsx` feeds, and
    maps the list onto sg's viewport + cards).
  - **Retained, not claimed replaced**: `number-input`. sg's
    `GlassNumberInput` is a controlled-only 36 px stepper without
    `defaultValue`, `invalid`, `size`, `split`/`pair`, `prefix`/`suffix`,
    `placeholder`, `onSubmit` or blurred/focus callbacks; those are the kit
    gallery's and the component's contract. The Keel implementation stays and
    the gap is recorded as 2C work (or an upstream sg extension).
- Delete the replaced Keel implementations: `Link`, `Accordion` +
  `AccordionItem`/`Trigger`/`Header`/`Panel`, the `Pagination*` compound,
  `Popover`, `ToggleGroup`'s child/multiple implementation, and the old `Toast`
  face (including its danger "copy error" affordance).
- Synchronise the kit's generated and tested surfaces: `web/kit/kit-manifest.tsx`,
  `web/kit/preview/preview-manifest.tsx` (variants, composite children,
  exclusions), `web/kit/kit-registry.generated.tsx`, the P0/container/overlay
  harnesses and tests, and `pages-coverage` (no page rows change).
- Change no product screen. `web/App.tsx` keeps its `ToastViewport` /
  `toast-*` call path unchanged.

## Direction recorded for 2B–2D (not implemented here)

- **2B display/feedback** (Button/IconButton/Badge/Card/Empty/Alert/Avatar/
  Separator/Skeleton/Spinner/Progress/Kbd), **2C forms**
  (Input/Textarea/Select/Combobox/Switch/Checkbox/RadioGroup/Field/Label) and
  **2D overlays/navigation** (Dialog/AlertDialog/Sheet/Tooltip/DropdownMenu/
  ContextMenu/Command/Tabs/Segmented/Collapsible/Breadcrumb/ScrollArea) MUST
  use thin compatibility facades: keep the Keel kit export names and API,
  render sg inside, map variants/sizes/props/events, delete the old
  implementation in the same batch, and do **not** force 150+ caller sites onto
  sg's raw API.
- Retain business composites (composer dock, conversation column,
  workspace/settings shells, sidebar/resizable), the DataTable column-template
  wrapper and `table-layout`, `tokens.ts` / `styles.tsx`, and components with no
  sg counterpart (InputGroup/Item/Listbox/NavStack/PasswordInput/Status/Toolbar/
  FieldGroup/KbdCap/ButtonGroup).
- The shell (`NativeShell` / `AppShell`) is Slice 3.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `solid-glass-adoption`: adds the slice 2A consumption contract (which kit
  files re-export sg, which are thin adapters, which stay Keel-owned, and the
  gallery/registry/evidence gates) plus the binding façade direction for slices
  2B–2D.

## Impact

- Web kit: the seven files above, the kit manifest / preview manifest, generated
  registries, P0/container/overlay harnesses and their tests.
- No product screen or route, no `web/App.tsx` call site, no theme, no shell, no
  go code, no API/schema.
- Gates: `nsh check` (web + kit), kit tests, `gen-registry --check`,
  `pages-coverage --check`, `kit-imports`, `solid-glass-imports`,
  `table-columns`, `ui-alignment`, `kit-icon-lint`.
- Evidence: affected `ComponentsPreview` entries before/after at 1280/390 ×
  light/dark, TUI assertions, script-generated HTML report.

## Acceptance

`openspec validate keel-ui-sg-migration-slice2 --strict` is valid; the migrated
files export only from the barrel; `gen-registry --check` and
`pages-coverage --check` pass; the affected TUI suites pass; every changed file
has an evidence row with `UNCOVERED=0`; no product screen changed; independent
review finds no P0/P1.
