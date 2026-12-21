// C2 · Textarea — issue #528 S3 B2: Solid Glass `Textarea`, direct re-export.
//
// The glass field frame, rows/height/autoGrow/maxHeight geometry, invalid
// edge, disabled dimming and the native multiline behavior are the pinned sg
// component as-is. Legacy props map directly (all product call sites use
// value/placeholder/rows/maxLength/invalid/disabled/onChange/a11y/testID; two
// sites that omitted `rows` got the explicit legacy default `rows={3}` during
// migration because sg's default is 4 rows).
//
// Deleted: the Keel field frame paint (glassField, minHeight formula, token
// text/placeholder/caret/selection, hover/focus/invalid rings).
export { Textarea } from "../../solid-glass";
