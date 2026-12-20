// C3 · Card — issue #528 S3 B1: Solid Glass `Card`/`CardHeader`/`CardTitle`/
// `CardDescription`/`CardContent`/`CardFooter` behind thin Keel adapters.
//
// The pane, its 12pt gap and 16pt vertical padding, the header rail and the
// footer row are the pinned Solid Glass components as-is. Keel keeps only the
// legacy call-site vocabulary:
//
// - `Card`: `children`, `selected`, `onPress`, `accessibilityLabel`, `testID`
//   and a caller-owned layout `style` pass through. `size` (the old
//   `"sm"`/`"default"` padding switch), `hoverStyle`, `activeStyle`,
//   `focusStyle` and `focusable` are deleted; sg owns the interactive face
//   (`onPress` adds its own active/focus states) and the padding. Call sites
//   dropped `size="sm"` in this batch; the accepted padding/radius delta is
//   recorded in the change docs.
// - `CardHeader`: `title`/`description` become sg `CardTitle`/
//   `CardDescription`, `leading` is content before the heading column,
//   `action` is sg's trailing slot, `children` is richer heading content.
//   `titleTestID` maps to sg `CardTitle`'s native testID; `headingTestID` and
//   the header `testID` are carried by a no-paint `View` wrapper (layout only,
//   no colour/surface/geometry), because sg's `CardHeader` exposes no testID.
// - `CardContent`/`CardFooter` carry their `testID` the same way (no-paint
//   wrapper); sg's parts expose no testID. `CardFooter` maps the legacy
//   left-aligned row to sg's native `justify` (default `"start"`), and the
//   caller's layout style is forwarded.
//
// Deleted: the Keel `glassCard` paint, the 20px gap/24px padding and the
// `CardSize` type (no sg size; `CardSize` is removed from the gallery's
// excluded-export table in this batch).
import type { JSX, ViewStyle } from "nsh";
import { View } from "nsh";
import {
  Card as GlassCard,
  CardContent as GlassCardContent,
  CardDescription as GlassCardDescription,
  CardFooter as GlassCardFooter,
  CardHeader as GlassCardHeader,
  CardTitle as GlassCardTitle,
} from "../../solid-glass";
import { space } from "../tokens";

export function Card(props: {
  children?: JSX.Element;
  selected?: boolean;
  onPress?: () => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: ViewStyle;
}) {
  return (
    <GlassCard
      testID={props.testID}
      selected={props.selected}
      onPress={props.onPress}
      accessibilityLabel={props.accessibilityLabel}
      style={props.style}
    >
      {props.children}
    </GlassCard>
  );
}

export function CardHeader(props: {
  leading?: JSX.Element;
  title?: string;
  description?: string;
  action?: JSX.Element;
  children?: JSX.Element;
  testID?: string;
  headingTestID?: string;
  titleTestID?: string;
  style?: ViewStyle;
}) {
  const heading = () => (
    <View
      testID={props.headingTestID}
      style={{ flexDirection: "column", gap: space.xxs, flex: 1, minWidth: 0 }}
    >
      <If when={props.title !== undefined}>
        <GlassCardTitle testID={props.titleTestID}>{props.title ?? ""}</GlassCardTitle>
      </If>
      <If when={props.description !== undefined}>
        <GlassCardDescription>{props.description ?? ""}</GlassCardDescription>
      </If>
      {props.children}
    </View>
  );
  const header = (
    <GlassCardHeader action={props.action} style={props.style}>
      <View
        style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md, flex: 1, minWidth: 0 }}
      >
        {props.leading ?? null}
        {heading()}
      </View>
    </GlassCardHeader>
  );
  return (
    <If when={props.testID !== undefined} else={header}>
      <View testID={props.testID}>{header}</View>
    </If>
  );
}

export function CardContent(props: { children?: JSX.Element; testID?: string; style?: ViewStyle }) {
  const content = <GlassCardContent style={props.style}>{props.children}</GlassCardContent>;
  return (
    <If when={props.testID !== undefined} else={content}>
      <View testID={props.testID}>{content}</View>
    </If>
  );
}

export function CardFooter(props: {
  children?: JSX.Element;
  justify?: "start" | "center" | "end";
  testID?: string;
  style?: ViewStyle;
}) {
  const footer = (
    <GlassCardFooter justify={props.justify ?? "start"} style={props.style}>
      {props.children}
    </GlassCardFooter>
  );
  return (
    <If when={props.testID !== undefined} else={footer}>
      <View testID={props.testID}>{footer}</View>
    </If>
  );
}
