// The product shell's Keel-owned slots and labels for the pinned Solid Glass
// `NativeShell` (S2-A #528).
//
// NativeShell owns the two native TitleBar panes, the sidebar/toolbar/mobile
// chrome and the built-in appearance control. This module only fills the
// content slots without styling the sg chrome:
//   · headerMeta   — plugin top-band contributions, connection notice,
//                    mobile-reachable non-critical actions (sound,
//                    notifications, command palette, settings door on plugins)
//                    and desktop-only location context (`!isMobile()` so the
//                    phone More sheet never shows desktop context);
//   · headerActions — supplied by App for the minimal critical workspace
//                    controls (kept below the appearance circle's 390 budget);
//   · brand        — `KeelMark` (App.tsx) instead of a custom BrandMark.
// The old SystemBar/TitleBar, breadcrumb chrome, theme button and app-drawn
// window controls are gone; there is no Keel style override on sg components.
import type { JSX } from "nsh";
import { platform, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { ShellLabels } from "../ui/solid-glass";
import { store } from "../data/store";
import { workDraft } from "../data/work-draft";
import type { Route } from "../data/route";
import { sessionTitle } from "../ui/session-title";
import {
  setSoundEnabled,
  soundPreferences,
} from "../data/sound";
import {
  Badge,
  Button,
  DropdownMenu,
  type MenuAction,
  IconButton,
  box,
  color,
  offset,
  radius,
  space,
  typeScale,
  weight,
} from "../ui/kit";
import { type IconName } from "../ui/icons";
import { PluginTopPanels } from "./books/plugin-top-panels";
import { isMobile, BOOK_TOUCH_PX } from "./books/common";
import {
  notificationPanelOpen,
  soundSettingsOpen,
  systemBarConnectionNotice,
} from "./system-bar";
import { openPalette } from "./command-palette";

/** Complete localized labels for NativeShell's own controls (design §4.3). */
export function shellLabels(): ShellLabels {
  return {
    collapseSidebar: t("shell.native.collapseSidebar"),
    expandSidebar: t("shell.native.expandSidebar"),
    openMenu: t("shell.native.openMenu"),
    closeMenu: t("shell.native.closeMenu"),
    light: t("shell.native.light"),
    dark: t("shell.native.dark"),
    switchToLight: t("shell.native.switchToLight"),
    switchToDark: t("shell.native.switchToDark"),
    more: t("shell.native.more"),
    moreToolbarActions: t("shell.native.moreToolbarActions"),
    allPages: t("shell.native.allPages"),
    close: t("shell.native.close"),
    minimizeWindow: t("shell.native.minimizeWindow"),
    maximizeWindow: t("shell.native.maximizeWindow"),
    restoreWindow: t("shell.native.restoreWindow"),
    closeWindow: t("shell.native.closeWindow"),
  };
}

/** The route name used by the shell title and the desktop-only context. */
export function appRouteTitle(): string {
  switch (store.route() as Route) {
    case "workspace": return t("shell.breadcrumb.workspace");
    case "settings": return t("shell.breadcrumb.settings");
    case "plugins": return t("shell.breadcrumb.plugins");
    case "kit": return t("shell.breadcrumb.kit");
    case "board":
      return store.routeBoardView() === "sync"
        ? t("shell.breadcrumb.boardSync")
        : store.routeBoardView() === "automation" ? t("shell.breadcrumb.boardAutomation") : t("shell.breadcrumb.board");
    case "teams": return t("shell.breadcrumb.teams");
    case "identity":
      return store.routeSection() === "groups"
        ? t("shell.breadcrumb.identityGroups")
        : t("shell.breadcrumb.identityAccounts");
    case "records": return t("shell.breadcrumb.records");
    case "gone": return t("shell.breadcrumb.gone");
  }
}

/** Desktop-only context in the toolbar (`!isMobile()` gated at the call site).
 * The phone More sheet renders headerMeta without this node. It appears only
 * when it adds information beyond the toolbar title: an open workspace
 * conversation gets 「工作台 › <session>」. A draft or employee detail owns the
 * main column (and the toolbar title), so the previous session's location must
 * not remain beside it. On a route whose title already names the screen there
 * is no second identical label. */
function DesktopLocation() {
  const useful = (): boolean =>
    store.route() === "workspace" &&
    !!store.activeId() &&
    store.routeObjectId() === null &&
    workDraft.botId() === null;
  const text = (): string => {
    const id = store.activeId();
    const row = id ? store.sessions().find((item) => item.sessionId === id) : undefined;
    return row ? `${t("shell.breadcrumb.workspace")} › ${sessionTitle(row)}` : t("shell.breadcrumb.workspace");
  };
  return (
    <If when={useful()}>
      <Text
        testID="app-chrome-location"
        accessibilityLabel={t("shell.breadcrumb.location")}
        style={{
          fontSize: typeScale.xs,
          color: color.mutedForeground,
          numberOfLines: 1,
          textOverflow: "ellipsis",
          flexShrink: 1,
          minWidth: 0,
        }}
      >
        {text()}
      </Text>
    </If>
  );
}

function ConnectionNotice() {
  const notice = () => systemBarConnectionNotice(store.route(), !!store.activeId(), store.connection().status);
  return (
    <If when={notice()}>
      {(current) => (
        <Badge
          testID="app-chrome-connection"
          variant={current().variant}
          label={current().label}
          icon={current().icon}
        />
      )}
    </If>
  );
}

/** One header action: an icon button on a drawn host, the same action as a
 * short text button in a terminal (an icon-only view has no characters there).
 * `count` draws the notification badge on the drawn form; the terminal label
 * already carries it. */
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

/** Mobile-reachable non-critical global actions. They live in headerMeta
 * (desktop toolbar + compact overflow + phone More sheet), never in
 * toolbarActions/toolbarSearch. The built-in NativeShell appearance control
 * replaces the old custom theme button. */
function GlobalActions() {
  const soundOn = () => soundPreferences().enabled;
  const pending = () => store.sessions().filter((row) => row.pendingDecision === true).length;
  /** The sound menu's rows: one toggle (checked while sounds are on) and the
   * settings entry. sg renders the row face; these are data, not JSX rows. */
  const soundMenuItems = (): MenuAction[] => [
    {
      id: "sound:toggle",
      icon: soundOn() ? "volume-off" : "volume",
      label: soundOn() ? "关闭提示音" : "打开提示音",
      checked: soundOn(),
      onSelect: () => setSoundEnabled(!soundOn()),
    },
    {
      id: "sound:settings",
      icon: "settings",
      label: "声音设置",
      onSelect: () => soundSettingsOpen.set(true),
    },
  ];
  return (
    <View
      testID="app-chrome-actions"
      style={{
        flexShrink: 0,
        flexDirection: "row",
        alignItems: "center",
        gap: isMobile() ? space.xxs : space.xs,
      }}
    >
      <DropdownMenu
        testID="app-chrome-sound-menu"
        accessibilityLabel="声音设置与提示音开关"
        trigger={
          <If
            when={platform.idiom === "terminal"}
            else={
              <IconButton
                testID="app-chrome-sound"
                icon={soundOn() ? "volume" : "volume-off"}
                label="声音选项"
                selected={soundOn()}
                style={isMobile() ? { width: BOOK_TOUCH_PX, height: BOOK_TOUCH_PX } : undefined}
              />
            }
          >
            <Button testID="app-chrome-sound" variant="ghost" label="声音" accessibilityLabel="声音选项" selected={soundOn()} />
          </If>
        }
        items={soundMenuItems()}
        // Right-edge anchor: the window's right rim is the trigger's, so the
        // popup stays inside the viewport with its own 4px inset (the old
        // `margin` prop is gone; the popup no longer sits flush at the edge).
        align="end"
      />
      <BarAction
        testID="app-chrome-notifications"
        icon="bell"
        label={pending() > 0 ? t("shell.notifications.pending", { count: pending() }) : t("shell.notifications")}
        terminalLabel={pending() > 0 ? t("shell.notifications.terminal", { count: pending() }) : t("shell.notifications")}
        count={pending()}
        onPress={() => notificationPanelOpen.set(true)}
      />
      <If when={store.route() === "plugins"}>
        <BarAction
          testID="app-chrome-settings"
          icon="settings"
          label="打开设置"
          terminalLabel="设置"
          onPress={() => store.openSettings()}
        />
      </If>
      <BarAction
        testID="app-chrome-command"
        icon="command"
        label="打开命令面板"
        terminalLabel="命令"
        onPress={openPalette}
      />
    </View>
  );
}

/** What NativeShell's `headerMeta` slot renders. The root testID `books-top`
 * keeps the plugin top-band contract addressable; the desktop-only location is
 * omitted on phones so the phone More sheet contains only actions + nav. */
export function AppHeaderMeta() {
  return (
    <View
      testID="books-top"
      accessibilityLabel="插件面板与顶部操作"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: isMobile() ? space.xs : space.sm,
        flexWrap: isMobile() ? "wrap" : "nowrap",
        minWidth: 0,
        flexShrink: 1,
        ...(isMobile() ? { width: "100%" } : null),
      }}
    >
      <ConnectionNotice />
      <PluginTopPanels />
      <If when={!isMobile()}>
        <DesktopLocation />
      </If>
      <GlobalActions />
    </View>
  );
}
