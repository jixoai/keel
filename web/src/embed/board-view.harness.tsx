// TUI/web fixture harness · the embeddable board view — change
// keel-embeddable-board-view, slice B4 (design §11.1).
//
// Mounts `KeelHarnessBoardView` with an injected origin/fetch answering
// `/v1/auth/whoami` and the `/v1/board/*` reads, and renders the host's event
// log above it. Every scenario names what the host passes and what the
// injected origin answers; a test opens one through `nsh/test` and asserts
// the rendered face, the intents and the request log.
//
// Launch parameters (`host.params.scenario`) drive the TUI tests; the static
// web build (the committed top-level entry `web/board-view-harness.tsx`, which
// imports this module) is driven by the page query (`?scenario=`), so the same
// harness is the evidence surface (design §11.3). `?appearance=light|dark`
// follows the matrix theme in that static build.
//
//   queue / readonly       read-only (default) queue from the injected transport
//   task                   view="task" taskId="809" opens the thread
//   task-missing           view="task" without taskId → board-view-task-missing
//   no-transport           no data.transport → board-view-no-transport
//   whoami-error           whoami 503 once → board-view-error with retry
//   channel                pinned channel="tasks/777" (switcher hidden, initialQuery.channel loses)
//   initial-query          initialQuery applied once (state all + archived; project ignored)
//   writable               readOnly:false: claim/reply posts through the injected transport
//   empty                  zero rows → default empty face
//   error                  queue read 500 → board-queue-error with request id + retry
//   board-401              board read 401 → board-local error face, store.auth unchanged
//   permission-server-403  whoami holds board.read, queue read 403 → board-permission board.read
//   missing-board-read     whoami holds task.read, lacks board.read → MigrationPage
//   missing-board-read-none whoami lacks board.read and task.read → NotFoundPage
//   loading-gate           whoami settles late → board-view-loading first, then content
//   loading                board reads never settle → board-queue-skeleton
//   no-nav / no-nav-task   no handlers: row press, back are no-ops
//   no-nav-workspace       no handlers: the permission face's workspace back is a no-op
//   nav / nav-task         handlers log task:<id>, back, workspace, query:<search>
//   nav-workspace          the permission face's back emits workspace
//   visibility-header      visibility.header:false → no header/tabs, rows remain
//   visibility-filters     visibility.filters:false → no state tabs/filter entry, rows remain
//   visibility-all-on      every visibility key true: embed still hides management faces
//   slots / slots-filtered slots.header/footer/empty bands (empty replaces only the
//                          default zero-row face, not the filtered branch)
//   slots-archived         slots.empty does not replace the archived empty branch
//   slots-no-channels      slots.empty does not replace the no-channel branch
//   theme-dark             theme="dark" sets the NSH scheme
//   theme-omitted          omitted leaves the host scheme untouched
//   density-compact        density="compact" narrows the chrome spacing
//   layout-compact         layout="compact" on a wide viewport → compact
//   layout-wide            layout="wide" on a narrow viewport → wide
//   layout-narrow          600px pane inside a 1440 window → measured compact
//   chat-board             one engine mounts KeelHarnessChatView + KeelHarnessBoardView
//   chat-board-task        the same with the board on a task thread
import { colorScheme, host, mount, setColorScheme, signal, Text, View } from "nsh";
import { KeelHarnessBoardView } from "./board-view";
import { KeelHarnessChatView } from "./chat-view";
import { Button, color, space, typeScale } from "../ui/kit";
import { store } from "../data/store";
import { can } from "../data/permissions";
import { boardSearchOf, boardStore } from "../data/board";
import { openDialog } from "../screens/board/state";
import { boardSurfaceFocused } from "../screens/board/queue";

const loc = (globalThis as { location?: { search?: string } }).location;
const staticMode = (): boolean => typeof loc?.search === "string";
const params = (host.params ?? {}) as { scenario?: string };
const scenario = (): string => {
  if (typeof params.scenario === "string" && params.scenario) return params.scenario;
  if (staticMode()) {
    try {
      const fromPage = new URLSearchParams(loc?.search ?? "").get("scenario");
      if (fromPage) return fromPage;
    } catch {
      /* not a browser search string */
    }
  }
  return "queue";
};

const BASE = "https://board.example";
const CHAT_BASE = "https://chat.example";

const json = (status: number, body: unknown, headers: Record<string, string> = {}): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });

const whoami = (permissions: Record<string, string> = { "board.read": "tenant", "board.write": "tenant" }) => ({
  tenantId: "t-1",
  account: { id: "acct-1", username: "acct-1", displayName: "李娜", kind: "human", isSuperAdmin: false },
  permissions,
});

const taskMessage = (
  id: string,
  moves: string[] = ["claim", "reply"],
  channel = "work",
  labels: Record<string, string> = {},
  archived = false,
) => ({
  id,
  channel,
  text: `任务 #${id} 的标题`,
  createdAt: "2026-12-20T10:00:00.000Z",
  labels,
  task: { state: "ready", owner: "acct-1", by: "acct-1", needs: [], epoch: 1, moves, ...(archived ? { archived: true } : {}) },
});

const calls: Array<{ url: string; method: string }> = [];
const callCount = signal(0);
const writeCount = signal(0);
const replies: Record<string, Array<Record<string, unknown>>> = {
  "809": [{ ...taskMessage("809"), id: "8091", text: "审计字段清单在文档末尾。", re: "809" }],
};
let whoamiFailuresLeft = scenario() === "whoami-error" ? 1 : 0;

/** The server-403 face is also the workspace-CTA route for the nav/no-nav
 * cases (its permission page carries a back button that emits workspace). */
const isServer403 = (): boolean =>
  scenario() === "permission-server-403" || scenario() === "nav-workspace" || scenario() === "no-nav-workspace";

const fetchImpl = async (input: string, init?: RequestInit): Promise<Response> => {
  const url = String(input);
  const method = (init?.method ?? "GET").toUpperCase();
  calls.push({ url, method });
  callCount.update((count) => count + 1);
  if (method !== "GET") writeCount.update((count) => count + 1);
  const rel = new URL(url).pathname;
  if (rel === "/v1/auth/whoami") {
    if (scenario() === "loading-gate") {
      // Long enough that the first observation reliably sees the bootstrap
      // loading face even on a loaded machine; the test then waits for content.
      await new Promise<void>((resolve) => setTimeout(resolve, 600));
      return json(200, whoami());
    }
    if (whoamiFailuresLeft > 0) {
      whoamiFailuresLeft -= 1;
      return json(503, { error: "whoami failed" });
    }
    if (scenario() === "missing-board-read") return json(200, whoami({ "task.read": "team" }));
    if (scenario() === "missing-board-read-none") return json(200, whoami({}));
    // visibility-all-on grants board.manage so the visibility gates are what
    // keeps management faces out, not merely a missing permission key.
    if (scenario() === "visibility-all-on") return json(200, whoami({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }));
    return json(200, whoami());
  }
  if (rel === "/v1/board/me") {
    const canWrite = scenario() !== "missing-board-read" && scenario() !== "missing-board-read-none";
    return json(200, { actor: "acct-1", account: { id: "acct-1", username: "acct-1" }, can: { board: { read: true, write: canWrite, manage: canWrite } } });
  }
  if (rel === "/v1/board/channels") {
    if (isServer403()) return json(403, { error: "missing_relation", reason: "missing_relation", requiredKey: "board.read" });
    if (scenario() === "slots-no-channels") return json(200, { channels: [], cursor: "" });
    return json(200, {
      channels: [{ path: "work", lastIndex: 1, messages: 1, threads: 1 }, { path: "tasks/777", lastIndex: 1, messages: 1, threads: 1 }],
      cursor: "1",
    });
  }
  if (rel === "/v1/board/actors") return json(200, { actors: [{ id: "acct-1", name: "李娜" }], cursor: "1" });
  if (rel === "/v1/board/tasks") {
    if (scenario() === "board-401") return json(401, { error: "unauthorized" });
    if (scenario() === "error") return json(500, { error: "pull failed" }, { "x-request-id": "req-embed-1" });
    if (isServer403()) return json(403, { error: "missing_relation", reason: "missing_relation", requiredKey: "board.read" });
    if (scenario() === "loading") return await new Promise<Response>(() => {});
    if (scenario() === "empty" || scenario() === "slots" || scenario() === "slots-filtered" || scenario() === "slots-archived" || scenario() === "slots-no-channels") return json(200, { tasks: [], cursor: "" });
    if (scenario() === "channel") {
      return json(200, {
        tasks: [{ message: taskMessage("809", ["claim", "reply"], "tasks/777"), replies: 0 }],
        cursor: "809",
      });
    }
    if (scenario() === "initial-query") {
      return json(200, {
        tasks: [{ message: taskMessage("809", ["claim", "reply"], "work", { priority: "high" }, true), replies: 0 }],
        cursor: "809",
      });
    }
    return json(200, {
      tasks: [
        { message: { ...taskMessage("809", ["claim", "reply"]), task: { ...taskMessage("809", ["claim", "reply"]).task, needs: ["812"] } }, replies: 1 },
        { message: taskMessage("812", ["reply"]), replies: 0 },
      ],
      cursor: "812",
    });
  }
  if (rel.startsWith("/v1/board/messages/")) {
    const id = rel.slice("/v1/board/messages/".length);
    const message = id === "809"
      ? { ...taskMessage(id), task: { ...taskMessage(id).task, needs: ["812"] } }
      : taskMessage(id);
    return json(200, { message, replies: replies[id] ?? [], cursor: id });
  }
  if (rel === "/v1/board/messages" && method === "POST") {
    const body = JSON.parse(String(init?.body ?? "{}")) as { re?: string; text?: string };
    const re = body.re ?? "809";
    const reply = { ...taskMessage(re), id: "900", text: `已回复：${body.text ?? ""}`, re };
    (replies[re] ??= []).push(reply);
    return json(200, { task: reply });
  }
  if (rel === "/v1/board/tasks/809/claim" && method === "POST") {
    const claimedMoves = ["renew", "release", "complete", "reply"];
    return json(200, {
      task: {
        ...taskMessage("809", claimedMoves),
        task: { ...taskMessage("809", claimedMoves).task, state: "claimed", epoch: 2, claim: { actor: "acct-1", until: "2026-12-20T11:00:00.000Z" } },
      },
      claim: { epoch: 2, until: "2026-12-20T11:00:00.000Z", token: "claim-token" },
    });
  }
  if (rel === "/v1/board/events") {
    const abort = init?.signal;
    const body = {
      getReader: () => ({
        read: () =>
          new Promise<{ done: true; value: undefined }>((resolve) => {
            if (!abort) return;
            if (abort.aborted) resolve({ done: true, value: undefined });
            else abort.addEventListener("abort", () => resolve({ done: true, value: undefined }), { once: true });
          }),
        releaseLock: () => {},
        cancel: async () => {},
      }),
    };
    return { ok: true, status: 200, headers: { get: () => null }, body } as unknown as Response;
  }
  return json(404, { error: "not found" });
};

// ---- the chat side of a same-engine Chat + Board mount ---------------------
const chatCalls: string[] = [];
const chatCallCount = signal(0);
const chatDecision = () => ({
  decisionId: "dec-release",
  kind: "approval",
  question: "是否在 22:00–23:00 窗口发布 Keel 0.1.0？",
  options: [
    { optionId: "approve", label: "批准发布", description: "立即进入发布窗口" },
    { optionId: "hold", label: "暂缓", description: "保持当前版本" },
  ],
  recommendation: "approve",
  status: "open",
  timeoutAt: Date.now() + 10 * 60_000,
  timestamp: Date.now() - 1000,
});
const chatEvents = () => [
  { seq: 1, kind: "user.message", payload: { text: "把 0.1.0 发布到生产环境。", timestamp: Date.now() - 3000 } },
  { seq: 2, kind: "assistant.message", payload: { role: "assistant", content: [{ type: "text", text: "发布包已构建并签名。" }], stopReason: "tool_use", timestamp: Date.now() - 2000 } },
  { seq: 3, kind: "decision", payload: chatDecision() },
];
const chatFetch = async (input: string, init?: RequestInit): Promise<Response> => {
  const url = String(input);
  const method = (init?.method ?? "GET").toUpperCase();
  chatCalls.push(`${method} ${url}`);
  chatCallCount.update((count) => count + 1);
  const rel = new URL(url).pathname;
  if (method === "GET" && rel === "/v1/sessions") {
    return json(200, { sessions: [{ sessionId: "demo-approval", createdAt: "2026-12-20T09:00:00Z", updatedAt: "2026-12-20T09:00:00Z", title: "发布审批", lastMessage: "发布审批", lastSeq: 3 }] });
  }
  if (method === "GET" && rel === "/v1/sessions/demo-approval/events") return json(200, { events: chatEvents() });
  if (method === "GET" && rel === "/v1/sessions/demo-approval/events/stream") {
    const s = init?.signal;
    const body = {
      getReader: () => ({
        read: () => new Promise<{ done: true; value: undefined }>((r) => {
          if (!s) return;
          if (s.aborted) r({ done: true, value: undefined });
          else s.addEventListener("abort", () => r({ done: true, value: undefined }), { once: true });
        }),
        releaseLock: () => {},
        cancel: async () => {},
      }),
    };
    return { ok: true, status: 200, headers: { get: () => null }, body } as unknown as Response;
  }
  if (method === "GET" && rel === "/v1/sessions/demo-approval/decisions") return json(200, { decisions: [chatDecision()] });
  if (method === "GET" && rel === "/v1/sessions/demo-approval") return json(200, { pendingInputs: [] });
  if (method === "GET" && rel === "/v1/settings/models") return json(500, { error: "no models" });
  if (method === "GET" && rel === "/v1/sessions/demo-approval/decisions/stream") return json(404, { error: "no stream" });
  return json(404, { error: "not found" });
};

// The harness stands in for the product's app root: no boot probe may run
// against the default host origin and reset the transport's whoami answer.
store.skipBootForTest();
store.resetAuthForTest();
store.auth.set("ok");

const events = signal<string[]>([]);
const log = (text: string) => events.update((list) => [...list, text]);

const isTaskScenario = (name: string): boolean =>
  name === "task" ||
  name === "task-missing" ||
  name === "readonly" ||
  name === "writable" ||
  name === "layout-narrow" ||
  name === "no-nav-task" ||
  name === "nav-task" ||
  name === "chat-board-task";

// A same-engine mount also backs the board-401 row (the sibling ChatView must
// keep rendering while the board's own 401 face is shown).
const isChatBoard = (name: string): boolean => name === "chat-board" || name === "chat-board-task" || name === "board-401";
const noHandlers = (name: string): boolean => name.startsWith("no-nav");

const visibilityFor = (name: string) => {
  if (name === "visibility-header") return { header: false };
  if (name === "visibility-filters") return { filters: false };
  if (name === "visibility-all-on") return { header: true, filters: true, newTask: true, channelAdmin: true, sync: true, automation: true };
  return undefined;
};

function slotsFor(name: string) {
  if (name === "slots" || name === "slots-filtered" || name === "slots-archived" || name === "slots-no-channels") {
    return {
      header: <Text testID="host-slot-header">宿主页头</Text>,
      footer: <Text testID="host-slot-footer">宿主页脚</Text>,
      empty: <Text testID="host-slot-empty">宿主空态</Text>,
    };
  }
  return undefined;
}

const initialQueryFor = (name: string) =>
  name === "initial-query"
    ? { state: "all" as const, labelKey: "priority", labelValue: "high", archived: true, project: "project-1" }
    : name === "channel"
      ? { channel: "work" }
      : name === "slots-filtered"
        ? { state: "completed" as const }
        : name === "slots-archived"
          ? { archived: true }
          : undefined;

const readOnlyFor = (name: string) => (name === "writable" ? false : undefined);
const densityFor = (name: string) => (name === "density-compact" ? ("compact" as const) : undefined);
const layoutFor = (name: string) => {
  if (name === "layout-compact") return "compact" as const;
  if (name === "layout-wide") return "wide" as const;
  return undefined;
};
const themeFor = (name: string) => (name === "theme-dark" ? ("dark" as const) : undefined);
const taskIdFor = (name: string) =>
  name === "task" || name === "readonly" || name === "writable" || name === "layout-narrow" || name === "no-nav-task" || name === "nav-task" || name === "chat-board-task"
    ? "809"
    : undefined;

// Host-side color scheme switch for the theme cases: the unknown scenario
// starts the host at light so a dark prop is observable; the omitted scenario
// reads the same host value back unchanged.
if (scenario() === "theme-dark" || scenario() === "theme-omitted") setColorScheme("light");

// Static evidence captures pass `?appearance=light|dark` so the host scheme
// (which the harness otherwise inherits from nsh.json) follows the matrix.
const launchAppearance = (): "light" | "dark" | undefined => {
  const raw =
    typeof (host.params as { appearance?: unknown } | undefined)?.appearance === "string"
      ? String((host.params as { appearance?: string }).appearance)
      : staticMode()
        ? (new URLSearchParams(loc?.search ?? "").get("appearance") ?? "")
        : "";
  return raw === "light" || raw === "dark" ? raw : undefined;
};
if (launchAppearance()) setColorScheme(launchAppearance()!);

// The initial-query re-render probe: a button re-renders the harness with the
// same props (the query must not be re-applied).
const rerenderTick = signal(0);

function ThemeProbe() {
  return (
    <Text testID="harness-color-scheme" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
      {`scheme=${colorScheme()}`}
    </Text>
  );
}

function Harness() {
  const name = scenario();
  const transport = name === "no-transport" ? undefined : { baseUrl: BASE, fetch: fetchImpl };
  const boardView = () => (
    <KeelHarnessBoardView
      view={name === "task-missing" || isTaskScenario(name) ? "task" : "queue"}
      taskId={taskIdFor(name)}
      channel={name === "channel" ? "tasks/777" : undefined}
      initialQuery={initialQueryFor(name)}
      layout={layoutFor(name)}
      theme={themeFor(name)}
      density={densityFor(name)}
      readOnly={readOnlyFor(name)}
      visibility={visibilityFor(name)}
      slots={slotsFor(name)}
      data={transport ? { transport } : undefined}
      onOpenTask={noHandlers(name) ? undefined : (id) => log(`task:${id}`)}
      onBack={noHandlers(name) ? undefined : () => log("back")}
      onNavigate={
        noHandlers(name)
          ? undefined
          : (intent) => {
              if (intent.kind === "task") log(`nav:task:${intent.taskId}`);
              else if (intent.kind === "back") log("nav:back");
              else if (intent.kind === "workspace") log("workspace");
              else if (intent.kind === "view") log(`view:${intent.view}`);
              else log("queue");
            }
      }
      onQueryChange={noHandlers(name) ? undefined : (query) => log(`query:${boardSearchOf(query)}`)}
    />
  );
  const paneWidth = name === "layout-narrow" ? 600 : undefined;
  const messageCalls = (): number => {
    callCount();
    return calls.filter((call) => call.url.includes("/v1/board/messages/")).length;
  };
  const pathOf = (url: string): string => url.replace(/^[a-z]+:\/\/[^/]*/i, "").split("?")[0] ?? "";
  // Reactive views over the call log: the component body runs once, so these
  // read `callCount()` inside the text interpolation to re-render on calls.
  const paths = (): string => {
    callCount();
    return [...new Set(calls.map((call) => {
      const path = pathOf(call.url);
      return path.startsWith("/v1/board/messages/") ? "/v1/board/messages/:id" : path;
    }))].sort().join(",");
  };
  const tasksUrls = (): string[] => {
    callCount();
    return calls.filter((call) => pathOf(call.url) === "/v1/board/tasks").map((call) => call.url.replace(/^[a-z]+:\/\/[^/]*/i, ""));
  };
  const lastTasks = (): string => {
    const list = tasksUrls();
    return list.length ? list[list.length - 1] : "";
  };
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column", backgroundColor: color.background }}>
      <View
        testID="harness-events"
        style={{ flexShrink: 0, gap: space.xxs, padding: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}
      >
        <ThemeProbe />
        <Each of={events()} key="index">
          {(item) => (
            <Text testID={`harness-event-${item()}`} style={{ fontSize: typeScale.xs, color: color.foreground }}>
              {item()}
            </Text>
          )}
        </Each>
        <Text testID="harness-calls" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`phase=${store.boardTransportPhase()} calls=${callCount()} writes=${writeCount()} messages=${messageCalls()} auth=${store.auth()} route=${store.route()} boardView=${store.routeBoardView()} object=${store.routeObjectId() ?? ""} search=${store.routeSearch()} query=${boardSearchOf(boardStore.query())} thread=${boardStore.threadId() ?? ""} boardFocused=${boardSurfaceFocused()} manage=${can("board.manage") ? 1 : 0} read=${can("board.read") ? 1 : 0} rerender=${rerenderTick()} paths=${paths()} tasksUrls=${tasksUrls().join(" ; ")} lastTasks=${lastTasks()}`}
        </Text>
        {isChatBoard(name) ? (
          <Text testID="harness-chat-calls" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {`chat=${chatCallCount()} board=${callCount()} foreignBoard=${calls.filter((call) => !call.url.startsWith(BASE)).length} foreignChat=${chatCalls.filter((call) => !call.startsWith("GET " + CHAT_BASE) && !call.startsWith("POST " + CHAT_BASE)).length} chatBoard=${chatCalls.filter((call) => call.includes("/v1/board/")).length} boardSession=${calls.filter((call) => call.url.includes("/v1/sessions")).length} boardWhoami=${calls.filter((call) => call.url.includes("/v1/auth/whoami")).length} chatWhoami=${chatCalls.filter((call) => call.includes("/v1/auth/whoami")).length} chatlog=${events().filter((line) => line.startsWith("chat:")).join(",")}`}
          </Text>
        ) : null}
        {name === "theme-omitted" ? (
          <Button testID="harness-host-scheme-dark" label="宿主切换深色" onPress={() => setColorScheme("dark")} />
        ) : null}
        {name === "initial-query" ? (
          <Button testID="harness-rerender" label="同样属性重渲染" onPress={() => rerenderTick.update((value) => value + 1)} />
        ) : null}
        {name === "readonly" ? (
          <Button
            testID="harness-seed-dialog"
            label="种入写入对话框"
            onPress={() => {
              openDialog("complete", "809");
              log("seeded");
            }}
          />
        ) : null}
      </View>
      <If
        when={isChatBoard(name)}
        else={
          <View testID="board-pane" style={{ flex: 1, minWidth: 0, minHeight: 0, ...(paneWidth ? { width: paneWidth } : {}) }}>
            {boardView()}
          </View>
        }
      >
        <View testID="chat-board-split" style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "row" }}>
          <View testID="pane-chat" style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
            <KeelHarnessChatView
              sessionId="demo-approval"
              data={{ transport: { baseUrl: CHAT_BASE, fetch: chatFetch } }}
              onNavigate={(intent) => events.update((list) => [...list, `chat:nav:${intent.kind}`])}
              onDecision={(answer) => {
                log(`chat:decision:${answer.decisionId}:${answer.optionId}`);
                return false;
              }}
            />
          </View>
          <View testID="pane-board" style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
            {boardView()}
          </View>
        </View>
      </If>
    </View>
  );
}

mount(Harness);
