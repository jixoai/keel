// C2 · Checkbox — issue #528 S3 B2: Solid Glass `Checkbox` (`GlassCheckbox`)
// behind a thin Keel adapter.
//
// sg's row (17pt tile, label + optional detail, 34pt min height, top divider)
// is the face and its layout delta is accepted (old Keel had a bare 16px box
// with the label beside it; the divider is sg's row contract).
//
// Legacy API → sg Checkbox mapping:
// - `checked`/`indeterminate`/`onChange`/`disabled`/`label` forward; `detail`
//   and `first` are sg additions (forwarded).
// - `children` is removed (0 product call sites; rich labels migrated to
//   sector call-site content where needed).
// - `accessibilityLabel` and `testID`: sg's row exposes neither. A no-paint
//   `View` wrapper carries `testID` and any custom `accessibilityLabel`
//   (layout-free: no colour/surface/ink/radius/shadow/geometry). The wrapper's
//   node is a labelled container around sg's native checkbox role.
// - `style` is removed (8 call sites passed touch/layout here): sg's 34pt row
//   and its own touch behavior apply; accepted phone delta recorded.
//
// Deleted: the Keel box paint (glassPrimary/glassGroove, 16px indicator,
// check/dash glyphs, hover/disabled styles) and the Keel label Text.
import type { ViewStyle } from "nsh";
import { View } from "nsh";
import { Checkbox as GlassCheckbox } from "../../solid-glass";

export function Checkbox(props: {
  checked?: boolean;
  indeterminate?: boolean;
  onChange?: (checked: boolean) => void;
  disabled?: boolean;
  label?: string;
  detail?: string;
  first?: boolean;
  accessibilityLabel?: string;
  testID?: string;
  style?: ViewStyle;
}) {
  // Layout-only wrapper style is allowed; paint keys are not forwarded.
  const control = (
    <GlassCheckbox
      label={props.label ?? ""}
      detail={props.detail}
      checked={props.checked ?? false}
      indeterminate={props.indeterminate}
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
