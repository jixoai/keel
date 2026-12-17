// C2 · InputGroup — shadcn-nsh `InputGroup` on NSH's native text fields: one
// frame around a control and its addons. The group draws the fill, the edge and
// the one focus ring; the control inside (`nsh/base` Input) draws none of them.
//
// Props — InputGroup
// | prop | type | default | notes |
// |---|---|---|---|
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | frame height and radius |
// | height | number? | – | explicit frame height (the 44px touch floor); wins over size |
// | invalid | boolean? | false | error state: destructive edge + ring |
// | disabled | boolean? | false | no presses; the control and buttons disabled; dimmed |
// | children | JSX.Element? | – | the control and its InputGroupAddons |
// | accessibilityLabel | string? | – | what screen readers call the group |
// | testID | string? | – | `id:` selector for tests |
// | style | StyleProp<ViewStyle>? | – | overrides (radius, padding, width) |
//
// Props — InputGroupInput / InputGroupTextarea
// | prop | type | default | notes |
// |---|---|---|---|
// | value / defaultValue | string? | – | controlled / first text |
// | placeholder | string? | – | shown while empty |
// | rows | number? | 3 | textarea only: minimum visible lines |
// | masked / maxLength / readonly / autoFocus | boolean/number? | – | native pass-through |
// | autoComplete | AutoComplete \| TextContentType? | – | autofill contract (a password's `current-password`) |
// | submitBehavior | "submit" \| "blurAndSubmit" \| "newline"? | – | Return's behavior |
// | onChange | (value: string) => void? | – | every edit |
// | onSubmit | (text: string) => void? | – | Return (with `submitBehavior`) |
// | disabled | boolean? | false | its own; the group's `disabled` disables it too |
// | ref | (ref: InputRef) => void? | – | `ref.focus()` puts the keys in the control |
// | accessibilityLabel | string? | placeholder | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | style | StyleProp<InputStyle>? | – | overrides the control's text |
//
// Props — InputGroupAddon
// | prop | type | default | notes |
// |---|---|---|---|
// | align | "inline-start" \| "inline-end" \| "block-start" \| "block-end" | "inline-start" | where it sits |
// | children | JSX.Element? | – | an InputGroupText, an InputGroupButton |
// | accessibilityLabel | string? | – | what screen readers call the addon |
// | testID | string? | – | `id:` selector for tests |
// | style | StyleProp<ViewStyle>? | – | overrides |
//
// Props — InputGroupText
// | prop | type | default | notes |
// |---|---|---|---|
// | children | string \| JSX.Element? | – | a string is set in the field's type, muted; an element is drawn as given |
// | testID | string? | – | `id:` selector for tests |
// | style | StyleProp<ViewStyle>? | – | overrides |
//
// Props — InputGroupButton
// | prop | type | default | notes |
// |---|---|---|---|
// | size | "xs" \| "sm" \| "icon-xs" \| "icon-sm" | "xs" | 24 / 28 px; the icon sizes are square |
// | variant | "default" \| "secondary" \| "outline" \| "ghost" \| "destructive" | "ghost" | Button's face |
// | label / icon | string? / IconName? | – | a word, a leading glyph |
// | onPress | () => void? | – | the button's own press |
// | disabled | boolean? | false | its own; the group's `disabled` disables it too |
// | accessibilityLabel | string? | label | what screen readers say |
// | testID | string? | – | `id:` selector for tests |
// | style | StyleProp<ViewStyle>? | – | overrides |
//
// States: default · focus-within (one ring on the frame) · invalid (destructive
// edge + ring) · disabled (dimmed, no presses). TUI: the group is one row; a
// press on a text addon puts the keys in the control, a press on a button is the
// button's alone.
import type { AutoComplete, InputRef, InputStyle, JSX, Signal, StyleProp, TextContentType, ViewStyle } from "nsh";
import { context, signal, Text, View } from "nsh";
import { Input as NativeInput } from "nsh/base";
import type { IconName } from "../../icons";
import { alpha, color, lineHeight, space, typeScale } from "../tokens";
import {
  controlFieldHeight,
  controlHeight,
  controlPadding,
  controlRadius,
  disabledOpacity,
  focusRing,
  glassField,
  invalidRing,
  withoutUndefined,
  type ControlSize,
} from "./styles";
import { Button, type ButtonVariant } from "./button";

/** Where an addon sits: on the control's line before it (`inline-start`) or
 * after it (`inline-end`), or on a line of its own above it (`block-start`) or
 * below it (`block-end`). The group lays its parts out in the order they are
 * written; a block addon spans the frame. */
export type InputGroupAddonAlign = "inline-start" | "inline-end" | "block-start" | "block-end";

/** A group button's size: `xs` is a 24px button, `sm` a 28px one; the `icon-`
 * sizes are squares of that height. */
export type InputGroupButtonSize = "xs" | "sm" | "icon-xs" | "icon-sm";

/** What a group's parts share: the control (so an addon's press focuses it)
 * and the size (so every part draws at one height). `disabled` on the frame
 * disables the controls inside it natively and dims the group once. */
type InputGroupContextValue = {
  input: Signal<InputRef | undefined>;
  size: () => ControlSize;
  /** The frame's resolved height: the size ladder, or the call site's touch
   * floor. The inner control is this minus its 1px edges. */
  height: () => number;
  disabled: () => boolean;
};

const inputGroup = context<InputGroupContextValue | null>(null);

function useInputGroup(): InputGroupContextValue {
  const group = inputGroup();
  if (!group) throw new Error("InputGroup parts must be used within <InputGroup>");
  return group;
}

/** The frame around a group's parts. It draws the field's shell and its one
 * focus ring; a control in it draws neither. `disabled` disables what it holds;
 * `invalid` edges the frame in the danger tone, its focus edge too. */
export function InputGroup(props: {
  size?: ControlSize;
  /** The frame's height, for a platform whose touch floor is taller than the
   * size ladder (the books shell's 44px phone controls). */
  height?: number;
  invalid?: boolean;
  disabled?: boolean;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const height = () => controlFieldHeight(size(), props.height);
  const input = signal<InputRef | undefined>(undefined);
  const disabled = () => props.disabled === true;
  return (
    <inputGroup.Provider value={{ input, size, height, disabled }}>
      <View
        testID={props.testID}
        role="group"
        accessibilityLabel={props.accessibilityLabel}
        accessibilityState={props.invalid ? { invalid: true } : undefined}
        disabled={props.disabled}
        style={[
          {
            // One frame: a row that wraps so a block addon takes a line of its
            // own, as wide as the room it is given.
            flexDirection: "row",
            flexWrap: "wrap",
            alignItems: "center",
            alignSelf: "stretch",
            minHeight: height(),
            borderRadius: controlRadius(size()),
            borderCurve: "continuous",
            ...glassField(),
            borderColor: props.invalid ? color.destructive : color.fieldEdge,
          },
          props.invalid ? invalidRing() : null,
          withoutUndefined(props.style),
        ]}
        hoverStyle={props.invalid ? invalidRing() : { borderColor: color.ring }}
        // The only focus ring: the control inside suppresses its own.
        focusWithinStyle={props.invalid ? invalidRing() : focusRing()}
        disabledStyle={{ opacity: disabledOpacity }}
      >
        {props.children}
      </View>
    </inputGroup.Provider>
  );
}

/** A group's single-line control: `nsh/base` Input with the group's text and a
 * transparent shell (no fill, no edge, no focus ring). Its ref is the group's
 * too, so an addon's press puts the keys here. */
export function InputGroupInput(props: {
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  masked?: boolean;
  autoComplete?: AutoComplete | TextContentType;
  disabled?: boolean;
  maxLength?: number;
  readonly?: boolean;
  autoFocus?: boolean;
  submitBehavior?: "submit" | "blurAndSubmit" | "newline";
  onChange?: (value: string) => void;
  onSubmit?: (text: string) => void;
  ref?: (ref: InputRef) => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<InputStyle>;
}) {
  const group = useInputGroup();
  return (
    <NativeInput
      testID={props.testID}
      value={props.value}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      masked={props.masked}
      autoComplete={props.autoComplete}
      disabled={props.disabled || group.disabled()}
      maxLength={props.maxLength}
      readonly={props.readonly}
      autoFocus={props.autoFocus}
      submitBehavior={props.submitBehavior}
      onChange={(event) => props.onChange?.(event.value)}
      onSubmit={(event) => props.onSubmit?.(event.text)}
      ref={(input) => {
        group.input.set(input);
        props.ref?.(input);
      }}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      // No frame of its own: the group's edge is the only one, and its 1px
      // border leaves the control 2px shorter than the frame.
      focusStyle={{ outlineWidth: 0 }}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[
        {
          flex: 1,
          minWidth: 0,
          height: group.height() - 2,
          paddingHorizontal: controlPadding(group.size()),
          borderRadius: 0,
          fontSize: typeScale.base,
          color: color.foreground,
          placeholderColor: color.mutedForeground,
          caretColor: color.foreground,
          selectionColor: alpha(color.primary, 0.25),
          backgroundColor: "transparent",
          borderWidth: 0,
          outlineStyle: "none",
        },
        withoutUndefined(props.style),
      ]}
    />
  );
}

/** A group's multi-line control (a composer, a note): the same ghost shell over
 * `nsh/base` Input with `multiline`; the group grows with it. */
export function InputGroupTextarea(props: {
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  rows?: number;
  maxLength?: number;
  disabled?: boolean;
  autoFocus?: boolean;
  onChange?: (value: string) => void;
  ref?: (ref: InputRef) => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<InputStyle>;
}) {
  const group = useInputGroup();
  const minHeight = () => (props.rows ?? 3) * Math.round(typeScale.base * lineHeight.relaxed) + space.lg;
  return (
    <NativeInput
      testID={props.testID}
      value={props.value}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      multiline
      maxLength={props.maxLength}
      disabled={props.disabled || group.disabled()}
      autoFocus={props.autoFocus}
      submitBehavior="newline"
      onChange={(event) => props.onChange?.(event.value)}
      ref={(input) => {
        group.input.set(input);
        props.ref?.(input);
      }}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      focusStyle={{ outlineWidth: 0 }}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[
        {
          flex: 1,
          minWidth: 0,
          minHeight: minHeight(),
          paddingHorizontal: controlPadding(group.size()),
          paddingVertical: space.sm,
          borderRadius: 0,
          fontSize: typeScale.base,
          lineHeight: typeScale.base * lineHeight.relaxed,
          textAlignVertical: "top",
          color: color.foreground,
          placeholderColor: color.mutedForeground,
          caretColor: color.foreground,
          selectionColor: alpha(color.primary, 0.25),
          backgroundColor: "transparent",
          borderWidth: 0,
          outlineStyle: "none",
        },
        withoutUndefined(props.style),
      ]}
    />
  );
}

/** What sits before or after the control. A press on it takes presses for the
 * control (an icon or a word is part of the field); a press on a button inside
 * it is the button's own and does not reach the addon. */
export function InputGroupAddon(props: {
  align?: InputGroupAddonAlign;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const group = useInputGroup();
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      // Not a stop of Tab: the control keeps the keyboard.
      focusable={false}
      onPress={() => group.input()?.focus()}
      style={[addonStyle(props.align ?? "inline-start", group.size()), withoutUndefined(props.style)]}
    >
      {props.children}
    </View>
  );
}

/** A word or a glyph beside the control: a string is set in the field's type in
 * the muted color; anything else is drawn as given. */
export function InputGroupText(props: {
  children?: string | JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      style={[{ flexDirection: "row", alignItems: "center", gap: space.sm }, withoutUndefined(props.style)]}
    >
      {typeof props.children === "string" ? (
        <Text style={{ fontSize: typeScale.base, color: color.mutedForeground }}>{props.children}</Text>
      ) : (
        props.children
      )}
    </View>
  );
}

/** A button in a group: a trailing clear, a send. Its size takes the group's
 * scale (`xs` 24px, `sm` 28px, `icon-*` square); `ghost` unless set. */
export function InputGroupButton(props: {
  size?: InputGroupButtonSize;
  variant?: ButtonVariant;
  label?: string;
  icon?: IconName;
  iconTrailing?: IconName;
  children?: JSX.Element;
  disabled?: boolean;
  loading?: boolean;
  onPress?: () => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  // A part of a group, not a free-standing button.
  const group = useInputGroup();
  const size = () => props.size ?? "xs";
  const square = () => size().startsWith("icon");
  const buttonSize = (): ControlSize => (size() === "sm" || size() === "icon-sm" ? "default" : "sm");
  const side = () => controlHeight(buttonSize());
  return (
    <Button
      variant={props.variant ?? "ghost"}
      size={buttonSize()}
      label={props.label}
      icon={props.icon}
      iconTrailing={props.iconTrailing}
      disabled={props.disabled || group.disabled()}
      loading={props.loading}
      onPress={props.onPress}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      testID={props.testID}
      style={[
        { alignSelf: "center" },
        square() ? { width: side(), paddingHorizontal: space.none } : null,
        withoutUndefined(props.style),
      ]}
    >
      {props.children}
    </Button>
  );
}

/** An addon's look: a row that keeps its size beside the control, inset the
 * field's padding on the side that faces the frame's edge; a block addon spans
 * its line. */
function addonStyle(align: InputGroupAddonAlign, size: ControlSize): StyleProp<ViewStyle> {
  const pad = controlPadding(size);
  const row: ViewStyle = {
    flexShrink: 0,
    flexDirection: "row",
    alignItems: "center",
    gap: space.sm,
  };
  switch (align) {
    case "block-start":
      return { ...row, width: "100%", paddingHorizontal: pad, paddingTop: space.xs };
    case "block-end":
      return { ...row, width: "100%", paddingHorizontal: pad, paddingBottom: space.xs };
    case "inline-end":
      return { ...row, paddingEnd: pad };
    default:
      return { ...row, paddingStart: pad };
  }
}
