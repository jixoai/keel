// Shared primitives of the catalog: the solid-glass faces every port composes.
// Behavior-heavy controls wrap nsh/base; static surfaces are token-only Views.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { signal, Text, View } from "nsh";
import { Button as NativeButton, Input as NativeInput, Avatar as NativeAvatar } from "nsh/base";
import { Icon, type IconName } from "./icons";
import {
  alpha,
  color,
  font,
  iconSize as iconSizes,
  lineHeight,
  radius,
  space,
  typeScale,
  weight,
} from "./tokens";
import {
  controlHeight,
  controlIconSize,
  controlPadding,
  controlRadius,
  disabledOpacity,
  fieldShell,
  focusRing,
  glassCard,
  glassControl,
  glassField,
  glassGroove,
  glassKnob,
  glassPrimary,
  invalidRing,
  withoutUndefined,
  type ControlSize,
} from "./styles";

export type { ControlSize } from "./styles";

// ---------------------------------------------------------------------------
// Button

export type ButtonVariant = "solid" | "secondary" | "outline" | "ghost" | "destructive" | "link";
export type ButtonSize = ControlSize | "icon";

const buttonFace = (variant: ButtonVariant) => {
  switch (variant) {
    case "secondary":
      return {
        base: { ...glassControl(), backgroundColor: color.secondary, borderColor: color.glassEdge },
        hover: { backgroundColor: alpha(color.foreground, 0.12) },
        ink: color.secondaryForeground,
      };
    case "outline":
      return {
        base: { ...glassControl(), borderColor: color.border },
        hover: { backgroundColor: alpha(color.foreground, 0.12) },
        ink: color.foreground,
      };
    case "ghost":
      return { base: {}, hover: { backgroundColor: color.hover }, ink: color.foreground };
    case "destructive":
      return {
        base: { ...glassPrimary(), backgroundColor: color.destructive, borderColor: alpha(color.destructive, 0.55) },
        hover: { backgroundColor: alpha(color.destructive, 0.9) },
        ink: color.destructiveForeground,
      };
    case "link":
      return { base: { backgroundColor: "transparent" as const }, hover: { opacity: 0.8 }, ink: color.primary };
    case "solid":
    default:
      return { base: glassPrimary(), hover: { backgroundColor: alpha(color.primary, 0.92) }, ink: color.primaryForeground };
  }
};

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
  const variant = () => props.variant ?? "solid";
  const size = () => props.size ?? "default";
  const square = () => size() === "icon";
  const face = () => buttonFace(variant());
  const dimension = () => (square() ? controlHeight("default") : controlHeight(size() as ControlSize));
  const iconPx = () => (square() ? controlIconSize("default") : controlIconSize(size() as ControlSize));
  return (
    <NativeButton
      testID={props.testID}
      disabled={props.disabled}
      selected={props.selected}
      busy={props.loading}
      onPress={props.onPress}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      tooltip={props.tooltip}
      hoverStyle={[face().hover, props.hoverStyle ?? null]}
      activeStyle={props.activeStyle ?? { opacity: 0.85 }}
      focusStyle={[focusRing(), props.focusStyle ?? null]}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "center",
          gap: space.xs,
          height: dimension(),
          minWidth: square() ? dimension() : undefined,
          paddingHorizontal: square() ? space.none : controlPadding(size() as ControlSize),
          borderRadius: controlRadius(square() ? "default" : (size() as ControlSize)),
        },
        variant() === "link" ? { backgroundColor: "transparent" as const } : null,
        face().base,
        props.invalid ? invalidRing() : null,
        withoutUndefined(props.style),
      ]}
      disabledStyle={{ opacity: disabledOpacity }}
    >
      {props.loading ? (
        <Spinner size={iconPx()} tint={face().ink} />
      ) : props.icon ? (
        <Icon name={props.icon} size={iconPx()} tint={face().ink} />
      ) : null}
      {props.label !== undefined ? (
        <Text
          style={{
            fontSize: typeScale.base,
            fontWeight: weight.medium,
            color: face().ink,
            textDecorationLine: variant() === "link" ? "underline" : undefined,
          }}
        >
          {props.label}
        </Text>
      ) : null}
      {props.children}
      {props.iconTrailing !== undefined ? <Icon name={props.iconTrailing} size={iconPx()} tint={face().ink} /> : null}
    </NativeButton>
  );
}

export function IconButton(props: {
  icon: IconName;
  label: string;
  onPress?: () => void;
  disabled?: boolean;
  selected?: boolean;
  variant?: ButtonVariant;
  size?: ControlSize;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <Button
      variant={props.variant ?? "ghost"}
      size={props.size === undefined ? "icon" : props.size}
      icon={props.icon}
      accessibilityLabel={props.label}
      disabled={props.disabled}
      selected={props.selected}
      onPress={props.onPress}
      testID={props.testID}
      style={props.style}
    />
  );
}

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

// ---------------------------------------------------------------------------
// Inputs

export function Input(props: {
  size?: ControlSize;
  height?: number;
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  masked?: boolean;
  invalid?: boolean;
  disabled?: boolean;
  multiline?: boolean;
  maxLength?: number;
  readonly?: boolean;
  autoFocus?: boolean;
  submitBehavior?: "submit" | "blurAndSubmit" | "newline";
  onChange?: (value: string) => void;
  onSubmit?: (text: string) => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const internal = signal(props.defaultValue ?? "");
  const current = () => props.value ?? internal();
  return (
    <NativeInput
      testID={props.testID}
      value={current()}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      masked={props.masked}
      disabled={props.disabled}
      multiline={props.multiline}
      maxLength={props.maxLength}
      readonly={props.readonly}
      autoFocus={props.autoFocus}
      submitBehavior={props.submitBehavior}
      onChange={(event: { value: string }) => {
        if (props.value === undefined) internal.set(event.value);
        props.onChange?.(event.value);
      }}
      onSubmit={(event: { text: string }) => props.onSubmit?.(event.text)}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      hoverStyle={{ borderColor: color.ring }}
      focusStyle={props.invalid ? invalidRing() : focusRing()}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[
        {
          ...glassField(),
          height: props.height ?? controlHeight(size()),
          minWidth: 0,
          borderRadius: controlRadius(size()),
          paddingHorizontal: controlPadding(size()),
          fontSize: typeScale.base,
          color: color.foreground,
          placeholderColor: color.mutedForeground,
          caretColor: color.foreground,
          selectionColor: alpha(color.primary, 0.25),
        },
        props.invalid ? invalidRing() : null,
        withoutUndefined(props.style),
      ]}
    />
  );
}

export function InputGroup(props: { children?: JSX.Element; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xs,
          ...fieldShell("default"),
          height: undefined,
          paddingHorizontal: space.xs,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

export function InputClear(props: { onPress?: () => void; label?: string; disabled?: boolean; style?: StyleProp<ViewStyle> }) {
  return (
    <IconButton
      icon="x"
      label={props.label ?? "Clear"}
      variant="ghost"
      size="sm"
      onPress={props.onPress}
      disabled={props.disabled}
      style={props.style}
    />
  );
}

export function Textarea(props: {
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  maxLength?: number;
  rows?: number;
  onChange?: (value: string) => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const height = () => 34 + ((props.rows ?? 4) - 1) * 20;
  const internal = signal(props.defaultValue ?? "");
  const current = () => props.value ?? internal();
  return (
    <NativeInput
      testID={props.testID}
      value={current()}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      multiline
      disabled={props.disabled}
      maxLength={props.maxLength}
      onChange={(event: { value: string }) => {
        if (props.value === undefined) internal.set(event.value);
        props.onChange?.(event.value);
      }}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      hoverStyle={{ borderColor: color.ring }}
      focusStyle={props.invalid ? invalidRing() : focusRing()}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[
        {
          ...glassField(),
          height: height(),
          minWidth: 0,
          borderRadius: radius.md,
          paddingHorizontal: space.lg,
          paddingVertical: space.md,
          fontSize: typeScale.base,
          lineHeight: Math.round(typeScale.base * lineHeight.normal),
          color: color.foreground,
          placeholderColor: color.mutedForeground,
          caretColor: color.foreground,
          selectionColor: alpha(color.primary, 0.25),
          textAlignVertical: "top",
        },
        props.invalid ? invalidRing() : null,
        props.style ?? null,
      ]}
    />
  );
}

// ---------------------------------------------------------------------------
// Text, labels, field family

export type TextTone = "default" | "muted" | "brand" | "danger" | "success" | "warning" | "info" | "link";
export type TextSize = "xs" | "sm" | "base" | "lg" | "xl" | "2xl";

const toneColor = (tone: TextTone): string => {
  switch (tone) {
    case "muted": return color.mutedForeground;
    case "brand": return color.brand;
    case "danger": return color.destructive;
    case "success": return color.success;
    case "warning": return color.warning;
    case "info": return color.info;
    case "link": return color.link;
    default: return color.foreground;
  }
};

export function Label(props: { children?: JSX.Element | string; htmlFor?: string; disabled?: boolean; style?: StyleProp<import("nsh").TextStyle> }) {
  return (
    <Text
      style={[
        {
          fontSize: typeScale.base,
          fontWeight: weight.medium,
          color: props.disabled ? color.mutedForeground : color.foreground,
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </Text>
  );
}

export function Field(props: { children?: JSX.Element; name?: string; invalid?: boolean; disabled?: boolean; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      accessibilityLabel={props.name}
      style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}
    >
      {props.children}
    </View>
  );
}

export function FieldLabel(props: { children?: JSX.Element | string; disabled?: boolean }) {
  return <Label disabled={props.disabled}>{props.children}</Label>;
}

export function FieldDescription(props: { children?: JSX.Element | string }) {
  return (
    <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
      {props.children}
    </Text>
  );
}

export function FieldError(props: { children?: JSX.Element | string }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs }}>
      <Icon name="alert-circle" size={iconSizes.sm} tint={color.destructive} />
      <Text style={{ fontSize: typeScale.sm, color: color.destructive }}>{props.children ?? "This field is invalid."}</Text>
    </View>
  );
}

export function FieldSet(props: { children?: JSX.Element; legend?: string; disabled?: boolean }) {
  return (
    <View style={{ flexDirection: "column", gap: space.md }}>
      {props.legend !== undefined ? (
        <Text style={{ fontSize: typeScale.lg, fontWeight: weight.semibold, color: color.foreground }}>{props.legend}</Text>
      ) : null}
      {props.children}
    </View>
  );
}

export function FieldGroup(props: { children?: JSX.Element; style?: StyleProp<ViewStyle> }) {
  return <View style={[{ flexDirection: "column", gap: space.lg }, props.style ?? null]}>{props.children}</View>;
}

// ---------------------------------------------------------------------------
// Surfaces

export function Card(props: {
  size?: "default" | "sm";
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      style={[
        {
          flexDirection: "column",
          gap: props.size === "sm" ? space.md : space.lg,
          padding: props.size === "sm" ? space.lg : space.xl,
          borderRadius: radius.lg,
          ...glassCard(),
          overflow: "hidden",
        },
        props.style ?? null,
      ]}
    >
      {props.children}
    </View>
  );
}

export function CardHeader(props: {
  title?: string;
  description?: string;
  action?: JSX.Element;
  children?: JSX.Element;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID}
      style={[{ flexDirection: "row", alignItems: "flex-start", justifyContent: "space-between", gap: space.md }, props.style ?? null]}
    >
      <View style={{ flexDirection: "column", gap: space.xxs, flex: 1 }}>
        {props.title !== undefined ? (
          <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.cardForeground }}>{props.title}</Text>
        ) : null}
        {props.description !== undefined ? (
          <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
            {props.description}
          </Text>
        ) : null}
        {props.children}
      </View>
      {props.action}
    </View>
  );
}

export function CardContent(props: { children?: JSX.Element; testID?: string; style?: StyleProp<ViewStyle> }) {
  return <View testID={props.testID} style={[{ flexDirection: "column", gap: space.md }, props.style ?? null]}>{props.children}</View>;
}

export function CardFooter(props: { children?: JSX.Element; testID?: string; style?: StyleProp<ViewStyle> }) {
  return <View testID={props.testID} style={[{ flexDirection: "row", alignItems: "center", gap: space.md }, props.style ?? null]}>{props.children}</View>;
}

export function Separator(props: { orientation?: "horizontal" | "vertical"; style?: StyleProp<ViewStyle> }) {
  const vertical = props.orientation === "vertical";
  return (
    <View
      role="none"
      style={[
        vertical ? { width: 1, alignSelf: "stretch", backgroundColor: color.border } : { height: 1, alignSelf: "stretch", backgroundColor: color.border },
        props.style ?? null,
      ]}
    />
  );
}

// ---------------------------------------------------------------------------
// Badge

export type BadgeVariant = "default" | "secondary" | "outline" | "success" | "warning" | "info" | "danger" | "ghost";

const badgeFace = (variant: BadgeVariant) => {
  switch (variant) {
    case "secondary": return { face: color.secondary, ink: color.secondaryForeground, border: color.glassEdge };
    case "outline": return { face: "transparent", ink: color.foreground, border: color.border };
    case "success": return { face: color.successTint, ink: color.foreground, border: alpha(color.success, 0.3) };
    case "warning": return { face: color.warningTint, ink: color.foreground, border: alpha(color.warning, 0.3) };
    case "info": return { face: color.infoTint, ink: color.foreground, border: alpha(color.info, 0.3) };
    case "danger": return { face: color.dangerTint, ink: color.foreground, border: alpha(color.destructive, 0.3) };
    case "ghost": return { face: "transparent", ink: color.mutedForeground, border: "transparent" };
    default: return { face: color.primary, ink: color.primaryForeground, border: "transparent" };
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
  style?: StyleProp<ViewStyle>;
}) {
  const face = () => badgeFace(props.variant ?? "default");
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      onPress={props.onPress}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xs,
          alignSelf: "flex-start",
          height: 20,
          paddingHorizontal: space.sm,
          borderRadius: radius.sm,
          backgroundColor: face().face,
          borderWidth: 1,
          borderColor: face().border,
        },
        props.disabled ? { opacity: disabledOpacity } : null,
        props.style ?? null,
      ]}
    >
      {props.icon !== undefined ? <Icon name={props.icon} size={iconSizes.xs} tint={face().ink} /> : null}
      {props.label !== undefined ? (
        <Text style={{ fontSize: typeScale.key, fontWeight: weight.medium, color: face().ink }}>{props.label}</Text>
      ) : null}
      {props.children}
    </View>
  );
}

// ---------------------------------------------------------------------------
// Loading / empty

export function Spinner(props: { size?: number; tint?: string }) {
  const size = () => props.size ?? 16;
  return (
    <View
      style={{
        width: size(),
        height: size(),
        animationName: "spin",
        animationDuration: 900,
        animationIterationCount: "infinite",
        animationTimingFunction: "linear",
      }}
    >
      <SpinnerRing size={size()} tint={props.tint ?? color.foreground} />
    </View>
  );
}

function SpinnerRing(props: { size: number; tint: string }) {
  return (
    <View
      style={{
        width: props.size,
        height: props.size,
        borderRadius: radius.pill,
        borderWidth: Math.max(1.5, props.size / 10),
        borderColor: alpha(props.tint, 0.2),
        borderTopColor: props.tint,
        borderRightColor: props.tint,
      }}
    />
  );
}

export function Skeleton(props: { width?: ViewStyle["width"]; height?: number; radius?: number; style?: StyleProp<ViewStyle> }) {
  return (
    <View
      style={[
        {
          width: props.width ?? "100%",
          height: props.height ?? 12,
          borderRadius: props.radius ?? radius.sm,
          ...glassGroove(),
          opacity: 0.7,
          animationName: "pulse",
          animationDuration: 1600,
          animationIterationCount: "infinite",
        },
        props.style ?? null,
      ]}
    />
  );
}

export function Empty(props: {
  icon?: IconName;
  title?: string;
  description?: string;
  action?: JSX.Element;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ alignItems: "center", justifyContent: "center", gap: space.md, paddingVertical: space["3xl"] }, props.style ?? null]}>
      <View
        style={{
          width: 44,
          height: 44,
          borderRadius: radius.pill,
          ...glassControl(),
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <Icon name={props.icon ?? "inbox"} size={20} tint={color.mutedForeground} />
      </View>
      <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>{props.title ?? "Nothing here yet"}</Text>
      {props.description !== undefined ? (
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, textAlign: "center", maxWidth: 280 }}>
          {props.description}
        </Text>
      ) : null}
      {props.action}
    </View>
  );
}

export function Kbd(props: { children?: JSX.Element | string }) {
  return (
    <View
      style={{
        minWidth: 18,
        height: 18,
        paddingHorizontal: space.xs,
        borderRadius: radius.xs,
        ...glassControl(),
        alignItems: "center",
        justifyContent: "center",
      }}
    >
      <Text style={{ fontSize: typeScale.xs, fontFamily: font.mono, color: color.mutedForeground }}>{props.children}</Text>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Avatar

const initials = (name?: string): string => {
  if (!name) return "";
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return "";
  if (words.length === 1) return words[0].slice(0, 2).toUpperCase();
  return (words[0][0] + words[1][0]).toUpperCase();
};

export function Avatar(props: {
  src?: string;
  name?: string;
  size?: number;
  fallback?: JSX.Element;
  status?: "online" | "busy" | "away";
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? 32;
  const dot = () => (props.status === "online" ? color.success : props.status === "busy" ? color.destructive : color.warning);
  return (
    <NativeAvatar
      testID={props.testID}
      src={props.src}
      name={props.name}
      accessibilityLabel={props.accessibilityLabel}
      fallback={
        props.fallback ?? (
          <View
            style={{
              width: size(),
              height: size(),
              borderRadius: radius.pill,
              backgroundColor: color.glassState,
              borderWidth: 1,
              borderColor: color.glassStateEdge,
              alignItems: "center",
              justifyContent: "center",
            }}
          >
            <Text style={{ fontSize: Math.round(size() * 0.36), fontWeight: weight.medium, color: color.foreground }}>
              {initials(props.name)}
            </Text>
          </View>
        )
      }
      fallbackDelay={120}
      imageStyle={{ width: size(), height: size(), borderRadius: radius.pill }}
      style={[{ width: size(), height: size(), borderRadius: radius.pill }, props.style ?? null]}
    >
      {props.status !== undefined ? (
        <View
          style={{
            position: "absolute",
            bottom: 0,
            right: 0,
            width: Math.max(8, Math.round(size() * 0.28)),
            height: Math.max(8, Math.round(size() * 0.28)),
            borderRadius: radius.pill,
            backgroundColor: dot(),
            borderWidth: 2,
            borderColor: color.background,
          }}
        />
      ) : null}
    </NativeAvatar>
  );
}

// ---------------------------------------------------------------------------
// Progress and Meter

export function Progress(props: {
  value?: number;
  label?: string;
  showValue?: boolean;
  indeterminate?: boolean;
  tone?: "default" | "success" | "warning" | "danger";
  style?: StyleProp<ViewStyle>;
}) {
  const tone = () =>
    props.tone === "success" ? color.success : props.tone === "warning" ? color.warning : props.tone === "danger" ? color.destructive : color.primary;
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined || props.showValue ? (
        <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.label}</Text>
          {props.showValue !== false ? (
            <Text style={{ fontSize: typeScale.sm, color: color.foreground, fontVariant: "tabular-nums" }}>
              {props.indeterminate ? "…" : `${Math.round(props.value ?? 0)}%`}
            </Text>
          ) : null}
        </View>
      ) : null}
      <View style={{ height: 6, borderRadius: radius.pill, backgroundColor: color.muted, overflow: "hidden" }}>
        <View
          style={{
            width: props.indeterminate ? "40%" : `${Math.max(0, Math.min(100, props.value ?? 0))}%`,
            height: "100%",
            borderRadius: radius.pill,
            backgroundColor: tone(),
          }}
        />
      </View>
    </View>
  );
}

export function Meter(props: {
  value: number;
  min?: number;
  max?: number;
  label?: string;
  showValue?: boolean;
  low?: number;
  high?: number;
  optimum?: number;
  style?: StyleProp<ViewStyle>;
}) {
  const span = () => (props.max ?? 100) - (props.min ?? 0) || 1;
  const pct = () => Math.max(0, Math.min(100, ((props.value - (props.min ?? 0)) / span()) * 100));
  const tone = () => {
    if (props.low !== undefined && props.value < props.low) return color.danger;
    if (props.high !== undefined && props.value > props.high) return color.warning;
    return color.success;
  };
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      <View style={{ flexDirection: "row", justifyContent: "space-between" }}>
        <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{props.label}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, fontVariant: "tabular-nums" }}>
          {props.value} / {props.max ?? 100}
        </Text>
      </View>
      <View style={{ height: 8, borderRadius: radius.pill, backgroundColor: color.muted, overflow: "hidden" }}>
        <View style={{ width: `${pct()}%`, height: "100%", borderRadius: radius.pill, backgroundColor: tone() }} />
      </View>
    </View>
  );
}
