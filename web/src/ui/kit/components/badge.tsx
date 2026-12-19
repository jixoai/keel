// C1 · Badge — slice 2B-1: a thin compatibility facade over Solid Glass's
// `Badge` (issue #519, change keel-ui-sg-migration-slice2). Keel keeps its
// `variant`/`onPress`/`icon`/`truncate` contract and 47 call sites; the old
// tint/finish tables are deleted and the pill, tone surface and layout come
// from `sg.Badge`.
//
// Props (unchanged public contract)
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "secondary" \| "destructive" \| "outline" \| "success" \| "warning" \| "info" \| "ghost" | "default" | mapped to sg tones; `info`/`ghost` have no sg tone and keep the kit's tint/ink as recorded fallbacks |
// | label | string? | – | text; omit when `children` carries it |
// | icon | IconName? | – | leading glyph in the variant's ink; Keel-only names fall back to Keel's `Icon` |
// | children | JSX.Element? | – | richer content (counters, dots) |
// | onPress | () => void? | – | interactive badge; sg's Badge is not pressable, so the facade wraps it in a pressable View |
// | disabled | boolean? | false | dims and removes the press target |
// | accessibilityLabel | string? | label | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | truncate | boolean? | false | one line, ellipsis: a badge wider than its column shrinks instead of overflowing it |
//
// Fallbacks recorded in the change spec: `info` → sg `secondary` tone with the
// kit's info tint and foreground ink; `ghost` → sg `secondary` tone with a
// transparent surface and muted ink. The pill padding/height are sg's (a little
// shorter than the old 20px box), and a clickable badge's hover is a soft ink
// wash rather than the old face swap.
//
// NSH does not re-run a child component when a prop changes; it updates the
// bindings that read the prop. Every prop-derived value here is an accessor
// read inside JSX, and the tone/icon (which sg snapshots at mount) key the
// `Each` so the sg pill remounts when they change.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Badge as GlassBadge, Icon as GlassIcon, type BadgeTone } from "../../solid-glass";
import { Icon, type IconName } from "../../icons";
import { alpha, color, radius, weight } from "../tokens";
import { corners, mergeStyle } from "./styles";
import { glassIconName } from "./icon-alias";

export type BadgeVariant =
  | "default"
  | "secondary"
  | "destructive"
  | "outline"
  | "success"
  | "warning"
  | "info"
  | "ghost";

/** The sg tone each Keel variant rides. `info`/`ghost` have no sg tone; they
 * take `secondary` and repaint its surface/ink below. */
const TONE: Record<BadgeVariant, BadgeTone> = {
  default: "default",
  secondary: "secondary",
  destructive: "destructive",
  outline: "outline",
  success: "success",
  warning: "warning",
  info: "secondary",
  ghost: "secondary",
};

/** The two variants without an sg tone. `info` restores the kit's link-tinted
 * pane; `ghost` clears the secondary material to a bare label. */
const FALLBACK: Partial<Record<BadgeVariant, ViewStyle>> = {
  info: {
    backgroundColor: color.infoTint,
    boxShadow: `inset 0 1px 0 ${alpha(color.info, 0.3)}, inset 0 0 0 1px ${alpha(color.info, 0.24)}`,
  },
  ghost: { backgroundColor: "transparent", boxShadow: "none" },
};

/** The label/icon ink of a Keel variant: sg's tone inks plus the two fallbacks
 * (`info` uses the foreground the old tinted face measured its contrast with,
 * `ghost` the muted ink). */
const inkOf = (variant: BadgeVariant): string => {
  switch (variant) {
    case "default":
      return color.primaryForeground;
    case "secondary":
      return color.secondaryForeground;
    case "destructive":
      return color.destructive;
    case "success":
      return color.success;
    case "warning":
      return color.warning;
    case "ghost":
      return color.mutedForeground;
    case "info":
    case "outline":
    default:
      return color.foreground;
  }
};

/** One leading glyph on the same mapping/fallback path as Button. */
function BadgeGlyph(props: { name: IconName; tint: string }) {
  const glass = glassIconName(props.name);
  return glass === undefined ? (
    <Icon name={props.name} size={11} tint={props.tint} />
  ) : (
    <GlassIcon name={glass} size={11} tint={props.tint} stroke={1.8} />
  );
}

/** The layout keys a call site puts on the badge (`alignSelf: "flex-start"`,
 * `flexShrink`, margins) must reach the pressable/accessible wrapper, not only
 * the inner pill: the wrapper is the flex item in the parent. Visual keys stay
 * on the pill. */
const LAYOUT_KEYS: ReadonlySet<string> = new Set([
  "alignSelf", "flexGrow", "flexShrink", "flexBasis", "width", "height",
  "minWidth", "minHeight", "maxWidth", "maxHeight", "margin", "marginTop",
  "marginRight", "marginBottom", "marginLeft", "marginHorizontal", "marginVertical",
  "position", "top", "right", "bottom", "left", "zIndex",
]);

const layoutOf = (style: StyleProp<ViewStyle>): ViewStyle => {
  const flat = mergeStyle(style);
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(flat)) {
    if (LAYOUT_KEYS.has(key)) out[key] = value;
  }
  return out as ViewStyle;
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
  const ink = () => inkOf(variant());
  const interactive = () => props.onPress !== undefined;
  const truncate = () => props.truncate === true;

  const pill = (
    <Each of={[`${variant()}|${props.icon ?? ""}`]} key={(key) => key}>
      {() => (
        <GlassBadge
          tone={TONE[variant()]}
          size="md"
          style={mergeStyle(
            FALLBACK[variant()],
            props.disabled ? { opacity: 0.5 } : null,
            truncate() ? { flexShrink: 1, minWidth: 0 } : null,
            props.style,
          )}
        >
          {props.icon ? <BadgeGlyph name={props.icon} tint={ink()} /> : null}
          {props.label ? (
            <Text
              style={{
                fontSize: 11,
                fontWeight: weight.medium,
                color: ink(),
                ...(truncate() ? { numberOfLines: 1, textOverflow: "ellipsis", flexShrink: 1, minWidth: 0 } : null),
              }}
            >
              {props.label}
            </Text>
          ) : null}
          {props.children}
        </GlassBadge>
      )}
    </Each>
  );

  return (
    <View
      testID={props.testID}
      role={interactive() ? "button" : "text"}
      disabled={interactive() ? props.disabled : undefined}
      onPress={interactive() && !props.disabled ? props.onPress : undefined}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      accessibilityState={{ disabled: Boolean(props.disabled) }}
      hoverStyle={interactive() && !props.disabled ? { backgroundColor: alpha(ink(), 0.08) } : undefined}
      focusStyle={
        interactive()
          ? {
              outlineStyle: "solid",
              outlineWidth: 2,
              outlineColor: alpha(color.foreground, 0.65),
              outlineOffset: 0,
            }
          : undefined
      }
      style={[
        { borderRadius: radius.pill, ...corners() },
        layoutOf(props.style),
        truncate() ? { flexShrink: 1, minWidth: 0 } : null,
      ]}
    >
      {pill}
    </View>
  );
}
