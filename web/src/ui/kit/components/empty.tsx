// C4 · Empty — issue #528 S3 B1: Solid Glass `Empty` behind a thin Keel
// adapter (TA, not a direct re-export).
//
// Why an adapter: the pinned sg `Empty` has no `accessibilityLabel` prop, while
// 48 product call sites pass one; dropping it would silently remove the
// region's accessible name. The adapter renders the sg component unchanged and
// carries the label (and the caller's legacy `testID`) on a no-paint layout
// wrapper: no colour, surface, ink, radius, shadow, typography or geometry of
// its own.
//
// Call-site vocabulary (migrated in this batch from the deleted compound parts)
// - `icon` → sg's 44pt mark (mapped through `glassIconName`); sg draws its own
//   muted disc. The old `EmptyMedia tone="brand"|"danger"` has no sg
//   counterpart: every empty state now uses sg's muted disc (accepted delta,
//   recorded in the change docs).
// - `title` (required by sg) / `description` → sg's text slots.
// - `action` → sg's bottom action row; pass a fragment for several actions or
//   a layout-only `View` when the group needs wrapping.
// - `children` → content between description and action (request ids,
//   technical detail, samples).
// - `accessibilityLabel` and `testID` → the no-paint wrapper.
// - `style` is caller-owned placement (layout only) on the wrapper.
//
// Deleted: `EmptyMedia` / `EmptyTitle` / `EmptyDescription` / `EmptyContent`
// and the Keel control-disc paint.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { View } from "nsh";
import { Empty as GlassEmpty } from "../../solid-glass";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";

export function Empty(props: {
  icon?: IconName;
  title?: string;
  description?: string | null;
  action?: JSX.Element | null;
  children?: JSX.Element | null;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      style={props.style}
    >
      <GlassEmpty
        icon={props.icon ? glassIconName(props.icon) : "inbox"}
        title={props.title ?? ""}
        description={props.description ?? undefined}
        action={props.action ?? undefined}
      >
        {props.children}
      </GlassEmpty>
    </View>
  );
}
