// C1 · Badge — issue #528 S1: consume Solid Glass as-is.
//
// Slice 2B-1 (#521) repainted sg's Badge with Keel's old 20px/12px/1px pill,
// Keel tints, borders and ink. Issue #528 reverts that: the height, font,
// padding, tone, surface and rim are sg-v1.4.0's native `Badge` at `size="md"`.
// Keel keeps only the product contract the 47 call sites need.
//
// Kept adapters
// - `variant` names map to sg tones; `info` and `ghost` have no sg tone and
//   stay on `secondary` (the recorded fallback).
// - the interactive badge keeps its outer pressable View (sg's Badge is not
//   pressable): role, disabled, a11y label, testID, hover/focus affordance.
// - `truncate` keeps its one-line ellipsis and the layout split that puts
//   `alignSelf`/`flexShrink`/margins on the wrapper and visual keys on the pill.
// - `icon` maps through `glassIconName`; the three names sg still lacks
//   (`filter`, `eye`, `eye-off`) draw Keel's glyph inside sg's Badge. Only the
//   glyph is Keel's; the surface, padding and label are sg's.
// - `disabled` is interaction-only: sg's Badge has no disabled paint, so the
//   outer View simply rejects presses and reports the a11y state. The pill is
//   not dimmed (no Keel opacity override).
//
// Known S1 changes
// - No Keel 1px frame: sg's tone supplies its own rim/shadow. A call site's
//   `borderColor` (model-picker's warning outline) no longer paints because sg
//   draws the edge as a box-shadow; recorded, not shimmed.
// - Labels use sg's `toneInk` for status tones. sg-v1.4.0 mixes the tone toward
//   the foreground so light/dark clear WCAG 4.5:1; the evidence report asserts
//   that instead of Keel colouring anything.
//
// NSH updates bindings instead of re-running a child component, so every
// prop-derived value is read inside JSX; the tone (which sg snapshots at mount)
// keys the `Each`, while an icon change remounts only the glyph.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, token, View } from "nsh";
import { Badge as GlassBadge, Icon as GlassIcon, toneInk, type BadgeTone } from "../../solid-glass";
import { Icon, type IconName } from "../../icons";
import { alpha, color, radius } from "../tokens";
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
 * take `secondary`. */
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

/** sg's badge ink for a tone (`badgeInk` in sg-v1.4.0). Read only by the two
 * composed paths (Keel-only glyph, truncate) so their label matches the native
 * one; the native path never reads it. Status tones go through sg's `toneInk`,
 * the same 40/60 mix that keeps them readable in both appearances. */
const badgeInk = (tone: BadgeTone): string => {
  if (tone === "default") return token("primary-foreground");
  if (tone === "destructive" || tone === "success" || tone === "warning") return toneInk(tone);
  if (tone === "outline") return token("foreground");
  return token("secondary-foreground");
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
          <Icon name={props.name} size={12} tint={props.tint} />
        ) : (
          <GlassIcon name={glass} size={12} tint={props.tint} stroke={1.8} />
        );
      }}
    </Each>
  );
}

const hasGlassGlyph = (name: IconName | undefined): boolean => name !== undefined && glassIconName(name) !== null;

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
  const tone = () => TONE[variant()];
  const interactive = () => props.onPress !== undefined;
  const truncate = () => props.truncate === true;
  // sg's label slot cannot carry an ellipsis or a Keel-only leading glyph, so
  // those two props compose the same sg surface with an explicit label.
  const compose = () => truncate() || (props.icon !== undefined && !hasGlassGlyph(props.icon));
  const pillStyle = () =>
    mergeStyle(
      truncate() ? { flexShrink: 1, minWidth: 0 } : null,
      splitStyle(props.style, false),
    );
  const labelText = () => (
    <Text
      style={{
        fontSize: 11,
        fontWeight: "500",
        color: badgeInk(tone()),
        ...(truncate() ? { numberOfLines: 1, textOverflow: "ellipsis", flexShrink: 1, minWidth: 0 } : null),
      }}
    >
      {props.label ?? ""}
    </Text>
  );

  const pill = (
    <Each of={[variant()]} key={(toneKey) => toneKey}>
      {() =>
        !compose() ? (
          <GlassBadge
            tone={tone()}
            size="md"
            label={props.label}
            icon={props.icon ? glassIconName(props.icon) ?? undefined : undefined}
            style={pillStyle()}
          >
            {props.children}
          </GlassBadge>
        ) : (
          <GlassBadge tone={tone()} size="md" style={pillStyle()}>
            {props.icon ? <BadgeGlyph name={props.icon} tint={badgeInk(tone())} /> : null}
            {props.label ? labelText() : null}
            {props.children}
          </GlassBadge>
        )
      }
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
      hoverStyle={interactive() && !props.disabled ? { backgroundColor: alpha(badgeInk(tone()), 0.08) } : undefined}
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
