// The 账簿 shell — change keel-bot-identity-access, A4.4a; top refactor A4.4f;
// shell IA change: four daily chapters (工作区 / 任务 / 员工 / 团队).
//
// The global system bar (App.tsx's `SystemBar`) is the app's top-level chrome:
// brand, plugin top-band slot, sound, notifications, theme, command palette and
// host-gated window controls. This shell owns only what is below it: the left
// rail on desktop (labels from 1280px, an icon rail from 768–1279) carrying the
// four daily chapters — 工作区 / 任务 / 员工 / 团队 — and the four bottom tabs on
// a phone plus the settings entry.
//
// 身份 and 记录 are management faces, not daily destinations: the settings
// page's 通用 section carries their entries (with the old `books-chapter-*`
// test ids and the same permission gates), so the rail is not a dumping
// ground. Account, sign-out, todo and the live-channel state stay on the
// settings page's General cards; search lives in each list that has something
// to filter.
//
// A chapter the reader may not read is not rendered at all (design §6.1: hide,
// never grey a destination without a path). The rail keeps the daily
// destinations' test ids (`books-chapter-*`); the phone's bottom tabs keep
// theirs (`books-tab-*`).
import type { JSX } from "nsh";
import { effect, safeAreaInsets, Text, View, windowSize } from "nsh";
import { t, type TranslationKey } from "nsh/i18n";
import {
  Button,
  glassBlur,
  IconButton,
  color,
  font,
  glassState,
  radius,
  space,
  typeScale,
  weight,
  box,
  column,
  corners,
  paneWidth,
  PANE_SEPARATOR_LAYOUT_PX,
  ResizablePane,
  WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX,
  rowHeight,
  tracking,} from "../../ui/kit";
import { Icon, type IconName } from "../../ui/icons";
import { store } from "../../data/store";
import { botAccess } from "../../data/bots";
import { identityStream } from "../../data/identity-stream";
import { canAny } from "../../data/permissions";
import { can } from "../../data/capabilities";
import {
  BOOK_TOUCH_PX,
  Hairline,
  Kicker,
  booksFocusStyle,
  isMobile,
  touchStyle, BOOK_PAPER_MAX_WIDTH_PX,
} from "./common";
import { MANAGEMENT_KEYS, TASK_KEYS } from "./management";

export type ChapterId = "workspace" | "board" | "bots" | "teams" | "identity" | "records";

interface ChapterEntry {
  id: ChapterId;
  num: string;
  /** The locale key of the chapter's label. */
  labelKey: TranslationKey;
  icon: IconName;
  /** The keys that make the chapter visible (workspace always is). */
  keys?: string[];
  /** A deployment capability the chapter also needs. The board entry is hidden
   * when the deployment explicitly disables the module or the tenant opts out
   * (issue #146), instead of opening a page that can only say "disabled". */
  feature?: string;
}

const CHAPTERS: ChapterEntry[] = [
  { id: "workspace", num: "01", labelKey: "shell.chapter.workspace", icon: "message" },
  { id: "board", num: "02", labelKey: "shell.chapter.board", icon: "inbox", keys: TASK_KEYS, feature: "board" },
  { id: "bots", num: "03", labelKey: "shell.chapter.bots", icon: "bot", keys: MANAGEMENT_KEYS.bots },
  { id: "teams", num: "04", labelKey: "shell.chapter.teams", icon: "users", keys: MANAGEMENT_KEYS.teams },
];

const chapterVisible = (chapter: ChapterEntry): boolean =>
  (!chapter.keys || canAny(chapter.keys)) && (!chapter.feature || can(chapter.feature));

/** The rail's two widths: labelled from 1280, icon-only on the tablet band.
 * The compact rail keeps 768 and 1024 from losing a chapter's width to labels
 * the bottom bar already taught. The labelled default is the kit's own pane
 * role (`paneWidth.leftNav.default`), so the workspace's resizable left
 * navigation and a fixed rail open at the same width. */
export const BOOK_RAIL_WIDTH_PX = paneWidth.leftNav.default;
export const BOOK_RAIL_COMPACT_WIDTH_PX = 60;
export const BOOK_RAIL_WIDE_MIN_PX = 1280;

const railWide = (): boolean => windowSize().width >= BOOK_RAIL_WIDE_MIN_PX;

// ---- the left rail ---------------------------------------------------------

function RailEntry(props: { chapter: ChapterEntry; compact: boolean }) {
  const active = () => store.route() === props.chapter.id;
  const compact = () => props.compact;
  return (
    <View
      testID={`books-chapter-${props.chapter.id}`}
      role="button"
      focusable
      onPress={() => store.openChapter(props.chapter.id)}
      accessibilityLabel={t("shell.openChapter", { chapter: t(props.chapter.labelKey) })}
      accessibilityState={{ selected: active() }}
      hoverStyle={active() ? undefined : { backgroundColor: color.hover }}
      focusStyle={booksFocusStyle()}
      style={[
        {
          flexDirection: "row",
          alignItems: "center",
          justifyContent: compact() ? "center" : "flex-start",
          gap: space.sm,
          height: compact() ? BOOK_TOUCH_PX : rowHeight.head,
          width: compact() ? BOOK_TOUCH_PX : undefined,
          alignSelf: compact() ? "center" : undefined,
          paddingHorizontal: compact() ? 0 : space.md,
          borderRadius: radius.md, ...corners(),
        },
        active() ? glassState() : {},
      ]}
    >
      <If
        when={compact()}
        else={
          <Text
            style={{
              width: box.legend.width,
              fontFamily: font.mono,
              fontSize: typeScale.key,
              letterSpacing: tracking.column,
              color: active() ? color.foreground : color.mutedForeground,
            }}
          >
            {props.chapter.num}
          </Text>
        }
      >
        <Icon
          name={props.chapter.icon}
          size={18}
          tint={active() ? color.foreground : color.mutedForeground}
        />
      </If>
      <If when={!compact()}>
        <Text
          style={{
            flex: 1,
            fontSize: typeScale.base,
            fontWeight: active() ? weight.medium : weight.regular,
            color: active() ? color.foreground : color.mutedForeground,
            numberOfLines: 1,
          }}
        >
          {t(props.chapter.labelKey)}
        </Text>
      </If>
    </View>
  );
}

/** The desktop chapter rail: navigation, and the one settings entry. It is a
 * pane standing at the page's left edge, with a hairline against the paper. */
export function ChapterRail(props: { fluid?: boolean }) {
  // A fluid rail is a column of `ResizablePane`: the pane sets the width, so
  // the rail fills it and keeps its labels (a 60px icon form cannot be
  // resized meaningfully). Every other route keeps the fixed compact/wide
  // branch.
  const compact = () => !props.fluid && !railWide();
  return (
    <View
      testID="books-rail"
      accessibilityLabel={t("shell.navigation")}
      style={{
        width: props.fluid ? "100%" : compact() ? BOOK_RAIL_COMPACT_WIDTH_PX : BOOK_RAIL_WIDTH_PX,
        flexShrink: 0,
        minWidth: 0,
        // The fluid rail is a column of the resizable pane (a column layout),
        // so it fills the panel vertically; the fixed rail is a row child and
        // stretches on its own.
        ...(props.fluid ? { flex: 1, minHeight: 0 } : { minHeight: 0 }),
        flexDirection: "column",
        backgroundColor: color.sidebar,
        backdropFilter: glassBlur(),
        borderRightWidth: 1,
        borderColor: color.sidebarBorder,
        boxShadow: `inset -1px 0 0 ${color.glassEdge}, inset 0 1px 0 ${color.glassInner}`,
      }}
    >
      <View style={{ flex: 1, minHeight: 0, padding: compact() ? space.sm : space.md, gap: space.xxs }}>
        <If when={!compact()}>
          <Text
            style={{
              paddingHorizontal: space.md,
              paddingBottom: space.sm,
              fontSize: typeScale.sm,
              fontWeight: weight.medium,
              letterSpacing: tracking.heading,
              color: color.mutedForeground,
              textTransform: "uppercase",
            }}
          >
            {t("shell.chapters")}
          </Text>
        </If>
        <Each of={CHAPTERS.filter((chapter) => chapterVisible(chapter))} key={(chapter) => chapter.id}>
          {(chapter) => <RailEntry chapter={chapter()} compact={compact()} />}
        </Each>
      </View>
      <Hairline />
      <View style={{ padding: compact() ? space.sm : space.md }}>
        <View
          testID="books-settings"
          role="button"
          focusable
          onPress={() => store.openSettings()}
          accessibilityLabel={t("shell.openSettings")}
          hoverStyle={{ backgroundColor: color.hover }}
          focusStyle={booksFocusStyle()}
          style={{
            flexDirection: "row",
            alignItems: "center",
            justifyContent: compact() ? "center" : "flex-start",
            gap: space.sm,
            height: compact() ? BOOK_TOUCH_PX : rowHeight.head,
            width: compact() ? BOOK_TOUCH_PX : undefined,
            alignSelf: compact() ? "center" : undefined,
            paddingHorizontal: compact() ? 0 : space.md,
            borderRadius: radius.md, ...corners(),
          }}
        >
          <Icon name="settings" size={16} tint={color.mutedForeground} />
          <If when={!compact()}>
            <Text style={{ fontSize: typeScale.base, color: color.mutedForeground }}>{t("shell.settings")}</Text>
          </If>
        </View>
      </View>
    </View>
  );
}

// ---- the phone's bottom bar ------------------------------------------------

function BottomBar() {
  const insets = safeAreaInsets();
  return (
    <View
      testID="books-tabbar"
      accessibilityLabel={t("shell.navigation")}
      style={{
        flexDirection: "row",
        alignItems: "stretch",
        backgroundColor: color.background,
        borderTopWidth: 1,
        borderTopColor: color.border,
        minHeight: BOOK_TOUCH_PX + space.lg,
        paddingTop: space.xxs,
        paddingBottom: space.sm + insets().bottom,
      }}
    >
      <Each of={CHAPTERS.filter((chapter) => chapterVisible(chapter))} key={(chapter) => chapter.id}>
        {(chapter) => {
          const active = () => store.route() === chapter().id;
          return (
            <View
              testID={`books-tab-${chapter().id}`}
              role="button"
              focusable
              onPress={() => store.openChapter(chapter().id)}
              accessibilityLabel={t("shell.openChapter", { chapter: t(chapter().labelKey) })}
              accessibilityState={{ selected: active() }}
              style={{
                flex: 1,
                minWidth: 0,
                minHeight: BOOK_TOUCH_PX,
                alignItems: "center",
                justifyContent: "center",
                gap: space.dense,
              }}
            >
              <View
                style={{
                  width: box.tile,
                  height: box.bar,
                  borderRadius: radius.hairline, ...corners(),
                  backgroundColor: active() ? color.foreground : "transparent",
                }}
              />
              <Icon name={chapter().icon} size={18} tint={active() ? color.foreground : color.mutedForeground} />
              <Text
                style={{
                  fontSize: typeScale.sm,
                  color: active() ? color.foreground : color.mutedForeground,
                  numberOfLines: 1,
                }}
              >
                {t(chapter().labelKey)}
              </Text>
            </View>
          );
        }}
      </Each>
      {/* Settings is not a chapter tab: it keeps its own 44px target after the
          three daily destinations, so the bottom bar stays the daily-chapter
          navigation. 身份 and 记录 are entered from settings. */}
      <View
        style={{
          width: BOOK_TOUCH_PX + space.xs,
          borderLeftWidth: 1,
          borderLeftColor: color.border,
          alignItems: "center",
          justifyContent: "center",
        }}
      >
        <IconButton
          testID="books-mobile-settings"
          icon="settings"
          label={t("shell.openSettings")}
          onPress={() => store.openSettings()}
          style={{ width: BOOK_TOUCH_PX, height: BOOK_TOUCH_PX }}
        />
      </View>
    </View>
  );
}

/** The container's main column is the workspace shell: its secondary
 * navigation (264 floor), its 1px splitter, and the conversation's 320 floor.
 * The chapter rail gives way first, so the shell's own columns keep their
 * floors. At 1280 the room (1280 − 585 − 1 = 694) is above the rail's 320
 * ceiling, so the reserve is a guard rather than a squeeze; it only bites if a
 * stored width would otherwise take the conversation below its floor. */
const BOOKS_PANES_MAIN_MIN_WIDTH_PX =
  paneWidth.secondaryNav.min + PANE_SEPARATOR_LAYOUT_PX + WORKSPACE_SHELL_MAIN_MIN_WIDTH_PX;

/** The desktop band where the chapter rail is a resizable column: the same
 * 1280 width at which the reference draws the labelled rail. The tablet band
 * keeps the compact 60px rail (the conversation keeps its width, and the
 * long-conversation TUI guard stays at the baseline's ~3.5s). */
const booksPaneRail = () => !isMobile() && railWide();

/** The shell below the global system bar: the desktop rail or the phone's
 * bottom tabs, and the chapter's paper. */
export function BooksChrome(props: { children?: JSX.Element }) {
  // The team/bot chapters read one shared store; the shell warms it once (the
  // top band no longer owns a todo count, but the lists still need the data).
  effect(() => {
    // The identity invalidation tail is keyed to the auth stage and to
    // app.read. `sync` starts it once after login (whoami lands a moment
    // later) and closes it on logout/401/account switch; the store's own
    // session teardown also calls the closer, so an unmounted shell cannot
    // leave the old cookie's stream running.
    identityStream.sync(store.auth());
    if (canAny(["bot.read", "bot.manage"])) botAccess.ensureBots();
    if (canAny(["team_bot.read", "team_bot.manage"])) botAccess.ensureTeams();
  });
  return (
    <View testID="books-shell" style={{ flex: 1, minHeight: 0, backgroundColor: color.background }}>
      <If
        when={booksPaneRail()}
        else={
          <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
            <If when={!isMobile()}>
              <ChapterRail />
            </If>
            <View style={{ flex: 1, minWidth: 0, minHeight: 0 }}>{props.children}</View>
          </View>
        }
      >
        <ResizablePane
          testID="books-panes"
          mainMinWidthPx={BOOKS_PANES_MAIN_MIN_WIDTH_PX}
          leftNav={{ children: <ChapterRail fluid /> }}
          main={<View style={{ flex: 1, minWidth: 0, minHeight: 0 }}>{props.children}</View>}
        />
      </If>
      <If when={isMobile()}>
        <BottomBar />
      </If>
    </View>
  );
}

// ---- the paper -------------------------------------------------------------

/** The identity chapter's 280px index column (≥1440 only). It sits inside the
 * paper, to the right of the chapter rail. */
export function IndexColumn(props: { children?: JSX.Element; testID?: string }) {
  return (
    <View
      testID={props.testID ?? "identity-index"}
      style={{
        width: column.index,
        flexShrink: 0,
        minHeight: 0,
        flexDirection: "column",
        borderRightWidth: 1,
        borderRightColor: color.border,
        backgroundColor: color.hoverFaint,
      }}
    >
      {props.children}
    </View>
  );
}

/** The paper: at most 1040 wide, 32px gutters, no card shell (bands + hairlines
 * carry the hierarchy). It scrolls as one column. */
export function Paper(props: { children?: JSX.Element; testID?: string; maxWidth?: number }) {
  return (
    <View testID={props.testID ?? "books-paper"} style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
      <View
        style={{
          flex: 1,
          minHeight: 0,
          width: "100%",
          maxWidth: props.maxWidth ?? BOOK_PAPER_MAX_WIDTH_PX,
          alignSelf: "center",
          paddingHorizontal: isMobile() ? space.lg : space["2xl"],
          paddingTop: space.lg,
          paddingBottom: isMobile() ? space.lg : space["2xl"],
          flexDirection: "column",
        }}
      >
        {props.children}
      </View>
    </View>
  );
}

/** A back row for an object page below the two-column breakpoint. */
export function BackToIndex(props: { label: string; onPress: () => void }) {
  return (
    <View style={{ flexDirection: "row", alignItems: "center", paddingBottom: space.sm }}>
      <Button
        testID="books-back"
        variant="ghost"
        size="sm"
        icon="chevron-left"
        label={props.label}
        accessibilityLabel={t("shell.back", { label: props.label })}
        onPress={props.onPress}
        style={touchStyle()}
      />
    </View>
  );
}

/** The chapter's summary band on a tablet/phone: the object's name, three facts
 * and the primary action, above the paper. */
export function SummaryBand(props: { kicker: string; title: string; facts?: string[]; actions?: JSX.Element; testID?: string }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
        gap: space.md,
        paddingBottom: space.md,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
      }}
    >
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Kicker text={props.kicker} />
        <Text
          style={{
            fontSize: isMobile() ? typeScale.section : typeScale["2xl"],
            fontWeight: weight.semibold,
            color: color.foreground,
            numberOfLines: 1,
            textOverflow: "ellipsis",
          }}
        >
          {props.title}
        </Text>
        {props.facts && props.facts.length ? (
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{props.facts.join(" · ")}</Text>
        ) : null}
      </View>
      {props.actions ? <View style={{ flexDirection: "row", gap: space.sm, flexShrink: 0 }}>{props.actions}</View> : null}
    </View>
  );
}
