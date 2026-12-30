// C3 · Collapsible — issue #528 S3 B3: Solid Glass `Collapsible`
// re-exported from the pinned `sg-v2.13.0`, consumed as-is.
//
// sg's contract: `Collapsible({ open, onOpenChange(open), title,
// description?, icon?, disabled?, reveal?, children?, variant?, accessibilityLabel?,
// testID?, style? })` — one glass disclosure row (title + optional
// description, optional leading icon, rotating chevron) over a content
// region the core animates from zero height; the content stays mounted.
//
// `variant` (sg-v2.11.0, additive optional, default `"framed"`):
// `"framed"` draws one `panel()` face with the row inset 6 pt at
// `concentric(R.card, 6)` = 8 and the icon tile at 7; `"bare"` draws no
// root panel, padding or ring, and the row takes `R.control` = 11 — for
// embedding in a caller's `Card`/dialog that already provides the outer
// face. Keel's 4 Card-hosted settings call sites pass `variant="bare"`;
// `ModelMetadataDialog`'s FieldGroup keeps the default `framed` (the dialog
// supplies no outer card face). `CollapsibleVariant` is exported by the
// upstream barrel (`export * from "./kit/navigation"`).
//
// testID contract: sg puts `testID` on the **whole disclosure panel**, not on
// the trigger. The trigger is an inner `role="button"` View whose accessible
// name is `accessibilityLabel ?? title`; tests press it by that label
// (`label:高级`), not by the panel's testID (pressing the panel does not
// toggle). Keel call sites keep their old testIDs on the panel for layout /
// presence assertions.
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
export type { CollapsibleProps, CollapsibleVariant } from "../../solid-glass";
