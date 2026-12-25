// C2 · Toggle — slice 2A: Solid Glass's `Toggle` behind a thin Keel adapter
// (issue #519, change keel-ui-sg-migration-slice2); `ToggleGroup` is a direct
// re-export of Solid Glass's data API.
//
// Why Toggle keeps an adapter instead of a bare re-export: Solid Glass's Toggle
// is controlled-only (`pressed` + `onChange`) and does not read the kit's
// `TouchTargetContext`, so a bare re-export would drop (a) the uncontrolled
// `defaultPressed` / `onPressedChange` shape the toolbar harnesses drive and
// (b) the 44×44 touch floor a `ToolbarItem` provides on a phone. The adapter
// owns those two behaviours and the old `variant` / `size` props, then renders
// `sg.Toggle` for the face, motion and pressed/disabled semantics. It is not a
// second implementation of the control.
//
// The old ToggleGroup (multiple child toggles, `value: string[]`) is replaced
// by sg's data API (`options`, `value: string | null`, `onChange`, `axis`).
// It had zero product call sites; the gallery and the P0 harness render the
// data API now, and the removed multiple-selection shape is recorded in the
// change spec.
import type { JSX, ViewStyle } from "nsh";
import { signal } from "nsh";
import { Toggle as GlassToggle, type IconName } from "../../solid-glass";
import { alpha, color, touchTarget } from "../tokens";
import { TouchTargetContext } from "./touch-target";

export type ToggleSize = "sm" | "default" | "lg";
export type ToggleVariant = "default" | "outline" | "tint";

/** One pressed button on the Solid Glass face, with the kit's uncontrolled
 * shape and its toolbar touch floor. */
export function Toggle(props: {
  pressed?: boolean;
  defaultPressed?: boolean;
  variant?: ToggleVariant;
  size?: ToggleSize;
  label?: string;
  icon?: IconName;
  disabled?: boolean;
  onPressedChange?: (pressed: boolean) => void;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: ViewStyle;
}) {
  const internal = signal(props.defaultPressed ?? false);
  const compact = TouchTargetContext();
  const pressed = () => props.pressed ?? internal();
  const variantStyle = (): ViewStyle => {
    if (props.variant === "outline") return { borderWidth: 1, borderColor: color.border };
    if (props.variant === "tint") {
      return pressed()
        ? { backgroundColor: alpha(color.primary, 0.12), borderWidth: 1, borderColor: alpha(color.primary, 0.35) }
        : { borderWidth: 1, borderColor: color.border };
    }
    return {};
  };
  return (
    <GlassToggle
      testID={props.testID}
      pressed={pressed()}
      disabled={props.disabled}
      label={props.label}
      icon={props.icon}
      size={props.size === "sm" ? "sm" : props.size === "lg" ? "lg" : "md"}
      accessibilityLabel={props.accessibilityLabel}
      onChange={(next) => {
        if (props.pressed === undefined) internal.set(next);
        props.onPressedChange?.(next);
      }}
      style={{
        ...variantStyle(),
        ...(props.style ?? {}),
        ...(compact() ? { minWidth: touchTarget, minHeight: touchTarget } : {}),
      }}
    >
      {props.children}
    </GlassToggle>
  );
}

export { ToggleGroup } from "../../solid-glass";
