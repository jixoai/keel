// C2 · PasswordInput — issue #528 S3 retained migration: Solid Glass
// `PasswordInput` (sg-v2.2.0 `kit/consumer.tsx`, issue #135), direct re-export.
//
// sg's contract: `PasswordInput({ value: string, onChange: (value: string) =>
// void, placeholder?, disabled?, error?, invalid?, size?: "sm"|"md",
// labels?: { reveal?, hide? }, accessibilityLabel?, testID?, style? })` — the
// kit `Input` masked, with an eye / eye-off `IconButton` in its trailing slot
// (`${testID}-reveal`, label flips between showcase/hide, `selected` while
// revealed) and its own error line under the field. The revealed state is
// sg's internal uncontrolled state; `value`/`onChange` are controlled.
//
// Deleted with the Keel implementation (alpha zero-compat, no facade):
// - `PasswordInputToggle` and its context; the reveal control is sg's;
// - Keel props with no sg counterpart: uncontrolled `defaultValue`, controlled
//   `visible`/`defaultVisible`/`onVisibleChange`, `onValueChange` (sg onChange),
//   `onSubmit`, `autoComplete` (codesite passes `current-password` today only
//   through this wrapper; 0 product call sites), `maxLength`, `readonly`,
//   `autoFocus`, `children` trailing replacement, `size` `default`/`lg`/`field`
//   ladder, `height`, `inputTestID`/`toggleTestID` (sg `testID` + `-reveal`),
//   `accessibilityLabel` fallback to placeholder (sg forwards the prop as-is);
// - the Keel InputGroup frame/addon/eye paint and the per-call-site styles.
// No product call sites existed (0 sites; kit harness/gallery/preview only).
export { PasswordInput } from "../../solid-glass";
export type { PasswordInputLabels, PasswordInputProps } from "../../solid-glass";
