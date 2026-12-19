# Proposal — Keel UI on nsh-solid-glass: S1, consume sg as-is

## Why

Issue #528 records the Owner's correction (2026-12-19): `jixoai/nsh-solid-glass`
is the fde2e product line's only UI library, and Keel must not redraw or
override its component styles ("别画蛇添足"). Slice 2B-1 (`2c9995f5`, PR #521)
was the opposite: its Button/IconButton/Badge facades kept Keel's old 24/28/32/34
heights, 15px labels, Keel ink, hover/active faces and a 28px square IconButton.
That visual layer is temporary debt.

S1 deletes the Keel visual overrides and lets sg-v1.4.0 render Button,
IconButton and Badge as-is. Keel keeps only the prop and behaviour adaptation
its existing call sites need: variant/size name mapping, icon mapping (three
names still need Keel's glyph), the tooltip text adaptation, the
hover/active wrappers that sg has no prop for, the invalid ring, the 44px touch
floor, the button event/a11y/testID contract, `ButtonGroup`, and the Badge
interactive outer with truncate/layout split.

The expected visual changes are accepted: sg's state faces, spacing, type,
selected glass state, 26/32/38 IconButton boxes, and Badge `toneInk` now win.
S1 lands on top of the `sg-v1.4.0` dependency bump; contrast is sg's own
`toneInk`/button ink and is asserted at >=4.5:1 in light and dark, with any
below-threshold pair reported upstream rather than coloured in Keel.

## What Changes

- `web/src/ui/kit/components/button.tsx` becomes a pure prop adapter over sg's
  `Button` and `IconButton`. Deleted: `glassSizeOf` surface-family mapping,
  `SQUARE_PX`, `surfaceOf`, `inkOf` faces, `hoverFaceOf`, `activeFaceOf`,
  `styleOf` geometry, the Keel label Text, the native `nsh/base` disabled /
  destructive / focus branches and the 0.5 disabled fade.
  Kept/added: variant and size translation, `icon`/`iconTrailing` mapping with
  sg's native `leading`/`trailing` slots for the three names sg still lacks,
  sg's native `tooltip` string (the product's one-line hints pass the string
  directly; the controlled Tooltip harness keeps a wrapper), `hoverStyle`/
  `activeStyle` wrapper Views (API adaptation; sg has no such props), `invalidRing`,
  `touchTargetStyle`, `loading`/`onPress`/`disabled`/`selected`/a11y/`testID`,
  `ButtonGroup`, remount keys. `focusStyle` stays in the type for call-site
  compatibility but is no longer painted: eight Button/IconButton call sites
  pass it (of 46 `focusStyle=` occurrences in web/src; the other 38 are
  controls that still honor it; messages ×4, attachment-row ×2,
  command-invocation ×2) and sg's own
  focus ring replaces their inset rings (recorded).
- `web/src/ui/kit/components/badge.tsx` becomes a pure prop adapter over sg's
  `Badge` at `size="md"`. Deleted: `surfaceOf`, `borderOf`, `inkOf`, the fixed
  20px/12px/4px/1px pill, Keel tints and the override of a call site's border.
  Kept/add: `TONE` (`info`/`ghost`→`secondary`), the interactive outer View,
  `truncate` (API-only; no product call site today), the layout/visual style
  split, icon mapping (three names use Keel's glyph), sg's `toneInk` for
  composed labels. `disabled` is interaction-only (no Keel opacity/dim).
- `icon-alias.ts` is a pure exhaustive map again: `sg-v1.4.0` covers 53 of 56
  names; `filter`, `eye` and `eye-off` keep Keel's glyph and are recorded as a
  remaining upstream gap (no Keel visual override).
- Tests and evidence updated to the sg measurements: the Board shortcut Button
  is now sg md 34 (was 28), and the evidence script asserts sg's 28/34/40,
  26/32/38, 11px/12px and selected-state facts instead of Keel's old ones.
- No product screen changes its Button/IconButton/Badge import, variant, size
  or label; the only call-site edits are four one-line `tooltip` values that
  move from `<Tooltip label>` to sg's native string.
- Contrast: Keel does not touch the palette. The report measures real ratios and
  asserts every pair is >=4.5:1 in light and dark; any below-threshold pair is
  reported upstream, not turned into a Keel colour.

## Direction recorded for S2–S4 (not implemented here)

- **S2 Shell**: confirm desktop uses `NativeShell` and the gallery/preview uses
  `AppShell`; map `WorkspaceShell`/`SettingsShell`/`Sidebar`/`Resizable`
  navigation, header, status and mobile behaviour onto the sg shell contract;
  enable `window.transparent` as INTEGRATION.md requires. `books/shell.tsx`'s
  product-side selected/accent styling stays untouched in S1 and is listed for
  S2 cleanup (a product concern, not a kit facade).
- **S3 Remaining components**: migrate Card/Empty/Alert/Avatar/Separator/
  Skeleton/Spinner/Progress/Kbd/Input/Textarea/Select/Combobox/Switch/Checkbox/
  RadioGroup/Dialog/AlertDialog/Sheet/Tooltip/DropdownMenu/ContextMenu/Command/
  Tabs/Segmented/Collapsible/Breadcrumb/ScrollArea/Table in batches, as-is,
  with Keel keeping only business composites and data logic.
- **S4 Delete the old kit**: reduce `tokens.ts`/`styles.tsx` to what business
  composites still need and remove kit files that no longer have a consumer.

Each slice keeps its own PR, independent review and evidence.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `solid-glass-adoption`: adds the S1 rule that Keel kit primitives consume sg
  as-is, the exact adapter surface that may remain, the accepted visual
  baseline changes, and the >=4.5:1 contrast assertion on sg's own palette.

## Impact

- Web kit: `web/src/ui/kit/components/button.tsx`,
  `web/src/ui/kit/components/badge.tsx`, the Board web geometry test, the S1
  evidence script/report and the OpenSpec change.
- No product screen, route, shell, theme, token, Go code or schema changes.
- Gates: `nsh check` (web + kit), kit 61, the affected kit/TUI/browser suites,
  `gen-registry --check`, `pages-coverage --check`, `kit-imports`,
  `solid-glass-imports`, `table-columns`, `ui-alignment`, `kit-icon-lint`,
  `kit-size-lint`, `web-tests-shards --check` and `git diff --check`.
- Evidence: before the S1 commit on the sg-v1.4.0 base vs after head, 1280/390 × light/dark, the
  component matrix (Button variants × sizes × states, IconButton, Badge 8
  variants), and Board/Records/Teams/Settings-Models/Settings-About/Plugins/
  Login/Work navigation/System bar/Composer/Model picker, script-generated HTML,
  `UNCOVERED=0`, with `sourceDirtyAtCapture` recorded.

## Acceptance

- `nsh check` is clean in `web` and `web/kit`; the kit suite is 61/61 and the
  affected screen/kit suites are green.
- The Board geometry test reads the sg md 34 for the shortcut Button.
- Evidence pairs are real packaged builds on top of the `sg-v1.4.0` bump, every
  changed file is covered, and the contrast table asserts >=4.5:1 with no
  allowlist.
- CI is 10/10; the `third_party` pin is the bump PR's, not this change's.
