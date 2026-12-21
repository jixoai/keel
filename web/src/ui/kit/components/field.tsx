// C2 · Field — issue #528 S3 B2: Solid Glass `FormField` behind a thin Keel
// adapter (NOT sg `Field`/`GlassField`).
//
// Legacy API → sg FormField mapping:
// - label / required / hint / error / disabled / children / testID / style →
//   sg props as-is (sg renders the label row, hint and the error row).
// - `orientation` is removed: sg FormField is column-only. The 2 product call
//   sites (`settings.tsx:870`, `settings-devices.tsx:706`) migrated to
//   standalone sg `Switch` rows whose own row already places label/detail
//   beside the control.
// - `accessibilityLabel` is removed: sg FormField has no group-label prop and
//   no product `Field` call site passed it (audited).
//
// `FieldGroup` has no sg counterpart and stays a gap-only layout wrapper (no
// colour, surface, ink, border, radius, shadow or typography of its own).
//
// Deleted: the Keel label/error paint (destructive glyph + ink, hint text
// style, manual 6px stack gap).
import type { JSX, ViewStyle } from "nsh";
import { View } from "nsh";
import { FormField as GlassFormField } from "../../solid-glass";
import { space } from "../tokens";

export function Field(props: {
  label?: string;
  hint?: string;
  error?: string;
  required?: boolean;
  disabled?: boolean;
  children?: JSX.Element;
  testID?: string;
  style?: ViewStyle;
}) {
  return (
    <GlassFormField
      label={props.label}
      required={props.required}
      hint={props.hint}
      error={props.error}
      disabled={props.disabled}
      testID={props.testID}
      style={props.style}
    >
      {props.children}
    </GlassFormField>
  );
}

/** A stack of `Field`s: a gap-only layout wrapper (no sg counterpart). */
export function FieldGroup(props: { children?: JSX.Element; style?: ViewStyle; testID?: string }) {
  return (
    <View testID={props.testID} style={[{ flexDirection: "column", gap: space.lg }, props.style ?? null]}>
      {props.children}
    </View>
  );
}
