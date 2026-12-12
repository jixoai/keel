// Quiet Workshop shell · #228 · 2026-12-12。
// 原始需求：让工作内容优先；用稳定、带文字的紧凑导航替代编号章节。
// 本文件只管导航、手机 tabs 与章节纸面。数据与能力仍来自原 store。
import type { JSX } from "nsh";
import { effect, platform, safeAreaInsets, Text, View } from "nsh";
import { t, type TranslationKey } from "nsh/i18n";
import {
  Button, color, radius, space, typeScale, weight,
  column, corners, workshop, touchTarget, iconSize,
} from "../../ui/kit";
import { Icon, type IconName } from "../../ui/icons";
import { store } from "../../data/store";
import { botAccess } from "../../data/bots";
import { identityStream } from "../../data/identity-stream";
import { canAny } from "../../data/permissions";
import { can } from "../../data/capabilities";
import { Kicker, isMobile, touchStyle, BOOK_PAPER_MAX_WIDTH_PX } from "./common";
import { MANAGEMENT_KEYS, TASK_KEYS } from "./management";

export type ChapterId = "workspace" | "board" | "bots" | "teams" | "identity" | "records";

interface ChapterEntry {
  id: ChapterId;
  labelKey: TranslationKey;
  icon: IconName;
  keys?: string[];
  feature?: string;
}

const CHAPTERS: ChapterEntry[] = [
  { id: "workspace", labelKey: "shell.chapter.workspace", icon: "message" },
  { id: "board", labelKey: "shell.chapter.board", icon: "inbox", keys: TASK_KEYS, feature: "board" },
  { id: "bots", labelKey: "shell.chapter.bots", icon: "bot", keys: MANAGEMENT_KEYS.bots },
  { id: "teams", labelKey: "shell.chapter.teams", icon: "users", keys: MANAGEMENT_KEYS.teams },
];

const chapterVisible = (chapter: ChapterEntry): boolean =>
  (!chapter.keys || canAny(chapter.keys)) && (!chapter.feature || can(chapter.feature));

/** 官方 Button 承担键盘、焦点与选中语义；图标和文字始终一起出现。 */
function RailEntry(props: { chapter: ChapterEntry; mobile?: boolean }) {
  const active = () => store.route() === props.chapter.id;
  return (
    <Button
      testID={`books-${props.mobile ? "tab" : "chapter"}-${props.chapter.id}`}
      variant="ghost"
      accessibilityLabel={t("shell.openChapter", { chapter: t(props.chapter.labelKey) })}
      selected={active()}
      onPress={() => store.openChapter(props.chapter.id)}
      style={{
        flex: props.mobile ? 1 : undefined,
        minWidth: touchTarget,
        height: props.mobile ? workshop.railEntryHeight - space.md : workshop.railEntryHeight,
        paddingHorizontal: space.xs,
        borderRadius: radius.lg,
        ...corners(),
        backgroundColor: active() ? color.sidebarAccent : "transparent",
        flexDirection: "column",
        gap: space.sm,
      }}
    >
      <If when={platform.idiom !== "terminal"}>
        <Icon name={props.chapter.icon} size={iconSize.xl} tint={active() ? color.brand : color.mutedForeground} />
      </If>
      <Text style={{
        fontSize: typeScale.sm,
        fontWeight: active() ? weight.semibold : weight.regular,
        color: active() ? color.sidebarAccentForeground : color.mutedForeground,
        numberOfLines: 1,
      }}>
        {t(props.chapter.labelKey)}
      </Text>
    </Button>
  );
}

/** 固定宽度的工作 rail；会话索引与详情栏继续由 WorkspaceShell 调整。 */
export function ChapterRail() {
  return (
    <View
      testID="books-rail"
      accessibilityLabel={t("shell.navigation")}
      style={{
        width: workshop.railWidth, flexShrink: 0, minHeight: 0,
        backgroundColor: color.sidebar, borderRightWidth: 1, borderColor: color.sidebarBorder,
        paddingHorizontal: space.md, paddingTop: space.lg, paddingBottom: space.xl,
      }}
    >
      <View style={{ flex: 1, minHeight: 0, gap: space.md }}>
        <Each of={CHAPTERS.filter(chapterVisible)} key={(chapter) => chapter.id}>
          {(chapter) => <RailEntry chapter={chapter()} />}
        </Each>
      </View>
      <Button
        testID="books-settings"
        variant="ghost"
        accessibilityLabel={t("shell.openSettings")}
        onPress={() => store.openSettings()}
        style={{ height: workshop.railEntryHeight, flexDirection: "column", gap: space.sm, paddingHorizontal: space.xs }}
      >
        <If when={platform.idiom !== "terminal"}><Icon name="settings" size={iconSize.xl} tint={color.mutedForeground} /></If>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("shell.settings")}</Text>
      </Button>
    </View>
  );
}

function BottomBar() {
  const insets = safeAreaInsets();
  return (
    <View
      testID="books-tabbar"
      accessibilityLabel={t("shell.navigation")}
      style={{
        flexDirection: "row", alignItems: "center", gap: space.xxs,
        backgroundColor: color.sidebar, borderTopWidth: 1, borderTopColor: color.sidebarBorder,
        paddingHorizontal: space.sm, paddingTop: space.sm, paddingBottom: space.sm + insets().bottom,
      }}
    >
      <Each of={CHAPTERS.filter(chapterVisible)} key={(chapter) => chapter.id}>
        {(chapter) => <RailEntry chapter={chapter()} mobile />}
      </Each>
      <Button
        testID="books-mobile-settings"
        variant="ghost"
        icon="settings"
        label={t("shell.settings")}
        accessibilityLabel={t("shell.openSettings")}
        onPress={() => store.openSettings()}
        style={{ minWidth: touchTarget, height: workshop.railEntryHeight - space.md,
          flexDirection: "column", gap: space.xs, paddingHorizontal: space.xs, flexShrink: 0 }}
      />
    </View>
  );
}

/** 保留真实身份变更流与原路由，不复制一次数据面。 */
export function BooksChrome(props: { children?: JSX.Element }) {
  effect(() => {
    identityStream.sync(store.auth());
    if (canAny(["bot.read", "bot.manage"])) botAccess.ensureBots();
    if (canAny(["team_bot.read", "team_bot.manage"])) botAccess.ensureTeams();
  });
  return (
    <View testID="books-shell" style={{ flex: 1, minHeight: 0, backgroundColor: color.background }}>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
        <If when={!isMobile()}><ChapterRail /></If>
        <View style={{ flex: 1, minWidth: 0, minHeight: 0 }}>{props.children}</View>
      </View>
      <If when={isMobile()}><BottomBar /></If>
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
