// C2 · Segmented — a one-of-N switch (shadcn-nsh's Tabs grammar without the
// tab panels): one tray exactly one field tall, options that fill it, and one
// selection. The tray's 1px edge is an inset shadow, not layout, so it never
// takes height from the options' touch target.
//
// This is the books shell's verified tray lifted into the kit: `size="field"`
// is the form/toolbar height (34px; a phone passes `height={fieldHeight()}` or
// `fieldHeightProp()` for the 44px floor), while `sm`/`default`/`lg` stay the
// dense ladder. Options carry no height of their own — they stretch to the
// tray — so a segment sits on the same baseline as the input beside it.
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | items | { id, label, count?, icon?, disabled?, accessibilityLabel? }[] | – | the options, in order |
// | value | T | – | the chosen id (app-owned) |
// | onSelect | (id: T) => void | – | a press chooses the option |
// | size | "sm" \| "default" \| "lg" \| "field" | "default" | tray height 24 / 28 / 32 / 34 |
// | height | number? | – | explicit tray height (the 44px touch floor); wins over size |
// | fullWidth | boolean? | false | stretch the tray and split it equally; default is content width |
// | disabled | boolean? | false | every option is disabled |
// | itemAccessibilityPrefix | string? | – | read before each option's label (unless the item has its own accessibilityLabel) |
// | accessibilityLabel | string? | – | what screen readers call the tray |
// | testID | string? | – | `id:` selector; an option is `${testID}-${id}` |
//
// States: selected · unselected · hover · disabled. TUI: the tray is one row
// of labels; the selected option carries accessibilityState.selected.
import type { StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Icon, type IconName } from "../../icons";
import { color, radius, space, typeScale, weight } from "../tokens";
import { controlFieldHeight, controlIconSize, controlPadding, controlRadius, focusRing, type ControlSize } from "./styles";

export function Segmented<T extends string>(props: {
  testID?: string;
  accessibilityLabel?: string;
  /** Prefixes each option's accessibility label (`时间范围 今天`). */
  itemAccessibilityPrefix?: string;
  items: ReadonlyArray<{
    id: T;
    label: string;
    count?: string;
    icon?: IconName;
    disabled?: boolean;
    /** What screen readers call the option. Defaults to the visible label;
     * use it when the visual `count` carries meaning (「任务图，3 条」). */
    accessibilityLabel?: string;
  }>;
  value: T;
  disabled?: boolean;
  onSelect: (id: T) => void;
  size?: ControlSize;
  /** The tray's height for a platform whose touch floor is taller than the
   * size ladder (the books shell's 44px phone controls). */
  height?: number;
  /** Stretch the tray and give every option an equal share. The default is a
   * content-sized tray: a full-width tray with content-sized options leaves a
   * dead tail, which is never a valid composition. */
  fullWidth?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const size = () => props.size ?? "default";
  const trayHeight = () => controlFieldHeight(size(), props.height);
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.accessibilityLabel}
      style={[
        {
          flexDirection: "row",
          alignSelf: props.fullWidth ? "stretch" : "flex-start",
          gap: space.xxs,
          height: trayHeight(),
          borderRadius: controlRadius(size()),
          borderCurve: "continuous",
          backgroundColor: color.muted,
          // The 1px edge is an inset shadow: drawn over the tray, it takes no
          // height from the options and needs no border-width arithmetic.
          boxShadow: `inset 0 0 0 1px ${color.border}`,
        },
        props.style ?? null,
      ]}
    >
      <Each of={props.items} key={(item) => item.id}>
        {(item) => {
          const active = () => props.value === item().id;
          const disabled = () => props.disabled === true || item().disabled === true;
          return (
            <View
              testID={props.testID ? `${props.testID}-${item().id}` : undefined}
              role="button"
              focusable={!disabled()}
              onPress={() => {
                if (!disabled()) props.onSelect(item().id);
              }}
              accessibilityLabel={
                item().accessibilityLabel ??
                (props.itemAccessibilityPrefix ? `${props.itemAccessibilityPrefix} ${item().label}` : item().label)
              }
              accessibilityState={{ selected: active(), disabled: disabled() }}
              hoverStyle={active() || disabled() ? undefined : { backgroundColor: color.hover }}
              focusStyle={disabled() ? undefined : focusRing()}
              style={{
                flexGrow: props.fullWidth ? 1 : 0,
                flexShrink: props.fullWidth ? 1 : 0,
                ...(props.fullWidth ? { flexBasis: 0 } : { flexBasis: "auto" }),
                minWidth: 0,
                // No height of its own: the tray is the one height source and
                // the option fills it (the books shell's verified pattern).
                alignSelf: "stretch",
                alignItems: "center",
                justifyContent: "center",
                gap: space.xs,
                paddingHorizontal: controlPadding(size()),
                borderRadius: radius.xs,
                borderCurve: "continuous",
                backgroundColor: active() && !disabled() ? color.selected : "transparent",
                opacity: disabled() ? 0.5 : 1,
              }}
            >
              {item().icon ? (
                <Icon
                  name={item().icon!}
                  size={controlIconSize(size())}
                  tint={disabled() ? color.mutedForeground : active() ? color.foreground : color.mutedForeground}
                />
              ) : null}
              <Text
                style={{
                  fontSize: size() === "sm" ? typeScale.xs : typeScale.sm,
                  lineHeight: size() === "sm" ? typeScale.xs : typeScale.sm,
                  fontWeight: weight.medium,
                  numberOfLines: 1,
                  textOverflow: "ellipsis",
                  color: disabled() ? color.mutedForeground : active() ? color.foreground : color.mutedForeground,
                }}
              >
                {item().label}
                {item().count ? ` ${item().count}` : ""}
              </Text>
            </View>
          );
        }}
      </Each>
    </View>
  );
}
