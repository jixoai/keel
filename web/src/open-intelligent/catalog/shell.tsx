// Catalog presentation helpers. These are Keel-owned (not upstream): the
// section headers, responsive cards, state rows and search rows that place the
// vendored demo sections inside Keel's Plugins route.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { platform, Text, View, windowSize } from "nsh";
import { Badge } from "../ui/primitives";
import { color, radius, space, typeScale, weight } from "../ui/tokens";
import { glassCard } from "../ui/styles";

/** The catalog is single-column below this width and on every terminal host:
 * the two-card row is a desktop reading shape, not a phone one. */
export const catalogIsNarrow = (): boolean =>
  platform.idiom === "terminal" || windowSize().width < 900;

export function SectionHeader(props: {
  title: string;
  description?: string;
  badge?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ flexDirection: "column", gap: 3 }, props.style ?? null]}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground }}>
          {props.title}
        </Text>
        {props.badge !== undefined ? <Badge variant="secondary" label={props.badge} /> : null}
      </View>
      {props.description !== undefined ? (
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, maxWidth: 760 }}>
          {props.description}
        </Text>
      ) : null}
    </View>
  );
}

export function DemoCard(props: {
  title: string;
  description?: string;
  children?: JSX.Element;
  wide?: boolean;
  badge?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      style={[
        {
          width: props.wide || catalogIsNarrow() ? "100%" : "48.5%",
          minWidth: props.wide || catalogIsNarrow() ? 0 : 340,
          flexDirection: "column",
          gap: space.lg,
          padding: space.xl,
          borderRadius: radius.lg,
          ...glassCard(),
        },
        props.style ?? null,
      ]}
    >
      <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
        <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: 2 }}>
          <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>
            {props.title}
          </Text>
          {props.description !== undefined ? (
            <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground, lineHeight: 16 }}>
              {props.description}
            </Text>
          ) : null}
        </View>
        {props.badge !== undefined ? <Badge variant="outline" label={props.badge} /> : null}
      </View>
      <View style={{ flexDirection: "column", gap: space.md }}>{props.children}</View>
    </View>
  );
}

export function StateRow(props: { children?: JSX.Element; label: string; style?: StyleProp<ViewStyle> }) {
  return (
    <View style={[{ flexDirection: "row", alignItems: "center", gap: space.md }, props.style ?? null]}>
      <Text style={{ width: catalogIsNarrow() ? 56 : 68, fontSize: typeScale["2xs"], color: color.mutedForeground, letterSpacing: 0.4 }}>
        {props.label.toUpperCase()}
      </Text>
      <View style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "center", flexWrap: "wrap", gap: space.sm }}>
        {props.children}
      </View>
    </View>
  );
}
