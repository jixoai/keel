// C3 · Tabs — shadcn/ui `Tabs` (+ List / Trigger / Content) on NSH's native
// `nsh/base` Tabs + Tab: the tab-list semantics, the arrow-key movement, the
// selected state and the natively-placed indicator are the component's; the kit
// carries the list's shell, the trigger faces and the indicator.
//
// Props — Tabs (the list)
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "line" | "default" | pill list on `muted`, or an underline list |
// | wrap | boolean? | false | flows the list onto more rows instead of scrolling sideways; the indicator is omitted because a wrapped list has no single bottom edge |
// | children | JSX.Element? | – | the Tab triggers |
// | accessibilityLabel | string? | – | what screen readers call the list (wrapper) |
// | testID | string? | – | `id:` selector for tests |
//
// Props — Tab (the trigger)
// | prop | type | default | notes |
// |---|---|---|---|
// | label | string? | – | the tab's text |
// | icon | IconName? | – | leading glyph |
// | selected | boolean? | false | the current tab (app-owned) |
// | disabled | boolean? | false | cannot be pressed; dimmed |
// | selectedStyle | StyleProp<ViewStyle>? | – | the face while selected (a tray fill for lists that carry no indicator, e.g. a wrapped list) |
// | underline | boolean? | false | while selected, draws the selection underline under this tab (for a wrapped list, whose shared native indicator has no single bottom edge); it reads as `<tab testID>-underline` |
// | onPress | () => void? | – | select this tab (also fired by arrow keys) |
//
// Props — TabsContent: `value` (this panel's tab), `current` (the selected
// tab), `children` — renders only while they match (shadcn's `TabsContent`).
//
// States: selected · unselected · disabled · hover. TUI: the terminal draws the
// selected tab bold (an underline when the app underlines its label).
import type { Bounds, JSX, StyleProp, ViewRef, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Tab as NativeTab, Tabs as NativeTabs } from "nsh/base";
import { Icon, type IconName } from "../../icons";
import { color, radius, space, typeScale, weight } from "../tokens";
import { glassTabsActive, glassTabsTray } from "./styles";

export type TabsVariant = "default" | "line";

export function Tabs(props: {
  variant?: TabsVariant;
  wrap?: boolean;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
}) {
  const line = () => (props.variant ?? "default") === "line";
  const wrap = () => props.wrap === true;
  return (
    <View
      testID={props.testID}
      role="tablist"
      accessibilityLabel={props.accessibilityLabel}
      style={{ flexDirection: "column", width: wrap() ? "100%" : undefined }}
    >
      <NativeTabs
        indicatorStyle={
          wrap()
            ? undefined
            : line()
              ? {
                  height: 2,
                  bottom: 0,
                  borderRadius: radius.pill,
                  borderCurve: "continuous",
                  backgroundColor: color.foreground,
                }
              : {
                  ...glassTabsActive(),
                  top: 2,
                  bottom: 2,
                  borderRadius: radius.sm,
                  borderCurve: "continuous",
                }
        }
        style={{
          flexDirection: "row",
          flexWrap: wrap() ? "wrap" : "nowrap",
          alignItems: "center",
          gap: line() ? space.md : space.xxs,
          rowGap: wrap() ? space.xxs : undefined,
          padding: line() ? 0 : 3,
          borderRadius: line() ? 0 : radius.lg,
          borderCurve: "continuous",
          ...(line()
            ? { backgroundColor: "transparent", borderBottomWidth: 1, borderBottomColor: color.border }
            : glassTabsTray()),
        }}
      >
        {props.children}
      </NativeTabs>
    </View>
  );
}

export function Tab(props: {
  ref?: ViewRef | ((node: ViewRef) => void);
  label?: string;
  icon?: IconName;
  selected?: boolean;
  disabled?: boolean;
  onPress?: () => void;
  onLayout?: (event: { bounds: Bounds }) => void;
  children?: JSX.Element;
  accessibilityLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
  selectedStyle?: StyleProp<ViewStyle>;
  underline?: boolean;
}) {
  return (
    <NativeTab
      onLayout={props.onLayout}
      ref={props.ref}
      testID={props.testID}
      selected={props.selected}
      disabled={props.disabled}
      onPress={props.onPress}
      selectedStyle={props.selectedStyle}
      accessibilityLabel={props.accessibilityLabel ?? props.label}
      hoverStyle={{ backgroundColor: props.selected ? undefined : color.hover }}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "center",
          gap: space.xs,
          height: 26,
          paddingHorizontal: space.lg,
          borderRadius: radius.md,
          borderCurve: "continuous",
        },
        props.style ?? null,
      ]}
    >
      {props.icon ? (
        <Icon name={props.icon} size={14} tint={props.selected ? color.foreground : color.mutedForeground} />
      ) : null}
      {props.label !== undefined ? (
        <Text
          style={{
            fontSize: typeScale.base,
            fontWeight: props.selected ? weight.medium : weight.regular,
            color: props.disabled ? color.mutedForeground : props.selected ? color.foreground : color.mutedForeground,
          }}
        >
          {props.label}
        </Text>
      ) : null}
      {props.children}
      {props.underline === true && props.selected === true ? (
        <View
          testID={props.testID ? `${props.testID}-underline` : undefined}
          style={{
            position: "absolute",
            left: space.xs,
            right: space.xs,
            bottom: 0,
            height: 2,
            borderRadius: radius.pill,
            borderCurve: "continuous",
            backgroundColor: color.foreground,
            pointerEvents: "none",
          }}
        />
      ) : null}
    </NativeTab>
  );
}

export function TabsContent(props: { value: string; current?: string; children?: JSX.Element; testID?: string }) {
  return (
    <If when={props.value === props.current}>
      <View testID={props.testID} style={{ paddingTop: space.lg, flexDirection: "column" }}>
        {props.children}
      </View>
    </If>
  );
}
