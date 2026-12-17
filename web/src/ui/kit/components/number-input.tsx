// C2 · NumberInput — shadcn-nsh v0.20.0 `NumberInput` on NSH's native number
// field (`nsh/base` NumberInput): typing, caret, the spin-button keys, min/max
// clamping, step buttons and screen reader increment/decrement are native; the
// kit carries the solid-glass well, the token text, the step buttons' faces and
// the invalid/focus rings. Upstream's `split` (minus before the field, plus
// after it) and `pair` (chevrons stacked at the field's end) layouts are kept.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | value | number \| null? | – | controlled number; `null` while the field reads as none |
// | defaultValue | number \| null? | null | first number when uncontrolled |
// | min / max | number \| null? | – | clamps steps and the value when the field is left / submitted |
// | step | number? | 1 | how far a step goes (Up/Down, the buttons, PageUp/PageDown ×10) |
// | steps | "split" \| "pair" | "pair" | button layout; changing it rebuilds the native field |
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | 24 / 28 / 32 / 34 px |
// | height | number? | – | overrides the size's height (the 44px touch floor) |
// | placeholder | string? | – | shown while empty |
// | invalid | boolean? | false | destructive edge + focus ring |
// | disabled | boolean? | false | no typing/steps/focus; dimmed |
// | readOnly | boolean? | false | text selectable, no typing or steps |
// | prefix / suffix | JSX.Element? | – | a currency sign / unit inside the well |
// | onValueChange | (value: number \| null) => void? | – | every change (typing, step, leave) |
// | onSubmit | (value: number \| null) => void? | – | Return, held to min/max |
// | onFocus / onBlur | () => void? | – | the native field took / lost focus |
// | accessibilityLabel | string? | placeholder | what screen readers call the field |
// | testID | string? | – | `id:` selector for tests |
//
// States: default · hover (edge lightens) · focus-within ring · invalid
// (destructive edge + ring) · disabled (dimmed) · empty (placeholder) ·
// at min/max (the dead step dims). TUI: the native spin button and its two
// step buttons carry the number.
import type { InputStyle, JSX, StyleProp, ViewStyle } from "nsh";
import { NumberInput as NativeNumberInput } from "nsh/base";
import { Icon } from "../../icons";
import { alpha, color, space, typeScale } from "../tokens";
import {
  controlHeight,
  controlIconSize,
  controlPadding,
  controlRadius,
  corners,
  disabledOpacity,
  focusRing,
  glassField,
  invalidRing,
  withoutUndefined,
  type ControlSize,
} from "./styles";

export type NumberInputSteps = "pair" | "split";

/** A number field with step buttons, shaped like the kit's other fields. */
export function NumberInput(props: {
  value?: number | null;
  defaultValue?: number | null;
  min?: number | null;
  max?: number | null;
  step?: number;
  steps?: NumberInputSteps;
  size?: ControlSize;
  height?: number;
  placeholder?: string;
  invalid?: boolean;
  disabled?: boolean;
  readOnly?: boolean;
  prefix?: JSX.Element;
  suffix?: JSX.Element;
  onValueChange?: (value: number | null) => void;
  onSubmit?: (value: number | null) => void;
  onFocus?: () => void;
  onBlur?: () => void;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const height = () => props.height ?? controlHeight(size());
  const split = () => (props.steps ?? "pair") === "split";
  const stepLane = () => (split() ? controlHeight(size()) : space["2xl"]);
  const glyph = () => (split() ? controlIconSize(size()) : controlIconSize(size()) - 2);

  // Split puts one step on each side of the field, `pair` stacks the two
  // chevrons in a column at the well's end. The native component reads the
  // layout when it mounts, so each layout is its own branch.
  const stepButton = (side: "decrement" | "increment"): StyleProp<ViewStyle> => {
    const border = { borderColor: color.border, borderWidth: 0 };
    if (split()) {
      return {
        ...border,
        width: stepLane(),
        alignItems: "center",
        justifyContent: "center",
        ...(side === "decrement" ? { borderRightWidth: 1 } : { borderLeftWidth: 1 }),
      };
    }
    return {
      ...border,
      flex: 1,
      alignItems: "center",
      justifyContent: "center",
      ...(side === "decrement" ? { borderTopWidth: 1 } : null),
    };
  };

  const stepClasses = () =>
    split()
      ? "enabled:hover:bg-muted active:bg-secondary disabled:opacity-50"
      : "flex-1 enabled:hover:bg-muted active:bg-secondary disabled:opacity-50";
  return (
    <NativeNumberInput
      testID={props.testID}
      value={props.value}
      defaultValue={props.defaultValue}
      min={props.min}
      max={props.max}
      step={props.step}
      disabled={props.disabled}
      readonly={props.readOnly}
      placeholder={props.placeholder}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      controlsRight={!split()}
      controlsStyle={split() ? undefined : { flexDirection: "column", width: stepLane(), borderLeftWidth: 1, borderLeftColor: color.border }}
      decrementButton={<Icon name={split() ? "minus" : "chevron-down"} size={glyph()} tint={color.mutedForeground} />}
      incrementButton={<Icon name={split() ? "plus" : "chevron-up"} size={glyph()} tint={color.mutedForeground} />}
      decrementButtonStyle={stepButton("decrement")}
      incrementButtonStyle={stepButton("increment")}
      decrementButtonClass={stepClasses()}
      incrementButtonClass={stepClasses()}
      prefix={props.prefix}
      suffix={props.suffix}
      onChange={(event) => props.onValueChange?.(event.value)}
      onSubmit={(event) => props.onSubmit?.(event.value)}
      onFocus={() => props.onFocus?.()}
      onBlur={() => props.onBlur?.()}
      hoverStyle={{ borderColor: props.invalid ? color.destructive : color.ring }}
      focusWithinStyle={props.invalid ? invalidRing() : focusRing()}
      disabledStyle={{ opacity: disabledOpacity }}
      style={[
        {
          height: height(),
          flexDirection: "row",
          alignItems: "stretch",
          overflow: "hidden",
          borderRadius: controlRadius(size()),
          ...corners(),
          ...glassField(),
        },
        props.invalid ? { borderColor: color.destructive } : null,
        withoutUndefined(props.style),
      ]}
      inputStyle={numberText(size())}
    />
  );
}

/** The field's text: the label size, tabular figures, the kit's ink tokens. */
function numberText(size: ControlSize): StyleProp<InputStyle> {
  return {
    flex: 1,
    minWidth: 0,
    paddingHorizontal: controlPadding(size),
    fontSize: typeScale.base,
    color: color.foreground,
    placeholderColor: color.mutedForeground,
    caretColor: color.foreground,
    selectionColor: alpha(color.primary, 0.25),
  };
}
