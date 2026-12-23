// C2 · Listbox — issue #528 S3 retained migration: Solid Glass `Listbox`
// (sg-v2.2.0 `kit/consumer.tsx`, issue #135), direct re-export.
//
// sg's contract: `Listbox({ items: ListboxItem[], value: string | string[] |
// null, onChange: (value) => void, multiple?, accessibilityLabel: string,
// disabled?, testID?, style?, empty? })` where `ListboxItem = { id, label,
// description?, icon?: IconName, disabled?, group?: string | null }`. The root
// is `role="listbox"`, each row `role="option"` (accessible name = label,
// selected/disabled in `accessibilityState`); arrows clamp at the ends, Home/End
// jump, Enter/Space choose the focused option (single id; multiple toggles an
// array), disabled options are skipped and refuse presses; adjacent items with
// one `group` share a muted `role="header"` heading; the selected row wears the
// shared selected pane and a check mark; `empty` (or sg's "No options") shows
// when there are no items.
//
// Deleted with the Keel implementation (alpha zero-compat, no facade):
// - compound parts `ListboxItem` (was a component), `ListboxGroup`,
//   `ListboxGroupLabel`, `ListboxItemIndicator`, `ListboxSeparator` and their
//   context/provider registry — sg consumes a data `items` array;
// - Keel types `ListboxChangeDetails`, `ListboxChangeReason`,
//   `ListboxChangeSource`, `ListboxActivation`, `ListboxOrientation`,
//   `ListboxProps`/`ListboxItemProps`/`ListboxItemIndicatorProps`/
//   `ListboxGroupProps`/`ListboxGroupLabelProps`/`ListboxSeparatorProps`;
// - Keel-only capabilities with no sg counterpart (recorded gaps, not
//   re-added): uncontrolled `defaultValue`, `onValueChange` details/reason/
//   cancel, `deselectable`, `readOnly`, `loop` (sg clamps), horizontal
//   `orientation`, `activation` automatic/manual, typeahead, Shift range,
//   Ctrl/Cmd+A, per-part testIDs and paint (`glassState`, indicator box).
// No product call sites existed (0 sites; kit harness/gallery/preview only).
export { Listbox } from "../../solid-glass";
export type { ListboxItem, ListboxProps } from "../../solid-glass";
