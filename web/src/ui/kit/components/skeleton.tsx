// C1 · Skeleton — issue #528 S3 B1: Solid Glass `Skeleton` behind a thin Keel
// adapter.
//
// Two behaviours need the adapter; the box itself is sg's pulse placeholder:
// - `lines > 1` composes N sg `Skeleton`s in a gap-only layout wrapper (the
//   last line keeps the legacy 80% width; an explicit `width` applies to the
//   other lines).
// - sg hides its skeletons from assistive tech; the product's 59
//   `accessibilityLabel` call sites (and the old default "加载中") still need a
//   name. The wrapper carries `accessibilityLabel` + `testID` only - no paint,
//   no geometry of its own (`width`/`height`/`radius` stay sg props).
//
// Deleted: the Keel pulse paint (glass inner/edge shadows, dynamic radius) and
// its `height: 12`/`radius: 8` defaults; sg's own 12pt height and 6pt radius
// now apply when a caller does not override them (accepted default delta).
import { View, type StyleProp, type ViewStyle } from "nsh";
import { Skeleton as GlassSkeleton } from "../../solid-glass";
import { space } from "../tokens";

export function Skeleton(props: {
  width?: number | `${number}%`;
  height?: number;
  radius?: number;
  lines?: number;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const lines = () => Math.max(1, props.lines ?? 1);
  const widthFor = (index: number) =>
    index === lines() - 1 && lines() > 1 ? "80%" : (props.width ?? "100%");
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel ?? "加载中"}
      style={[{ flexDirection: "column", gap: space.sm, alignSelf: "stretch" }, props.style ?? null]}
    >
      {Array.from({ length: lines() }, (_, index) => (
        <GlassSkeleton width={widthFor(index)} height={props.height} radius={props.radius} />
      ))}
    </View>
  );
}
