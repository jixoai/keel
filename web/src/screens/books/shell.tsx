// Quiet Workshop shell · #228 · 2026-12-12；材质与一级导航 · #381 · 2026-12-16。
// 原始需求：让工作内容优先；用稳定、带文字的紧凑导航替代编号章节。
// #381：一级导航严格参考 macOS 侧栏——展开是带分节标题的文字列表，收起后
// 完全隐藏（系统栏的按钮恢复）；手机端是 4 项 + 「更多」的底部导航，更多展开为
// 完整长列表的 BottomSheet。表面材质由 `resolveShellMaterial` 按宿主解析
// （macOS Liquid Glass / Vibrancy、Windows Mica、Web/Linux 渐变回退）。
// 本文件只管导航、手机 tabs 与章节纸面。数据与能力仍来自原 store。
import type { JSX } from "nsh";
import { effect, platform, safeAreaInsets, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import {
  Button, box, color, currentShellHost, iconSize, paneWidth, radius,
  resolveShellMaterial, rowHeight, ScrollArea, Sheet, shellWindowSurface, shellSurfaceStyle, space,
  typeScale, weight, column, corners, workshop, touchTarget, overlayHeight, font, tracking,
} from "../../ui/kit";
import { Icon } from "../../ui/icons";
import { store } from "../../data/store";
import { botAccess } from "../../data/bots";
import { identityStream } from "../../data/identity-stream";
import { canAny } from "../../data/permissions";
import { can } from "../../data/capabilities";
import { isMobile, Kicker, touchStyle, BOOK_PAPER_MAX_WIDTH_PX } from "./common";
import {
  mobilePrimaryPartition,
  primaryNavNarrow,
  visiblePrimaryNav,
  type ChapterId,
  type PrimaryNavEntry,
} from "./nav-model";
import { primaryNavCollapsedNow, restorePrimaryNavCollapsed } from "./nav-state";

export type { ChapterId };

/** The primary list's gate: the chapter's keys/feature, and the settings door
 * (ungated, as before). */
const entryVisible = (entry: PrimaryNavEntry): boolean =>
  (!entry.keys || canAny(entry.keys)) && (!entry.feature || can(entry.feature));

/** The one navigation result per entry: chapters open their route, settings
 * opens the settings page. No page reads a role name. */
export const openPrimaryNavEntry = (entry: PrimaryNavEntry): void => {
  if (entry.id === "settings") {
    store.openSettings();
    return;
  }
  store.openChapter(entry.id);
};

const entryLabel = (entry: PrimaryNavEntry): string => t(entry.labelKey);
const entryAccessibilityLabel = (entry: PrimaryNavEntry): string =>
  entry.id === "settings"
    ? t("shell.openSettings")
    : t("shell.openChapter", { chapter: entryLabel(entry) });

/** One labelled row: the macOS sidebar's icon + text + selected pill. */
function PrimaryNavRow(props: {
  entry: PrimaryNavEntry;
  testID?: string;
  onSelect: () => void;
  /** The phone's sheet draws the same row at the 44px touch floor. */
  mobile?: boolean;
}) {
  const active = () => store.route() === props.entry.id;
  return (
    <Button
      testID={props.testID}
      variant="ghost"
      accessibilityLabel={entryAccessibilityLabel(props.entry)}
      selected={active()}
      onPress={props.onSelect}
      hoverStyle={{ backgroundColor: active() ? color.sidebarAccent : color.hover }}
      activeStyle={{ backgroundColor: active() ? color.sidebarAccent : color.selected }}
      style={{
        height: props.mobile ? touchTarget : rowHeight.head,
        flexDirection: "row",
        justifyContent: "flex-start",
        alignItems: "center",
        gap: space.md,
        paddingHorizontal: space.md,
        borderRadius: radius.md,
        ...corners(),
        backgroundColor: active() ? color.sidebarAccent : "transparent",
      }}
    >
      {/* The persisted position marker: a 3px jade rail, the same selected
          language the session rows use, kept in layout even when idle so the
          icon and label never shift. */}
      <View
        accessibilityElementsHidden
        style={{
          width: box.selectionRail,
          height: space.xl,
          flexShrink: 0,
          borderRadius: radius.pill,
          backgroundColor: active() ? color.brand : "transparent",
        }}
      />
      <Icon
        name={props.entry.icon}
        size={props.mobile ? iconSize.lg : iconSize.md}
        tint={active() ? color.brand : color.shellMaterialMuted}
      />
      <Text
        style={{
          flex: 1,
          minWidth: 0,
          fontSize: typeScale.base,
          fontWeight: active() ? weight.semibold : weight.regular,
          color: active() ? color.sidebarAccentForeground : color.shellMaterialMuted,
          numberOfLines: 1,
          textOverflow: "ellipsis",
        }}
      >
        {entryLabel(props.entry)}
      </Text>
    </Button>
  );
}

const navMaterial = () =>
  resolveShellMaterial({ host: currentShellHost(), surface: "nav", version: platform.version });

/** 展开的一级导航（图 2）：分节标题 + 图标/文字行；列表可滚动、可无限追加，
 * 设置固定在底部。 */
export function PrimaryNav() {
  const plan = navMaterial();
  const entries = () => visiblePrimaryNav(entryVisible);
  const list = () => entries().filter((entry) => !entry.footer);
  const footer = () => entries().filter((entry) => entry.footer);
  return (
    <View
      testID="books-rail"
      accessibilityLabel={t("shell.navigation")}
      macos={plan.macos}
      style={{
        width: primaryNavNarrow(windowSize().width) ? paneWidth.leftNav.min : paneWidth.leftNav.default,
        flexShrink: 0,
        minHeight: 0,
        flexDirection: "column",
        borderRightWidth: 1,
        borderColor: color.sidebarBorder,
        paddingHorizontal: space.sm,
        paddingTop: space.md,
        paddingBottom: space.md,
        ...shellSurfaceStyle(plan),
      }}
    >
      <View style={{ paddingHorizontal: space.sm, paddingBottom: space.sm }}>
        <Text
          testID="books-rail-kicker"
          style={{
            fontFamily: font.mono,
            fontSize: typeScale.sm,
            letterSpacing: tracking.heading,
            color: color.shellMaterialMuted,
          }}
        >
          {t("shell.primaryNav")}
        </Text>
      </View>
      <ScrollArea testID="books-rail-scroll" accessibilityLabel={t("shell.navigation")} style={{ flex: 1, minHeight: 0 }}>
        <View testID="books-rail-list" style={{ flexDirection: "column", gap: space.xxs, paddingBottom: space.sm }}>
          <Each of={list()} key={(entry) => entry.id}>
            {(entry) => (
              <PrimaryNavRow
                entry={entry()}
                testID={`books-chapter-${entry().id}`}
                onSelect={() => openPrimaryNavEntry(entry())}
              />
            )}
          </Each>
        </View>
      </ScrollArea>
      <If when={footer().length > 0}>
        <View
          testID="books-rail-footer"
          style={{
            flexDirection: "column",
            gap: space.xxs,
            paddingTop: space.sm,
            borderTopWidth: 1,
            borderColor: color.sidebarBorder,
          }}
        >
          <Each of={footer()} key={(entry) => entry.id}>
            {(entry) => (
              <PrimaryNavRow
                entry={entry()}
                testID={entry().id === "settings" ? "books-settings" : `books-nav-${entry().id}`}
                onSelect={() => openPrimaryNavEntry(entry())}
              />
            )}
          </Each>
        </View>
      </If>
    </View>
  );
}

/** 手机底部的一级导航：最多 4 项 + 「更多」；「更多」是完整长列表的
 * BottomSheet（与桌面端同一数据源）。 */
function BottomBar() {
  const insets = safeAreaInsets();
  const sheetOpen = signal(false);
  const plan = navMaterial();
  const entries = () => visiblePrimaryNav(entryVisible);
  const partition = () => mobilePrimaryPartition(entries());
  const hasOverflow = () => partition().overflow.length > 0;
  const choose = (entry: PrimaryNavEntry) => {
    sheetOpen.set(false);
    openPrimaryNavEntry(entry);
  };
  return (
    <View>
      <View
        testID="books-tabbar"
        accessibilityLabel={t("shell.navigation")}
        macos={plan.macos}
        style={{
          flexDirection: "row",
          alignItems: "center",
          gap: space.xxs,
          borderTopWidth: 1,
          borderTopColor: color.sidebarBorder,
          paddingHorizontal: space.sm,
          paddingTop: space.sm,
          paddingBottom: space.sm + insets().bottom,
          ...shellSurfaceStyle(plan),
        }}
      >
        <Each of={partition().tabs} key={(entry) => entry.id}>
          {(entry) => (
            <Button
              testID={`books-tab-${entry().id}`}
              variant="ghost"
              accessibilityLabel={entryAccessibilityLabel(entry())}
              selected={store.route() === entry().id}
              onPress={() => choose(entry())}
              style={{
                flex: 1,
                minWidth: touchTarget,
                height: workshop.railEntryHeight - space.md,
                paddingHorizontal: space.xs,
                borderRadius: radius.lg,
                ...corners(),
                backgroundColor: store.route() === entry().id ? color.sidebarAccent : "transparent",
                borderWidth: store.route() === entry().id ? 1 : 0,
                borderColor: color.sidebarAccent,
                flexDirection: "column",
                gap: space.sm,
              }}
            >
              <If when={platform.idiom !== "terminal"}>
                <Icon
                  name={entry().icon}
                  size={iconSize.xl}
                  tint={store.route() === entry().id ? color.brand : color.mutedForeground}
                />
              </If>
              <Text
                style={{
                  fontSize: typeScale.sm,
                  fontWeight: store.route() === entry().id ? weight.semibold : weight.regular,
                  color: store.route() === entry().id ? color.sidebarAccentForeground : color.shellMaterialMuted,
                  numberOfLines: 1,
                }}
              >
                {entryLabel(entry())}
              </Text>
            </Button>
          )}
        </Each>
        <If when={hasOverflow()}>
          <Button
            testID="books-more"
            variant="ghost"
            accessibilityLabel={t("shell.primaryNav.more")}
            selected={sheetOpen()}
            onPress={() => sheetOpen.set(true)}
            style={{
              minWidth: touchTarget,
              height: workshop.railEntryHeight - space.md,
              flexDirection: "column",
              gap: space.xs,
              paddingHorizontal: space.xs,
              flexShrink: 0,
            }}
          >
            {/* More is a drawer trigger, not a selected chapter: its resting
                ink stays muted like every unselected tab (#458). */}
            <Icon
              name="dots"
              size={iconSize.xl}
              tint={sheetOpen() ? color.brand : color.shellMaterialMuted}
            />
            <Text
              style={{
                fontSize: typeScale.sm,
                fontWeight: sheetOpen() ? weight.semibold : weight.regular,
                color: sheetOpen() ? color.sidebarAccentForeground : color.shellMaterialMuted,
                numberOfLines: 1,
              }}
            >
              {t("shell.primaryNav.more")}
            </Text>
          </Button>
        </If>
      </View>
      <If when={hasOverflow()}>
        <Sheet
          testID="books-more-sheet"
          open={sheetOpen()}
          side="bottom"
          title={t("shell.primaryNav.more")}
          description={t("shell.primaryNav.moreDescription")}
          accessibilityLabel={t("shell.primaryNav.more")}
          onOpenChange={(event) => sheetOpen.set(event.open)}
          onClose={() => sheetOpen.set(false)}
          // A bottom sheet sizes to its content; the complete navigation list
          // is the reason this sheet exists, so it opens at the phone sheet's
          // option-list role (`overlayHeight.scope`) and the ScrollArea fills
          // it — the list stays scrollable and unbounded below that height.
          style={{ height: overlayHeight.scope }}
        >
          <ScrollArea testID="books-more-scroll" accessibilityLabel={t("shell.primaryNav.more")} style={{ flex: 1, minHeight: 0 }}>
            <View testID="books-more-list" style={{ flexDirection: "column", gap: space.xxs }}>
              <Each of={entries()} key={(entry) => entry.id}>
                {(entry) => (
                  <PrimaryNavRow
                    entry={entry()}
                    mobile
                    testID={
                      entry().id === "settings"
                        ? "books-mobile-settings"
                        : `books-more-entry-${entry().id}`
                    }
                    onSelect={() => choose(entry())}
                  />
                )}
              </Each>
            </View>
          </ScrollArea>
        </Sheet>
      </If>
    </View>
  );
}

/** 保留真实身份变更流与原路由，不复制一次数据面。 */
export function BooksChrome(props: { children?: JSX.Element; hideBottomBar?: boolean }) {
  effect(() => {
    identityStream.sync(store.auth());
    if (canAny(["bot.read", "bot.manage"])) botAccess.ensureBots();
    if (canAny(["team_bot.read", "team_bot.manage"])) botAccess.ensureTeams();
  });
  effect(() => {
    restorePrimaryNavCollapsed();
  });
  const collapsed = () => primaryNavCollapsedNow();
  // The workspace paints its own main column and lets the shell surfaces show
  // the window material; every other chapter keeps one opaque paper background.
  const transparentContent = () => !isMobile() && store.route() === "workspace";
  return (
    <View
      testID="books-shell"
      style={{
        flex: 1,
        minHeight: 0,
        backgroundColor: shellWindowSurface(currentShellHost()) === "theme" ? color.background : "transparent",
      }}
    >
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
        <If when={!isMobile() && !collapsed()}>
          <PrimaryNav />
        </If>
        <View
          style={{
            flex: 1,
            minWidth: 0,
            minHeight: 0,
            backgroundColor: transparentContent() ? "transparent" : color.background,
          }}
        >
          {props.children}
        </View>
      </View>
      <If when={isMobile() && !props.hideBottomBar}>
        <BottomBar />
      </If>
    </View>
  );
}

/** 身份章节的索引列，由纸面布局决定是否显示。 */
export function IndexColumn(props: { children?: JSX.Element; testID?: string }) {
  return (
    <View testID={props.testID ?? "identity-index"} style={{
      width: column.index, flexShrink: 0, minHeight: 0, flexDirection: "column",
      borderRightWidth: 1, borderRightColor: color.border, backgroundColor: color.hoverFaint,
    }}>{props.children}</View>
  );
}

/** 管理章节的阅读纸面；布局升级留在后续 slice。 */
export function Paper(props: { children?: JSX.Element; testID?: string; maxWidth?: number }) {
  return (
    <View testID={props.testID ?? "books-paper"} style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
      <View style={{
        flex: 1, minHeight: 0, width: "100%", maxWidth: props.maxWidth ?? BOOK_PAPER_MAX_WIDTH_PX,
        alignSelf: "center", paddingHorizontal: isMobile() ? space.lg : space["2xl"],
        paddingTop: space.lg, paddingBottom: isMobile() ? space.lg : space["2xl"], flexDirection: "column",
      }}>{props.children}</View>
    </View>
  );
}

export function BackToIndex(props: { label: string; onPress: () => void }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", paddingBottom: space.sm }}>
      <Button testID="books-back" variant="ghost" size="sm" icon="chevron-left" label={props.label}
        accessibilityLabel={t("shell.back", { label: props.label })} onPress={props.onPress} style={touchStyle()} />
    </View>
  );
}

export function SummaryBand(props: { kicker: string; title: string; facts?: string[]; actions?: JSX.Element; testID?: string }) {
  return (
    <View testID={props.testID} style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md,
      paddingBottom: space.md, borderBottomWidth: 1, borderBottomColor: color.border }}>
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Kicker text={props.kicker} />
        <Text style={{ fontSize: isMobile() ? typeScale.section : typeScale["2xl"], fontWeight: weight.semibold,
          color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>{props.title}</Text>
        <If when={!!props.facts?.length}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.facts?.join(" · ") ?? ""}</Text>
        </If>
      </View>
      <If when={!!props.actions}><View style={{ flexDirection: "row", gap: space.sm, flexShrink: 0 }}>{props.actions}</View></If>
    </View>
  );
}
