// C2 · Toggle — shadcn-nsh v0.20.0 `Toggle` / `ToggleGroup` extracted onto
// NSH's native `nsh/base` Toggle and ToggleGroup (toggle button role, keyboard
// activation, disabled state and pressed state are native; the kit carries the
// default/outline/tint faces, sizes and the inset tray).
//
// Props — Toggle
// | prop | type | default | notes |
// |---|---|---|---|
// | pressed | boolean? | – | controlled on/off; omit to let the toggle own it |
// | defaultPressed | boolean? | false | first state while `pressed` is absent |
// | value | string? | – | the toggle's value inside a ToggleGroup |
// | variant | "default" \| "outline" \| "tint" | "default" | bare / field edge / tinted wash while on |
// | size | "sm" \| "default" \| "lg" | "default" | 24 / 28 / 32 px control height |
// | label | string? | – | text content; omit when `children` carries it |
// | icon | IconName? | – | leading lucide glyph |
// | disabled | boolean? | false | no presses, dimmed; a disabled group disables it too |
// | onPressedChange | (pressed: boolean) => void? | – | press asks for the opposite state |
// | children | JSX.Element? | – | richer content after the label |
// | accessibilityLabel | string? | label | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
//
// Props — ToggleGroup
// | prop | type | default | notes |
// |---|---|---|---|
// | value | string[]? | – | controlled pressed values; omit to let the group own them |
// | defaultValue | string[]? | [] | first pressed values while uncontrolled |
// | onValueChange | (value: string[]) => void? | – | a press asks for the next set |
// | multiple | boolean? | false | any number pressed at once |
// | deselectable | boolean? | true | pressing the last pressed toggle may clear it |
// | orientation | "horizontal" \| "vertical" | "horizontal" | layout and arrow axis |
// | inset | boolean? | true | wraps the toggles in the inset muted tray |
// | disabled | boolean? | false | every toggle in the group is disabled |
// | children | JSX.Element \| (() => JSX.Element)? | – | the `Toggle`s (a deferred function is evaluated inside the group provider) |
// | accessibilityLabel | string? | – | what screen readers call the group |
// | testID | string? | – | `id:` selector for tests |
//
// States: off · on (solid primary or tint wash) · outline/tint · disabled
// (dimmed, rejects presses). On a phone a toggle inside a `ToolbarItem` grows
// to the 44px touch floor (its own press target). TUI: the native toggle
// exposes its pressed accessibility state; a group is one tab stop with arrow
// movement.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { context, signal, Text } from "nsh";
import { Toggle as NativeToggle, ToggleGroup as NativeToggleGroup } from "nsh/base";
import { Icon, type IconName } from "../../icons";
import { alpha, color, radius, space, typeScale, weight } from "../tokens";
import {
  controlHeight,
  controlIconSize,
  controlRadius,
  corners,
  disabledOpacity,
  focusRing,
  glassPrimary,
  glassStateFill,
  glassTabsTray,
  touchTargetStyle,
} from "./styles";
import { TouchTargetContext } from "./touch-target";

export type ToggleSize = "sm" | "default" | "lg";
export type ToggleVariant = "default" | "outline" | "tint";

type ToggleGroupContextValue = {
  value: () => string[];
  press: (value: string, pressed: boolean) => void;
  disabled: () => boolean;
};

const ToggleGroupContext = context<ToggleGroupContextValue | null>(null);

export function Toggle(props: {
  pressed?: boolean;
  defaultPressed?: boolean;
  value?: string;
  variant?: ToggleVariant;
  size?: ToggleSize;
  label?: string;
  icon?: IconName;
  disabled?: boolean;
  onPressedChange?: (pressed: boolean) => void;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
  hoverStyle?: StyleProp<ViewStyle>;
  activeStyle?: StyleProp<ViewStyle>;
  pressedStyle?: StyleProp<ViewStyle>;
  focusStyle?: StyleProp<ViewStyle>;
  disabledStyle?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultPressed ?? false);
  const group = ToggleGroupContext();
  // A tool inside a `ToolbarItem` grows to the 44px touch floor on a phone;
  // the press target is the toggle itself, not the box around it.
  const toolTouch = TouchTargetContext();
  const variant = () => props.variant ?? "default";
  const size = () => props.size ?? "default";
  const on = () => (group && props.value != null ? group.value().includes(props.value) : props.pressed ?? internal());
  const disabled = () => !!props.disabled || (group?.disabled() ?? false);
  const change = (event: { pressed: boolean }) => {
    if (group && props.value != null) {
      group.press(props.value, event.pressed);
      return;
    }
    if (props.pressed === undefined) internal.set(event.pressed);
    props.onPressedChange?.(event.pressed);
  };
  const ink = () => {
    if (disabled()) return color.mutedForeground;
    if (variant() === "tint") return color.foreground;
    return on() ? color.primaryForeground : color.mutedForeground;
  };
  const face = (): StyleProp<ViewStyle> => {
    if (on()) {
      if (variant() === "tint") {
        return {
          backgroundColor: alpha(color.primary, 0.12),
          borderWidth: 1,
          borderColor: alpha(color.primary, 0.35),
        };
      }
      return glassPrimary();
    }
    if (variant() === "outline" || variant() === "tint") {
      return { backgroundColor: "transparent", borderWidth: 1, borderColor: color.border };
    }
    return { backgroundColor: "transparent", borderWidth: 1, borderColor: "transparent" };
  };
  const hover = (): StyleProp<ViewStyle> | undefined => {
    if (disabled()) return undefined;
    if (variant() === "tint" && on()) return { backgroundColor: alpha(color.primary, 0.16) };
    if (on() && variant() !== "tint") return { backgroundColor: alpha(color.primary, 0.9) };
    return { backgroundColor: color.hover };
  };
  const labelSize = () => (size() === "sm" ? typeScale.xs : size() === "lg" ? typeScale.base : typeScale.sm);
  return (
    <NativeToggle
      testID={props.testID}
      pressed={on()}
      disabled={disabled()}
      onChange={change}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      hoverStyle={[hover(), props.hoverStyle ?? null]}
      activeStyle={[glassStateFill(), { opacity: 0.88 }, props.activeStyle ?? null]}
      pressedStyle={props.pressedStyle}
      focusStyle={[focusRing(), props.focusStyle ?? null]}
      disabledStyle={{ opacity: disabledOpacity, ...(props.disabledStyle as ViewStyle | undefined) }}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "center",
          gap: space.xs,
          minWidth: controlHeight(size()),
          height: controlHeight(size()),
          paddingHorizontal: size() === "lg" ? space.lg : space.md,
          borderRadius: controlRadius(size()),
          ...corners(),
        },
        face(),
        props.style ?? null,
        touchTargetStyle(toolTouch()),
      ]}
    >
      {props.icon ? <Icon name={props.icon} size={controlIconSize(size())} tint={ink()} /> : null}
      {props.label !== undefined ? (
        <Text
          style={{
            fontSize: labelSize(),
            fontWeight: weight.medium,
            numberOfLines: 1,
            color: ink(),
          }}
        >
          {props.label}
        </Text>
      ) : null}
      {props.children}
    </NativeToggle>
  );
}

function ToggleGroupContent(props: { render: () => JSX.Element }) {
  return props.render();
}

export function ToggleGroup(props: {
  value?: string[];
  defaultValue?: string[];
  onValueChange?: (value: string[]) => void;
  multiple?: boolean;
  deselectable?: boolean;
  orientation?: "horizontal" | "vertical";
  inset?: boolean;
  disabled?: boolean;
  children?: JSX.Element | (() => JSX.Element);
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal<string[]>(props.defaultValue ?? []);
  const value = () => props.value ?? internal();
  const vertical = () => props.orientation === "vertical";
  const press = (item: string, pressed: boolean) => {
    const before = value();
    const next = pressed
      ? props.multiple
        ? before.includes(item)
          ? before
          : [...before, item]
        : [item]
      : props.deselectable !== false || before.length > 1
        ? before.filter((entry) => entry !== item)
        : before;
    if (next.length === before.length && next.every((entry, index) => entry === before[index])) return;
    if (props.value === undefined) internal.set(next);
    props.onValueChange?.(next);
  };
  const inset = () => props.inset !== false;
  return (
    <ToggleGroupContext.Provider value={{ value, press, disabled: () => !!props.disabled }}>
      <NativeToggleGroup
        testID={props.testID}
        axis={vertical() ? "vertical" : "horizontal"}
        disabled={props.disabled}
        accessibilityLabel={props.accessibilityLabel}
        style={[
          {
            flexDirection: vertical() ? "column" : "row",
            alignItems: vertical() ? "stretch" : "center",
            gap: space.xxs,
            padding: inset() ? space.xxs : 0,
            borderRadius: radius.md,
            ...corners(),
            ...(inset() ? glassTabsTray() : null),
          },
          props.style ?? null,
        ]}
      >
        {typeof props.children === "function" ? <ToggleGroupContent render={props.children} /> : props.children}
      </NativeToggleGroup>
    </ToggleGroupContext.Provider>
  );
}
