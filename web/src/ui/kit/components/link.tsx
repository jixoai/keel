// C4 · Link — shadcn-nsh v0.20.0 `Link` extracted onto NSH's native
// `nsh/base` Link (link role, keyboard activation, disabled/current state,
// press/open reporting and hit slop are native; the kit carries the token ink,
// underline and external arrow).
//
// Props
// | prop | type | default | notes |
// |---|---|---|---|
// | href | string \| null? | – | destination URL or app path |
// | title | string \| null? | – | destination title/hint (native link) |
// | openWith | "system" \| "app"? | "system" | who opens `href`; `app` calls `onOpen` |
// | onOpen | (event: { href: string }) => void? | – | the link opened its href |
// | onPress | () => void? | – | the link was pressed |
// | label | string? | – | visible text; omit when `children` carries it |
// | current | boolean? | false | the page this link names is the current page |
// | visited | boolean? | false | the app has opened it before (muted ink) |
// | quiet | boolean? | false | muted, no static underline |
// | inline | boolean? | false | sits inline rather than as a self-starting row |
// | icon | boolean? | false | external arrow after the label |
// | disabled | boolean? | false | no presses; muted ink and disabled fade |
// | children | JSX.Element? | – | richer content after the label |
// | accessibilityLabel | string? | label | what screen readers say |
// | accessibilityHint | string? | – | what activation does, for screen readers |
// | testID | string? | – | `id:` selector for tests |
// | style / hoverStyle / activeStyle / focusStyle / disabledStyle | StyleProp? | – | overrides |
//
// States: default (link ink + underline) · hover/active · focus ring · current
// (foreground, semibold) · visited/quiet (muted) · external (arrow) · disabled
// (muted, dimmed, rejects presses). TUI: enabled links render as terminal
// hyperlinks; activation reports through the native link.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { Text, View } from "nsh";
import { Link as NativeLink, type LinkProps as BaseLinkProps } from "nsh/base";
import { Icon } from "../../icons";
import { color, iconSize, radius, space, typeScale, weight } from "../tokens";
import { corners, disabledOpacity, focusRing } from "./styles";

export function Link(
  props: Omit<BaseLinkProps, "children" | "style" | "hoverStyle" | "activeStyle" | "focusStyle" | "disabledStyle"> & {
    /** A quiet link (a footer's): muted ink and no static underline. */
    quiet?: boolean;
    /** The page it names is the one shown. */
    current?: boolean;
    /** The app has opened it before (muted ink). */
    visited?: boolean;
    /** Inline on a paragraph's baseline rather than a self-starting row. */
    inline?: boolean;
    /** External arrow after the label. */
    icon?: boolean;
    /** Visible text; omit when `children` carries it. */
    label?: string;
    /** Richer content after the label. */
    children?: JSX.Element;
    style?: StyleProp<ViewStyle>;
    hoverStyle?: StyleProp<ViewStyle>;
    activeStyle?: StyleProp<ViewStyle>;
    focusStyle?: StyleProp<ViewStyle>;
    disabledStyle?: StyleProp<ViewStyle>;
  },
) {
  const {
    quiet,
    visited,
    inline,
    icon,
    label,
    children,
    style,
    hoverStyle,
    activeStyle,
    focusStyle,
    disabledStyle,
    accessibilityLabel,
    ...rest
  } = props;
  const ink = () => {
    if (props.disabled) return color.mutedForeground;
    if (props.current) return color.foreground;
    if (visited || quiet) return color.mutedForeground;
    return color.link;
  };
  const underlined = () => !quiet && !props.disabled;
  return (
    <NativeLink
      {...rest}
      accessibilityLabel={accessibilityLabel ?? label}
      hoverStyle={[{ opacity: 0.86 }, hoverStyle ?? null]}
      activeStyle={[{ opacity: 0.72 }, activeStyle ?? null]}
      focusStyle={[focusRing(), focusStyle ?? null]}
      disabledStyle={[{ opacity: disabledOpacity }, disabledStyle ?? null]}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          alignSelf: inline ? undefined : "flex-start",
          borderRadius: radius.xs,
          ...corners(),
        },
        style ?? null,
      ]}
    >
      {label !== undefined ? (
        <Text
          style={{
            fontSize: typeScale.base,
            fontWeight: props.current ? weight.semibold : weight.medium,
            color: ink(),
            textDecorationLine: underlined() ? "underline" : undefined,
          }}
        >
          {label}
        </Text>
      ) : null}
      {children}
      {icon ? (
        <View style={{ pointerEvents: "none" }}>
          <Icon name="external" size={iconSize.xs} tint={ink()} />
        </View>
      ) : null}
    </NativeLink>
  );
}
