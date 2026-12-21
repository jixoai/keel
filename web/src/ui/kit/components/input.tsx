// C2 · Input — issue #528 S3 B2: Solid Glass `Input` behind a thin Keel
// adapter. The glass frame, the leading icon slot, the trailing slot and the
// 30/36 field heights are sg's as-is.
//
// Legacy API → sg Input mapping:
// - `size`: `default`/`field`/`lg`/`md` → sg `md` (36pt); `sm` → sg `sm`
//   (30pt). The old 24/28/32/34 ladder and its 44px touch `height` override
//   are dropped (accepted delta, phone reachability verified in evidence).
// - `height`, `multiline` are removed: sg Input has no height prop and is
//   single-line (product's only multiline field is `composer.tsx`'s
//   `nsh/base` Input, not this kit component). Textarea is the multiline kit
//   primitive.
// - `focusStyle` is removed: sg owns its focus ring (session-list's borderless
//   search field migrated to sg's native field; see B2 call-site notes).
// - `invalid` maps onto sg's invalid edge + accessibilityState.invalid.
// - `error` is an sg addition forwarded to sg's error field.
// - `readonly`/`autoFocus`/`submitBehavior` are forwarded through sg's host
//   prop passthrough (they stay in the adapter's type; no product call site
//   passes readonly/autoFocus today).
// - `value`/`defaultValue`/`placeholder`/`masked`/`maxLength`/`disabled`/
//   `onChange`/`onSubmit`/`onBlur`/`onFocus`/`accessibilityLabel`/`testID`/
//   `style` (caller-owned layout only) forward as-is.
// - `icon`/`trailing` are sg additions (not gaps): use them for leading and
//   trailing slots.
//
// Deleted: the Keel field paint (glassField, control heights, token text,
// invalid/hover/focus rings) and `size` geometry helpers.
import type { JSX, ViewStyle } from "nsh";
import { Input as GlassInput } from "../../solid-glass";
import type { IconName } from "../../icons";
import { glassIconName } from "./icon-alias";
import type { ControlSize } from "./styles";

export function Input(props: {
  size?: ControlSize | "md";
  value?: string;
  defaultValue?: string;
  placeholder?: string;
  masked?: boolean;
  invalid?: boolean;
  error?: string;
  disabled?: boolean;
  maxLength?: number;
  readonly?: boolean;
  autoFocus?: boolean;
  submitBehavior?: "submit" | "blurAndSubmit" | "newline";
  onChange?: (value: string) => void;
  onSubmit?: (text: string) => void;
  onBlur?: () => void;
  onFocus?: () => void;
  accessibilityLabel?: string;
  testID?: string;
  icon?: IconName;
  trailing?: JSX.Element;
  style?: ViewStyle;
}) {
  return (
    <GlassInput
      size={props.size === "sm" ? "sm" : "md"}
      value={props.value}
      defaultValue={props.defaultValue}
      placeholder={props.placeholder}
      masked={props.masked}
      invalid={props.invalid}
      error={props.error}
      disabled={props.disabled}
      maxLength={props.maxLength}
      readonly={props.readonly}
      autoFocus={props.autoFocus}
      submitBehavior={props.submitBehavior}
      onChange={(value) => props.onChange?.(value)}
      onSubmit={(text) => props.onSubmit?.(text)}
      onBlur={() => props.onBlur?.()}
      onFocus={() => props.onFocus?.()}
      accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
      icon={props.icon ? glassIconName(props.icon) : undefined}
      trailing={props.trailing}
      testID={props.testID}
      style={props.style}
    />
  );
}
