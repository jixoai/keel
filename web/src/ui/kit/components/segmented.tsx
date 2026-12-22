// C2 · Segmented — issue #528 S3 B3: Solid Glass `Segmented` (data API)
// re-exported from the pinned `sg-v1.11.1`, consumed as-is.
//
// sg's contract: `Segmented({ items: NavItem[], value, onChange(id),
// accessibilityLabel?, testID?, style? })` — the same spring-driven tab list
// in its well (12pt track, 3pt inset, 9pt pane). Each `NavItem` is
// `{ id, label, icon?, count?: number, disabled?, testID? }`.
//
// Legacy API → sg Segmented deltas (all call sites migrated): `onSelect` →
// `onChange`; `count` string → numeric `count`; the tray/option
// `size`/`height`/`fullWidth`/`itemAccessibilityPrefix` and the per-item
// `accessibilityLabel` are removed (sg has one 36pt tray, no touch-height
// override and no per-item a11y label — the visible label is the accessible
// name). The old tray/indicator paint (`controlFieldHeight`,
// `controlRadius`, `controlPadding`, `glassState`, inset track edge) is
// deleted; call sites no longer need the generic parameter (sg's `value` and
// `onChange` are `string`; call sites cast in the handler).
export { Segmented } from "../../solid-glass";
export type { SegmentedProps } from "../../solid-glass";
