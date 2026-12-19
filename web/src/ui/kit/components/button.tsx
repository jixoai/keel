// C1 · Button / IconButton — slice 2B-1: thin compatibility facades over Solid
// Glass (issue #519, change keel-ui-sg-migration-slice2). Keel keeps its public
// exports, props and 53 call sites; the old face, press feedback and icon
// bookkeeping are deleted and the surface/state come from `sg.Button`.
// `IconButton` is a square `sg.Button` (not sg's 26/32/38 IconButton). The
// disabled face runs on `nsh/base`'s Button so it can keep Keel's 0.5 fade.
//
// Props (unchanged public contract)
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "secondary" \| "ghost" \| "outline" \| "destructive" \| "link" | "default" | mapped to sg `primary`/`secondary`/`ghost`/`outline`/`destructive`; `link` has no sg variant and is drawn as `ghost` with the kit ink and an underline; `destructive` keeps the old solid red pane + white ink |
// | size | "sm" \| "default" \| "lg" \| "field" \| "icon" | "default" | Keel's ladder is kept: 24 / 28 / 32 / 34px, `icon` is a 28px square |
// | label | string? | – | text content; omit when `children` carries it |
// | icon | IconName? | – | leading Keel glyph; aliased to the sg set where it exists, drawn by Keel `Icon` otherwise |
// | iconTrailing | IconName? | – | trailing glyph (menus, disclosure) |
// | children | JSX.Element? | – | richer content (badges, two-line labels) |
// | disabled | boolean? | false | 0.5 fade, no press target (kept from the kit) |
// | invalid | boolean? | false | the kit's destructive ring, added to sg's style |
// | selected | boolean? | false | accessibility/toggle state; it never repaints the face |
// | loading | boolean? | false | sg swaps the leading slot for its Spinner |
// | onPress | () => void? | – | press/click/Space/Return |
// | accessibilityLabel | string? | label | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | tooltip | JSX.Element? | – | sg has no tooltip prop; the facade gives it to a wrapper View |
// | style / hoverStyle / activeStyle / focusStyle | StyleProp<ViewStyle>? | – | overrides; hover/active go to a wrapper View that inherits the call site's radius/layout, focus is merged into the sg style |
//
// Geometry stays Keel's: 15px medium label, 4px gap, the 8/12px horizontal
// padding ladder and the 24/28/32/34 heights. sg supplies the state and press
// feedback. Destructive stays a solid red pane with `primary-foreground` ink
// (WCAG 1.4.3), not sg's 12% tint + red text.
//
// NSH updates bindings instead of re-running a child component. Every
// prop-derived value is an accessor read in JSX; sg snapshots `variant`/`size`
// at mount so those key the `Each` (with `selected` reactive in sg's style).
// An icon change remounts only the small glyph, never the press target, so
// `file→check` / volume switches keep focus.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Button as BaseButton } from "nsh/base";
import {
  Button as GlassButton,
  Icon as GlassIcon,
  type ControlSize as GlassControlSize,
} from "../../solid-glass";
import { Icon, type IconName } from "../../icons";
import { alpha, color, space, typeScale, weight } from "../tokens";
import {
  controlHeight,
  controlIconSize,
  controlPadding,
  controlRadius,
  corners,
  focusRing,
  glassControl,
  glassPrimary,
  glassStateFill,
  invalidRing,
  mergeStyle,
  touchTargetStyle,
  type ControlSize,
} from "./styles";
import { glassIconName } from "./icon-alias";
import { Spinner } from "./spinner";
import { TouchTargetContext } from "./touch-target";

export type ButtonVariant = "default" | "secondary" | "ghost" | "outline" | "destructive" | "link";
export type ButtonSize = ControlSize | "icon";

/** Keel's size ladder → the sg size whose surface/state we ride. The facade
 * overrides sg's height/padding/radius to Keel's numbers, so this only picks
 * the surface family. */
const glassSizeOf = (size: ButtonSize | ControlSize | undefined): GlassControlSize =>
  size === "lg" || size === "field" ? "md" : "sm";

/** A Keel size, with `icon` standing on the default control size. */
const controlSizeOf = (size: ButtonSize | ControlSize | undefined): ControlSize =>
  size === undefined || size === "icon" ? "default" : size;

/** The kit's `size="icon"` square: the old default height, 28px. */
const SQUARE_PX = controlHeight("default");

const variantOf = (variant: ButtonVariant): "primary" | "secondary" | "ghost" | "outline" | "destructive" =>
  variant === "default" ? "primary" : variant === "link" ? "ghost" : variant;

/** The resting surface, kept from the old Keel face so sg's selected glass
 * state cannot flip a primary button to grey. Read inside render. */
const surfaceOf = (variant: ButtonVariant): ViewStyle => {
  switch (variant) {
    case "secondary":
      return mergeStyle(glassControl(), { backgroundColor: color.secondary, borderColor: color.glassEdge });
    case "ghost":
      return { backgroundColor: "transparent", boxShadow: "none" };
    case "outline":
      return mergeStyle(glassControl(), { borderWidth: 1, borderColor: color.border });
    case "destructive":
      return mergeStyle(glassPrimary(), { backgroundColor: color.destructive, borderColor: alpha(color.destructive, 0.55) });
    case "link":
      return { backgroundColor: "transparent", boxShadow: "none" };
    case "default":
    default:
      return mergeStyle(glassPrimary());
  }
};

/** The ink of each resting face. `selected` is accessibility state only, as it
 * was in the old Button: it never changes the face or the ink. */
const inkOf = (variant: ButtonVariant): string => {
  switch (variant) {
    case "default":
    case "destructive":
      return color.primaryForeground;
    case "secondary":
      return color.secondaryForeground;
    case "link":
      return color.primary;
    case "outline":
    case "ghost":
    default:
      return color.foreground;
  }
};

/** One icon: the sg glyph when its table has a name for it, otherwise Keel's
 * own drawing. The keyed `Each` remounts only this child on an icon change. */
function Glyph(props: { name: IconName; size: number; tint: string }) {
  return (
    <Each of={[props.name]} key={(name) => name}>
      {() => {
        const glass = glassIconName(props.name);
        return glass === null ? (
          <Icon name={props.name} size={props.size} tint={props.tint} />
        ) : (
          <GlassIcon name={glass} size={props.size} tint={props.tint} stroke={1.8} />
        );
      }}
    </Each>
  );
}

/** The state faces the native path owns (sg hard-codes glass-state hover for
 * non-primary, which erases a solid destructive pane). */
const hoverFaceOf = (variant: ButtonVariant): StyleProp<ViewStyle> => {
  // Solid destructive stays readable on hover: mixing toward the theme
  // foreground darkens it in light and lightens it in dark, so the
  // `primaryForeground` ink keeps its contrast instead of sg's glass-state
  // wash (which measured ~1.1–1.4:1).
  if (variant === "destructive") return { backgroundColor: `color-mix(in oklab, ${color.destructive} 88%, ${color.foreground})` };
  if (variant === "default") return { opacity: 0.94 };
  return glassStateFill();
};

const activeFaceOf = (variant: ButtonVariant): StyleProp<ViewStyle> =>
  variant === "destructive"
    ? { backgroundColor: `color-mix(in oklab, ${color.destructive} 82%, ${color.foreground})`, scale: 0.985 }
    : { opacity: 0.82, scale: 0.985 };

export function Button(props: {
  variant?: ButtonVariant;
  size?: ButtonSize;
  label?: string;
  icon?: IconName;
  iconTrailing?: IconName;
  children?: JSX.Element;
  disabled?: boolean;
  invalid?: boolean;
  selected?: boolean;
  loading?: boolean;
  onPress?: () => void;
  accessibilityLabel?: string;
  testID?: string;
  tooltip?: JSX.Element;
  style?: StyleProp<ViewStyle>;
  hoverStyle?: StyleProp<ViewStyle>;
  activeStyle?: StyleProp<ViewStyle>;
  focusStyle?: StyleProp<ViewStyle>;
}) {
  const variant = () => props.variant ?? "default";
  const size = () => props.size ?? "default";
  const controlSize = () => controlSizeOf(size());
  const glassSize = () => glassSizeOf(size());
  const square = () => size() === "icon";
  const selected = () => Boolean(props.selected);
  const ink = () => inkOf(variant());
  const toolTouch = TouchTargetContext();
  const remountKey = () => `${variant()}|${size()}|${props.disabled ? "1" : "0"}`;
  // sg hard-codes hover/active for non-primary variants (a glass-state fill)
  // and its own focus ring. Destructive must keep a readable red face on
  // hover/press, and a call-site `focusStyle` (the inset ring) must survive.
  // Those cases run on `nsh/base` with the facade's own state faces.
  const nativeFace = () => props.disabled || variant() === "destructive" || props.focusStyle !== undefined;
  const styleOf = () =>
    mergeStyle(
      square()
        ? {
            width: SQUARE_PX,
            height: SQUARE_PX,
            paddingHorizontal: space.none,
            gap: space.none,
            borderRadius: controlRadius("default"),
            ...corners(),
          }
        : {
            height: controlHeight(controlSize()),
            paddingHorizontal: controlPadding(controlSize()),
            gap: space.xs,
            borderRadius: controlRadius(controlSize()),
            ...corners(),
          },
      // `sg.Button` centers its row itself; the native face starts from
      // `nsh/base`'s column default. State the row on the shared style so both
      // faces match and an icon+label cannot stack.
      { flexDirection: "row", alignItems: "center", justifyContent: "center" },
      surfaceOf(variant()),
      props.invalid ? invalidRing() : null,
      props.style,
      touchTargetStyle(toolTouch()),
    );

  const hoverOf = () => hoverFaceOf(variant());
  const activeOf = () => activeFaceOf(variant());

  const content = (native: boolean) => (
    <>
      {native && props.loading ? <Spinner size={controlIconSize(controlSize())} tint={ink()} /> : !props.loading && props.icon ? <Glyph name={props.icon} size={controlIconSize(controlSize())} tint={ink()} /> : null}
      {props.label ? (
        <Text
          style={{
            fontSize: typeScale.base,
            fontWeight: weight.medium,
            color: ink(),
            textDecorationLine: variant() === "link" ? "underline" : undefined,
          }}
        >
          {props.label}
        </Text>
      ) : null}
      {props.children}
      {props.iconTrailing ? <Glyph name={props.iconTrailing} size={controlIconSize(controlSize())} tint={ink()} /> : null}
    </>
  );

  const button = (
    <Each of={[remountKey()]} key={(key) => key}>
      {() =>
        !nativeFace() ? (
          <GlassButton
            testID={props.testID}
            variant={variantOf(variant())}
            size={glassSize()}
            selected={props.selected}
            loading={props.loading}
            accessibilityLabel={props.accessibilityLabel ?? props.label}
            onPress={props.onPress}
            style={styleOf()}
          >
            {content(false)}
          </GlassButton>
        ) : (
          // A disabled sg Button hard-codes a 0.42 fade; the old control's 0.5
          // is part of the Keel contract. Destructive and call-site focus rings
          // need state faces sg does not expose. All three run on the same
          // headless Button with the facade's row geometry.
          <BaseButton
            testID={props.testID}
            disabled={props.disabled}
            selected={props.selected}
            busy={props.loading}
            accessibilityLabel={props.accessibilityLabel ?? props.label}
            onPress={() => {
              if (props.loading) return;
              props.onPress?.();
            }}
            style={styleOf()}
            hoverStyle={hoverOf()}
            activeStyle={activeOf()}
            disabledStyle={{ opacity: 0.5 }}
            focusVisibleStyle={mergeStyle(focusRing(), props.focusStyle)}
          >
            {content(true)}
          </BaseButton>
        )
      }
    </Each>
  );

  return wrapButton(button, props);
}

/** Layout keys plus the rounded box: the hover/active wrapper paints the call
 * site's radius and occupies the same flex box as the control. */
const WRAPPER_KEYS: ReadonlySet<string> = new Set([
  "alignSelf", "flexGrow", "flexShrink", "flexBasis", "width", "height",
  "minWidth", "minHeight", "maxWidth", "maxHeight", "margin", "marginTop",
  "marginRight", "marginBottom", "marginLeft", "marginHorizontal", "marginVertical",
  "position", "top", "right", "bottom", "left", "zIndex", "borderRadius", "borderCurve", "overflow",
]);

const wrapperStyleOf = (style: StyleProp<ViewStyle>): ViewStyle => {
  const flat = mergeStyle(style);
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(flat)) {
    if (WRAPPER_KEYS.has(key)) out[key] = value;
  }
  return out as ViewStyle;
};

/** Solid Glass has no tooltip/free hover/active props on Button, so those
 * three call-site contracts are carried by wrapper Views around the sg control.
 * The wrappers only exist when a call site uses one of them. */
function wrapButton(
  button: JSX.Element,
  props: {
    tooltip?: JSX.Element;
    style?: StyleProp<ViewStyle>;
    hoverStyle?: StyleProp<ViewStyle>;
    activeStyle?: StyleProp<ViewStyle>;
  },
): JSX.Element {
  const withTooltip = (
    <If when={props.tooltip !== undefined} else={button}>
      <View tooltip={props.tooltip}>{button}</View>
    </If>
  );
  return (
    <If when={props.hoverStyle !== undefined || props.activeStyle !== undefined} else={withTooltip}>
      <View
        hoverStyle={props.hoverStyle}
        activeStyle={props.activeStyle}
        style={wrapperStyleOf(props.style)}
      >
        {withTooltip}
      </View>
    </If>
  );
}

/** A vertical group of buttons that share edges (shadcn's `ButtonGroup` idea),
 * rendered as a row of kit Buttons with the middle radii cut. Solid Glass has
 * no group primitive, so this composition stays in the kit. */
export function ButtonGroup(props: { children?: JSX.Element; style?: StyleProp<ViewStyle>; accessibilityLabel?: string }) {
  return (
    <View
      accessibilityLabel={props.accessibilityLabel}
      style={[{ flexDirection: "row", gap: space.xs, alignItems: "center" }, props.style ?? null]}
    >
      {props.children}
    </View>
  );
}

/** The primary icon affordance: a square `sg.Button` with Keel's box ladder
 * (28/24/32/34), 16px glyph and resting surface. A bare `sg.IconButton` is
 * 26/32/38 with a 14/16 glyph and paints its `selected` glass state, which
 * moved the top bar; the facade keeps the Keel square and only passes
 * `selected` for accessibility. */
export function IconButton(props: {
  icon: IconName;
  label: string;
  onPress?: () => void;
  disabled?: boolean;
  selected?: boolean;
  variant?: ButtonVariant;
  size?: ControlSize;
  testID?: string;
  tooltip?: JSX.Element;
  style?: StyleProp<ViewStyle>;
  focusStyle?: StyleProp<ViewStyle>;
}) {
  const variant = () => props.variant ?? "ghost";
  const controlSize = () => props.size ?? "default";
  const box = () => controlHeight(controlSize());
  const glassSize = (): GlassControlSize => (controlSize() === "lg" ? "md" : "sm");
  const selected = () => Boolean(props.selected);
  const ink = () => inkOf(variant());
  const toolTouch = TouchTargetContext();
  const nativeFace = () => props.disabled || variant() === "destructive" || props.focusStyle !== undefined;
  const style = () =>
    mergeStyle(
      {
        width: box(),
        height: box(),
        paddingHorizontal: space.none,
        gap: space.none,
        borderRadius: controlRadius(controlSize()),
        ...corners(),
      },
      // `sg.Button` centers its child; the `nsh/base` face needs the row.
      { flexDirection: "row", alignItems: "center", justifyContent: "center" },
      surfaceOf(variant()),
      props.style,
      touchTargetStyle(toolTouch()),
    );
  const button = (
    <Each of={[`${variant()}|${controlSize()}|${props.disabled ? "1" : "0"}`]} key={(key) => key}>
      {() =>
        !nativeFace() ? (
          <GlassButton
            testID={props.testID}
            variant={variantOf(variant())}
            size={glassSize()}
            selected={props.selected}
            accessibilityLabel={props.label}
            onPress={props.onPress}
            style={style()}
          >
            <Glyph name={props.icon} size={16} tint={ink()} />
          </GlassButton>
        ) : (
          <BaseButton
            testID={props.testID}
            disabled={props.disabled}
            selected={props.selected}
            accessibilityLabel={props.label}
            onPress={props.onPress}
            style={style()}
            hoverStyle={hoverFaceOf(variant())}
            activeStyle={activeFaceOf(variant())}
            disabledStyle={{ opacity: 0.5 }}
            focusVisibleStyle={mergeStyle(focusRing(), props.focusStyle)}
          >
            <Glyph name={props.icon} size={16} tint={ink()} />
          </BaseButton>
        )
      }
    </Each>
  );

  return (
    <If when={props.tooltip !== undefined} else={button}>
      <View tooltip={props.tooltip}>{button}</View>
    </If>
  );
}
