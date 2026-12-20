// The root overlays and the connection-notice projection that used to live in
// the Keel system bar (S2-A #528).
//
// The custom SystemBar/TitleBar, brand wrapper, breadcrumb chrome and
// app-drawn window controls are deleted: NativeShell owns the two native
// TitleBar panes and reserves the platform's window-control area; the buttons
// themselves stay the platform's (macOS traffic lights; Windows caption
// buttons drawn by nsh 0.10.1's chrome for an opaque hidden title bar). The
// notification panel and the sound dialog remain app-root siblings so they
// are available on every route (including the unauthenticated face) and are
// never clipped by the toolbar row.
import { effect, signal, Text, View } from "nsh";
import type { ConnectionState } from "../data/contract";
import { store, type Notice } from "../data/store";
import type { Route } from "../data/route";
import { sessionTitle } from "../ui/session-title";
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
  Button,
  Dialog,
  Switch,
  color,
  overlay,
  space,
  typeScale,
  weight,
  type BadgeVariant,
} from "../ui/kit";
import { Icon, type IconName } from "../ui/icons";
import { LiveBadge, PressRow, formatWhen } from "./books/common";

/** The notification panel and the sound dialog are module-level, like the
 * app's other overlays, so the toolbar action and the root host share one flag. */
export const notificationPanelOpen = signal(false);
export const soundSettingsOpen = signal(false);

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
 * shell's toolbar row. */
export function SystemBarOverlays(props: { onOpenSession?: (sessionId: string) => void }) {
  recordNoticeHistory();
  return (
    <View testID="app-overlays" style={{ flex: 0 }}>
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
