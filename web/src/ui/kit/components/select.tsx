// solid-glass-lint-ignore standard-select — the UI Kit wrapper owns the trigger,
// popup/sheet and row styling on the native nsh/base Select behavior.
// C2 · Select — shadcn/ui `Select` on NSH's native `nsh/base` Select: the list,
// the popup/sheet placement, the keys (arrows, Home/End, typeahead), the
// controlled `value` and the AT trigger value are native; the kit supplies the
// trigger shell and the row look.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | items | { value, title, disabled?, group? }[] | – | the options, in order |
// | value | string \| null? | – | chosen value (app-owned) |
// | defaultValue | string? | – | first value when uncontrolled |
// | onChange | (value: string \| null) => void? | – | a choice (null: cleared) |
// | placeholder | string? | "请选择" | shown while nothing is chosen |
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | trigger height |
// | variant | "default" \| "ghost" | "default" | `ghost` draws no fill, edge, radius or shadow — for a composite shell's inline slot |
// | height | number? | – | explicit trigger height; wins over size (phone 44). A ghost trigger ignores it: the composite shell owns the height. |
// | searchable | boolean? | false | a filter field above the rows |
// | disabled | boolean? | false | does not open; dimmed |
// | invalid | boolean? | false | destructive trigger border + ring |
// | placement / align | "top"\|"bottom" / "start"\|"center"\|"end"? | "bottom"/"start" | desktop popup side |
// | triggerLeading | JSX.Element? | – | a mark before the trigger's title (the chosen provider's logo) |
// | renderItemLeading | (entry) => JSX.Element? | – | a mark before each row's title (the row's provider logo) |
// | accessibilityLabel | string? | – | what screen readers call the choice |
// | testID | string? | – | `id:` selector for tests |
//
// States: empty (placeholder) · chosen · open (expanded trigger) · disabled ·
// invalid. TUI: the trigger is one row with the chosen title and `▾`.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Select as NativeSelect, type OpenChangeReason, type SelectEntry, type SelectItem } from "nsh/base";
import { Icon } from "../../icons";
import { color, radius, space, typeScale } from "../tokens";
import { controlFieldHeight, controlHeight, controlIconSize, controlPadding, controlRadius, corners, focusRing, glassField, invalidRing, menuRow, popupSurface, withoutUndefined, type ControlSize } from "./styles";

export type { SelectItem };

export function Select(props: {
  items?: SelectItem[];
  value?: string | null;
  defaultValue?: string | null;
  /** Controlled list visibility; omit to let the native select own it. */
  open?: boolean | null;
  /** Open at first while `open` is not set. */
  defaultOpen?: boolean;
  /** Reports every open/close; required when `open` is controlled. */
  onOpenChange?: (event: { open: boolean; reason: OpenChangeReason }) => void;
  onChange?: (value: string | null) => void;
  placeholder?: string;
  size?: ControlSize;
  /** `ghost` removes the trigger's own fill, edge, radius and shadow so it can
   * sit inside a composite field's single shell (a Combobox prefix, a group). */
  variant?: "default" | "ghost";
  /** The trigger's height, for a platform whose touch floor is taller than the
   * size ladder (the books shell's 44px phone controls). */
  height?: number;
  searchable?: boolean;
  searchPlaceholder?: string;
  disabled?: boolean;
  invalid?: boolean;
  placement?: "top" | "bottom" | "left" | "right";
  align?: "start" | "center" | "end";
  /** A mark before the trigger's title (the chosen provider's logo). */
  triggerLeading?: JSX.Element;
  /** A mark before each row's title (the row's provider logo). */
  renderItemLeading?: (entry: SelectEntry) => JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const ghost = () => (props.variant ?? "default") === "ghost";
  const title = () => props.items?.find((item) => item.value === props.value)?.title;
  return (
    <NativeSelect
      testID={props.testID}
      items={props.items}
      value={props.value}
      defaultValue={props.defaultValue}
      open={props.open ?? null}
      defaultOpen={props.defaultOpen}
      onOpenChange={(event) => props.onOpenChange?.(event)}
      placeholder={props.placeholder ?? "请选择"}
      searchable={props.searchable}
      searchPlaceholder={props.searchPlaceholder}
      disabled={props.disabled}
      placement={props.placement ?? "bottom"}
      align={props.align ?? "start"}
      offset={4}
      accessibilityLabel={props.accessibilityLabel}
      onChange={(event) => props.onChange?.(event.value)}
      popupStyle={popupSurface()}
      listStyle={{ maxHeight: 260 }}
      itemStyle={[
        menuRow(),
        { fontSize: typeScale.base, color: color.popoverForeground },
      ]}
      renderGroup={(group) => (
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, padding: space.xs }}>{group.title}</Text>
      )}
      searchStyle={{
        ...glassField(),
        height: controlHeight("sm"),
        borderRadius: controlRadius("sm"),
        borderCurve: "continuous",
        paddingHorizontal: space.sm,
        fontSize: typeScale.sm,
        color: color.foreground,
        placeholderColor: color.mutedForeground,
      }}
      empty={
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, padding: space.md }}>没有可选项</Text>
      }
      clearButton={<Icon name="x" size={12} tint={color.mutedForeground} />}
      clearButtonAccessibilityLabel="清除选择"
      renderItem={(entry: SelectEntry) => (
        <View style={{ flexDirection: "row", alignItems: "center", justifyContent: "space-between", flex: 1 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1, minWidth: 0 }}>
            {props.renderItemLeading?.(entry) ?? null}
            <Text
              style={{
                flexShrink: 1,
                minWidth: 0,
                fontSize: typeScale.base,
                color: entry.disabled ? color.mutedForeground : color.popoverForeground,
              }}
            >
              {entry.title}
            </Text>
          </View>
          {entry.value === props.value ? <Icon name="check" size={12} tint={color.primary} /> : null}
        </View>
      )}
      trigger={
        <View
          style={{
            ...(ghost() ? null : glassField()),
            flexDirection: "row",
            alignItems: "center",
            justifyContent: "space-between",
            gap: space.sm,
            ...(ghost()
              ? {
                  // No second shell: the composite field owns the fill, edge
                  // and focus ring; this trigger only lays out its text/mark.
                  // `height: "100%"` (not alignSelf): nsh/base places the
                  // trigger absolutely inside its own band, so a stretch does
                  // not reach it — the trigger would size to its text row and
                  // sit on the shell's top edge (the issue #77 baseline).
                  // The minHeight is the ladder's shell minus its two 1px
                  // edges: a ghost used on its own (outside a composite) keeps
                  // a field-sized press target instead of collapsing to the
                  // 14px text row, and inside a 34px shell it fits exactly.
                  alignSelf: "stretch",
                  height: "100%",
                  minHeight: controlFieldHeight(size(), props.height) - 2,
                  backgroundColor: "transparent",
                  borderWidth: 0,
                  borderRadius: 0,
                  boxShadow: "none",
                  paddingHorizontal: space.xs,
                }
              : {
                  height: props.height ?? controlHeight(size()),
                  paddingHorizontal: controlPadding(size()),
                  borderRadius: controlRadius(size()),
                  borderCurve: "continuous",
                  borderColor: props.invalid ? color.destructive : color.fieldEdge,
                }),
          }}
        >
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1, minWidth: 0 }}>
            {props.triggerLeading ?? null}
            <Text
              style={{
                flexShrink: 1,
                minWidth: 0,
                fontSize: typeScale.base,
                lineHeight: typeScale.base,
                numberOfLines: 1,
                textOverflow: "ellipsis",
                color: props.disabled
                  ? color.mutedForeground
                  : title() === undefined
                    ? color.mutedForeground
                    : color.foreground,
              }}
            >
              {title() ?? props.placeholder ?? "请选择"}
            </Text>
          </View>
          <Icon name="chevron-down" size={controlIconSize(size())} tint={color.mutedForeground} />
        </View>
      }
      hoverStyle={ghost() ? undefined : { borderColor: color.ring }}
      // A ghost trigger is a part of a composite shell: the shell owns the one
      // focus ring (Combobox's focusWithinStyle / InputGroup's focusWithinStyle).
      // Drawing one here would be the second ring the composite contract bans.
      focusStyle={ghost() ? undefined : props.invalid ? invalidRing() : focusRing()}
      disabledStyle={{ opacity: 0.5 }}
      style={[{ alignSelf: "stretch", borderRadius: ghost() ? 0 : controlRadius(size()), ...corners() }, withoutUndefined(props.style)]}
    />
  );
}
