// C3 · Item — issue #528 S3 retained migration: Solid Glass `Item` /
// `ItemGroup` / `ItemSeparator` (sg-v2.2.0 `kit/consumer.tsx`, issue #135),
// direct re-export.
//
// sg's contract:
// - `Item({ title: string, description?, leading?, trailing?, icon?: IconName,
//   selected?, disabled?, onPress?, accessibilityLabel?, testID?, style? })` —
//   a pressable row `role="button"` (`accessibilityLabel ?? title`,
//   `accessibilityState.selected/disabled`, 44pt minHeight, selected pane +
//   hover/press/focus ring, disabled dims once and refuses presses); the icon
//   tile is a 28pt glass mark, `leading` replaces it, `trailing` occupies the
//   end slot.
// - `ItemGroup({ title?, children?, style?, testID? })` — a column with an
//   optional muted `role="header"` heading (`role="group"`).
// - `ItemSeparator({ style?, testID? })` — a hairline border row.
//
// Deleted with the Keel implementation (alpha zero-compat, no facade):
// - the compound family `ItemMedia`, `ItemContent`, `ItemTitle`,
//   `ItemDescription`, `ItemActions`, `ItemHeader`, `ItemFooter` and their
//   props/types (`ItemMediaProps` etc.) — sg expresses the row as data props
//   (`title`/`description`/`leading`/`trailing`/`icon`) and `ItemGroup.title`;
// - Keel `variant` (`default`/`outline`/`muted`), `size` (`default`/`sm`),
//   `selectable`, `ItemVariant`/`ItemSize`/`ItemMediaVariant`, the `role="list"`
//   / `li` semantics and the Keel row/media/separator paint.
// No product call sites existed (0 sites; kit harness/gallery/preview only).
export { Item, ItemGroup, ItemSeparator } from "../../solid-glass";
export type { ItemGroupProps, ItemProps, ItemSeparatorProps } from "../../solid-glass";
