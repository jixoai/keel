// C1 · Button / IconButton — issue #528 S1: consume Solid Glass as-is.
//
// Slice 2B-1 (#521) wrapped sg in a facade that re-drew Keel's old metrics
// (24/28/32/34 heights, 15px labels, Keel ink, hover faces, a 28px square
// IconButton). Issue #528 reverts that visual layer: the face, size ladder,
// label type, ink, hover/active/pressed behaviour, focus ring, disabled fade
// and `selected` state are all sg-v1.4.0's. Keel keeps only the prop and
// behaviour adaptations its 53 Button / 10 IconButton call sites need.
//
// Kept adapters
// - `variant` names map to sg's (`default`→`primary`, `link`→`ghost` with the
//   underline that makes the link variant a link).
// - `size` names map to sg's native ladder (sm 28 / md 34 / lg 40). Keel's
//   `field` (34) rides md and `icon` becomes sg's IconButton (26/32/38).
// - `icon`/`iconTrailing` map through `glassIconName`; the three names sg still
//   lacks (`filter`, `eye`, `eye-off`) use sg's native `leading`/`trailing`
//   slots for Keel's glyph. No label or face is composed around them.
// - `tooltip` uses sg's native `tooltip` string in v1.4.0. The product's
//   one-line hints pass a string; a rich/controlled JSX tooltip (the kit's own
//   Tooltip harness) keeps the old wrapper View.
// - `hoverStyle` and `activeStyle` keep their wrapper Views: sg has no free
//   hover/active props (API adaptation, not a face override). `invalid` adds
//   the kit's error ring to sg's style; the 44px touch floor comes from
//   `TouchTargetContext`.
// - `loading`, `onPress`, `disabled`, `selected`, `accessibilityLabel`, `testID`
//   and `ButtonGroup` keep their public shapes. `selected` now passes straight
//   through: sg paints its glass selected state (a primary button leaves its
//   solid pane), which is the intended S1 change.
// - `focusStyle` stays in the prop type so call sites compile, but it is no
//   longer painted: sg owns its focus ring. This is recorded as a known S1
//   visual change (call-site inset rings are dropped).
//
// NSH updates bindings instead of re-running a child component. sg snapshots
// `variant`/`size` in its body, so those key the `Each` and remount the
// control; every prop-derived value below is read inside JSX.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, token, View } from "nsh";
import {
  Button as GlassButton,
  Icon as GlassIcon,
  IconButton as GlassIconButton,
  type ControlSize as GlassControlSize,
} from "../../solid-glass";
import { Icon, type IconName } from "../../icons";
import { invalidRing, mergeStyle, touchTargetStyle, type ControlSize } from "./styles";
import { glassIconName } from "./icon-alias";
import { TouchTargetContext } from "./touch-target";
import { space } from "../tokens";

export type ButtonVariant = "default" | "secondary" | "ghost" | "outline" | "destructive" | "link";
export type ButtonSize = ControlSize | "icon";

type GlassVariant = "primary" | "secondary" | "ghost" | "outline" | "destructive";

/** Keel's size name → sg's native control size. sg's ladder is 28/34/40; the
 * product's 34px `field` and the 28px `default` both ride md, and `lg` is sg's
 * 40. This is a name translation, not a metric override. */
const glassSize = (size: ButtonSize): GlassControlSize =>
  size === "sm" ? "sm" : size === "lg" ? "lg" : "md";

/** The sg surface family. `link` has no sg variant; it is a ghost button with
 * the underline composed in its label. */
const glassVariant = (variant: ButtonVariant): GlassVariant =>
  variant === "default" ? "primary" : variant === "link" ? "ghost" : variant;

/** sg's own button metrics, read only by the Keel-only glyph fallback so the
 * composed row matches the native one. Mirrors `BUTTON_METRICS` in the pinned
 * sg-v1.3.2 `src/sg/kit/base.tsx`; the native path never reads it. */
const fallbackMetrics = (size: GlassControlSize): { fontSize: number; icon: number } =>
  size === "sm" ? { fontSize: 12.5, icon: 14 } : size === "lg" ? { fontSize: 15, icon: 18 } : { fontSize: 14, icon: 16 };

/** sg's IconButton boxes, used only when a Keel-only glyph needs the fallback
 * square. They are sg's native 26/32/38, not the old 28px Keel box. */
const iconButtonBox = (size: GlassControlSize): { box: number; icon: number } =>
  size === "sm" ? { box: 26, icon: 14 } : size === "lg" ? { box: 38, icon: 18 } : { box: 32, icon: 16 };

/** sg's ink rule (`buttonInk` in sg-v1.3.2): primary and destructive keep their
 * pane ink only while unselected; every other state draws the foreground. */
const inkOf = (variant: ButtonVariant, selected: boolean): string => {
  if (variant === "default" && !selected) return token("primary-foreground");
  if (variant === "destructive" && !selected) return token("destructive");
  return token("foreground");
};

/** One glyph: the sg table's name when it has one, otherwise Keel's drawing.
 * The keyed `Each` remounts only this small child on an icon change, so the
 * press target keeps focus while a file→check switch redraws. */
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

/** A composed label for the two paths sg cannot render as-is: `link` (sg's
 * label has no underline) and a Keel-only glyph (the glyph must lead a label
 * that sg's own label slot would otherwise render first). It mirrors sg's
 * label type exactly; no Keel metric, weight or ink survives. */
function Label(props: { text: string; variant: ButtonVariant; selected: boolean; size: GlassControlSize }) {
  return (
    <Text
      style={{
        fontSize: fallbackMetrics(props.size).fontSize,
        fontWeight: "500",
        color: inkOf(props.variant, props.selected),
        textDecorationLine: props.variant === "link" ? "underline" : undefined,
      }}
    >
      {props.text}
    </Text>
  );
}

/** Whether the leading/trailing glyph must use sg's `leading`/`trailing` slot
 * (one of the three names sg still lacks). */
const needsFallback = (name: IconName | undefined): boolean => name !== undefined && glassIconName(name) === null;

/** sg v1.4.0's tooltip prop is a string. Keel's product call sites pass that
 * string directly; a JSX tooltip (the controlled Tooltip harness) keeps the
 * old wrapper because its element cannot be reduced to text. */
const tooltipText = (tooltip: JSX.Element | string | undefined): string | undefined =>
  typeof tooltip === "string" ? tooltip : undefined;

const richTooltip = (tooltip: JSX.Element | string | undefined): JSX.Element | undefined =>
  tooltip !== undefined && typeof tooltip !== "string" ? tooltip : undefined;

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
  tooltip?: JSX.Element | string;
  style?: StyleProp<ViewStyle>;
  hoverStyle?: StyleProp<ViewStyle>;
  activeStyle?: StyleProp<ViewStyle>;
  /** Accepted for call-site compatibility; sg owns the focus ring now. */
  focusStyle?: StyleProp<ViewStyle>;
}) {
  const variant = () => props.variant ?? "default";
  const size = () => props.size ?? "default";
  const selected = () => Boolean(props.selected);
  const glass = () => glassSize(size());
  const toolTouch = TouchTargetContext();
  const remountKey = () => `${variant()}|${size()}|${props.disabled ? "1" : "0"}`;
  // `link` needs a composed label because sg has no underline variant. A
  // Keel-only glyph uses sg's own leading/trailing slot, so no other path
  // re-draws the row.
  const composeLabel = () => variant() === "link";
  const leading = () =>
    !props.loading && props.icon && needsFallback(props.icon) ? (
      <Glyph name={props.icon} size={fallbackMetrics(glass()).icon} tint={inkOf(variant(), selected())} />
    ) : undefined;
  const trailing = () =>
    props.iconTrailing && needsFallback(props.iconTrailing) ? (
      <Glyph name={props.iconTrailing} size={fallbackMetrics(glass()).icon} tint={inkOf(variant(), selected())} />
    ) : undefined;
  const tooltip = () => tooltipText(props.tooltip);
  const style = () =>
    mergeStyle(
      props.invalid ? invalidRing() : null,
      props.style,
      touchTargetStyle(toolTouch()),
    );

  if (size() === "icon") {
    const box = iconButtonBox(glass());
    const square = mergeStyle(style(), { width: box.box, height: box.box, paddingHorizontal: 0 });
    const control = (
      <Each of={[remountKey()]} key={(key) => key}>
        {() =>
          needsFallback(props.icon) ? (
            <GlassButton
              testID={props.testID}
              variant={glassVariant(variant())}
              size={glass()}
              disabled={props.disabled}
              selected={props.selected}
              loading={props.loading}
              tooltip={tooltip()}
              accessibilityLabel={props.accessibilityLabel ?? props.label}
              onPress={props.onPress}
              style={square}
            >
              {props.loading ? null : <Glyph name={props.icon ?? "plus"} size={box.icon} tint={inkOf(variant(), selected())} />}
              {props.children}
            </GlassButton>
          ) : (
            <GlassIconButton
              testID={props.testID}
              icon={glassIconName(props.icon ?? "plus") ?? "plus"}
              variant={glassVariant(variant())}
              size={glass()}
              disabled={props.disabled}
              selected={props.selected}
              loading={props.loading}
              tooltip={tooltip()}
              accessibilityLabel={props.accessibilityLabel ?? props.label ?? ""}
              onPress={props.onPress}
              style={style()}
            />
          )
        }
      </Each>
    );
    return wrapButton(control, { ...props, tooltip: richTooltip(props.tooltip) });
  }

  const control = (
    <Each of={[remountKey()]} key={(key) => key}>
      {() => (
        <GlassButton
          testID={props.testID}
          variant={glassVariant(variant())}
          size={glass()}
          disabled={props.disabled}
          selected={props.selected}
          loading={props.loading}
          tooltip={tooltip()}
          accessibilityLabel={props.accessibilityLabel ?? props.label}
          onPress={props.onPress}
          style={style()}
          label={composeLabel() ? undefined : props.label}
          icon={props.icon ? glassIconName(props.icon) ?? undefined : undefined}
          iconRight={props.iconTrailing ? glassIconName(props.iconTrailing) ?? undefined : undefined}
          leading={leading()}
          trailing={trailing()}
        >
          {composeLabel() && props.label ? (
            <Label text={props.label} variant={variant()} selected={selected()} size={glass()} />
          ) : null}
          {props.children}
        </GlassButton>
      )}
    </Each>
  );

  return wrapButton(control, { ...props, tooltip: richTooltip(props.tooltip) });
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

/** SG v1.4.0 has a native `tooltip` string but no free hover/active props.
 * The facade keeps wrapper Views for `hoverStyle`/`activeStyle` (API
 * adaptation) and only for a rich JSX tooltip that cannot be reduced to a
 * one-line string. The wrappers exist only when a call site uses one. */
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
 * rendered as a row of kit Buttons. Solid Glass has no group primitive, so this
 * composition stays in the kit. */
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

/** The icon-only affordance: sg's own IconButton (26/32/38 boxes with
 * 14/16/18 glyphs and a native tooltip string). One of the three remaining
 * Keel-only glyphs composes the same sg square; it never rebuilds the old 28px
 * Keel box. */
export function IconButton(props: {
  icon: IconName;
  label: string;
  onPress?: () => void;
  disabled?: boolean;
  selected?: boolean;
  variant?: ButtonVariant;
  size?: ControlSize;
  testID?: string;
  tooltip?: JSX.Element | string;
  style?: StyleProp<ViewStyle>;
  /** Accepted for call-site compatibility; sg owns the focus ring now. */
  focusStyle?: StyleProp<ViewStyle>;
}) {
  const variant = () => props.variant ?? "ghost";
  const controlSize = () => props.size ?? "default";
  const selected = () => Boolean(props.selected);
  const glass = (): GlassControlSize => (controlSize() === "sm" ? "sm" : controlSize() === "lg" ? "lg" : "md");
  const toolTouch = TouchTargetContext();
  const style = () => mergeStyle(props.style, touchTargetStyle(toolTouch()));
  const tooltip = () => tooltipText(props.tooltip);
  const button = (
    <Each of={[`${variant()}|${controlSize()}|${props.disabled ? "1" : "0"}`]} key={(key) => key}>
      {() =>
        needsFallback(props.icon) ? (
          <GlassButton
            testID={props.testID}
            variant={glassVariant(variant())}
            size={glass()}
            disabled={props.disabled}
            selected={props.selected}
            tooltip={tooltip()}
            accessibilityLabel={props.label}
            onPress={props.onPress}
            style={mergeStyle(style(), {
              width: iconButtonBox(glass()).box,
              height: iconButtonBox(glass()).box,
              paddingHorizontal: 0,
            })}
          >
            <Glyph name={props.icon} size={iconButtonBox(glass()).icon} tint={inkOf(variant(), selected())} />
          </GlassButton>
        ) : (
          <GlassIconButton
            testID={props.testID}
            icon={glassIconName(props.icon) ?? "plus"}
            variant={glassVariant(variant())}
            size={glass()}
            disabled={props.disabled}
            selected={props.selected}
            tooltip={tooltip()}
            accessibilityLabel={props.label}
            onPress={props.onPress}
            style={style()}
          />
        )
      }
    </Each>
  );

  return (
    <If when={richTooltip(props.tooltip) !== undefined} else={button}>
      <View tooltip={richTooltip(props.tooltip)}>{button}</View>
    </If>
  );
}
