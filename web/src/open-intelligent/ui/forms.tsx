// Form controls: number, OTP, password, token input, calendar, date and time.
// The behavior-heavy ones wrap nsh/base; PasswordInput and DateInput compose
// native primitives because nsh/base exposes the behavior they need.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { signal, Text, View } from "nsh";
import {
  NumberInput as NativeNumberInput,
  OtpInput as NativeOtpInput,
  Calendar as NativeCalendar,
  DatePicker as NativeDatePicker,
  TimeField as NativeTimeField,
} from "nsh/base";
import { Icon } from "./icons";
import { IconButton, Input, Label } from "./primitives";
import { alpha, color, radius, space, typeScale, weight } from "./tokens";
import { glassField, glassPopover } from "./styles";

// ---------------------------------------------------------------------------
// Number input

export function NumberInput(props: {
  value?: number | null;
  defaultValue?: number | null;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  readonly?: boolean;
  placeholder?: string;
  label?: string;
  suffix?: string;
  onChange?: (value: number | null) => void;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined ? <Label>{props.label}</Label> : null}
      <NativeNumberInput
        value={props.value}
        defaultValue={props.defaultValue}
        min={props.min}
        max={props.max}
        step={props.step}
        disabled={props.disabled}
        readonly={props.readonly}
        placeholder={props.placeholder}
        accessibilityLabel={props.label ?? props.placeholder}
        onChange={(event: { value: number | null }) => props.onChange?.(event.value)}
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: space.xs,
          height: 34,
          paddingHorizontal: space.xs,
          borderRadius: radius.md,
          ...glassField(),
        }}
        inputStyle={{
          flex: 1,
          height: 30,
          paddingHorizontal: space.sm,
          fontSize: typeScale.base,
          color: color.foreground,
          placeholderColor: color.mutedForeground,
          textAlign: "center",
          backgroundColor: "transparent",
        }}
        decrementButtonStyle={stepButton()}
        incrementButtonStyle={stepButton()}
        decrementButton={<Icon name="minus" size={13} tint={color.foreground} />}
        incrementButton={<Icon name="plus" size={13} tint={color.foreground} />}
        suffix={
          props.suffix !== undefined ? (
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, paddingRight: space.sm }}>{props.suffix}</Text>
          ) : undefined
        }
      />
    </View>
  );
}

const stepButton = () => ({
  width: 26,
  height: 26,
  borderRadius: radius.sm,
  alignItems: "center" as const,
  justifyContent: "center" as const,
  backgroundColor: color.glassState,
});

// ---------------------------------------------------------------------------
// OTP input

export function OTPInput(props: {
  length?: number;
  value?: string | null;
  defaultValue?: string;
  onChange?: (value: string) => void;
  onComplete?: (value: string) => void;
  masked?: boolean;
  disabled?: boolean;
  groups?: number;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const length = () => props.length ?? 6;
  return (
    <NativeOtpInput
      length={length()}
      value={props.value}
      defaultValue={props.defaultValue}
      masked={props.masked}
      disabled={props.disabled}
      groups={props.groups}
      accessibilityLabel={props.label ?? "Verification code"}
      onChange={(event: { value: string }) => props.onChange?.(event.value)}
      onComplete={(event: { value: string }) => props.onComplete?.(event.value)}
      cellStyle={{
        width: 38,
        height: 44,
        borderRadius: radius.md,
        ...glassField(),
        fontSize: typeScale.xl,
        fontWeight: weight.semibold,
        color: color.foreground,
        textAlign: "center",
      }}
      cellClass="focus:border-ring data-filled:bg-secondary"
      groupStyle={{ flexDirection: "row", gap: space.sm }}
      groupClass="gap-2"
      caretStyle={{ width: 2, height: 20, backgroundColor: color.foreground }}
      style={[{ flexDirection: "row", gap: space.md }, props.style ?? null]}
    />
  );
}

// ---------------------------------------------------------------------------
// Password input

export function PasswordInput(props: {
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  label?: string;
  onChange?: (value: string) => void;
  style?: StyleProp<ViewStyle>;
}) {
  const visible = signal(false);
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined ? <Label>{props.label}</Label> : null}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          height: 34,
          paddingLeft: space.lg,
          paddingRight: space.xs,
          borderRadius: radius.md,
          ...glassField(),
          opacity: props.disabled ? 0.5 : 1,
        }}
      >
        <Input
          value={props.value}
          defaultValue={props.defaultValue}
          placeholder={props.placeholder}
          disabled={props.disabled}
          invalid={props.invalid}
          masked={!visible()}
          accessibilityLabel={props.label ?? props.placeholder ?? "Password"}
          onChange={props.onChange}
          style={{ flex: 1, height: 30, borderWidth: 0, backgroundColor: "transparent", boxShadow: undefined, paddingHorizontal: 0 }}
        />
        <IconButton
          icon={visible() ? "eye-off" : "eye"}
          label={visible() ? "Hide password" : "Show password"}
          variant="ghost"
          size="sm"
          onPress={() => visible.update((current) => !current)}
        />
      </View>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Token input

export function TokenInput(props: {
  value: string[];
  onChange?: (value: string[]) => void;
  placeholder?: string;
  label?: string;
  disabled?: boolean;
  onTokenPress?: (token: string) => void;
  style?: StyleProp<ViewStyle>;
}) {
  const draft = signal("");
  const add = () => {
    const token = draft().trim();
    if (!token) return;
    props.onChange?.([...props.value, token]);
    draft.set("");
  };
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined ? <Label>{props.label}</Label> : null}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          flexWrap: "wrap",
          gap: space.xs,
          minHeight: 34,
          padding: space.xs,
          borderRadius: radius.md,
          ...glassField(),
          opacity: props.disabled ? 0.5 : 1,
        }}
      >
        {props.value.map((token) => (
          <View
            style={{
              flexDirection: "row",
              alignItems: "center",
              gap: space.xs,
              height: 22,
              paddingLeft: space.sm,
              paddingRight: space.xxs,
              borderRadius: radius.sm,
              backgroundColor: color.secondary,
              borderWidth: 1,
              borderColor: color.glassEdge,
            }}
          >
            <Text style={{ fontSize: typeScale.xs, color: color.foreground }}>{token}</Text>
            <View
              role="button"
              accessibilityLabel={`Remove ${token}`}
              onPress={() => props.onChange?.(props.value.filter((value) => value !== token))}
              style={{ width: 16, height: 16, alignItems: "center", justifyContent: "center", borderRadius: radius.xs }}
              hoverStyle={{ backgroundColor: color.hover }}
            >
              <Icon name="x" size={10} tint={color.mutedForeground} />
            </View>
          </View>
        ))}
        <Input
          value={draft()}
          placeholder={props.value.length === 0 ? props.placeholder ?? "Type and press Return" : ""}
          disabled={props.disabled}
          onChange={(value) => draft.set(value)}
          onSubmit={add}
          accessibilityLabel={props.label ?? "Add token"}
          style={{ flex: 1, minWidth: 120, height: 26, backgroundColor: "transparent", borderWidth: 0, boxShadow: undefined }}
        />
      </View>
    </View>
  );
}


const WEEKDAYS = ["Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function calendarItem(entry: { kind: string; value: number; month: number; year: number }): JSX.Element {
  if (entry.kind === "previous") return <Icon name="chevron-left" size={13} tint={color.mutedForeground} />;
  if (entry.kind === "next") return <Icon name="chevron-right" size={13} tint={color.mutedForeground} />;
  const text = entry.kind === "weekday"
    ? WEEKDAYS[entry.value] ?? ""
    : entry.kind === "month"
      ? MONTHS[entry.value - 1] ?? String(entry.value)
      : entry.kind === "monthToggle"
        ? `${MONTHS[entry.month - 1] ?? entry.month} ${entry.year}`
        : entry.kind === "yearToggle"
          ? String(entry.year)
          : String(entry.value);
  return <Text style={{ fontSize: typeScale.sm, color: color.foreground, textAlign: "center" }}>{text}</Text>;
}

// ---------------------------------------------------------------------------
// Calendar

export function Calendar(props: {
  value?: string | null;
  defaultValue?: string | null;
  onChange?: (value: string | null) => void;
  range?: boolean;
  numberOfMonths?: number;
  disabled?: boolean;
  label?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <NativeCalendar
      value={props.value}
      defaultValue={props.defaultValue}
      range={props.range}
      numberOfMonths={props.numberOfMonths ?? 1}
      accessibilityLabel={props.label}
      onChange={(event: { value: string | [string | null, string | null] | null }) => {
        const value = event.value;
        props.onChange?.(Array.isArray(value) ? (value[1] ?? value[0]) : value);
      }}
      style={[
        {
          width: 288,
          padding: space.md,
          borderRadius: radius.lg,
          ...glassField(),
          flexDirection: "column",
          gap: space.md,
        },
        props.style ?? null,
      ]}
      headerStyle={{ flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: space.sm }}
      bodyStyle={{ flexDirection: "column", gap: space.xs }}
      monthStyle={{ flexDirection: "column", gap: space.xs }}
      rowStyle={{ flexDirection: "row", justifyContent: "space-between" }}
      itemStyle={{ fontSize: typeScale.sm, color: color.foreground, textAlign: "center" }}
      itemClass="rounded-md px-1 py-1 selected:bg-secondary hover:bg-accent"
      renderItem={calendarItem}
    />
  );
}

// ---------------------------------------------------------------------------
// Date picker

export function DatePicker(props: {
  value?: string | null;
  defaultValue?: string | null;
  onChange?: (value: string | null) => void;
  placeholder?: string;
  label?: string;
  disabled?: boolean;
  range?: boolean;
  cleanable?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const text = () => (props.value !== undefined ? props.value : props.defaultValue ?? null);
  return (
    <NativeDatePicker
      value={props.value}
      defaultValue={props.defaultValue}
      range={props.range}
      cleanable={props.cleanable}
      disabled={props.disabled}
      accessibilityLabel={props.label ?? props.placeholder}
      onChange={(event: { value: string | [string | null, string | null] | null }) => {
        const value = event.value;
        props.onChange?.(Array.isArray(value) ? (value[1] ?? value[0]) : value);
      }}
      trigger={
        <View
          style={[
            {
              flexDirection: "row",
              alignItems: "center",
              gap: space.sm,
              height: 34,
              paddingHorizontal: space.lg,
              borderRadius: radius.md,
              ...glassField(),
              opacity: props.disabled ? 0.5 : 1,
            },
            props.style ?? null,
          ]}
          hoverStyle={{ borderColor: color.ring }}
        >
          <Icon name="calendar" size={14} tint={color.mutedForeground} />
          <Text style={{ flex: 1, fontSize: typeScale.base, color: text() ? color.foreground : color.mutedForeground }}>
            {text() ?? props.placeholder ?? "Pick a date"}
          </Text>
          <Icon name="chevron-down" size={14} tint={color.mutedForeground} />
        </View>
      }
      popupStyle={{
        ...glassPopover(),
        borderRadius: radius.lg,
        padding: space.md,
      }}
      calendarStyle={{ backgroundColor: "transparent" }}
      itemStyle={{ fontSize: typeScale.sm, color: color.foreground, textAlign: "center" }}
      itemClass="rounded-md px-1 py-1 selected:bg-secondary hover:bg-accent"
      renderItem={calendarItem}
    />
  );
}

// ---------------------------------------------------------------------------
// Date input (typed ISO date; a segment editor is not exposed by nsh/base)

export function DateInput(props: {
  value?: string | null;
  defaultValue?: string;
  onChange?: (value: string) => void;
  label?: string;
  disabled?: boolean;
  invalid?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined ? <Label>{props.label}</Label> : null}
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Icon name="calendar" size={14} tint={color.mutedForeground} />
        <Input
          value={props.value ?? props.defaultValue}
          placeholder="YYYY-MM-DD"
          disabled={props.disabled}
          invalid={props.invalid}
          accessibilityLabel={props.label ?? "Date"}
          onChange={props.onChange}
          style={{ flex: 1 }}
        />
      </View>
    </View>
  );
}

// ---------------------------------------------------------------------------
// Time input

export function TimeInput(props: {
  value?: string | null;
  defaultValue?: string;
  onChange?: (value: string) => void;
  label?: string;
  disabled?: boolean;
  precision?: "minute" | "second";
  hourCycle?: "h12" | "h23";
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[{ flexDirection: "column", gap: space.sm }, props.style ?? null]}>
      {props.label !== undefined ? <Label>{props.label}</Label> : null}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: space.xs,
          height: 34,
          paddingHorizontal: space.lg,
          borderRadius: radius.md,
          ...glassField(),
          opacity: props.disabled ? 0.5 : 1,
        }}
      >
        <Icon name="clock" size={14} tint={color.mutedForeground} />
        <NativeTimeField
          value={props.value}
          defaultValue={props.defaultValue}
          precision={props.precision}
          hourCycle={props.hourCycle ?? "h23"}
          disabled={props.disabled}
          accessibilityLabel={props.label}
          onChange={(event: { value: string }) => props.onChange?.(event.value)}
          style={{ flexDirection: "row", alignItems: "center", flex: 1 }}
          segmentStyle={{ fontSize: typeScale.base, color: color.foreground, fontVariant: "tabular-nums", paddingHorizontal: 2 }}
          separatorStyle={{ fontSize: typeScale.base, color: color.mutedForeground }}
        />
      </View>
    </View>
  );
}
