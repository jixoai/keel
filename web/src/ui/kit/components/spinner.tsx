// C1 · Spinner — issue #528 S3 B1: Solid Glass `Spinner` behind a thin Keel
// adapter.
//
// sg's ring (13/17/22 boxes, border track + tinted lit quadrant) is the face.
// Keel keeps its numeric `size` vocabulary:
// - `size` ≤ 13 → `sm` (13), ≤ 17 → `md` (17), else `lg` (22); the legacy
//   default 16 is `md` (17). Product 14/16 become 17 and 12 becomes 13: the
//   accepted visual delta is recorded in the change docs.
// - `tint`, `accessibilityLabel` (the legacy Chinese default "加载中" is
//   preserved), `testID` and the native `decorative` flag are forwarded.
//
// Deleted: the Keel ring paint (border colours and animation).
import type { ViewStyle } from "nsh";
import { Spinner as GlassSpinner, type ControlSize } from "../../solid-glass";

export type SpinnerSize = number | ControlSize;

const glassSize = (size: SpinnerSize | undefined): ControlSize => {
  if (size === "sm" || size === "md" || size === "lg") return size;
  if (size === undefined) return "md";
  return size <= 13 ? "sm" : size <= 17 ? "md" : "lg";
};

export function Spinner(props: {
  size?: SpinnerSize;
  tint?: string;
  accessibilityLabel?: string;
  decorative?: boolean;
  testID?: string;
  style?: ViewStyle;
}) {
  return (
    <GlassSpinner
      size={glassSize(props.size)}
      tint={props.tint}
      accessibilityLabel={props.accessibilityLabel ?? "加载中"}
      decorative={props.decorative}
      testID={props.testID}
      style={props.style}
    />
  );
}
