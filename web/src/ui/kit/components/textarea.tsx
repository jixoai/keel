// C2 · Textarea — issue #528 S3 B2: Solid Glass `Textarea`, direct re-export.
//
// The glass field frame, rows/height/autoGrow/maxHeight geometry, invalid
// edge, disabled dimming and the native multiline behavior are the pinned sg
// component as-is. Legacy props map directly (most product call sites pass
// explicit `rows`; two sites — `work-navigation.tsx` project description and
// `surfaces/speech/index.tsx` TTS text — omitted `rows`: Keel's old default was
// 3 rows, sg's default is 4. That 3→4 height delta is accepted and recorded in
// the B2 evidence residuals rather than forcing a local override prop).
//
// Deleted: the Keel field frame paint (glassField, minHeight formula, token
// text/placeholder/caret/selection, hover/focus/invalid rings).
export { Textarea } from "../../solid-glass";
