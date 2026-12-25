// C1 · Kbd — issue #528 S3 B1: Solid Glass `Kbd` behind a thin Keel adapter.
//
// sg's keycap (clear-glass control, 11pt muted label) is the face. Keel keeps
// the legacy combination vocabulary: `keys` composes one sg keycap per key with
// a plain `+` text separator (layout/text only), `label` becomes a single cap,
// and the outer no-paint row carries `testID`, `accessibilityLabel` (default
// "⌘+K" joined like before) and the `keyboardkey` role. `style` is caller-owned
// layout. `children` (custom content) renders after the caps.
//
// Deleted: `KbdCap` and its Keel control paint (no product callers; the gallery
// composite-child entry was removed in this batch).
import type { JSX, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Kbd as GlassKbd, text } from "../../solid-glass";
import { space, typeScale } from "../tokens";

export function Kbd(props: {
  keys?: string[];
  label?: string;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: ViewStyle;
}) {
  const keys = () => props.keys ?? (props.label !== undefined ? [props.label] : []);
  return (
    <View
      testID={props.testID}
      role="keyboardkey"
      accessibilityLabel={props.accessibilityLabel ?? keys().join("+")}
      style={[
        { flexDirection: "row", alignItems: "center", gap: space.xxs, pointerEvents: "none" },
        props.style ?? null,
      ]}
    >
      {keys().map((key, index) => (
        <>
          {index > 0 ? <Text style={{ fontSize: typeScale.xs, color: text.muted() }}>+</Text> : null}
          <GlassKbd label={key} />
        </>
      ))}
      {props.children}
    </View>
  );
}
