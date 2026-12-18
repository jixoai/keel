// The global system bar — the shell IA change.
//
// One bar for every route: the Joined Keel mark / window-drag area on the left,
// the plugin top-band slot in the middle, and a few global actions on the right.
// Sound's toggle and preferences share one official menu; the chapter shell owns
// Settings navigation, so the duplicate shortcut appears only on standalone
// plugin/gallery routes. Host window controls remain native and conditional.
//
// Host rules this file follows:
//   · the window's hidden title bar (`nsh.json` `window.titleBar`) puts the app
//     bar at the window's top edge, and `TitleBar` makes that whole row the
//     drag/double-click region. The window keeps its system frame, so
//     eight-way resize stays the platform's — the app draws no resize handles.
//   · window controls come from `nsh/desktop` only. `isAvailable` is false on
//     the web and in a terminal, and a title bar that reserves native control
//     width (`titleBar().left/right` non-zero: macOS traffic lights, the
//     Windows/Linux caption buttons) already has the system's own controls — in
//     either case the app draws none, never a fake button. Where it does draw
//     them, each view carries `desktop={{ windowControl }}` and the platform
//     carries out its press, so no JS handler can run it twice.
//   · both ends of the bar pad for the host's controls: the left for macOS's
//     traffic lights, the right for Windows/Linux caption buttons, plus the
//     kit's small gap. Without a hidden bar the kit gutter stays.
//   · a terminal draws no icons, so each action falls back to a short text
//     button with the same accessibility label (the kit's own `HeaderAction`
//     pattern in App.tsx).
//   · the plugin slot keeps its contract: a contribution renders in
//     `books-top`, and with none the same area is only the drag region, never
//     an empty panel.
import type { JSX } from "nsh";
import { colorScheme, effect, platform, signal, Text, View, windowSize } from "nsh";
import {
  isAvailable as desktopIsAvailable,
  currentWindow,
  titleBar,
  type WindowRef,
} from "nsh/desktop";
import { TitleBar } from "nsh/base";
import { t } from "nsh/i18n";
import type { ConnectionState } from "../data/contract";
import { store, type Notice } from "../data/store";
import type { Route } from "../data/route";
import { sessionTitle } from "../ui/session-title";
import { applyAppearance } from "../ui/appearance";
import {
  previewSoundCue,
  setSoundEnabled,
  setSoundVolume,
  soundAvailable,
  soundPreferences,
  type SoundVolume,
} from "../data/sound";
import {
  Badge,
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
  Button,
  Dialog,
  DropdownMenu,
  DropdownMenuItem,
  currentShellHost,
  IconButton,
  resolveShellMaterial,
  shellSurfaceStyle,
  Switch,
  color,
  radius,
  space,
  typeScale,
  weight,
  box,
  controlHeight,
  corners,
  overlay,
  offset,
  workshop,
  type BadgeVariant,
} from "../ui/kit";
import { Icon, type IconName } from "../ui/icons";
import { BOOK_TOUCH_PX, LiveBadge, PressRow, formatWhen, isMobile } from "./books/common";
import { primaryNavRoute, primaryNavToggleVisible } from "./books/nav-model";
import { primaryNavCollapsedNow, togglePrimaryNavCollapsed } from "./books/nav-state";
import { BrandMark, PluginTopPanels, topBandHasContent } from "./books/plugin-top-panels";
import { openPalette } from "./command-palette";
import {
  NO_TITLE_BAR,
  systemBarInsets,
  windowControlsAvailableFor,
  type SystemBarArea,
} from "./system-bar-metrics";

/** The bar's height: the Editorial Workshop chrome band. */
export const SYSTEM_BAR_HEIGHT_PX = workshop.systemBarHeight;

/** The notification panel and the sound dialog are module-level, like the
 * app's other overlays, so the bar and a future shortcut share one flag. */
export const notificationPanelOpen = signal(false);
export const soundSettingsOpen = signal(false);

// ---- the bar --------------------------------------------------------------

/** The host's hidden title bar area: all zeros on the web, in a terminal and
 * with the system title bar. */
function titleBarArea(): SystemBarArea {
  if (!desktopIsAvailable) return NO_TITLE_BAR;
  try {
    return titleBar();
  } catch {
    return NO_TITLE_BAR;
  }
}

/** The bar's two insets: the host's control width plus one gap where it keeps
 * controls, the kit's gutter elsewhere. Windows hidden reports its caption
 * buttons on `right`, so the actions never sit underneath them. */
function barInsets(): { left: number; right: number } {
  return systemBarInsets(titleBarArea(), {
    desktop: desktopIsAvailable,
    base: isMobile() ? space.sm : space.lg,
    gap: space.sm,
  });
}

export function SystemBar() {
  // The bar is part of the window, not a painted panel (issue #381 item 1): the
  // plan names the system material per host, and the web/Linux fallback is the
  // theme's gradient. Native materials are view props, so `macos` is spread
  // beside the style; the plan is host-constant and safe to resolve per mount.
  const material = resolveShellMaterial({
    host: currentShellHost(),
    surface: "topbar",
    version: platform.version,
  });
  return (
    <TitleBar
      testID="keel-system-bar"
      accessibilityLabel="系统栏"
      macos={material.macos}
      style={{
        height: SYSTEM_BAR_HEIGHT_PX,
        flexShrink: 0,
        flexDirection: "row",
        alignItems: "center",
        gap: isMobile() ? space.sm : space.md,
        // The bar's own padding replaces `TitleBar`'s automatic insets, so the
        // two sides use one explicit contract here (and Windows' right
        // reservation is not at the component's discretion). Inline reads stay
        // reactive: a component body runs once.
        paddingLeft: barInsets().left,
        // The terminal's last action cell otherwise touches the right edge;
        // one extra gutter keeps the bar from looking cut off.
        paddingRight: barInsets().right + (platform.idiom === "terminal" && isMobile() ? space.sm : 0),
        ...shellSurfaceStyle(material),
      }}
    >
      {/* The brand and the plugin slot: the `TitleBar` around them is the
          window's drag region, and the slot renders nothing when no plugin
          contributes. */}
      <View
        testID="books-top"
        accessibilityLabel="品牌、插件面板与窗口拖动区"
        style={{
          flex: 1,
          // A terminal lays a view with no text out at no width; one point of
          // floor keeps the slot an addressable (and plugin-renderable) region.
          minWidth: platform.idiom === "terminal" ? 1 : 0,
          flexDirection: "row",
          alignItems: "center",
          gap: space.sm,
        }}
      >
        <View testID="system-bar-brand" style={{ flexShrink: 0 }}>
          <BrandMark />
        </View>
        {/* A phone keeps the top band for the plugin panel; the page below
            already names the route, so the breadcrumb yields instead of both
            shrinking into clipped words. */}
        <If when={!isMobile() || !topBandHasContent()}>
          <SystemBreadcrumb />
        </If>
        <ConnectionNotice />
        <PluginTopPanels />
        <View style={{ flex: 1, minWidth: 0 }} />
      </View>
      <SystemBarActions />
    </TitleBar>
  );
}

export interface SystemBarConnectionNotice {
  label: string;
  variant: BadgeVariant;
  icon: IconName;
}

/** Project only an actionable connection warning for an open workspace.
 *
 * The labels stay Chinese on purpose: `system-bar.test.tsx` pins this pure
 * projection's exact strings, and it renders only for a live workspace session
 * whose transport is not open — a state the English acceptance suites never
 * enter (they read the board/identity routes, where this returns null). Its
 * English copy is an open gap, tracked in the change's NEEDS rather than
 * half-localized here. */
export function systemBarConnectionNotice(
  route: Route,
  hasActiveSession: boolean,
  status: ConnectionState["status"],
): SystemBarConnectionNotice | null {
  if (route !== "workspace" || !hasActiveSession || status === "open") return null;
  if (status === "closed") return { label: "连接已断开", variant: "destructive", icon: "wifi-off" };
  if (status === "reconnecting") return { label: "正在重连", variant: "warning", icon: "refresh" };
  return { label: "连接中", variant: "warning", icon: "refresh" };
}

/** The current location stays compact enough to share the title band with the
 * plugin slot. A workspace session is the leaf of its route, not a second logo.
 *
 * Every label comes from the `shell.*` namespace: the bar is global chrome, so
 * English has no Chinese fallback (the board/identity acceptance suites scan the
 * whole rendered screen, breadcrumb included). */
function SystemBreadcrumb() {
  // A phone's system bar carries the chapter only: the workspace header
  // right below already names the open session, and squeezing it between the
  // brand and the action icons truncated it to a single character ("Work > 发").
  const workspaceSession = () => store.route() === "workspace" && !!store.activeId() && !isMobile();
  const activeTitle = () => {
    const id = store.activeId();
    const row = id ? store.sessions().find((item) => item.sessionId === id) : undefined;
    return row ? sessionTitle(row) : t("shell.breadcrumb.activeSession");
  };
  const routeTitle = (): string => {
    switch (store.route() as Route) {
      case "workspace": return t("shell.breadcrumb.workspace");
      case "settings": return t("shell.breadcrumb.settings");
      case "plugins": return t("shell.breadcrumb.plugins");
      case "kit": return t("shell.breadcrumb.kit");
      case "board":
        return store.routeBoardView() === "sync"
          ? t("shell.breadcrumb.boardSync")
          : store.routeBoardView() === "automation" ? t("shell.breadcrumb.boardAutomation") : t("shell.breadcrumb.board");
      case "bots": return t("shell.breadcrumb.bots");
      case "teams": return t("shell.breadcrumb.teams");
      case "identity":
        return store.routeSection() === "groups"
          ? t("shell.breadcrumb.identityGroups")
          : t("shell.breadcrumb.identityAccounts");
      case "records": return t("shell.breadcrumb.records");
      case "gone": return t("shell.breadcrumb.gone");
    }
  };
  const crumbsStyle = { minWidth: 0, flexWrap: "nowrap" as const, gap: space.xs };
  return (
    <Breadcrumb
      testID="system-bar-breadcrumb"
      accessibilityLabel={t("shell.breadcrumb.location")}
      style={{ minWidth: 0, flexShrink: 1, overflow: "hidden" }}
    >
      <If when={workspaceSession()} else={
        <BreadcrumbList style={crumbsStyle}>
          <BreadcrumbItem style={{ flex: 1, minWidth: 0 }}>
            <BreadcrumbPage label={routeTitle()} size="sm" style={{ flex: 1, minWidth: 0 }} />
          </BreadcrumbItem>
        </BreadcrumbList>
      }>
        <BreadcrumbList style={crumbsStyle}>
          <BreadcrumbItem>
            <BreadcrumbLink
              label={t("shell.breadcrumb.workspace")}
              size="sm"
              materialInk
              accessibilityLabel={t("shell.breadcrumb.backToWorkspace")}
              onPress={() => store.openChapter("workspace")}
            />
          </BreadcrumbItem>
          <BreadcrumbSeparator />
          <BreadcrumbItem style={{ flex: 1, minWidth: 0 }}>
            <BreadcrumbPage label={activeTitle()} size="sm" style={{ flex: 1, minWidth: 0 }} />
          </BreadcrumbItem>
        </BreadcrumbList>
      </If>
    </Breadcrumb>
  );
}

/** Only a live workspace session needs a connection prompt; no healthy-state
 * badge is shown. The status comes from the active transport projection. */
function ConnectionNotice() {
  const notice = () => systemBarConnectionNotice(store.route(), !!store.activeId(), store.connection().status);
  return (
    <If when={notice()}>
      {(current) => (
        <Badge
          testID="system-bar-connection"
          variant={current().variant}
          label={current().label}
          icon={current().icon}
        />
      )}
    </If>
  );
}

/** The right end: primary system actions and native controls supplied by the host. */
function SystemBarActions() {
  const soundOn = () => soundPreferences().enabled;
  const dark = () => colorScheme() === "dark";
  const toggleTheme = () => applyAppearance(dark() ? "light" : "dark");
  const pending = () => store.sessions().filter((row) => row.pendingDecision === true).length;
  return (
    <View
      testID="system-bar-actions"
      style={{ flexShrink: 0, flexDirection: "row", alignItems: "center", gap: isMobile() ? space.xxs : space.xs }}
    >
      {/* The primary list's toggle (issue #381, Fig 3): the shell hides the
          list entirely and the bar is its one way back. Only on routes that
          have the list, and only where it fits beside a 208px column. */}
      <If
        when={primaryNavToggleVisible(isMobile()) && primaryNavRoute(store.route())}
      >
        <BarAction
          testID="system-bar-primary-nav"
          icon="panel"
          label={
            primaryNavCollapsedNow()
              ? t("shell.primaryNav.expand")
              : t("shell.primaryNav.collapse")
          }
          terminalLabel={
            primaryNavCollapsedNow()
              ? t("shell.primaryNav.expandShort")
              : t("shell.primaryNav.collapseShort")
          }
          selected={!primaryNavCollapsedNow()}
          onPress={() => togglePrimaryNavCollapsed()}
        />
      </If>
      <DropdownMenu
        testID="system-bar-sound-menu"
        accessibilityLabel="声音设置与提示音开关"
        trigger={
          <If when={platform.idiom === "terminal"} else={
            <IconButton testID="system-bar-sound" icon={soundOn() ? "volume" : "volume-off"}
              label="声音选项" selected={soundOn()}
              style={isMobile() ? { width: BOOK_TOUCH_PX, height: BOOK_TOUCH_PX } : undefined} />
          }>
            <Button testID="system-bar-sound" variant="ghost" label="声音"
              accessibilityLabel="声音选项" selected={soundOn()} />
          </If>
        }
      >
        <DropdownMenuItem
          testID="system-bar-sound-toggle"
          icon={soundOn() ? "volume-off" : "volume"}
          label={soundOn() ? "关闭提示音" : "打开提示音"}
          checked={soundOn()}
          onSelect={() => setSoundEnabled(!soundOn())}
        />
        <DropdownMenuItem testID="system-bar-sound-settings" icon="settings"
          label="声音设置" onSelect={() => soundSettingsOpen.set(true)} />
      </DropdownMenu>
      <BarAction
        testID="system-bar-notifications"
        icon="bell"
        label={pending() > 0 ? t("shell.notifications.pending", { count: pending() }) : t("shell.notifications")}
        terminalLabel={pending() > 0 ? t("shell.notifications.terminal", { count: pending() }) : t("shell.notifications")}
        count={pending()}
        onPress={() => notificationPanelOpen.set(true)}
      />
      <BarAction
        testID="system-bar-theme"
        icon={dark() ? "sun" : "moon"}
        label={dark() ? "切换到浅色主题" : "切换到深色主题"}
        terminalLabel={dark() ? "浅色" : "深色"}
        onPress={toggleTheme}
      />
      <If when={store.route() === "plugins" || store.route() === "kit"}>
        <BarAction
          testID="system-bar-settings"
          icon="settings"
          label="打开设置"
          terminalLabel="设置"
          onPress={() => store.openSettings()}
        />
      </If>
      <BarAction
        testID="system-bar-command"
        icon="command"
        label="打开命令面板"
        terminalLabel="命令"
        onPress={openPalette}
      />
      <WindowControls />
    </View>
  );
}

/** One system action: an icon button on a drawn host, the same action as a
 * short text button in a terminal (an icon-only view has no characters
 * there). `count` draws the notification badge on the drawn form; the terminal
 * label already carries it. */
function BarAction(props: {
  testID: string;
  icon: IconName;
  label: string;
  terminalLabel: string;
  onPress: () => void;
  selected?: boolean;
  count?: number;
}) {
  const control = () => (isMobile() ? { width: BOOK_TOUCH_PX, height: BOOK_TOUCH_PX } : null);
  // A narrow terminal has no touch floor and its text labels are wider than
  // the phone's 44px icon targets; without compact padding the six actions
  // consume the row and leave the plugin top-band slot 24px (issue #138).
  const terminalCompact = () => platform.idiom === "terminal" && isMobile();
  return (
    <If
      when={platform.idiom === "terminal"}
      else={
        <View style={{ position: "relative", alignItems: "center", justifyContent: "center" }}>
          <IconButton
            testID={props.testID}
            icon={props.icon}
            label={props.label}
            selected={props.selected}
            onPress={props.onPress}
            style={control()}
          />
          <If when={(props.count ?? 0) > 0}>
            <View
              accessibilityElementsHidden
              style={{
                position: "absolute",
                top: offset.badge,
                right: offset.badge,
                minWidth: box.counter,
                height: box.counter,
                paddingHorizontal: space.dense,
                borderRadius: radius.pill,
                backgroundColor: color.danger,
                alignItems: "center",
                justifyContent: "center",
                pointerEvents: "none",
              }}
            >
              <Text style={{ fontSize: typeScale["2xs"], fontWeight: weight.semibold, color: color.destructiveForeground }}>
                {(props.count ?? 0) > 9 ? "9+" : String(props.count ?? 0)}
              </Text>
            </View>
          </If>
        </View>
      }
    >
      <Button
        testID={props.testID}
        variant="ghost"
        size="sm"
        label={props.terminalLabel}
        accessibilityLabel={props.label}
        selected={props.selected}
        onPress={props.onPress}
        style={terminalCompact() ? { paddingHorizontal: space.xxs, minWidth: 0 } : undefined}
      />
    </If>
  );
}

// ---- window controls ------------------------------------------------------

/** Whether this host lets the app draw the window buttons: `nsh/desktop` is
 * available AND the hidden title bar reserves no native control width (macOS
 * traffic lights, Windows/Linux caption buttons). A browser and a terminal
 * answer false, so the bar never grows fake buttons. */
export function windowControlsAvailable(): boolean {
  return windowControlsAvailableFor(titleBarArea(), desktopIsAvailable);
}

function currentWindowRef(): WindowRef | null {
  if (!desktopIsAvailable) return null;
  try {
    return currentWindow();
  } catch {
    return null;
  }
}

function WindowControls() {
  // Captured while rendering: `currentWindow()` throws outside a component.
  // The platform carries out each press (`windowControl`); the ref only feeds
  // the maximize/restore label and icon.
  const win = windowControlsAvailable() ? currentWindowRef() : null;
  // `state` is a method on the real ref; the optional call keeps the label
  // normal for a host whose ref reports nothing yet.
  const maximized = () => win?.state?.()?.mode === "maximized";
  return (
    <If when={win !== null}>
      <View
        testID="system-bar-window-controls"
        style={{ flexDirection: "row", alignItems: "center", marginLeft: space.xxs }}
      >
        <WindowButton testID="system-bar-window-minimize" label="最小化窗口" control="minimize">
          <Icon name="minus" size={14} tint={color.mutedForeground} />
        </WindowButton>
        <WindowButton
          testID="system-bar-window-maximize"
          label={maximized() ? "还原窗口" : "最大化窗口"}
          control="maximize"
        >
          <Icon name={maximized() ? "copy" : "square"} size={12} tint={color.mutedForeground} />
        </WindowButton>
        <WindowButton testID="system-bar-window-close" label="关闭窗口" control="close" danger>
          <Icon name="x" size={14} tint={color.mutedForeground} />
        </WindowButton>
      </View>
    </If>
  );
}

function WindowButton(props: {
  testID: string;
  label: string;
  control: "minimize" | "maximize" | "close";
  danger?: boolean;
  children?: JSX.Element;
}) {
  return (
    <View
      testID={props.testID}
      role="button"
      focusable
      accessibilityLabel={props.label}
      desktop={{ windowControl: props.control }}
      hoverStyle={{ backgroundColor: props.danger ? color.dangerTint : color.hover }}
      style={{ width: box.windowControl, height: controlHeight("default"), alignItems: "center", justifyContent: "center", borderRadius: radius.sm , ...corners()}}
    >
      {props.children}
    </View>
  );
}

// ---- the notification panel ----------------------------------------------

interface RecentNotice {
  id: string;
  tone: Notice["tone"];
  text: string;
  at: number;
}

const recentNotices = signal<RecentNotice[]>([]);
let lastNotice: Notice | null = null;
let noticeSeq = 0;

/** Keep the last few in-app notices for the panel. Mounted once by
 * `SystemBarOverlays`, so a toast's six-second lifetime does not erase the
 * fact from the panel. */
function recordNoticeHistory() {
  effect(() => {
    const notice = store.notice();
    if (notice === lastNotice) return;
    lastNotice = notice;
    if (!notice) return;
    noticeSeq += 1;
    recentNotices.update((list) => [{ id: `notice-${noticeSeq}`, tone: notice.tone, text: notice.text, at: Date.now() }, ...list].slice(0, 8));
  });
}

/** The mounted overlays: the notification panel and the sound dialog. They
 * live at the app root (as siblings of the routed screen), never inside the
 * bar's fixed-height row. */
export function SystemBarOverlays(props: { onOpenSession?: (sessionId: string) => void }) {
  recordNoticeHistory();
  return (
    <View testID="system-bar-overlays" style={{ flex: 0 }}>
      <NotificationPanel onOpenSession={props.onOpenSession} />
      <SoundSettingsDialog />
    </View>
  );
}

function pendingApprovals() {
  return store.sessions().filter((row) => row.pendingDecision === true);
}

function NotificationPanel(props: { onOpenSession?: (sessionId: string) => void }) {
  const openSession = (sessionId: string) => {
    notificationPanelOpen.set(false);
    props.onOpenSession?.(sessionId);
  };
  return (
    <Dialog
      testID="notifications-panel"
      open={notificationPanelOpen()}
      onOpenChange={(event) => notificationPanelOpen.set(event.open)}
      title="通知"
      description="需要你决定的审批，和这台客户端最近的提示。"
      size="default"
      maxHeight={overlay.search}
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>
            待审批 · {pendingApprovals().length}
          </Text>
          <LiveBadge testID="notifications-live" />
        </View>
        <If
          when={pendingApprovals().length > 0}
          else={
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              没有等待你的审批。运行中的会话会在问题到达时出现在这里，并响一声提示音（可在声音设置里关闭）。
            </Text>
          }
        >
          <View testID="notifications-approvals" style={{ flexDirection: "column" }}>
            <Each of={pendingApprovals()} key={(row) => row.sessionId}>
              {(row) => (
                <PressRow
                  testID={`notifications-approval-${row().sessionId}`}
                  accessibilityLabel={`打开待审批会话 ${sessionTitle(row())}`}
                  onPress={() => openSession(row().sessionId)}
                >
                  <Icon name="bell" size={14} tint={color.warning} />
                  <View style={{ flex: 1, minWidth: 0 }}>
                    <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {sessionTitle(row())}
                    </Text>
                    <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                      {row().lastMessage ?? "等待你的确认"}
                    </Text>
                  </View>
                  <Icon name="chevron-right" size={12} tint={color.mutedForeground} />
                </PressRow>
              )}
            </Each>
          </View>
        </If>
        <View style={{ height: 1, backgroundColor: color.border }} />
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>最近提示</Text>
        <If
          when={recentNotices().length > 0}
          else={
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              还没有新的提示。保存失败、连接状态和审批到达都会留在这里。
            </Text>
          }
        >
          <View testID="notifications-recent" style={{ flexDirection: "column", gap: space.sm }}>
            <Each of={recentNotices()} key={(item) => item.id}>
              {(item) => (
                <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.sm }}>
                  <Icon name={item().tone === "danger" ? "alert" : item().tone === "warn" ? "alert" : "info"} size={14} tint={item().tone === "danger" ? color.danger : item().tone === "warn" ? color.warning : color.mutedForeground} />
                  <View style={{ flex: 1, minWidth: 0 }}>
                    <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{item().text}</Text>
                    <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{formatWhen(new Date(item().at).toISOString())}</Text>
                  </View>
                </View>
              )}
            </Each>
          </View>
        </If>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Icon name="wifi" size={14} tint={color.mutedForeground} />
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {store.mode() === "offline" ? "离线：恢复连接后提示会继续到达。" : "实时通道与审批通知已打开。"}
          </Text>
        </View>
      </View>
    </Dialog>
  );
}

// ---- the sound dialog -----------------------------------------------------

const VOLUMES: Array<{ id: SoundVolume; label: string }> = [
  { id: "low", label: "低" },
  { id: "medium", label: "中" },
  { id: "high", label: "高" },
];

function SoundSettingsDialog() {
  return (
    <Dialog
      testID="sound-settings"
      open={soundSettingsOpen()}
      onOpenChange={(event) => soundSettingsOpen.set(event.open)}
      title="声音"
      description="审批到达时是否响提示音；普通运行输出不会响。"
      size="sm"
    >
      <View style={{ flexDirection: "column", gap: space.lg }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
          <Switch
            testID="sound-settings-enabled"
            checked={soundPreferences().enabled}
            onChange={(checked) => setSoundEnabled(checked)}
            label={`提示音 ${soundPreferences().enabled ? "开" : "关"}`}
            accessibilityLabel="切换审批提示音"
          />
        </View>
        <View style={{ flexDirection: "column", gap: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>音量</Text>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
            <Each of={VOLUMES} key={(entry) => entry.id}>
              {(entry) => (
                <Button
                  testID={`sound-settings-volume-${entry().id}`}
                  variant={soundPreferences().volume === entry().id ? "secondary" : "ghost"}
                  size="sm"
                  label={entry().label}
                  accessibilityLabel={`提示音音量 ${entry().label}`}
                  selected={soundPreferences().volume === entry().id}
                  onPress={() => setSoundVolume(entry().id)}
                />
              )}
            </Each>
            <Button
              testID="sound-settings-preview"
              variant="outline"
              size="sm"
              icon="volume"
              label="试听"
              accessibilityLabel="试听提示音"
              onPress={() => void previewSoundCue()}
            />
          </View>
        </View>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {soundAvailable() === false
            ? "这台宿主不播放应用内声音；系统通知仍由浏览器或操作系统决定。"
            : "提示音只响一次，音量为本机偏好；系统通知仍由浏览器或操作系统决定。"}
        </Text>
      </View>
    </Dialog>
  );
}
