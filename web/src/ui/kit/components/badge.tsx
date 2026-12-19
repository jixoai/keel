// C1 · Badge — slice 2B-1: a thin compatibility facade over Solid Glass's
// `Badge` (issue #519, change keel-ui-sg-migration-slice2). Keel keeps its
// `variant`/`onPress`/`icon`/`truncate` contract and 47 call sites; the old
// tint/finish tables are deleted. sg supplies the tone's state/rim layer; the
// visible surface and the 20px/12px/1px box stay Keel's.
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
// | accessibilityLabel | string? | default | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | truncate | boolean? | false | one line, ellipsis: a badge wider than its column shrinks instead of overflowing it |
//
// Contrast: success/warning/destructive labels use `foreground`, not the hue
// (the old face measured those hues at 2.46–3.85:1 on their own tint in
// light). The pill keeps the kit's 20px box, 1px border and 12px label; the
// tone only supplies sg's state/rim layer. A call site's `borderColor`
// therefore stays visible, including model-picker's warning outline.
//
// NSH updates bindings instead of re-running a child component, so every
// prop-derived value is an accessor read in JSX; the tone (which sg snapshots
// at mount) keys the `Each`, while an icon change remounts only the glyph.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Badge as GlassBadge, Icon as GlassIcon, type BadgeTone } from "../../solid-glass";
import { Icon, type IconName } from "../../icons";
import { alpha, color, radius, space, typeScale, weight } from "../tokens";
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

/** The resting face of each variant. Keel owns this, so a theme switch and the
 * app build cannot lose the pill (sg's tone material is only the motion/rim
 * layer beneath it). Read inside render: tokens are appearance-dependent. */
const surfaceOf = (variant: BadgeVariant): ViewStyle => {
  switch (variant) {
    case "default":
      return { backgroundColor: color.primary };
    case "secondary":
      return { backgroundColor: color.secondary };
    case "destructive":
      return { backgroundColor: alpha(color.destructive, 0.14) };
    case "success":
      return { backgroundColor: color.successTint };
    case "warning":
      return { backgroundColor: color.warningTint };
    case "info":
      return {
        backgroundColor: color.infoTint,
        boxShadow: `inset 0 1px 0 ${alpha(color.info, 0.3)}, inset 0 0 0 1px ${alpha(color.info, 0.24)}`,
      };
    case "ghost":
      return { backgroundColor: "transparent", boxShadow: "none" };
    case "outline":
    default:
      return { backgroundColor: "transparent" };
  }
};

/** The visible 1px frame each variant carries (the old badge always had one);
 * a call site's `borderColor` overrides it through `style`. Read inside render. */
const borderOf = (variant: BadgeVariant): string => {
  switch (variant) {
    case "outline":
      return color.border;
    case "destructive":
      return alpha(color.destructive, 0.3);
    case "success":
      return alpha(color.success, 0.3);
    case "warning":
      return alpha(color.warning, 0.3);
    case "info":
      return alpha(color.info, 0.3);
    default:
      return "transparent";
  }
};

/** The label/icon ink. Status hues stay `foreground` (WCAG 1.4.3 on the tint:
 * light success 2.77, warning 2.46, info 3.38, destructive 3.85 before; the
 * foreground ink measures 8.26–8.72 light and 7.19–7.73 dark). */
const inkOf = (variant: BadgeVariant): string => {
  switch (variant) {
    case "default":
      return color.primaryForeground;
    case "secondary":
      return color.secondaryForeground;
    case "ghost":
      return color.mutedForeground;
    case "destructive":
    case "success":
    case "warning":
    case "info":
    case "outline":
    default:
      return color.foreground;
  }
};

/** The layout keys a call site puts on the badge (`alignSelf: "flex-start"`,
 * `flexShrink`, margins) belong to the wrapper, the flex item in the parent.
 * Visual keys stay on the pill. */
const LAYOUT_KEYS: ReadonlySet<string> = new Set([
  "alignSelf", "flexGrow", "flexShrink", "flexBasis", "width", "height",
  "minWidth", "minHeight", "maxWidth", "maxHeight", "margin", "marginTop",
  "marginRight", "marginBottom", "marginLeft", "marginHorizontal", "marginVertical",
  "position", "top", "right", "bottom", "left", "zIndex",
]);

const splitStyle = (style: StyleProp<ViewStyle>, keepLayout: boolean): ViewStyle => {
  const flat = mergeStyle(style);
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(flat)) {
    if (LAYOUT_KEYS.has(key) === keepLayout) out[key] = value;
  }
  return out as ViewStyle;
};

/** One leading glyph: sg's glyph where the table names it, Keel's otherwise.
 * The keyed `Each` remounts this small child on an icon change (not the pill,
 * so focus is not lost). */
function BadgeGlyph(props: { name: IconName; tint: string }) {
  return (
    <Each of={[props.name]} key={(name) => name}>
      {() => {
        const glass = glassIconName(props.name);
        return glass === null ? (
          <Icon name={props.name} size={11} tint={props.tint} />
        ) : (
          <GlassIcon name={glass} size={11} tint={props.tint} stroke={1.8} />
        );
      }}
    </Each>
  );
}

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
    <Each of={[variant()]} key={(tone) => tone}>
      {() => (
        <GlassBadge
          tone={TONE[variant()]}
          size="md"
          style={mergeStyle(
            {
              height: 20,
              paddingHorizontal: space.sm,
              gap: space.xxs,
              justifyContent: "center",
              borderWidth: 1,
              borderColor: borderOf(variant()),
            },
            surfaceOf(variant()),
            props.disabled ? { opacity: 0.5 } : null,
            truncate() ? { flexShrink: 1, minWidth: 0 } : null,
            splitStyle(props.style, false),
          )}
        >
          {props.icon ? <BadgeGlyph name={props.icon} tint={ink()} /> : null}
          {props.label ? (
            <Text
              style={{
                fontSize: typeScale.sm,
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
        splitStyle(props.style, true),
        truncate() ? { flexShrink: 1, minWidth: 0 } : null,
      ]}
    >
      {pill}
    </View>
  );
}
