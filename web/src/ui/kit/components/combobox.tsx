// solid-glass-lint-ignore standard-select — the UI Kit wrapper owns the field,
// list, sheet and row styling on the native nsh/base Combobox behavior.
// C2 · Combobox — shadcn/ui `Combobox` (the cmdk vocabulary: type to filter,
// arrows to move, Return to choose) on NSH's native `nsh/base` Combobox: the
// filter field, the list (popup on desktops, sheet on touch), the keys and the
// multiple-value semantics are native; the kit supplies the shell and rows.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | items | { value, title, disabled?, group? }[] | – | the options |
// | value | string[]? | – | chosen values (app-owned) |
// | onChange | (values: string[]) => void? | – | a choice or a clear toggles the set |
// | multiple | boolean? | false | several values; the list stays open |
// | query | string? | – | controlled filter text |
// | onQueryChange | (query: string) => void? | – | every keystroke in the filter field |
// | placeholder | string? | "搜索…" | the field's placeholder |
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | the one field shell: 24 / 28 / 32 / 34 px |
// | height | number? | – | explicit shell height (the 44px touch floor); wins over size |
// | disabled | boolean? | false | dimmed, does not open |
// | invalid | boolean? | false | destructive shell border + ring |
// | cleanable | boolean? | true | a × clears the value |
// | prefix | JSX.Element? | search icon | the inline-start slot before the field (a select, a glyph) |
// | suffix | JSX.Element? | – | the inline-end slot after the trigger button |
// | accessibilityLabel | string? | – | what screen readers call the choice |
// | testID | string? | – | `id:` selector for tests |
// | inputTestID | string? | – | `id:` of the native input (the test hook for typing) |
//
// States: empty (placeholder + hint) · chosen (check at the row's end) · open ·
// disabled · invalid. TUI: the field is one row; rows are titles with `✓`.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Combobox as NativeCombobox, type OpenChangeReason, type SelectEntry, type SelectItem } from "nsh/base";
import { Icon } from "../../icons";
import { color, space, typeScale } from "../tokens";
import { controlFieldHeight, controlIconSize, controlPadding, controlRadius, focusRing, glassField, invalidRing, menuRow, popupSurface, type ControlSize } from "./styles";

export function Combobox(props: {
  items?: SelectItem[];
  value?: string[];
  onChange?: (values: string[]) => void;
  /** Controlled list visibility; omit to let the native combobox own it. */
  open?: boolean | null;
  /** Open at first while `open` is not set. */
  defaultOpen?: boolean;
  /** Reports every open/close; required when `open` is controlled. */
  onOpenChange?: (event: { open: boolean; reason: OpenChangeReason }) => void;
  multiple?: boolean;
  query?: string;
  onQueryChange?: (query: string) => void;
  placeholder?: string;
  size?: ControlSize;
  /** The shell's height, for a platform whose touch floor is taller than the
   * size ladder (the books shell's 44px phone controls). */
  height?: number;
  disabled?: boolean;
  invalid?: boolean;
  cleanable?: boolean;
  /** The inline-start slot inside the field, before the text (default: the
   * search icon). One slot: typing still goes to the single native input. */
  prefix?: JSX.Element;
  /** The inline-end slot, after the trigger button (native `nsh/base` order). */
  suffix?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  /** The id UI tests find the native input by. */
  inputTestID?: string;
  empty?: JSX.Element;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const fieldHeight = () => controlFieldHeight(size(), props.height);
  const has = (value: string) => (props.value ?? []).includes(value);
  return (
    <NativeCombobox
      testID={props.testID}
      inputTestID={props.inputTestID}
      items={props.items}
      multiple={props.multiple}
      value={props.value ?? null}
      open={props.open ?? null}
      defaultOpen={props.defaultOpen}
      onOpenChange={(event) => props.onOpenChange?.(event)}
      query={props.query ?? null}
      onQueryChange={(event) => props.onQueryChange?.(event.query)}
      placeholder={props.placeholder ?? "搜索…"}
      disabled={props.disabled}
      cleanable={props.cleanable ?? true}
      accessibilityLabel={props.accessibilityLabel}
      onChange={(event) => props.onChange?.(event.value)}
      clearButton={<Icon name="x" size={12} tint={color.mutedForeground} />}
      clearButtonAccessibilityLabel="清除选择"
      triggerButton={<Icon name="chevron-down" size={controlIconSize(size())} tint={color.mutedForeground} />}
      prefix={props.prefix ?? <Icon name="search" size={controlIconSize(size())} tint={color.mutedForeground} />}
      suffix={props.suffix}
      popupStyle={popupSurface()}
      listStyle={{ maxHeight: 260 }}
      itemStyle={[menuRow(), { fontSize: typeScale.base, color: color.popoverForeground }]}
      renderGroup={(group) => (
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, padding: space.xs }}>{group.title}</Text>
      )}
      inputStyle={{
        // The outer view is the one field shell (fill, edge, focus ring). The
        // native input paints none of it: a second shell here is what produced
        // the 30+28px double border and the chevron floating between them.
        height: fieldHeight() - 2,
        borderRadius: 0,
        borderWidth: 0,
        paddingHorizontal: 0,
        backgroundColor: "transparent",
        outlineStyle: "none",
        fontSize: typeScale.base,
        color: color.foreground,
        placeholderColor: color.mutedForeground,
      }}
      empty={
        props.empty ?? (
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, padding: space.md }}>没有匹配的项</Text>
        )
      }
      renderItem={(entry: SelectEntry) => (
        <View style={{ flexDirection: "row", alignItems: "center", justifyContent: "space-between", flex: 1 }}>
          <Text
            style={{
              fontSize: typeScale.base,
              color: entry.disabled ? color.mutedForeground : color.popoverForeground,
            }}
          >
            {entry.title}
          </Text>
          {has(entry.value) ? <Icon name="check" size={12} tint={color.primary} /> : null}
        </View>
      )}
      hoverStyle={{ borderColor: color.ring }}
      // The one ring: the shell owns it whether the host itself or the native
      // input/prefix Select inside it holds the keyboard focus.
      focusStyle={props.invalid ? invalidRing() : focusRing()}
      focusWithinStyle={props.invalid ? invalidRing() : focusRing()}
      disabledStyle={{ opacity: 0.5 }}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
          alignSelf: "stretch",
          height: fieldHeight(),
          paddingHorizontal: controlPadding(size()),
          borderRadius: controlRadius(size()),
          borderCurve: "continuous",
          ...glassField(),
          borderColor: props.invalid ? color.destructive : color.fieldEdge,
        },
        props.style ?? null,
      ]}
    />
  );
}
