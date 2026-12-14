// C2 · Input — shadcn/ui `Input` on NSH's native text field (`nsh/base`
// Input): typing, caret, selection, IME, submit — all native; the kit carries
// the shell (height, radius, border, padding) and the sizes.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | 24 / 28 / 32 / 34 px |
// | height | number? | – | overrides the size's height (the 44px touch floor) |
// | value | string? | – | controlled text |
// | defaultValue | string? | – | first text when uncontrolled |
// | placeholder | string? | – | shown while empty |
// | masked | boolean? | false | password-style hiding |
// | invalid | boolean? | false | error state: destructive border + ring |
// | disabled | boolean? | false | no focus, no typing; dimmed |
// | onSubmit | (text: string) => void? | – | Return (with `submitBehavior`) |
// | onChange | (value: string) => void? | – | every edit |
// | onBlur | () => void? | – | the field lost the focus (native) |
// | maxLength / readonly / autoFocus | number/boolean? | – | native pass-through |
// | accessibilityLabel | string? | placeholder | what screen readers say |
// | testID | string? | – | `id:` selector for tests (also how `type` finds it) |
// | focusStyle | StyleProp<ViewStyle>? | kit ring | focus-only appearance override; invalid state stays destructive |
//
// States: default · hover (border lightens) · focus ring · disabled (dimmed,
// unfocusable) · invalid (destructive ring) · empty (placeholder shows). TUI:
// one editable row; `type("id:…")` types into it.
import type { InputStyle, StyleProp, ViewStyle } from "nsh";
import { Input as NativeInput } from "nsh/base";
import { alpha, color, typeScale } from "../tokens";
import { controlHeight, controlPadding, controlRadius, focusRing, glassField, invalidRing, withoutUndefined, type ControlSize } from "./styles";

export function Input(props: {
  size?: ControlSize;
  /** The visual field height. A phone toolbar passes 44 (the touch floor);
   * otherwise `size` decides. */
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
  onBlur?: () => void;
  accessibilityLabel?: string;
  testID?: string;
  focusStyle?: StyleProp<ViewStyle>;
  style?: StyleProp<InputStyle>;
}) {
  const size = () => props.size ?? "default";
  return (
    <NativeInput
      testID={props.testID}
      value={props.value}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      masked={props.masked}
      disabled={props.disabled}
      multiline={props.multiline}
      maxLength={props.maxLength}
      readonly={props.readonly}
      autoFocus={props.autoFocus}
      submitBehavior={props.submitBehavior}
      onChange={(event) => props.onChange?.(event.value)}
      onSubmit={(event) => props.onSubmit?.(event.text)}
      onBlur={() => props.onBlur?.()}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      hoverStyle={{ borderColor: color.ring }}
      focusStyle={props.invalid ? invalidRing() : props.focusStyle ?? focusRing()}
      disabledStyle={{ opacity: 0.5 }}
      style={[
        {
          ...glassField(),
          height: props.height ?? controlHeight(size()),
          minWidth: 0,
          borderRadius: controlRadius(size()),
          borderCurve: "continuous",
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
