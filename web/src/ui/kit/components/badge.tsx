// C1 · Badge — shadcn/ui `Badge` (radix-mira): a pill of one short status
// token, never a paragraph.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "secondary" \| "destructive" \| "outline" \| "success" \| "warning" \| "info" \| "ghost" | "default" | tint families from the theme |
// | label | string? | – | text; omit when `children` carries it |
// | icon | IconName? | – | leading glyph in the tint's ink |
// | children | JSX.Element? | – | richer content (counters, dots) |
// | onPress | () => void? | – | interactive badge (filters, remove chips) |
// | disabled | boolean? | false | only meaningful with `onPress` |
// | accessibilityLabel | string? | label | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | truncate | boolean? | false | one line, ellipsis: a badge wider than its
// |          |          |       | column shrinks instead of overflowing it |
//
// States: default · hover (when pressable) · disabled (dimmed, unfocusable) ·
// empty (`label`/`children` absent renders the outline only). TUI: one short
// row; the label is what tests read.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Icon, type IconName } from "../../icons";
import { alpha, color, radius, space, typeScale, weight } from "../tokens";
import { glassPrimary } from "./styles";

export type BadgeVariant =
  | "default"
  | "secondary"
  | "destructive"
  | "outline"
  | "success"
  | "warning"
  | "info"
  | "ghost";

/** A tint family's faces. The semantic hue lives in `face` and `border` — the
 * tint that *is* the meaning — while the glyph and the label both take
 * `color.foreground`.
 *
 * Painting the label in the hue failed 1.4.3 measured against its own tinted
 * face: light warning 2.46:1, success 2.77, info 3.38, destructive 3.85 (dark
 * info 3.83, destructive 3.78). The same faces with the foreground ink measure
 * 8.26–8.72 light and 7.19–7.73 dark. Colour is never the only channel here
 * either: a status badge always carries an icon and a word. */
const badgeTint = (variant: BadgeVariant): { face: string; ink: string; border: string } => {
  switch (variant) {
    case "secondary":
      return { face: color.secondary, ink: color.secondaryForeground, border: "transparent" };
    case "destructive":
      return { face: alpha(color.destructive, 0.14), ink: color.foreground, border: alpha(color.destructive, 0.3) };
    case "success":
      return { face: color.successTint, ink: color.foreground, border: alpha(color.success, 0.3) };
    case "warning":
      return { face: color.warningTint, ink: color.foreground, border: alpha(color.warning, 0.3) };
    case "info":
      return { face: color.infoTint, ink: color.foreground, border: alpha(color.info, 0.3) };
    case "outline":
      return { face: "transparent", ink: color.foreground, border: color.border };
    case "ghost":
      return { face: "transparent", ink: color.mutedForeground, border: "transparent" };
    case "default":
    default:
      return { face: color.primary, ink: color.primaryForeground, border: "transparent" };
  }
};

/** The glass finish of one badge kind: the ink's solid pane, clear glass, an
 * empty frame, or glass tinted the colour of its meaning (vendor
 * `[data-slot="badge"]` rules). */
const badgeFinish = (variant: BadgeVariant): StyleProp<ViewStyle> => {
  switch (variant) {
    case "default":
      return glassPrimary();
    case "secondary":
      return {
        backgroundColor: color.secondary,
        borderColor: color.glassEdge,
        boxShadow: `inset 0 1px 0 ${color.glassControlRim}, inset 0 0 0 1px ${color.glassEdge}`,
      };
    case "outline":
      return {
        backgroundColor: "transparent",
        borderColor: color.border,
        boxShadow: `inset 0 1px 0 ${color.glassControlRim}, inset 0 0 0 1px ${color.border}`,
      };
    case "destructive":
      return {
        boxShadow: `inset 0 1px 0 ${alpha(color.destructive, 0.28)}, inset 0 0 0 1px ${alpha(color.destructive, 0.16)}`,
      };
    case "success":
    case "warning":
    case "info": {
      const hue = variant === "success" ? color.success : variant === "warning" ? color.warning : color.info;
      return {
        boxShadow: `inset 0 1px 0 ${alpha(hue, 0.3)}, inset 0 0 0 1px ${alpha(hue, 0.24)}`,
      };
    }
    case "ghost":
    default:
      return { backgroundColor: "transparent", borderColor: "transparent" };
  }
};

export function Badge(props: {
  variant?: BadgeVariant;
  label?: string;
  icon?: IconName;
  children?: JSX.Element;
  onPress?: () => void;
  disabled?: boolean;
  accessibilityLabel?: string;
  testID?: string;
  truncate?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const variant = () => props.variant ?? "default";
  const tint = () => badgeTint(variant());
  const clickable = () => props.onPress !== undefined;
  return (
    <View
      testID={props.testID}
      disabled={props.disabled}
      onPress={props.disabled || !clickable() ? undefined : props.onPress}
      role={clickable() ? "button" : "text"}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      accessibilityState={{ disabled: props.disabled }}
      hoverStyle={clickable() && !props.disabled ? { backgroundColor: alpha(tint().face, 0.85) } : undefined}
      focusStyle={clickable() ? { borderColor: color.ring } : undefined}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "center",
          gap: space.xxs,
          height: 20,
          paddingHorizontal: space.sm,
          borderRadius: radius.pill,
          borderCurve: "continuous",
          backgroundColor: tint().face,
          borderWidth: 1,
          borderColor: tint().border,
          ...badgeFinish(variant()),
          ...(props.truncate === true ? { flexShrink: 1, minWidth: 0 } : null),
        },
        props.disabled ? { opacity: 0.5 } : null,
        props.style ?? null,
      ]}
    >
      {props.icon ? <Icon name={props.icon} size={11} tint={tint().ink} /> : null}
      {props.label ? (
        <Text
          style={{
            fontSize: typeScale.sm,
            fontWeight: weight.medium,
            color: tint().ink,
            ...(props.truncate === true
              ? { numberOfLines: 1, textOverflow: "ellipsis", flexShrink: 1, minWidth: 0 }
              : null),
          }}
        >
          {props.label}
        </Text>
      ) : null}
      {props.children}
    </View>
  );
}
