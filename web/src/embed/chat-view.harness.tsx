// TUI/web evidence harness · the embeddable chat view — change
// keel-embeddable-chat-view.
//
// The scenario arrives in the launch parameters (`host.params`), so the same
// component runs against the app's fixture transport with a scripted identity
// transport for the collaboration reads:
//
//   captain        captain-only, visibility asks for team/subagents (ignored)
//   collaboration  full collaboration: member tasks + subagents
//   team-only      full collaboration with subagents hidden
//   nav-ignored    a board entry with no host sink
//   nav-custom     a board entry with a recording sink
//   approval       the open decision, host records onDecision/onApproval
//   approval-ro    the same read-only (options locked, no event)
//   readonly       the composer is gone
//   composer-nosend / composer-nostop / composer-off
//   mention        a send handled by the host (records onMention/onSend)
//
// The event log is ordinary text in the harness (above the view); the test
// reads it with `texts()`, the same way the terminal host reports the app.
import { effect, host, mount, signal, Text, View } from "nsh";
import { KeelHarnessChatView } from "./chat-view";
import type {
  ChatViewComposerOptions,
  ChatViewDecisionAnswer,
  ChatViewError,
  ChatViewMention,
  ChatViewNavigationIntent,
  ChatViewSendInput,
  ChatViewStopInput,
  ChatViewVisibility,
} from "./contract";
import { store } from "../data/store";
import type { IdentityApi } from "../data/identity-api";
import type { TeamTaskView } from "../data/contract";
import type { SubagentView } from "../data/bots-wire";
import { color, Button, space, typeScale } from "../ui/kit";
import { NativeShell } from "../ui/solid-glass";

interface HarnessParams {
  scenario?: string;
  session?: string;
  /** The test-only session switches above the view (long-history TUI case). */
  switch?: boolean;
  /** Mount the real workspace shell column around the chat view (geometry
   * cases): a header slot, the main column and its height hand-off, without
   * the workspace's navigation column. */
  shell?: boolean;
}

const params = (host.params ?? {}) as HarnessParams;
const scenario = (): string => String(params.scenario ?? "captain");

const TASKS: TeamTaskView[] = [
  {
    taskId: "task-archive",
    sessionId: "demo-member-archive",
    title: "归档查询",
    status: "in_progress",
    origin: "subagent",
    createdAt: "2026-12-01T09:00:00Z",
    updatedAt: "2026-12-01T09:04:00Z",
  },
  {
    taskId: "task-terms",
    sessionId: "demo-member-terms",
    title: "条款核对",
    status: "done",
    origin: "tool",
    createdAt: "2026-12-01T09:01:00Z",
    updatedAt: "2026-12-01T09:06:00Z",
  },
];

const SUBAGENTS: SubagentView[] = [
  {
    id: "sub-archive",
    parentSessionId: "demo-chat",
    sessionId: "demo-member-archive",
    task: "归档查询",
    agent: "知识库",
    status: "running",
    origin: "spawn",
    depth: 1,
    maxDepth: 3,
    startedAt: "2026-12-01T09:00:00Z",
  },
  {
    id: "sub-terms",
    parentSessionId: "demo-chat",
    sessionId: "demo-member-terms",
    task: "条款核对",
    agent: "客服",
    status: "done",
    origin: "fork",
    startedAt: "2026-12-01T09:01:00Z",
    endedAt: "2026-12-01T09:06:00Z",
  },
];

const collaborationIdentity = (): IdentityApi =>
  ({
    // `identityApi()` accepts the object only when the account read is there
    // (the identity surface's marker); the chat itself needs the two run reads.
    async listAccounts() {
      return { items: [], limit: 100, hasMore: false };
    },
    async teamTasks() {
      return { tasks: TASKS.map((task) => ({ ...task })), hasMore: false };
    },
    async listSubagents() {
      return SUBAGENTS.map((record) => ({ ...record }));
    },
  }) as unknown as IdentityApi;

const collaboration = scenario() === "collaboration" || scenario() === "team-only";
if (collaboration) store.setIdentityTransport(collaborationIdentity());

interface LoggedEvent {
  id: number;
  text: string;
}

const events = signal<LoggedEvent[]>([]);
let sequence = 0;
const log = (text: string) => {
  sequence += 1;
  events.update((list) => [...list, { id: sequence, text }]);
};

const navToken = (intent: ChatViewNavigationIntent): string => {
  switch (intent.kind) {
    case "session":
      return `nav:session:${intent.sessionId}`;
    case "bot":
      return `nav:bot:${intent.botId ?? ""}`;
    case "team":
      return `nav:team:${intent.teamId ?? ""}`;
    case "account":
      return `nav:account:${intent.accountId ?? ""}`;
    case "board":
      return `nav:board:${intent.taskId ?? ""}`;
    case "plugin":
      return `nav:plugin:${intent.pluginId ?? ""}`;
    default:
      return `nav:${intent.kind}`;
  }
};

const onNavigate =
  scenario() === "nav-ignored"
    ? undefined
    : (intent: ChatViewNavigationIntent) => log(navToken(intent));

const decisionScenarios = new Set(["approval", "frozen-approval"]);
const onDecision =
  decisionScenarios.has(scenario())
    ? (answer: ChatViewDecisionAnswer) =>
        log(`decision:${answer.decisionId}:${answer.optionId}`)
    : undefined;
const onApproval =
  decisionScenarios.has(scenario())
    ? (answer: ChatViewDecisionAnswer) =>
        log(`approval:${answer.decisionId}:${answer.optionId}`)
    : undefined;

const onSend = (input: ChatViewSendInput): boolean => {
  log(`send:${input.delivery}:${input.text}`);
  return scenario() === "mention";
};
const onStop = (input: ChatViewStopInput): boolean => {
  log(`stop:${input.sessionId}`);
  return true;
};
const onError = (error: ChatViewError) => log(`error:${error.phase}:${error.message}`);
const onMention = (mention: ChatViewMention) => log(`mention:${mention.mentions.join(",")}`);

const visibilityFor = (): ChatViewVisibility => {
  switch (scenario()) {
    case "captain":
      return { team: true, subagents: true };
    case "collaboration":
      return { team: true, subagents: true };
    case "team-only":
      return { team: true, subagents: false };
    case "nav-ignored":
    case "nav-custom":
      return { board: true };
    default:
      return {};
  }
};

const composerFor = (): ChatViewComposerOptions | undefined => {
  switch (scenario()) {
    case "composer-nosend":
      return { send: false };
    case "composer-nostop":
      return { stop: false };
    case "composer-off":
      return { enabled: false };
    default:
      return undefined;
  }
};

const sessionFor = (): string => {
  if (params.session) return String(params.session);
  if (scenario() === "approval" || scenario() === "approval-ro") return "demo-approval";
  if (scenario() === "frozen-approval") return "demo-approval";

  if (scenario() === "composer-nostop") return "demo-guide";
  if (scenario() === "readonly-error") return "demo-failed";
  return "demo-chat";
};

const readOnly = scenario() === "readonly" || scenario() === "approval-ro" || scenario() === "readonly-error";

/** The session the host mounts. A host may switch its `sessionId` prop while
 * the view stays mounted (the product's own session list does the same through
 * the store); these test switches drive that path so the TUI suite can prove
 * the transcript restores the reader's place across a session change without
 * paying the whole workspace shell's cost. */
const harnessSession = signal(sessionFor());

// Server-frozen scenarios (change keel-session-freeze): the store's freeze
// projection is what the product reads, not the host's readOnly prop. A host
// that never set readOnly must still see the lock when the server froze the
// session, and the two states must not diverge. The fixture serves the ordinary
// demo sessions; these scenarios set the SERVER side of the projection on top
// of them, so the product's read path (sessionFreeze + the list row) renders.
const frozenScenarios = new Set(["frozen", "frozen-approval"]);
if (frozenScenarios.has(scenario())) {
  // The fixture boot is asynchronous (the constructor's detect() installs the
  // fixture client and opens the session through the view's own effect). The
  // freeze fact is therefore applied once the session is open, exactly where a
  // server read would land — not before the transport exists.
  const actor = "11111111-1111-1111-1111-111111111111";
  const freeze = {
    frozen: true,
    frozenAt: "2026-12-13T10:00:00Z",
    frozenByAccountId: actor,
    frozenByDisplayName: "安全管理员",
    freezeReason: "移交安全评审",
  };
  let attempts = 0;
  const apply = () => {
    const id = store.activeId();
    if (!id) {
      attempts += 1;
      if (attempts < 200) setTimeout(apply, 25);
      return;
    }
    store.sessionFreeze.set(freeze);
    store.mergeSessionsForTest([{ sessionId: id, ...freeze }]);
  };
  apply();
}
const collaborationMode =
  scenario() === "collaboration" || scenario() === "team-only" || scenario() === "collab-slot";

const chatView = () => (
  <KeelHarnessChatView
    sessionId={harnessSession()}
    mode={collaborationMode ? "collaboration" : "captain-only"}
    visibility={visibilityFor()}
    composer={composerFor()}
    readOnly={readOnly}
    layout="wide"
    slots={
      scenario() === "collab-slot"
        ? { collaboration: <Text testID="host-collab-slot">宿主协作面板</Text> }
        : undefined
    }
    onNavigate={onNavigate}
    onDecision={onDecision}
    onApproval={onApproval}
    onSend={onSend}
    onStop={onStop}
    onError={onError}
    onMention={onMention}
    onSessionChange={(id) => log(`session:${id ?? "null"}`)}
  />
);

// Windowed-mode evidence (jixoai/keel#681): logs each window state change
// (`win:<loadedTurns>:<hasOlder>:<hasNewer>:<tailBoundarySeq>`) so TUI cases
// can assert the initial 100-turn page and the sentinel-driven loads without
// reaching into the test module's store instance.
let lastWindowLog = "";
effect(() => {
  const state = store.windowState();
  if (!state) return;
  const text = `win:${state.loadedTurns}:${state.hasOlder}:${state.hasNewer}:${state.tailBoundarySeq}`;
  if (text === lastWindowLog) return;
  lastWindowLog = text;
  log(text);
});

function Harness() {
  if (params.shell) {
    // The product's real shell around the chat view (S2-C): NativeShell's
    // toolbar is the header whose bottom edge the conversation viewport starts
    // at, and `contentMode="fill"` gives the view the bounded height it owns.
    return (
      <NativeShell
        items={[{ id: "workspace", title: "工作台", icon: "message", group: "导航" }]}
        activeId="workspace"
        onNavigate={() => {}}
        title="长会话几何"
        contentMode="fill"
        appearanceToggle={false}
        mobileNav={false}
        nativeGlass={false}
      >
        {chatView()}
      </NativeShell>
    );
  }
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column", backgroundColor: color.background }}>
      {params.switch ? (
        <View
          testID="harness-session-switch"
          style={{ flexShrink: 0, flexDirection: "row", gap: space.sm, padding: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}
        >
          <Button
            testID="harness-switch-stress"
            variant="ghost"
            size="sm"
            label="压测会话"
            accessibilityLabel="切到压测会话"
            onPress={() => harnessSession.set("stress-1000")}
          />
          <Button
            testID="harness-switch-short"
            variant="ghost"
            size="sm"
            label="短会话"
            accessibilityLabel="切到短会话"
            onPress={() => harnessSession.set("demo-chat")}
          />
        </View>
      ) : null}
      <View
        testID="harness-events"
        style={{
          flexShrink: 0,
          maxHeight: 132,
          gap: space.xxs,
          padding: space.sm,
          borderBottomWidth: 1,
          borderBottomColor: color.border,
        }}
      >
        <Text testID="harness-route" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          route:{store.route()}
        </Text>
        <Each of={events()} key={(event) => event.id}>
          {(event) => (
            <Text testID={`harness-event-${event().id}`} style={{ fontSize: typeScale.xs, color: color.foreground }}>
              {event().text}
            </Text>
          )}
        </Each>
      </View>
      <View style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
        {chatView()}
      </View>
    </View>
  );
}

mount(Harness);
