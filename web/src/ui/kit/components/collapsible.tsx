// C3 · Collapsible — issue #528 S3 B3: Solid Glass `Collapsible`
// re-exported from the pinned `sg-v1.11.1`, consumed as-is.
//
// sg's contract: `Collapsible({ open, onOpenChange(open), title,
// description?, icon?, disabled?, reveal?, children?, accessibilityLabel?,
// testID?, style? })` — one glass disclosure row (title + optional
// description, optional leading icon, rotating chevron) over a content
// region the core animates from zero height; the content stays mounted.
//
// Deleted: `CollapsibleTrigger` and the old header/panel paint
// (`glassStateFill`, `focusRing`, `disabledOpacity`, `radius`, `space`,
// `typeScale`, `weight`, chevron convention, the 32/44pt trigger height).
// Call sites moved the trigger's label/icon into `title`/`icon`, used
// `onOpenChange` for the toggle, and pass the former `content` as
// `children`; custom trigger rows (the transcript's running spinner, tone
// chip, args preview and duration; the tool-family count Badge) collapse to
// sg's title/description/icon contract — the status text remains in the
// title, the decorations are accepted deltas.
export { Collapsible } from "../../solid-glass";
export type { CollapsibleProps } from "../../solid-glass";
