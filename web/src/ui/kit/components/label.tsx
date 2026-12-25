// C2 · Label — issue #528 S3 B1: Solid Glass `Label` behind a thin Keel
// adapter.
//
// sg's row (12.5pt medium name, destructive ink on error, `*` after a required
// field) is the face. Keel keeps its vocabulary: `label` → sg `text`,
// `invalid` → sg `error`, `required`/`disabled`/`children` pass through.
// sg's `Label` exposes no `testID`; when one is passed the adapter wraps it in a
// layout-only `View` (no paint). `style` is caller-owned layout (sg's Label
// style is a row ViewStyle, not the old text style).
//
// Deleted: the Keel text paint (type/ink/required marker colour) and the
// dedicated accessible name: the visible text is the name now (the label text
// and the old accessibilityLabel were the same string). `Field` keeps calling
// this adapter with the same props (B2 migrates it).
import type { JSX, ViewStyle } from "nsh";
import { View } from "nsh";
import { Label as GlassLabel } from "../../solid-glass";

export function Label(props: {
  label?: string;
  required?: boolean;
  disabled?: boolean;
  invalid?: boolean;
  children?: JSX.Element;
  testID?: string;
  style?: ViewStyle;
}) {
  const label = (
    <GlassLabel
      text={props.label}
      required={props.required}
      disabled={props.disabled}
      error={props.invalid}
      style={props.style}
    >
      {props.children}
    </GlassLabel>
  );
  return (
    <If when={props.testID !== undefined} else={label}>
      <View testID={props.testID}>{label}</View>
    </If>
  );
}
