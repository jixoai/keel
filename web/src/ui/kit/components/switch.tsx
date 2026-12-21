// C2 · Switch — issue #528 S3 B2: Solid Glass `Switch` (`GlassSwitch`)
// behind a thin Keel adapter.
//
// sg's row (label + optional detail, the 34×20 track trailing, 10pt vertical
// padding and top divider) is the face; the old Keel 32×18 / 28×16 track is
// deleted and the 34×20 row delta is accepted (recorded in the change docs).
//
// Legacy API → sg Switch mapping:
// - `checked`/`onChange`/`disabled`/`label` forward; `detail` and `first` are
//   sg additions (forwarded).
// - `size` is removed (2 product `size="sm"` sites dropped; sg has one row).
// - `children` is removed (0 product call sites).
// - `accessibilityLabel` and `testID`: sg's row exposes neither. A no-paint
//   `View` wrapper carries `testID` and any custom `accessibilityLabel`
//   (layout-free; the sg row keeps its own switch role and accessible name).
// - `style` is forwarded to the wrapper (caller layout only; 5 sites passed
//   `touchStyle()` — layout minHeight, no paint).
//
// Deleted: the Keel track/thumb paint (glassPrimary/glassGroove/glassKnob,
// 28/32px geometry, translate transform, hover/disabled styles) and the old
// label Text.
export type SwitchSize = "sm" | "default";

import type { ViewStyle } from "nsh";
import { View } from "nsh";
import { Switch as GlassSwitch } from "../../solid-glass";

export function Switch(props: {
  checked?: boolean;
  onChange?: (checked: boolean) => void;
  disabled?: boolean;
  label?: string;
  detail?: string;
  first?: boolean;
  accessibilityLabel?: string;
  testID?: string;
  style?: ViewStyle;
}) {
  const control = (
    <GlassSwitch
      label={props.label ?? ""}
      detail={props.detail}
      checked={props.checked ?? false}
      onChange={(next: boolean) => props.onChange?.(next)}
      disabled={props.disabled}
      first={props.first}
    />
  );
  if (props.testID === undefined && props.accessibilityLabel === undefined && props.style === undefined) return control;
  return (
    <View testID={props.testID} accessibilityLabel={props.accessibilityLabel} style={props.style}>
      {control}
    </View>
  );
}
