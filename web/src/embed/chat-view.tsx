// KeelHarnessChatView — the embeddable, native chat surface for one session
// (change keel-embeddable-chat-view).
//
// This is the public entry a downstream host compiles against. It renders the
// app's existing conversation (Conversation → TurnRow/ApprovalCard/Composer/
// AttachmentRow), adds an optional collaboration rail and an optional
// navigation row, and reports every navigation/action to the host. It reads no
// route, opens no webview and never calls a Keel chapter itself.
//
// Keel's own workspace renders this same component with its own navigation
// sink; the app shell's header, sidebar and status pane stay outside it. That
// is what keeps the app's behavior and the embeddable surface one
// implementation.
import { cleanup, effect, type JSX, setColorScheme, signal, View, windowSize } from "nsh";
import type {
  ChatViewNavigationIntent,
  ChatViewVisibility,
  KeelHarnessChatViewProps,
} from "./contract";
import {
  chatViewRuntime,
  createChatViewRuntime,
  setChatViewRuntime,
} from "./runtime";
import { CollaborationRail } from "./collaboration-rail";
import { Conversation } from "../screens/conversation";
import { store } from "../data/store";
import {
  Button,
  color,
  space,
  WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX,
} from "../ui/kit";
import type { IconName } from "../ui/icons";

/** One navigation entry the host opted into. */
interface NavigationEntry {
  id: string;
  label: string;
  icon: IconName;
  intent: ChatViewNavigationIntent;
}

const NAVIGATION: Array<{
  key: keyof ChatViewVisibility;
  id: string;
  label: string;
  icon: IconName;
  intent: () => ChatViewNavigationIntent;
  collaborationOnly?: boolean;
}> = [
  { key: "board", id: "board", label: "任务", icon: "inbox", intent: () => ({ kind: "board" }) },
  { key: "plugins", id: "plugin", label: "插件", icon: "layers", intent: () => ({ kind: "plugin" }) },
  { key: "settings", id: "settings", label: "设置", icon: "settings", intent: () => ({ kind: "settings" }) },
  { key: "account", id: "account", label: "账号", icon: "shield", intent: () => ({ kind: "account" }) },
  { key: "bot", id: "bot", label: "员工", icon: "bot", intent: () => ({ kind: "bot" }) },
  {
    key: "team",
    id: "team",
    label: "团队",
    icon: "users",
    intent: () => ({ kind: "team" }),
    collaborationOnly: true,
  },
];

const entriesFor = (props: KeelHarnessChatViewProps): NavigationEntry[] =>
  NAVIGATION.filter((entry) => {
    if (props.visibility?.[entry.key] !== true) return false;
    if (entry.collaborationOnly && props.mode !== "collaboration") return false;
    return true;
  }).map((entry) => ({ id: entry.id, label: entry.label, icon: entry.icon, intent: entry.intent() }));

function NavigationRow(props: { entries: NavigationEntry[]; runtime: ReturnType<typeof createChatViewRuntime> }) {
  return (
    <View
      testID="chat-view-nav"
      accessibilityLabel="聊天导航"
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.xs,
        flexWrap: "wrap",
        flexShrink: 0,
        paddingHorizontal: space.md,
        paddingVertical: space.xs,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
        backgroundColor: color.background,
      }}
    >
      <Each of={props.entries} key={(entry) => entry.id}>
        {(entry) => (
          <Button
            testID={`chat-view-nav-${entry().id}`}
            variant="ghost"
            size="sm"
            icon={entry().icon}
            label={entry().label}
            accessibilityLabel={`打开${entry().label}`}
            onPress={() => props.runtime.navigate(entry().intent)}
          />
        )}
      </Each>
    </View>
  );
}

/** The host's header slot, with the same row grammar as the navigation row so
 * a host-supplied title never collides with the chat's first message. */
function SlotRow(props: { testID: string; children?: JSX.Element }) {
  return (
    <View
      testID={props.testID}
      style={{
        flexShrink: 0,
        paddingHorizontal: space.md,
        paddingVertical: space.xs,
        borderBottomWidth: 1,
        borderBottomColor: color.border,
      }}
    >
      {props.children}
    </View>
  );
}

/**
 * One session's full chat surface. See `contract.ts` for every prop; the
 * defaults are the app's own behavior with no collaboration chrome.
 */
export function KeelHarnessChatView(props: KeelHarnessChatViewProps) {
  const runtime = createChatViewRuntime(props);
  // The one seam the existing chat components read (readOnly, composer
  // options, plugin slots, host sinks). One view per engine; see runtime.ts.
  setChatViewRuntime(runtime);
  cleanup(() => {
    if (chatViewRuntime() === runtime) setChatViewRuntime(null);
  });

  // The view's own width, not the window's: a floating window is often much
  // narrower than the screen. Before the first layout the window stands in.
  const measuredWidth = signal(0);
  const width = () => (measuredWidth() > 0 ? measuredWidth() : windowSize().width);
  const compactLayout = () =>
    props.layout === "compact" ||
    (props.layout !== "wide" && width() <= WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX);
  const wide = () => !compactLayout();

  // ---- the host's transport ------------------------------------------------
  let installedBase: string | undefined;
  let installedFetch: unknown;
  effect(() => {
    const transport = props.data?.transport;
    if (!transport) return;
    if (installedBase === transport.baseUrl && installedFetch === transport.fetch) return;
    installedBase = transport.baseUrl;
    installedFetch = transport.fetch;
    // Installed synchronously: the session-open effect below must never run
    // ahead of it, so there is one ordering, not two 0ms timers racing.
    store.installChatTransport({ baseUrl: transport.baseUrl, fetch: transport.fetch });
  });

  // ---- the session scope ---------------------------------------------------
  let wantedSession: string | null = null;
  let openGeneration = 0;
  effect(() => {
    const wanted = props.sessionId;
    if (!wanted) return;
    // Wait for the store's boot probe / an injected transport to settle and
    // for the session list to land: opening against a half-built transport
    // would report a session that is not there yet.
    if (store.mode() === "checking" || store.sessionsLoading()) return;
    if (store.activeId() === wanted) {
      wantedSession = wanted;
      return;
    }
    if (wantedSession === wanted) return;
    // The dedupe mark is set when the open actually starts, not when the timer
    // is scheduled: an effect re-run that cancels this timer must leave the
    // session openable, not mark it as already opened.
    const generation = ++openGeneration;
    const timer = setTimeout(() => {
      if (generation !== openGeneration) return;
      wantedSession = wanted;
      void store.openSession(wanted);
    }, 0);
    cleanup(() => {
      if (generation === openGeneration) openGeneration += 1;
      clearTimeout(timer);
    });
  });

  let lastSession: string | null | undefined = undefined;
  effect(() => {
    const id = store.activeId();
    if (lastSession === id) return;
    lastSession = id;
    runtime.sessionChange(id);
  });

  // ---- the theme -----------------------------------------------------------
  effect(() => {
    if (!props.theme) return;
    setColorScheme(props.theme);
  });

  // ---- errors the host may observe ----------------------------------------
  let lastTurnError = "";
  effect(() => {
    const row = store.turnError();
    const key = row ? `${row.sessionId}|${row.turnId ?? ""}|${row.text}` : "";
    if (key && key !== lastTurnError) {
      lastTurnError = key;
      runtime.error({
        sessionId: row!.sessionId,
        phase: "turn",
        message: row!.text,
        retryable: row!.retryable,
      });
    }
    if (!row) lastTurnError = "";
  });
  let lastConnection = "";
  effect(() => {
    const status = store.connection().status;
    const sessionId = store.activeId();
    if (status === "closed" && lastConnection !== "closed" && sessionId) {
      runtime.error({
        sessionId,
        phase: "connection",
        message: "连接已断开；重新连接后会补齐缺失的事件。",
      });
    }
    lastConnection = status;
  });
  // `openSession` keeps its failure in the store's notice; a host listening for
  // `phase:"session"` must see the real reason, not only a generic closed
  // connection. The prefix is the store's own wording, not a client string.
  let lastNotice = "";
  effect(() => {
    const text = store.notice()?.text ?? "";
    if (!text) {
      lastNotice = "";
      return;
    }
    if (text === lastNotice) return;
    lastNotice = text;
    const prefix = "打开会话失败：";
    if (text.startsWith(prefix)) {
      runtime.error({
        sessionId: store.activeId(),
        phase: "session",
        message: text.slice(prefix.length),
        retryable: true,
      });
    }
  });

  // ---- collaboration -------------------------------------------------------
  const teamVisible = () => props.mode === "collaboration" && props.visibility?.team === true;
  const subagentsVisible = () => props.mode === "collaboration" && props.visibility?.subagents === true;
  // The built-in rail needs a minimum width to keep the conversation usable.
  // A host-supplied `slots.collaboration` is not width-gated (the host owns
  // its own responsive design) and does not need `visibility.team/subagents`:
  // those two flags belong to the built-in rail's sections.
  const collaborationVisible = () =>
    (teamVisible() || subagentsVisible()) && width() >= 720;
  const collaborationSlot = () => props.mode === "collaboration" && !!props.slots?.collaboration;
  const navEntries = () => entriesFor(props);

  return (
    <View
      testID="keel-chat-view"
      onLayout={(event) => {
        const next = event.bounds.size.width;
        if (Math.abs(next - measuredWidth()) < 0.5) return;
        measuredWidth.set(next);
      }}
      // No page fill of its own: in the product workspace this mounts inside
      // the floating card's transparent page (the card face shows through);
      // a downstream embed host supplies its own surface at its wrapper.
      style={{
        flex: 1,
        minWidth: 0,
        minHeight: 0,
        flexDirection: "row",
      }}
    >
      <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
        <If when={!!props.slots?.header}>
          <SlotRow testID="chat-view-header">{props.slots?.header}</SlotRow>
        </If>
        <If when={navEntries().length > 0}>
          <NavigationRow entries={navEntries()} runtime={runtime} />
        </If>
        <View style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
          <Conversation
            wide={wide()}
            initialScroll={props.initialScroll}
            empty={props.slots?.empty}
            banner={props.slots?.composerBanner}
          />
        </View>
        <If when={!!props.slots?.footer}>
          <SlotRow testID="chat-view-footer">{props.slots?.footer}</SlotRow>
        </If>
      </View>
      <If when={collaborationSlot()}>
        {props.slots?.collaboration}
      </If>
      <If when={!props.slots?.collaboration && collaborationVisible()}>
        <CollaborationRail
          team={teamVisible()}
          subagents={subagentsVisible()}
          compact={props.density === "compact"}
        />
      </If>
    </View>
  );
}
