// C3 · Item — shadcn-nsh v0.20.0 `Item` / `ItemGroup` / `ItemSeparator` /
// `ItemMedia` / `ItemContent` / `ItemTitle` / `ItemDescription` /
// `ItemActions` / `ItemHeader` / `ItemFooter` extracted onto NSH views with
// Keel tokens (solid-glass surfaces, the 4px space ladder, the type scale).
// The family is layout only: no chosen state, role or press of its own; a
// chosen row is the app's, and a pressable row wraps its parts itself.
//
// Props — Item
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "outline" \| "muted" | "default" | bare row / hairline edge / muted well |
// | size | "default" \| "sm" | "default" | roomy two-line row / tighter one-line row |
// | selectable | boolean? | true | the row's words select and copy together |
// | children | JSX.Element? | – | media, content and actions |
// | testID / style / …view props | – | – | every `View` prop passes through |
//
// Props — ItemGroup
// | prop | type | default | notes |
// |---|---|---|---|
// | children | JSX.Element? | – | `Item`s and `ItemSeparator`s (a list on the web) |
// | testID / style / …view props | – | – | `role="list"`, `ul` on the web |
//
// Props — ItemSeparator
// | prop | type | default | notes |
// |---|---|---|---|
// | children | JSX.Element? | – | optional content beside the rule |
// | testID / style / …view props | – | – | a hairline; `role="none"`, `li` on the web |
//
// Props — ItemMedia
// | prop | type | default | notes |
// |---|---|---|---|
// | variant | "default" \| "icon" \| "image" | "default" | app content / icon tile / clipping frame |
// | testID / style / …view props | – | – | fixed square for the icon and image tiles |
//
// Props — ItemContent / ItemActions / ItemHeader / ItemFooter
// | prop | type | default | notes |
// |---|---|---|---|
// | children | JSX.Element? | – | content column / trailing controls / full-width lines |
// | testID / style / …view props | – | – | every `View` prop passes through |
//
// Props — ItemTitle / ItemDescription
// | prop | type | default | notes |
// |---|---|---|---|
// | children | JSX.Element? | – | the row's label / its quieter second line |
// | testID / style / …text props | – | – | every `Text` prop passes through |
//
// States: default · hover/selected come from the caller (the family is layout
// only) · `outline` edge · `muted` well · `sm` density · empty (no content).
// TUI: the group is a list, each row reads as its title and description, and
// the icon tile draws its glyph.
import type { JSX, StyleProp, TextProps, TextStyle, ViewProps, ViewStyle } from "nsh";
import { split, Text, View } from "nsh";
import { color, radius, space, touchTarget, typeScale, weight } from "../tokens";
import { controlHeight, corners } from "./styles";

/** The row's surface: `default` draws nothing, `outline` its hairline edge,
 * `muted` the muted well a section's content sits in. */
export type ItemVariant = "default" | "outline" | "muted";

/** The row's density: `default` leaves room for a title and a description,
 * `sm` is one line tighter. */
export type ItemSize = "default" | "sm";

/** What sits before the content: the app's own view, the icon tile, or the
 * square frame that clips an image. */
export type ItemMediaVariant = "default" | "icon" | "image";

/** A list of items (`role="list"`, a `ul` on the web). */
export type ItemGroupProps = ViewProps;

/** A hairline between items (`role="none"`, a `li` on the web). */
export type ItemSeparatorProps = ViewProps;

/** One row: media, content and actions. Layout only. */
export type ItemProps = ViewProps & {
  variant?: ItemVariant;
  size?: ItemSize;
  selectable?: boolean;
};

/** What sits before a row's content. */
export type ItemMediaProps = ViewProps & { variant?: ItemMediaVariant };

/** A row's title and description column. */
export type ItemContentProps = ViewProps;

/** A row's title. */
export type ItemTitleProps = TextProps;

/** A quieter line under a row's title, wrapping to two lines. */
export type ItemDescriptionProps = TextProps;

/** What sits at a row's end. */
export type ItemActionsProps = ViewProps;

/** A full-width line above a row's content. */
export type ItemHeaderProps = ViewProps;

/** A full-width line under a row's content. */
export type ItemFooterProps = ViewProps;

/** The icon tile's side: a control's box plus one 8px step (40px). */
const itemIconTile = (): number => controlHeight("lg") + space.md;

/** The image frame's side: the touch floor less one 8px step (36px). */
const itemImageTile = (): number => touchTarget - space.md;

/** A row's padding and gap: `sm` takes one ladder step off each side. */
const itemRowBox = (size: ItemSize): ViewStyle =>
  size === "sm"
    ? { paddingVertical: space.sm, paddingHorizontal: space.md, gap: space.sm }
    : { paddingVertical: space.md, paddingHorizontal: space.lg, gap: space.md };

/** One row's surface, edge and corners, read when it draws so a theme switch
 * repaints it. */
const itemRow = (variant: ItemVariant, size: ItemSize): ViewStyle => ({
  ...itemRowBox(size),
  flexDirection: "row",
  flexWrap: "wrap",
  alignItems: "center",
  minHeight: touchTarget,
  borderRadius: radius.control,
  ...corners(),
  borderWidth: 1,
  borderColor: variant === "outline" ? color.border : "transparent",
  backgroundColor: variant === "muted" ? color.muted : "transparent",
});

/** A list of items: a column, one 8px step apart. */
const itemGroup = (): ViewStyle => ({
  flexDirection: "column",
  gap: space.md,
  width: "100%",
});

/** A hairline between items, one 4px step above and below. */
const itemSeparator = (): ViewStyle => ({
  height: 1,
  backgroundColor: color.border,
  marginVertical: space.xs,
});

/** The title and description: a column that takes the room the row leaves. */
const itemContent = (): ViewStyle => ({
  flexGrow: 1,
  flexShrink: 1,
  // A base of 0 lets the content take the room left of the controls and wrap
  // its words inside it instead of growing past them.
  flexBasis: 0,
  flexDirection: "column",
  gap: space.xxs,
});

/** The title: the row's label, not a section heading. */
const itemTitle = (): TextStyle => ({
  alignSelf: "flex-start",
  fontSize: typeScale.base,
  fontWeight: weight.medium,
  color: color.foreground,
});

/** The description: a step quieter and muted, cut after two lines. */
const itemDescription = (): TextStyle => ({
  fontSize: typeScale.caption,
  color: color.mutedForeground,
  numberOfLines: 2,
});

/** The controls at the row's end: buttons, a badge, a toggle. */
const itemActions = (): ViewStyle => ({
  flexShrink: 0,
  flexDirection: "row",
  alignItems: "center",
  gap: space.md,
  userSelect: "none",
});

/** A line across the whole row: a title one side, a word the other. */
const itemFullLine = (): ViewStyle => ({
  flexBasis: "100%",
  flexDirection: "row",
  alignItems: "center",
  justifyContent: "space-between",
  gap: space.md,
});

/** A list of items; a `ul` on the web. */
export function ItemGroup(props: ItemGroupProps) {
  const [own, rest] = split(props, ["web", "class", "classList", "style"]);
  return (
    <View
      {...rest}
      role="list"
      web={{ element: "ul", ...own.web }}
      class={own.class}
      classList={own.classList}
      style={[itemGroup(), own.style ?? null]}
    >
      {props.children}
    </View>
  );
}

/** A hairline between items; a `li` with `role="none"` on the web. */
export function ItemSeparator(props: ItemSeparatorProps) {
  const [own, rest] = split(props, ["web", "class", "classList", "style", "children"]);
  return (
    <View
      {...rest}
      role="none"
      web={{ element: "li", ...own.web }}
      class={own.class}
      classList={own.classList}
      style={[itemSeparator(), own.style ?? null]}
    >
      {own.children}
    </View>
  );
}
/** One row, `variant="default"` and `size="default"` unless told otherwise; a
 * `li` on the web. Layout only: the caller owns chosen and pressed states. */
export function Item(props: ItemProps) {
  const [own, rest] = split(props, ["variant", "size", "selectable", "web", "class", "classList", "style"]);
  return (
    <View
      {...rest}
      selectable={own.selectable ?? true}
      web={{ element: "li", ...own.web }}
      class={own.class}
      classList={own.classList}
      style={[itemRow(own.variant ?? "default", own.size ?? "default"), own.style ?? null]}
    >
      {props.children}
    </View>
  );
}

/** A row's media: the app's own content, an icon's tile, or a frame that clips
 * an image. */
export function ItemMedia(props: ItemMediaProps) {
  const [own, rest] = split(props, ["variant", "class", "classList", "style", "children"]);
  const variant = () => own.variant ?? "default";
  const tile = (): ViewStyle => {
    if (variant() === "default") return {};
    const side = variant() === "icon" ? itemIconTile() : itemImageTile();
    return {
      width: side,
      height: side,
      borderRadius: radius.control,
      ...corners(),
      backgroundColor: color.muted,
      ...(variant() === "icon" ? { borderWidth: 1, borderColor: color.border } : { overflow: "hidden" as const }),
    } as ViewStyle;
  };
  return (
    <View
      {...rest}
      class={own.class}
      classList={own.classList}
      style={[
        {
          flexShrink: 0,
          alignItems: "center",
          justifyContent: "center",
          userSelect: "none",
        },
        tile(),
        own.style ?? null,
      ]}
    >
      {own.children}
    </View>
  );
}

/** A row's title and description. */
export function ItemContent(props: ItemContentProps) {
  const [own, rest] = split(props, ["class", "classList", "style", "children"]);
  return (
    <View {...rest} class={own.class} classList={own.classList} style={[itemContent(), own.style ?? null]}>
      {own.children}
    </View>
  );
}

/** A row's title. */
export function ItemTitle(props: ItemTitleProps) {
  const [own, rest] = split(props, ["class", "classList", "style", "children"]);
  return (
    <Text {...rest} class={own.class} classList={own.classList} style={[itemTitle(), own.style ?? null]}>
      {own.children}
    </Text>
  );
}

/** A quieter line under a row's title. */
export function ItemDescription(props: ItemDescriptionProps) {
  const [own, rest] = split(props, ["class", "classList", "style", "children"]);
  return (
    <Text {...rest} class={own.class} classList={own.classList} style={[itemDescription(), own.style ?? null]}>
      {own.children}
    </Text>
  );
}

/** What sits at a row's end. */
export function ItemActions(props: ItemActionsProps) {
  const [own, rest] = split(props, ["class", "classList", "style", "children"]);
  return (
    <View {...rest} class={own.class} classList={own.classList} style={[itemActions(), own.style ?? null]}>
      {own.children}
    </View>
  );
}

/** A line across the row above its content. */
export function ItemHeader(props: ItemHeaderProps) {
  const [own, rest] = split(props, ["class", "classList", "style", "children"]);
  return (
    <View {...rest} class={own.class} classList={own.classList} style={[itemFullLine(), own.style ?? null]}>
      {own.children}
    </View>
  );
}

/** A line across the row under its content. */
export function ItemFooter(props: ItemFooterProps) {
  const [own, rest] = split(props, ["class", "classList", "style", "children"]);
  return (
    <View {...rest} class={own.class} classList={own.classList} style={[itemFullLine(), own.style ?? null]}>
      {own.children}
    </View>
  );
}
