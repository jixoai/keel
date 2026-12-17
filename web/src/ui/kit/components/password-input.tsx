// C2 · PasswordInput — shadcn-nsh v0.20.0 `PasswordInput`: a group's frame
// around a masked text field, with the eye in its trailing addon that shows
// the text. The frame, the single focus ring, the control and the addon are the
// kit's own InputGroup parts (`nsh/base` Input owns typing and masking); this
// component adds the visibility state and the toggle, exactly as upstream.
//
// Props — PasswordInput
// | prop | type | default | notes |
// |---|---|---|---|
// | value | string? | – | controlled text |
// | defaultValue | string? | "" | first text when uncontrolled |
// | onChange / onValueChange | (value: string) => void? | – | every edit; `onValueChange` mirrors shadcn-nsh's name |
// | onSubmit | (text: string) => void? | – | Return |
// | visible | boolean? | – | controlled: the text reads as typed instead of dots |
// | defaultVisible | boolean? | false | first visibility when `visible` is absent |
// | onVisibleChange | (visible: boolean) => void? | – | the eye asked for the other state |
// | invalid | boolean? | false | destructive frame edge + focus ring |
// | disabled | boolean? | false | frame dims, control takes no keys, eye takes no press |
// | placeholder | string? | – | shown while empty |
// | autoComplete | AutoComplete \| TextContentType? | "current-password" | what autofill is told it holds |
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | frame height and radius |
// | height | number? | – | explicit frame height (the 44px touch floor) |
// | maxLength / readonly / autoFocus | number/boolean? | – | native pass-through |
// | children | JSX.Element? | – | replaces the trailing eye (a clear button beside it) |
// | accessibilityLabel | string? | placeholder | what screen readers call the field |
// | testID | string? | – | `id:` selector for the frame |
// | inputTestID | string? | – | `id:` selector for the editable control |
// | toggleTestID | string? | – | `id:` selector for the trailing eye |
//
// Props — PasswordInputToggle
// | prop | type | default | notes |
// |---|---|---|---|
// | accessibilityLabel | string? | "显示密码" / "隐藏密码" | what the press does |
// | disabled | boolean? | group's | its own; the frame's disables it too |
// | onPress | () => void? | – | after the visibility flip |
// | testID | string? | – | `id:` selector for tests |
//
// States: masked · shown · focus-within ring · invalid (destructive edge +
// ring) · disabled (dimmed, no presses) · empty (placeholder). TUI: the
// control stays the one editable row; the toggle reports its state through its
// accessibility label.
import type { AutoComplete, JSX, StyleProp, TextContentType, ViewStyle } from "nsh";
import { context, signal } from "nsh";
import type { ControlSize } from "./styles";
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from "./input-group";

/** What a password input's parts share: whether the text shows, how to flip
 * it, and whether the control is disabled. Read where used, so a part follows
 * its root. */
type PasswordInputAxes = {
  shown: () => boolean;
  toggle: () => void;
  disabled: () => boolean;
};

const PasswordInputContext = context<PasswordInputAxes | null>(null);

/** A masked text field with a trailing eye that shows the text. */
export function PasswordInput(props: {
  value?: string;
  defaultValue?: string;
  onChange?: (value: string) => void;
  onValueChange?: (value: string) => void;
  onSubmit?: (text: string) => void;
  visible?: boolean;
  defaultVisible?: boolean;
  onVisibleChange?: (visible: boolean) => void;
  invalid?: boolean;
  disabled?: boolean;
  placeholder?: string;
  autoComplete?: AutoComplete | TextContentType;
  size?: ControlSize;
  height?: number;
  maxLength?: number;
  readonly?: boolean;
  autoFocus?: boolean;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  inputTestID?: string;
  toggleTestID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const internal = signal(props.defaultVisible ?? false);
  const shown = () => props.visible ?? internal();
  const disabled = () => !!props.disabled;
  const toggle = () => {
    if (disabled()) return;
    const next = !shown();
    if (props.visible === undefined) internal.set(next);
    props.onVisibleChange?.(next);
  };
  return (
    <PasswordInputContext.Provider value={{ shown, toggle, disabled }}>
      <InputGroup
        size={props.size}
        height={props.height}
        invalid={props.invalid}
        disabled={props.disabled}
        testID={props.testID}
        style={props.style}
      >
        <InputGroupInput
          testID={props.inputTestID}
          value={props.value}
          defaultValue={props.defaultValue}
          placeholder={props.placeholder}
          masked={!shown()}
          // What the platform's autofill is told it holds: a password the user
          // has, unless the app says it is one they are choosing.
          autoComplete={props.autoComplete ?? "current-password"}
          disabled={props.disabled}
          maxLength={props.maxLength}
          readonly={props.readonly}
          autoFocus={props.autoFocus}
          onChange={(value) => {
            props.onChange?.(value);
            props.onValueChange?.(value);
          }}
          onSubmit={(text) => props.onSubmit?.(text)}
          accessibilityLabel={props.accessibilityLabel ?? props.placeholder}
        />
        <InputGroupAddon align="inline-end">
          {props.children ?? <PasswordInputToggle testID={props.toggleTestID} />}
        </InputGroupAddon>
      </InputGroup>
    </PasswordInputContext.Provider>
  );
}

/** The eye that shows a password input's text, and hides it again: an eye
 * while the text is masked, an eye with its slash while it is shown, in the
 * frame's trailing addon. */
export function PasswordInputToggle(props: {
  accessibilityLabel?: string;
  disabled?: boolean;
  onPress?: () => void;
  testID?: string;
}) {
  const input = PasswordInputContext();
  const shown = () => input?.shown() ?? false;
  // Not under a PasswordInput there is nothing to show and no press.
  const disabled = () => props.disabled ?? input?.disabled() ?? true;
  return (
    <InputGroupButton
      testID={props.testID}
      size="icon-xs"
      variant="ghost"
      icon={shown() ? "eye-off" : "eye"}
      accessibilityLabel={props.accessibilityLabel ?? (shown() ? "隐藏密码" : "显示密码")}
      disabled={disabled()}
      onPress={() => {
        input?.toggle();
        props.onPress?.();
      }}
    />
  );
}
