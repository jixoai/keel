// C1 · Button / IconButton — slice 2B-1: thin compatibility facades over Solid
// Glass (issue #519, change keel-ui-sg-migration-slice2). Keel keeps its public
// exports, props and 53 call sites; the old face, press feedback and icon
// bookkeeping are deleted and the surface, state and layout come from
// `sg.Button` / `sg.IconButton`.
//
// Props (unchanged public contract)
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "secondary" \| "ghost" \| "outline" \| "destructive" \| "link" | "default" | mapped to sg `primary`/`secondary`/`ghost`/`outline`/`destructive`; `link` has no sg variant and is drawn as `ghost` with the kit ink and an underline |
// | size | "sm" \| "default" \| "lg" \| "field" \| "icon" | "default" | mapped by height: sm/default→sg sm (28), field/lg→sg md (34); `icon` is the kit's 28px square |
// | label | string? | – | text content; omit when `children` carries it |
// | icon | IconName? | – | leading Keel glyph; aliased to the sg set where it exists, drawn by Keel `Icon` otherwise |
// | iconTrailing | IconName? | – | trailing glyph (menus, disclosure) |
// | children | JSX.Element? | – | richer content (badges, two-line labels) |
// | disabled | boolean? | false | sg's disabled/busy semantics |
// | invalid | boolean? | false | the kit's destructive ring, added to sg's style |
// | selected | boolean? | false | toggled trigger / current tab |
// | loading | boolean? | false | sg swaps the leading slot for its Spinner |
// | onPress | () => void? | – | press/click/Space/Return |
// | accessibilityLabel | string? | label | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | tooltip | JSX.Element? | – | sg has no tooltip prop; the facade gives it to a wrapper View |
// | style / hoverStyle / activeStyle / focusStyle | StyleProp<ViewStyle>? | – | overrides; hover/active go to a wrapper View (sg owns its own press feedback), focus is merged into the sg style |
//
// Facade notes:
// - The label, icons and children are composed as sg Button `children`, so all
//   29 Keel-only icon names still render and the ink follows the mapped variant.
// - NSH does not re-run a child component when a prop changes; it updates the
//   bindings that read the prop. Every prop-derived value here is therefore an
//   accessor read inside JSX, and the values sg itself snapshots at mount
//   (variant, size, selected, icon) key the `Each` so the sg control remounts
//   when they change.
// - `ButtonGroup` has no sg equivalent and stays the kit's View row.
// - Behavior differences (link surface, disabled fade 0.42 instead of 0.5,
//   sm 24→28 and lg 32→34 by sg's ladder, hover/active wrapping) are recorded
//   in the change spec.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import {
  Button as GlassButton,
  Icon as GlassIcon,
  IconButton as GlassIconButton,
  type ControlSize as GlassControlSize,
} from "../../solid-glass";
import { Icon, type IconName } from "../../icons";
import { color, space, weight } from "../tokens";
import { controlHeight, invalidRing, mergeStyle, touchTargetStyle, type ControlSize } from "./styles";
import { glassIconName } from "./icon-alias";
import { TouchTargetContext } from "./touch-target";

export type ButtonVariant = "default" | "secondary" | "ghost" | "outline" | "destructive" | "link";
export type ButtonSize = ControlSize | "icon";

/** Keel's size ladder → Solid Glass's three control sizes, chosen by height:
 * `default` (28px) and `sm` land on sg `sm` (28px); `field` (34px) and `lg`
 * land on sg `md` (34px). `icon` keeps the kit's 28px square. */
const glassSizeOf = (size: ButtonSize | ControlSize | undefined): GlassControlSize =>
  size === "lg" || size === "field" ? "md" : "sm";

/** The kit's `size="icon"` square: the old default height, 28px. */
const SQUARE_PX = controlHeight("default");

/** Solid Glass's button metrics, repeated only so the composed label/icon use
 * the same type sizes as the slot sg would have drawn. */
const LABEL_PX: Record<GlassControlSize, number> = { sm: 12.5, md: 14, lg: 15 };
const ICON_PX: Record<GlassControlSize, number> = { sm: 14, md: 16, lg: 18 };
const ICON_BOX: Record<GlassControlSize, number> = { sm: 26, md: 32, lg: 38 };

const variantOf = (variant: ButtonVariant): "primary" | "secondary" | "ghost" | "outline" | "destructive" =>
  variant === "default" ? "primary" : variant === "link" ? "ghost" : variant;

/** sg's `buttonInk`: primary ink on an unselected primary pane, the failure
 * hue on an unselected destructive pane, foreground everywhere else. `link`
 * keeps the kit's `primary` ink. */
const inkOf = (variant: ButtonVariant, selected: boolean): string => {
  if (variant === "link") return color.primary;
  if (variant === "default" && !selected) return color.primaryForeground;
  if (variant === "destructive" && !selected) return color.destructive;
  return color.foreground;
};

/** One icon: the sg glyph when its table has a name for it, otherwise Keel's
 * own drawing. `stroke` keeps Keel's 1.8 weight on both paths. */
function Glyph(props: { name: IconName; size: number; tint: string }) {
  const glass = glassIconName(props.name);
  return glass === undefined ? (
    <Icon name={props.name} size={props.size} tint={props.tint} />
  ) : (
    <GlassIcon name={glass} size={props.size} tint={props.tint} stroke={1.8} />
  );
}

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
  const glassSize = () => glassSizeOf(size());
  const square = () => size() === "icon";
  const selected = () => Boolean(props.selected);
  const ink = () => inkOf(variant(), selected());
  const toolTouch = TouchTargetContext();
  // sg snapshots its variant/size and icon at mount (selected stays reactive
  // through its own style binding); the key remounts the control when a
  // snapshotted value changes. Everything else stays a binding.
  const remountKey = () =>
    `${variant()}|${size()}|${props.icon ?? ""}|${props.iconTrailing ?? ""}`;

  const button = (
    <Each of={[remountKey()]} key={(key) => key}>
      {() => (
        <GlassButton
          testID={props.testID}
          variant={variantOf(variant())}
          size={glassSize()}
          disabled={props.disabled}
          selected={props.selected}
          loading={props.loading}
          accessibilityLabel={props.accessibilityLabel ?? props.label}
          onPress={props.onPress}
          style={mergeStyle(
            square()
              ? { width: SQUARE_PX, height: SQUARE_PX, paddingHorizontal: space.none, gap: space.none }
              : null,
            props.invalid ? invalidRing() : null,
            props.style,
            props.focusStyle,
            touchTargetStyle(toolTouch()),
          )}
        >
          {props.loading ? null : props.icon ? <Glyph name={props.icon} size={ICON_PX[glassSize()]} tint={ink()} /> : null}
          {props.label ? (
            <Text
              style={{
                fontSize: LABEL_PX[glassSize()],
                fontWeight: weight.medium,
                color: ink(),
                textDecorationLine: variant() === "link" ? "underline" : undefined,
              }}
            >
              {props.label}
            </Text>
          ) : null}
          {props.children}
          {props.iconTrailing ? <Glyph name={props.iconTrailing} size={ICON_PX[glassSize()]} tint={ink()} /> : null}
        </GlassButton>
      )}
    </Each>
  );

  return wrapButton(button, props);
}

/** Solid Glass has no tooltip/free hover/active props on Button, so those
 * three call-site contracts are carried by wrapper Views around the sg control.
 * The wrappers only exist when a call site uses one of them. */
function wrapButton(
  button: JSX.Element,
  props: { tooltip?: JSX.Element; hoverStyle?: StyleProp<ViewStyle>; activeStyle?: StyleProp<ViewStyle> },
): JSX.Element {
  const withTooltip = (
    <If when={props.tooltip !== undefined} else={button}>
      <View tooltip={props.tooltip}>{button}</View>
    </If>
  );
  return (
    <If when={props.hoverStyle !== undefined || props.activeStyle !== undefined} else={withTooltip}>
      <View hoverStyle={props.hoverStyle} activeStyle={props.activeStyle}>{withTooltip}</View>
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

/** The primary icon affordance. Mapped names use `sg.IconButton`; the 27
 * Keel-only names fall back to `sg.Button` with Keel's glyph, so the square,
 * ink, state and disabled semantics still come from Solid Glass. */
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
  const glassSize = () => glassSizeOf(props.size ?? "default");
  const selected = () => Boolean(props.selected);
  const ink = () => inkOf(variant(), selected());
  const toolTouch = TouchTargetContext();
  const style = () => mergeStyle(props.style, props.focusStyle, touchTargetStyle(toolTouch()));
  const glass = () => glassIconName(props.icon);

  const button = (
    <Each of={[`${variant()}|${glassSize()}|${props.icon}`]} key={(key) => key}>
      {() => (
        <If
          when={glass() === undefined}
          else={
            <GlassIconButton
              testID={props.testID}
              icon={glass() ?? "x"}
              accessibilityLabel={props.label}
              variant={variantOf(variant())}
              size={glassSize()}
              disabled={props.disabled}
              selected={props.selected}
              onPress={props.onPress}
              style={style()}
            />
          }
        >
          <GlassButton
            testID={props.testID}
            variant={variantOf(variant())}
            size={glassSize()}
            disabled={props.disabled}
            selected={props.selected}
            accessibilityLabel={props.label}
            onPress={props.onPress}
            style={mergeStyle(
              { width: ICON_BOX[glassSize()], height: ICON_BOX[glassSize()], paddingHorizontal: space.none, gap: space.none },
              style(),
            )}
          >
            <Icon name={props.icon} size={ICON_PX[glassSize()]} tint={ink()} />
          </GlassButton>
        </If>
      )}
    </Each>
  );

  return (
    <If when={props.tooltip !== undefined} else={button}>
      <View tooltip={props.tooltip}>{button}</View>
    </If>
  );
}
