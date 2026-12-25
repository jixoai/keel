// IUI layout primitives: the small vocabulary the source markup composes with.
// In NSH these are TSX helpers over View/Text, reading the same tokens.
import type { ImageAsset, JSX, StyleProp, ViewStyle } from "nsh";
import { Image, Text, View } from "nsh";
import { alpha, color, lineHeight, radius, space, typeScale, weight } from "./tokens";
import { glassCard, glassStateFill } from "./styles";
import { Icon, type IconName } from "./icons";

export function Box(props: { children?: JSX.Element; gap?: number; padding?: number; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      style={[
        {
          flexDirection: "column",
          gap: props.gap ?? space.md,
          padding: props.padding,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

export function Row(props: {
  children?: JSX.Element;
  gap?: number;
  wrap?: boolean;
  align?: "start" | "center" | "end" | "stretch";
  justify?: "start" | "center" | "end" | "between";
  style?: StyleProp<ViewStyle>;
}) {
  const align = () => (props.align === "start" ? "flex-start" : props.align === "end" ? "flex-end" : props.align ?? "center");
  const justify = () =>
    props.justify === "center" ? "center" : props.justify === "end" ? "flex-end" : props.justify === "between" ? "space-between" : "flex-start";
  return (
    <View
      style={[
        {
          flexDirection: "row",
          alignItems: align(),
          justifyContent: justify(),
          flexWrap: props.wrap ? "wrap" : "nowrap",
          gap: props.gap ?? space.md,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

export function Grid(props: { children?: JSX.Element; columns?: number; gap?: number; style?: StyleProp<ViewStyle> }) {
  const cols = () => props.columns ?? 2;
  return (
    <View
      style={[
        {
          flexDirection: "row",
          flexWrap: "wrap",
          gap: props.gap ?? space.md,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

export function GridItem(props: { children?: JSX.Element; span?: number; style?: StyleProp<ViewStyle> }) {
  return (
    <View style={[{ flexBasis: `${100 / (props.span ?? 1)}%`, flexGrow: 1, minWidth: 0 }, props.style ?? null]}>
      {props.children}
    </View>
  );
}

export function Title(props: { children?: JSX.Element | string; level?: 1 | 2 | 3 | 4; style?: StyleProp<ViewStyle> }) {
  const size = () =>
    props.level === 1 ? typeScale["3xl"] : props.level === 2 ? typeScale["2xl"] : props.level === 3 ? typeScale.xl : typeScale.lg;
  return (
    <Text style={[{ fontSize: size(), fontWeight: weight.semibold, color: color.foreground, lineHeight: Math.round(size() * 1.25) }, props.style ?? null]}>
      {props.children}
    </Text>
  );
}

export function BodyText(props: { children?: JSX.Element | string; size?: "sm" | "base" | "lg"; muted?: boolean; style?: StyleProp<ViewStyle> }) {
  const size = () => (props.size === "sm" ? typeScale.sm : props.size === "lg" ? typeScale.lg : typeScale.base);
  return (
    <Text
      style={[
        {
          fontSize: size(),
          lineHeight: Math.round(size() * lineHeight.normal),
          color: props.muted ? color.mutedForeground : color.foreground,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </Text>
  );
}

export function Spacer() {
  return <View style={{ flex: 1 }} />;
}

export function Divider(props: { vertical?: boolean; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      style={[
        props.vertical ? { width: 1, alignSelf: "stretch", backgroundColor: color.border } : { height: 1, alignSelf: "stretch", backgroundColor: color.border },
        props.style ?? null,
      ]}
    />
  );
}

export function Link(props: { children?: JSX.Element | string; href?: string; icon?: IconName; style?: StyleProp<ViewStyle> }) {
  return (
    <View role="link" style={[{ flexDirection: "row", alignItems: "center", gap: space.xs }, props.style ?? null]}>
      <Text style={{ fontSize: typeScale.base, color: color.link, textDecorationLine: "underline" }}>{props.children}</Text>
      {props.icon !== undefined ? <Icon name={props.icon} size={12} tint={color.link} /> : null}
    </View>
  );
}

export function List(props: { children?: JSX.Element; style?: StyleProp<ViewStyle> }) {
  return <View style={[{ flexDirection: "column", gap: 1 }, props.style ?? null]}>{props.children}</View>;
}

export function ListItem(props: { children?: JSX.Element; icon?: IconName; onPress?: () => void; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      role={props.onPress !== undefined ? "button" : undefined}
      onPress={props.onPress}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          paddingVertical: space.sm,
          paddingHorizontal: space.sm,
          borderRadius: radius.sm,
        },
        props.style ?? null,
      ]}
      hoverStyle={props.onPress !== undefined ? { backgroundColor: color.hover } : undefined}
    >
      {props.icon !== undefined ? <Icon name={props.icon} size={14} tint={color.mutedForeground} /> : null}
      <Text style={{ flex: 1, fontSize: typeScale.base, color: color.foreground }}>{props.children}</Text>
    </View>
  );
}

export function MediaImage(props: { src: string | ImageAsset; width?: number; height?: number; radius?: number; style?: StyleProp<ViewStyle> }) {
  return (
    <Image
      src={props.src}
      style={[
        {
          width: props.width ?? "100%",
          height: props.height ?? 120,
          borderRadius: props.radius ?? radius.md,
        },
        props.style ?? null,
      ]}
    />
  );
}

export function Surface(props: { children?: JSX.Element; style?: StyleProp<ViewStyle> }) {
  return <View style={[{ borderRadius: radius.lg, padding: space.lg, ...glassCard() }, props.style ?? null]}>{props.children}</View>;
}

export function Inset(props: { children?: JSX.Element; style?: StyleProp<ViewStyle> }) {
  return <View style={[{ borderRadius: radius.md, padding: space.md, ...glassStateFill() }, props.style ?? null]}>{props.children}</View>;
}
