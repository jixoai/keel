// Selection controls: checkboxes, switches, radios, sliders, toggles and the
// segmented control. Each wraps nsh/base for behavior (roles, keyboard, AT)
// and paints the solid-glass face with tokens.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import {
  Checkbox as NativeCheckbox,
  Switch as NativeSwitch,
  Radio as NativeRadio,
  RadioGroup as NativeRadioGroup,
  Slider as NativeSlider,
  Toggle as NativeToggle,
  ToggleGroup as NativeToggleGroup,
  Button as NativeButton,
} from "nsh/base";
import { Icon, type IconName } from "./icons";
import { alpha, color, iconSize, radius, space, typeScale, weight } from "./tokens";
import {
  disabledOpacity,
  focusRing,
  glassGroove,
  glassKnob,
  glassPrimary,
  glassStateFill,
  glassTabsActive,
  glassTabsTray,
} from "./styles";

// ---------------------------------------------------------------------------
// Checkbox

export function Checkbox(props: {
  checked?: boolean;
  indeterminate?: boolean;
  onChange?: (checked: boolean) => void;
  disabled?: boolean;
  label?: string;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const filled = () => !!props.checked || !!props.indeterminate;
  return (
    <NativeCheckbox
      testID={props.testID}
      checked={props.checked}
      indeterminate={props.indeterminate}
      disabled={props.disabled}
      onChange={(event: { checked: boolean }) => props.onChange?.(event.checked)}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      indicatorStyle={{
        width: 16,
        height: 16,
        borderRadius: radius.xs,
        ...(filled() ? glassPrimary() : glassGroove()),
        alignItems: "center",
        justifyContent: "center",
      }}
      indicator={
        <View style={{ width: 16, height: 16, alignItems: "center", justifyContent: "center" }}>
          {props.indeterminate ? (
            <View style={{ width: 8, height: 2, borderRadius: 1, backgroundColor: color.primaryForeground }} />
          ) : props.checked ? (
            <Icon name="check" size={11} tint={color.primaryForeground} />
          ) : null}
        </View>
      }
      hoverStyle={{ opacity: 0.92 }}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[{ flexDirection: "row", alignItems: "center", gap: space.sm }, props.style ?? null]}
    >
      {props.label !== undefined ? (
        <Text style={{ fontSize: typeScale.base, color: props.disabled ? color.mutedForeground : color.foreground }}>
          {props.label}
        </Text>
      ) : null}
      {props.children}
    </NativeCheckbox>
  );
}

export function CheckboxGroup(props: {
  options: { value: string; label: string; disabled?: boolean }[];
  value: string[];
  onChange?: (value: string[]) => void;
  disabled?: boolean;
  label?: string;
  direction?: "row" | "column";
  style?: StyleProp<ViewStyle>;
}) {
  const toggle = (option: string) => {
    const next = props.value.includes(option) ? props.value.filter((v) => v !== option) : [...props.value, option];
    props.onChange?.(next);
  };
  return (
    <View
      role="group"
      accessibilityLabel={props.label}
      style={[
        {
          flexDirection: props.direction === "row" ? "row" : "column",
          flexWrap: "wrap",
          gap: props.direction === "row" ? space.lg : space.sm,
        },
        props.style ?? null,
      ]}
    >
      {props.options.map((option) => (
        <Checkbox
          checked={props.value.includes(option.value)}
          disabled={props.disabled || option.disabled}
          onChange={() => toggle(option.value)}
          label={option.label}
        />
      ))}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Switch

export function Switch(props: {
  checked?: boolean;
  onChange?: (checked: boolean) => void;
  disabled?: boolean;
  size?: "sm" | "default";
  label?: string;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const travel = () => (size() === "sm" ? 12 : 14);
  const thumb = () => (size() === "sm" ? 14 : 16);
  return (
    <NativeSwitch
      testID={props.testID}
      checked={props.checked}
      disabled={props.disabled}
      onChange={(event: { checked: boolean }) => props.onChange?.(event.checked)}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      trackStyle={{
        width: size() === "sm" ? 28 : 32,
        height: size() === "sm" ? 16 : 18,
        borderRadius: radius.pill,
        padding: 1,
        justifyContent: "center",
        ...(props.checked
          ? { ...glassPrimary(), backgroundColor: color.info, borderColor: alpha(color.info, 0.55) }
          : glassGroove()),
      }}
      thumbStyle={{
        width: thumb(),
        height: thumb(),
        borderRadius: radius.pill,
        ...glassKnob(),
        transform: props.checked ? `translateX(${travel()}px)` : "translateX(0px)",
        transitionProperty: "transform, background-color",
        transitionDuration: 120,
        transitionTimingFunction: "ease-out",
      }}
      hoverStyle={{ opacity: 0.92 }}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[{ flexDirection: "row", alignItems: "center", gap: space.md }, props.style ?? null]}
    >
      {props.label !== undefined ? (
        <Text style={{ fontSize: typeScale.base, color: props.disabled ? color.mutedForeground : color.foreground }}>
          {props.label}
        </Text>
      ) : null}
      {props.children}
    </NativeSwitch>
  );
}

// ---------------------------------------------------------------------------
// Radio

export function Radio(props: {
  checked?: boolean;
  onChange?: () => void;
  disabled?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ flexDirection: "row", alignItems: "center", gap: space.sm }, props.style ?? null]}>
      <NativeRadio
        checked={props.checked}
        disabled={props.disabled}
        onChange={() => props.onChange?.()}
        accessibilityLabel={props.label}
        style={{ width: 16, height: 16, flexGrow: 0, flexShrink: 0, flexDirection: "row", alignItems: "center" }}
      >
        <View
          style={{
            width: 16,
            height: 16,
            flexGrow: 0,
            flexShrink: 0,
            borderRadius: radius.pill,
            ...(props.checked
              ? { ...glassPrimary(), backgroundColor: color.info, borderColor: alpha(color.info, 0.55) }
              : glassGroove()),
            alignItems: "center",
            justifyContent: "center",
          }}
        >
          {props.checked ? <View style={{ width: 6, height: 6, borderRadius: radius.pill, backgroundColor: color.primaryForeground }} /> : null}
        </View>
      </NativeRadio>
      {props.label !== undefined ? (
        <Text style={{ fontSize: typeScale.base, color: props.disabled ? color.mutedForeground : color.foreground }}>{props.label}</Text>
      ) : null}
    </View>
  );
}

export function RadioGroup(props: {
  options: { value: string; label: string; disabled?: boolean }[];
  value?: string;
  onChange?: (value: string) => void;
  disabled?: boolean;
  label?: string;
  direction?: "row" | "column";
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeRadioGroup
      accessibilityLabel={props.label}
      axis={props.direction === "row" ? "horizontal" : "vertical"}
      style={[
        { flexDirection: props.direction === "row" ? "row" : "column", gap: props.direction === "row" ? space.lg : space.sm },
        props.style ?? null,
      ]}
    >
      {props.options.map((option) => (
        <Radio
          checked={props.value === option.value}
          disabled={props.disabled || option.disabled}
          onChange={() => props.onChange?.(option.value)}
          label={option.label}
        />
      ))}
    </NativeRadioGroup>
  );
}

// ---------------------------------------------------------------------------
// Slider

export function Slider(props: {
  value?: number | [number, number];
  defaultValue?: number | [number, number];
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  label?: string;
  showValue?: boolean;
  onChange?: (value: number | [number, number]) => void;
  accessibilityLabel?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined || props.showValue !== false ? (
        <View style={{ flexDirection: "row", justifyContent: "space-between" }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.label}</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: "tabular-nums" }}>
            {Array.isArray(props.value) ? props.value.join(" – ") : (props.value ?? props.defaultValue ?? 0)}
          </Text>
        </View>
      ) : null}
      <NativeSlider
        value={props.value}
        defaultValue={props.defaultValue}
        min={props.min}
        max={props.max}
        step={props.step}
        disabled={props.disabled}
        accessibilityLabel={props.accessibilityLabel ?? props.label}
        trackStyle={{ height: 24, justifyContent: "center" }}
        indicatorStyle={{ height: 6, borderRadius: radius.pill, backgroundColor: color.muted, overflow: "hidden" }}
        rangeStyle={{ backgroundColor: color.info, borderRadius: radius.pill }}
        thumbStyle={{
          width: 16,
          height: 16,
          borderRadius: radius.pill,
          ...glassKnob(),
          borderWidth: 1,
          borderColor: color.info,
        }}
        onChange={(event: { value: number | [number, number] }) => props.onChange?.(event.value)}
        disabledStyle={{ opacity: 0.5 }}
      />
    </View>
  );
}

// ---------------------------------------------------------------------------
// Toggle

export function Toggle(props: {
  pressed?: boolean;
  onChange?: (pressed: boolean) => void;
  disabled?: boolean;
  icon?: IconName;
  label?: string;
  accessibilityLabel?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const ink = () => (props.pressed ? color.primaryForeground : color.foreground);
  return (
    <NativeToggle
      pressed={props.pressed}
      disabled={props.disabled}
      onChange={(event: { pressed: boolean }) => props.onChange?.(event.pressed)}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      pressedStyle={{ ...glassPrimary() }}
      hoverStyle={{ backgroundColor: color.hover }}
      focusStyle={focusRing()}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "center",
          gap: space.xs,
          height: 28,
          paddingHorizontal: space.md,
          borderRadius: radius.md,
        },
        props.style ?? null,
      ]}
    >
      {props.icon !== undefined ? <Icon name={props.icon} size={14} tint={ink()} /> : null}
      {props.label !== undefined ? (
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: ink() }}>{props.label}</Text>
      ) : null}
    </NativeToggle>
  );
}

export function ToggleGroup(props: { children?: JSX.Element; disabled?: boolean; label?: string; style?: StyleProp<ViewStyle> }) {
  return (
    <NativeToggleGroup
      disabled={props.disabled}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          padding: 3,
          borderRadius: radius.lg,
          ...glassTabsTray(),
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </NativeToggleGroup>
  );
}

// ---------------------------------------------------------------------------
// Segmented control

export function SegmentedControl(props: {
  options: { value: string; label?: string; icon?: IconName; disabled?: boolean }[];
  value: string;
  onChange?: (value: string) => void;
  disabled?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeToggleGroup
      disabled={props.disabled}
      accessibilityLabel={props.label}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          padding: 3,
          borderRadius: radius.lg,
          ...glassTabsTray(),
        },
        props.style ?? null,
      ]}
    >
      {props.options.map((option) => {
        const selected = () => props.value === option.value;
        return (
          <NativeToggle
            pressed={selected()}
            disabled={props.disabled || option.disabled}
            onChange={() => props.onChange?.(option.value)}
            accessibilityLabel={option.label}
            pressedStyle={{ ...glassTabsActive() }}
            hoverStyle={selected() ? undefined : { backgroundColor: color.hover }}
            disabledStyle={{ opacity: disabledOpacity }}
            style={{
              flexDirection: "row",
              alignItems: "center",
              justifyContent: "center",
              gap: space.xs,
              height: 26,
              paddingHorizontal: space.lg,
              borderRadius: radius.md,
            }}
          >
            {option.icon !== undefined ? <Icon name={option.icon} size={14} tint={color.foreground} /> : null}
            {option.label !== undefined ? (
              <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{option.label}</Text>
            ) : null}
          </NativeToggle>
        );
      })}
    </NativeToggleGroup>
  );
}

// ---------------------------------------------------------------------------
// Rating

export function Rating(props: {
  value: number;
  max?: number;
  onChange?: (value: number) => void;
  disabled?: boolean;
  readonly?: boolean;
  size?: number;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const max = () => props.max ?? 5;
  return (
    <View
      accessibilityLabel={props.label ?? `Rating: ${props.value} of ${max()}`}
      style={[{ flexDirection: "row", alignItems: "center", gap: space.xxs }, props.style ?? null]}
    >
      {Array.from({ length: max() }, (_, index) => {
        const filled = () => index < Math.round(props.value);
        return (
          <NativeToggle
            pressed={false}
            disabled={props.disabled || props.readonly}
            onChange={() => props.onChange?.(index + 1)}
            accessibilityLabel={`${index + 1} star${index === 0 ? "" : "s"}`}
            hoverStyle={{ opacity: 0.8 }}
            style={{ padding: 2, borderRadius: radius.xs }}
          >
            <Icon name="star" size={props.size ?? 18} tint={filled() ? color.warning : color.mutedForeground} filled={filled()} />
          </NativeToggle>
        );
      })}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Listbox (always-visible single choice list)

export function Listbox(props: {
  options: { value: string; label: string; icon?: IconName; disabled?: boolean }[];
  value?: string;
  onChange?: (value: string) => void;
  disabled?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      role="listbox"
      accessibilityLabel={props.label}
      style={[
        {
          flexDirection: "column",
          gap: space.xxs,
          padding: space.xs,
          borderRadius: radius.lg,
          ...glassStateFill(),
        },
        props.style ?? null,
      ]}
    >
      {props.options.map((option) => {
        const selected = () => props.value === option.value;
        return (
          <NativeButton
            selected={selected()}
            role="option"
            disabled={props.disabled || option.disabled}
            onPress={() => props.onChange?.(option.value)}
            accessibilityLabel={option.label}
            hoverStyle={selected() ? undefined : { backgroundColor: color.hover }}
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: space.md,
              height: 30,
              paddingHorizontal: space.sm,
              borderRadius: radius.sm,
              backgroundColor: selected() ? color.primary : "transparent",
            }}
          >
            {option.icon !== undefined ? (
              <Icon name={option.icon} size={14} tint={selected() ? color.primaryForeground : color.mutedForeground} />
            ) : null}
            <Text style={{ flex: 1, fontSize: typeScale.base, color: selected() ? color.primaryForeground : color.foreground }}>
              {option.label}
            </Text>
            {selected() ? <Icon name="check" size={14} tint={color.primaryForeground} /> : null}
          </NativeButton>
        );
      })}
    </View>
  );
}
