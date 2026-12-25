// C2 · NumberInput — issue #528 S3 B2: Solid Glass `NumberInput`
// (`GlassNumberInput`), direct re-export.
//
// Audit found 0 product kit call sites (only the gallery and the P1 harness);
// this supersedes the S3-S2A "retained" status recorded for the component.
//
// Legacy API dropped (no product callers; gallery/harness migrated to sg's
// own props): `defaultValue` (sg is controlled: value: number | null),
// `steps` pair/split (sg has one framed pair layout), `size`/`height`
// (sg fixed 36pt frame), `placeholder`, `invalid`/`readOnly`, `prefix`/`suffix`,
// `onSubmit`/`onFocus`/`onBlur`, `onValueChange` (sg `onChange(number | null)`),
// `accessibilityLabel` (sg `label: string`, required), `testID` (sg exposes
// none; harness selectors use the accessible name).
//
// Deleted: the Keel well paint, step-button faces/states, invalid/focus rings
// and the numeric inputStyle.
export { NumberInput } from "../../solid-glass";
