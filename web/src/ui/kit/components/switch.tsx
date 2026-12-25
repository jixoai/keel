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
// - `testID`: sg's row exposes no testID. A no-paint `View` wrapper carries
//   only `testID` (and caller layout `style`); it carries no accessibility
//   label, so the native switch role is the one accessible node.
// - `accessibilityLabel`: removed. sg GlassSwitch names the role from its
//   visible `label` only (it has no accessibilityLabel prop), so the visible
//   label is the accessible name. Label-less product Switch sites gained a
//   visible label from existing i18n copy (board watcher/schedule action,
//   board sync row) or count as standalone rows with `first`; custom names
//   that differed are dropped to the visible name and recorded as an upstream
//   parity request.
// - `first`: forwarded; standalone action-row switches pass `first={true}` so
//   sg's row divider is not painted above a trailing switch.
// - `style` is forwarded to the wrapper (caller layout only; 5 sites passed
//   `touchStyle()` — layout minHeight, no paint).
//
// Deleted: the Keel track/thumb paint (glassPrimary/glassGroove/glassKnob,
// 28/32px geometry, translate transform, hover/disabled styles) and the old
// label Text.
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
  if (props.testID === undefined && props.style === undefined) return control;
  return (
    <View testID={props.testID} style={props.style}>
      {control}
    </View>
  );
}
