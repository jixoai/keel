// C2 · Segmented — issue #528 S3 B3: Solid Glass `Segmented` (data API)
// re-exported from the pinned `sg-v2.13.0`, consumed as-is.
//
// sg's contract: `Segmented({ items: NavItem[], value, onChange(id),
// accessibilityLabel?, testID?, style? })` — a single-choice set in its
// 12pt glass well (3pt inset, 9pt pane). Since `sg-v2.9.4` the parts are
// `nsh/base` `RadioGroup`/`Radio` (segmented radio semantics, upstream #33):
// the root is `role="radiogroup"` named by `accessibilityLabel`, each segment
// is `role="radio"` named by its visible label with `checked` for
// `value === id` and `disabled` forwarded. Keyboard is the base contract:
// Tab enters at the checked segment (else the first enabled), Left/Right move
// and check (wrapping, skipping disabled), Space checks the focused segment;
// no Home/End roving. Each `NavItem` is
// `{ id, label, icon?, count?: number, disabled?, testID? }`. Look is
// unchanged: one 30pt segment, clear-glass `selected()` pane per checked
// segment (the base Radio draws no travelling spring indicator), 13pt label,
// 11pt count, 12pt well.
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
