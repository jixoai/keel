# Design

## Scope and ownership

This slice extracts the P1 missing shadcn-nsh v0.20.0 listbox family into
`web/src/ui/kit/components/listbox.tsx` and registers it in the preview
manifest. It follows the existing kit conventions: NSH signals and `keymap`
own behavior, roles and keyboard semantics; the kit supplies tokenized
styling (solid-glass helpers, `web/theme.json` tokens, the 4px space ladder,
the type scale); public components are re-exported from
`web/src/ui/kit/components/index.ts`; every public runtime/type export is
classified by `web/kit/gen-registry.mjs`.

Owned paths: `web/src/ui/kit/components/listbox.tsx`,
`web/src/ui/kit/components/index.ts`, kit harnesses/tests,
`web/kit/kit-manifest.tsx`, `web/kit/preview/preview-manifest.tsx`,
`web/kit/preview/shadcn-nsh-coverage.md`, generated registries, and this
change's openspec/evidence files. No production screen or route edits.

## Component extraction

Upstream `packages/ui/listbox.tsx` builds on `Item` (press/role/selection
classes), private `lib/collection`, `lib/selection` and `lib/state` helpers,
and theme classes. Keel's `Item` is deliberately layout-only, so the listbox
ports the private models into its own file and composes real `Item` parts:

- `Listbox` owns a controlled/uncontrolled value (`string | string[] | null`),
  a `SelectionModel` (choose/toggle/extend/toggleAll with a range anchor), and
  a `Collection` (row registry, highlight, key walk, typeahead).
- The root is one tab stop: `role="listbox"`, `focusable` unless disabled,
  `onFocusIn`/`onFocusOut` gate the key bindings, and a press on a row returns
  focus to the root. `keymap.bind(..., { forFocus: true })` binds Up/Down (or
  Left/Right horizontally), Home/End, Page Up/Down, Space/Return, their Shift
  forms, and Ctrl/Cmd+A while the list is focused and enabled; a plain key of
  length one feeds typeahead through `onKeyDown` on the web/desktop. Named
  keys flow through `keymap`, which is what the TUI host delivers.
- `ListboxItem` is an `Item` with `role="option"`, `focusable={false}`,
  `web={{ element: undefined }}` (a `div`, not `Item`'s `li`),
  `accessibilityState={{ selected, disabled }}`, `selectedStyle` using
  `color.selected`, a glass cursor (`glassState`) while the keys' highlight is
  on it, hover/active/disabled states, and `onPress` routing through the list
  with the pointer's Shift. It registers `{ value, title, disabled }` in the
  list's registry and unregisters on cleanup; a disabled change re-registers
  without looping (the registry ignores equal entries).
- `ListboxItemIndicator` reads the row's `ListboxItemContext` and draws a
  16px check box whose opacity follows the selection, so a chosen row shows
  the check without a CSS `group-selected:` analogue.
- `ListboxGroup` is `role="group"` with its label signal bound to
  `accessibilityLabel`; `ListboxGroupLabel` registers its string with the
  section; `ListboxSeparator` is the theme's hairline with 4px above/below,
  decorative to AT.
- Deferred `children` functions (`ListboxChildren`, `ListboxItemChildren`,
  `ListboxGroupChildren`) resolve composed preview children where each
  provider is mounted. This mirrors `ToolbarChildren` and is additive to the
  upstream prop type (`JSX.Element | (() => JSX.Element)`).

Token divergence from upstream is documented in the file header: upstream's
`class`/`classList` look becomes token styles; `density.gap` becomes
`space.md`; the label uses `typeScale.sm`/`weight.medium`; the indicator uses
`iconSize.md`/`iconSize.sm`; the 44px floor comes from `Item`'s
`minHeight: touchTarget`, not a new literal.

`onValueChange(value, details)` reports `reason` (`"itemPress"` |
`"listNavigation"`), `source` (from NSH's input modality), an optional
`event`, and `cancel()`; a controlled list reports the change and leaves the
value to the app, while an uncontrolled list writes it unless cancelled.

## Preview manifest and coverage

- Kit manifest entry `Listbox` (form group):
  - variants `single` (`defaultValue: "recent"`), `multiple`
    (`multiple` + two chosen values), `automatic` (`activation:
    "automatic"`), `horizontal` (`orientation: "horizontal"`) — all real
    props, no invented modes;
  - states `default` / `disabled` / `empty` (`children: null`);
  - children: `ListboxGroup` sections ("排序", "筛选") with
    `ListboxGroupLabel`, three `ListboxItem` rows (最近/未读/归档) and a
    `ListboxSeparator`; each row carries `ItemContent`/`ItemTitle` and
    `ListboxItemIndicator`; children are deferred functions so the gallery's
    composed tree keeps the list/row/section contexts.
- Tags: `Listbox` is form + data-display.
- Classification: `ListboxItem`, `ListboxItemIndicator`, `ListboxGroup`,
  `ListboxGroupLabel`, `ListboxSeparator` are composite children rendered by
  the entry's compose; all prop/type exports are type-only exclusions.
- Coverage table: covered 48→49, missing 26→25, P1 11→10; the row carries
  exact export/file:line evidence for all six components. The Apple catalog
  note counts 6 missing + 8 kit-covered + 7 page-fitted of 21 modules.

## Verification

- Kit TUI tests exercise the listbox role and selected state, single press
  and keyboard walk with wrap, disabled rejection, uncontrolled changes,
  multiple toggles, Shift/Home range extension, Ctrl/Cmd+A, automatic
  navigation, Home/End/Page Up/Down, deselectable/readOnly contracts, focus
  hand-off between two lists, dynamic row add/remove, horizontal arrows,
  group roles/labels and separators (separator geometry is Web evidence).
- Gates: `cd web && nsh check`, `cd web/kit && nsh check && nsh test`,
  `node web/kit/gen-registry.mjs --check`, `node scripts/preview-boundary.mjs
  --web web --kit web/kit`, `node scripts/kit-imports.mjs --web web`,
  `node scripts/kit-size-lint.mjs --web web`,
  `node scripts/kit-icon-lint.mjs --web web`,
  `node scripts/ui-alignment.mjs --web web`,
  `node scripts/web-tests-shards.mjs --check`, `git diff --check`, and strict
  OpenSpec validation.
- Evidence: the packaged `web/kit` standalone build captured at 1280×800 and
  390×844 in dark/light for every variant/state of the `Listbox` entry, with
  browser interaction assertions (pointer selection, keyboard selection,
  automatic navigation, multiple toggle, disabled rejection, typeahead,
  group/separator geometry, 44px row height), zero console/page/HTTP errors,
  no horizontal overflow, and dark/light screenshot hashes that differ; the
  script derives coverage from the coverage table and its own
  checks/screenshots, writes `report.json` + `report.html`, and reports
  UNCOVERED=0.
