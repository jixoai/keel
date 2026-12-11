// C3 · Card — shadcn/ui `Card` (+ Header / Title / Description / Content /
// Footer): the one container every surface uses, so padding and borders do not
// drift per screen.
//
// Props — Card
// | prop | type | default | notes |
// |---|---|---|---|
// | size | "default" \| "sm" | "default" | sm drops the padding one step |
// | children | JSX.Element? | – | Header / Content / Footer |
// | accessibilityLabel | string? | – | what screen readers call the group |
// | testID | string? | – | `id:` selector for tests |
// | hoverStyle / activeStyle / focusStyle | StyleProp<ViewStyle>? | – | pointer / press / keyboard feedback |
// | onPress | () => void? | – | makes the card a real button (role + focusability) |
// | focusable | boolean? | – | keyboard focus without a press action (absent keeps the runtime default) |
// | style | StyleProp<ViewStyle>? | – | overrides |
//
// Props — CardHeader
// | prop | type | default | notes |
// |---|---|---|---|
// | leading | JSX.Element? | – | a mark before the heading column (a provider logo) |
// | title | string? | – | the card's title |
// | description | string? | – | muted line under the title |
// | action | JSX.Element? | – | trailing control (a menu, a button) |
// | children | JSX.Element? | – | richer content |
// | headingTestID | string? | – | `id:` selector for the title/column (layout tests) |
// | titleTestID | string? | – | `id:` selector for the title line (layout tests) |
//
// Props — CardContent / CardFooter: `children` + `style`. `CardFooter` is a row.
//
// States: default · with action · with description · footer-less. TUI: a bordered
// block whose title/description/content render as text rows.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { color, lineHeight, radius, space, typeScale, useMotion, weight } from "../tokens";
import { glassCard } from "./styles";

export type CardSize = "default" | "sm";

export function Card(props: {
  size?: CardSize;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  hoverStyle?: StyleProp<ViewStyle>;
  activeStyle?: StyleProp<ViewStyle>;
  focusStyle?: StyleProp<ViewStyle>;
  onPress?: () => void;
  focusable?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const pad = () => (props.size === "sm" ? space.lg : space.xl);
  const feedback = useMotion();
  const interactive = () =>
    props.onPress !== undefined ||
    props.hoverStyle !== undefined ||
    props.activeStyle !== undefined ||
    props.focusStyle !== undefined ||
    props.focusable === true;
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      role={props.onPress !== undefined ? "button" : undefined}
      // Only an interactive card declares focusability: a plain container must
      // keep the runtime's default, not an explicit `false`.
      focusable={props.focusable ?? (props.onPress !== undefined ? true : undefined)}
      onPress={props.onPress}
      hoverStyle={props.hoverStyle}
      activeStyle={props.activeStyle}
      focusStyle={props.focusStyle}
      style={[
        {
          flexDirection: "column",
          gap: props.size === "sm" ? space.md : space.lg,
          padding: pad(),
          borderRadius: radius.lg,
          borderCurve: "continuous",
          ...glassCard(),
          overflow: "hidden",
        },
        // A glass card animates opacity only. Its paint carries a
        // `backdrop-filter`; a transform transition would re-rasterize the
        // blurred backdrop on every frame, so a caller's transform face (if
        // any) applies at once and colour/opacity carries the feedback.
        interactive() ? feedback.transition("opacity") : null,
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

export function CardHeader(props: {
  leading?: JSX.Element;
  title?: string;
  description?: string;
  action?: JSX.Element;
  children?: JSX.Element;
  testID?: string;
  /** `id:` selector for the title/description column (layout tests). */
  headingTestID?: string;
  /** `id:` selector for the title line (layout tests). */
  titleTestID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID}
      style={[
        { flexDirection: "row", alignItems: "flex-start", justifyContent: "space-between", gap: space.md },
        props.style ?? null,
      ]}
    >
      <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md, flex: 1, minWidth: 0 }}>
        {props.leading ?? null}
        <View testID={props.headingTestID} style={{ flexDirection: "column", gap: space.xxs, flex: 1, minWidth: 0 }}>
          {props.title !== undefined ? (
            <Text
              testID={props.titleTestID}
              style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.cardForeground }}
            >
              {props.title}
            </Text>
          ) : null}
          {props.description !== undefined ? (
            // The description is prose that wraps: 1.5, not the host's ~1.25.
            <Text
              style={{
                fontSize: typeScale.sm,
                lineHeight: Math.round(typeScale.sm * lineHeight.normal),
                color: color.mutedForeground,
              }}
            >
              {props.description}
            </Text>
          ) : null}
          {props.children}
        </View>
      </View>
      {props.action}
    </View>
  );
}

export function CardContent(props: { children?: JSX.Element; testID?: string; style?: StyleProp<ViewStyle> }) {
  return (
    <View testID={props.testID} style={[{ flexDirection: "column", gap: space.md }, props.style ?? null]}>
      {props.children}
    </View>
  );
}

export function CardFooter(props: { children?: JSX.Element; testID?: string; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      testID={props.testID}
      style={[{ flexDirection: "row", alignItems: "center", gap: space.md }, props.style ?? null]}
    >
      {props.children}
    </View>
  );
}
