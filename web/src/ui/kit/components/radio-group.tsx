// C2 · RadioGroup — issue #528 S3 B2: Solid Glass `RadioGroup` + `Radio`
// (`GlassRadioGroup`/`GlassRadio`) composed per option behind a thin Keel
// adapter.
//
// Legacy API → sg composition:
// - `options[]` → one sg `Radio` per option: `label` → sg label,
//   `checked` = (value === option.value), `disabled` = group or option
//   disabled, `onChange` → `onChange(option.value)`.
// - `orientation` → sg `axis` (`horizontal` / `vertical`).
// - `disabled` applies to every option (sg Radio takes disabled per option).
// - `accessibilityLabel` → sg RadioGroup's own label prop.
// - `testID` → a no-paint `View` wrapper (sg RadioGroup exposes no testID);
//   `style` is forwarded to the wrapper (caller layout only).
// - `optionStyle` is removed (3 product call sites dropped their touch style;
//   sg Radio rows are 34pt fixed; the phone delta is recorded).
//
// Deleted: the old `nsh/base` RadioGroup/Radio render and the Keel ring/dot
// paint (glassPrimary/glassGroove, 16px ring, 6px dot, hover/disabled styles).
import type { StyleProp, ViewStyle } from "nsh";
import { View } from "nsh";
import { Radio as GlassRadio, RadioGroup as GlassRadioGroup } from "../../solid-glass";

export function RadioGroup(props: {
  value?: string;
  options?: { value: string; label: string; disabled?: boolean }[];
  onChange?: (value: string) => void;
  disabled?: boolean;
  orientation?: "vertical" | "horizontal";
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const group = (
    <GlassRadioGroup
      accessibilityLabel={props.accessibilityLabel}
      axis={props.orientation === "horizontal" ? "horizontal" : "vertical"}
    >
      {(props.options ?? []).map((option) => (
        <GlassRadio
          label={option.label}
          checked={props.value === option.value}
          disabled={!!props.disabled || !!option.disabled}
          onChange={() => props.onChange?.(option.value)}
        />
      ))}
    </GlassRadioGroup>
  );
  if (props.testID === undefined && props.style === undefined) return group;
  return (
    <View testID={props.testID} style={props.style}>
      {group}
    </View>
  );
}
