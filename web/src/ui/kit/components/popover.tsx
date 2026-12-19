// C4 · Popover — slice 2A: re-exported from Solid Glass (issue #519).
//
// Solid Glass's Popover keeps the trigger + content shape but reports
// `onOpenChange(open: boolean)` instead of the old `{ open, reason }` event and
// omits `width` / `closeOnEscape` / `closeOnPressOutside` (the native popup's
// defaults apply). The kit had zero product call sites; the gallery's
// placement variants and the overlay harness were moved to sg's API.
export { Popover } from "../../solid-glass";
