// C4 · NavStack — shadcn-nsh v0.20.0 `NavStack` / `NavPage` / `PageHeader`
// extracted onto NSH's native `nsh/base` NavStack and NavPage (routes, page
// mounting, back handling and native headers are native; the kit carries the
// desktop/web header and the page fill).
//
// Props — NavStack<R>
// | prop | type | default | notes |
// |---|---|---|---|
// | state | NavStackState<R>? | – | caller-owned routes (`createNavStack`); omit with `initialRoutes` |
// | initialRoutes | R[]? | [] | convenience state when `state` is absent |
// | onChange | (routes: readonly R[]) => void? | – | routes changed, bottom to top |
// | children | (route: R, index: () => number) => JSX.Element | – | render a page per route |
// | testID / style | – | – | standard selectors and overrides |
//
// Props — NavPage
// | prop | type | default | notes |
// |---|---|---|---|
// | title | string? | – | the page title (system header on mobile; kit header on desktop/web) |
// | headerRight | JSX.Element? | – | trailing header item |
// | header | JSX.Element \| ((page: NavPageSlot) => JSX.Element)? | – | custom header; replaces the kit header |
// | backLabel | string? | "返回" | back button accessible label |
// | onBackPress / popOnBack | – | – | back callback runs first; `popOnBack={false}` keeps the page |
// | children | JSX.Element? | – | page content |
//
// Props — PageHeader
// | prop | type | default | notes |
// |---|---|---|---|
// | title | string \| (() => string)? | – | header title (reactive function allowed) |
// | right | JSX.Element? | – | trailing item |
// | above | () => boolean | – | whether a page stands below (shows the back button) |
// | back | () => void? | – | back button press |
// | backLabel | string? | "返回" | back button accessible label |
//
// States: root (title only) · stacked (back button + title, pop/back) · custom
// header slot · disabled back (`popOnBack={false}` reports without popping).
// TUI: routes update and the back button reports through the native stack.
import type { JSX, StyleProp, ViewStyle } from "nsh";
import { context, Text, View } from "nsh";
import {
  NavPage as BaseNavPage,
  NavStack as BaseNavStack,
  createNavStack,
  type NavPageProps as BaseNavPageProps,
  type NavStackProps as BaseNavStackProps,
} from "nsh/base";
import { color, space, typeScale, weight } from "../tokens";
import { IconButton } from "./button";

export { createNavStack };
export type { NavStackChangeEvent, NavStackState } from "nsh/base";

/** What a page reads from the stack it stands in: depth and how to leave it. */
export type NavPageSlot = {
  /** The pages on the stack, the one shown included. */
  pages: () => number;
  /** Runs the page's `onBackPress`, then pops when `popOnBack` allows. */
  back: () => void;
};

/** A stack's props: routes/state and the rest of `nsh/base`'s NavStack. */
export type NavStackProps<R> = Omit<BaseNavStackProps<R>, "state" | "onChange" | "class"> & {
  state?: BaseNavStackProps<R>["state"];
  /** First routes when `state` is not provided. */
  initialRoutes?: R[];
  /** Reports routes changed, bottom to top. */
  onChange?: (routes: readonly R[]) => void;
};

/** The page's header: an element, or a function of the page slot. */
export type NavPageHeader = JSX.Element | ((page: NavPageSlot) => JSX.Element);

/** A page's props: native NavPage options plus the kit header/custom slot. */
export type NavPageProps = Omit<BaseNavPageProps, "header" | "class"> & {
  header?: NavPageHeader;
  /** Back button's accessible label (default "返回"). */
  backLabel?: string;
};

/** Desktop/web page header props. */
export type PageHeaderProps = {
  /** Title text or reactive accessor. */
  title?: string | (() => string);
  /** Trailing slot. */
  right?: JSX.Element;
  /** Whether a page stands below this one. */
  above: () => boolean;
  /** Back button press. */
  back?: () => void;
  /** Back button's accessible label (default "返回"). */
  backLabel?: string;
  testID?: string;
  style?: StyleProp<ViewStyle>;
};

const NavPageSlotContext = context<NavPageSlot | null>(null);

export function NavStack<R>(props: NavStackProps<R>) {
  const fallback = props.state == null ? createNavStack<R>(props.initialRoutes ?? []) : null;
  const state = () => props.state ?? fallback!;
  const slot: NavPageSlot = {
    pages: () => state().routes().length,
    back: () => state().pop(),
  };
  return (
    <NavPageSlotContext.Provider value={slot}>
      <BaseNavStack
        state={state()}
        testID={props.testID}
        onChange={(event) => props.onChange?.(event.routes)}
        style={[{ flex: 1, backgroundColor: color.background }, props.style ?? null]}
      >
        {props.children}
      </BaseNavStack>
    </NavPageSlotContext.Provider>
  );
}

export function PageHeader(props: PageHeaderProps) {
  const title = () => (typeof props.title === "function" ? props.title() : props.title ?? "");
  return (
    <View
      testID={props.testID}
      style={[
        {
          height: 48,
          flexDirection: "row",
          alignItems: "center",
          gap: space.md,
          paddingHorizontal: space.lg,
          backgroundColor: color.panel,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        },
        props.style ?? null,
      ]}
    >
      <If when={props.above()}>
        <IconButton
          testID={props.testID ? `${props.testID}-back` : undefined}
          icon="chevron-left"
          label={props.backLabel ?? "返回"}
          onPress={props.back}
        />
      </If>
      <Text
        style={{
          flexGrow: 1,
          flexShrink: 1,
          flexBasis: 0,
          fontSize: typeScale.base,
          fontWeight: weight.semibold,
          color: color.foreground,
          numberOfLines: 1,
          textOverflow: "ellipsis",
        }}
      >
        {title()}
      </Text>
      {props.right}
    </View>
  );
}

export function NavPage(props: NavPageProps) {
  const slot = NavPageSlotContext();
  const { header: ownHeader, backLabel, children, style, ...rest } = props;
  const above = () => slot != null && slot.pages() > 1;
  const back = () => {
    props.onBackPress?.();
    if (props.popOnBack !== false) slot?.back();
  };
  const pageSlot: NavPageSlot = { pages: () => slot?.pages() ?? 1, back };
  const hasHeader = () => props.title != null || props.headerRight != null || above();
  const header =
    ownHeader == null ? (
      <If when={hasHeader()}>
        <PageHeader
          title={props.title}
          right={props.headerRight}
          back={slot ? back : undefined}
          above={above}
          backLabel={backLabel}
        />
      </If>
    ) : typeof ownHeader === "function" ? (
      ownHeader(pageSlot)
    ) : (
      ownHeader
    );
  return (
    <BaseNavPage {...rest} header={header} style={[{ flex: 1 }, style ?? null]}>
      {children}
    </BaseNavPage>
  );
}
