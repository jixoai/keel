// C2 · Textarea — issue #528 S3 B2: Solid Glass `Textarea`, direct re-export.
//
// The glass field frame, rows/height/autoGrow/maxHeight geometry, invalid
// edge, disabled dimming and the native multiline behavior are the pinned sg
// component as-is. Legacy props map directly. Most product call sites pass
// explicit `rows`. One site — `work-navigation.tsx` project description —
// omitted `rows` and now passes `rows={3}` explicitly to keep the legacy 3-row
// height. `surfaces/speech/index.tsx` TTS text still omits `rows`: Keel's old
// default was 3 rows and sg's default is 4, so that one site accepts the 3→4
// height delta (recorded in the B2 evidence residuals) rather than adding a
// local override prop.
//
// Deleted: the Keel field frame paint (glassField, minHeight formula, token
// text/placeholder/caret/selection, hover/focus/invalid rings).
export { Textarea } from "../../solid-glass";
