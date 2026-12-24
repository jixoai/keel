// TUI fixture harness · the embeddable board view (B1 smoke) — change
// keel-embeddable-board-view.
//
// Mounts `KeelHarnessBoardView` with an injected origin/fetch answering
// `/v1/auth/whoami` and the `/v1/board/*` reads, and renders the host's event
// log above it. The test opens it through `nsh/test` and asserts the read-only
// queue face, task open/back intents, and the missing/absent-transport faces.
//
//   queue          read-only queue from the injected transport
//   task           view="task" taskId="809" opens the thread
//   task-missing   view="task" without taskId → board-view-task-missing
//   no-transport   no data.transport → board-view-no-transport
//   whoami-error   whoami 503 → board-view-error with retry
import { host, mount, signal, Text, View } from "nsh";
import { KeelHarnessBoardView } from "./board-view";
import { Button, color, space, typeScale } from "../ui/kit";
import { store } from "../data/store";

interface HarnessParams {
  scenario?: string;
}

const params = (host.params ?? {}) as HarnessParams;
const scenario = (): string => String(params.scenario ?? "queue");

const BASE = "https://board.example";

const json = (status: number, body: unknown, headers: Record<string, string> = {}): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });

const whoami = () => ({
  tenantId: "t-1",
  account: { id: "acct-1", username: "acct-1", displayName: "李娜", kind: "human", isSuperAdmin: false },
  permissions: { "board.read": "tenant", "board.write": "tenant" },
});

const taskMessage = (id: string) => ({
  id,
  channel: "work",
  text: `任务 #${id} 的标题`,
  createdAt: "2026-12-20T10:00:00.000Z",
  labels: {},
  task: { state: "ready", owner: "acct-1", by: "acct-1", needs: [], epoch: 1, moves: ["claim"] },
});

const calls: string[] = [];

const fetchImpl = async (input: string, init?: RequestInit): Promise<Response> => {
  const url = String(input);
  calls.push(url);
  const rel = new URL(url).pathname;
  if (rel === "/v1/auth/whoami") {
    if (scenario() === "whoami-error") return json(503, { error: "whoami failed" });
    return json(200, whoami());
  }
  if (rel === "/v1/board/me") {
    return json(200, { actor: "acct-1", account: { id: "acct-1", username: "acct-1" }, can: { board: { read: true, write: true, manage: true } } });
  }
  if (rel === "/v1/board/channels") {
    return json(200, { channels: [{ path: "work", lastIndex: 1, messages: 1, threads: 1 }], cursor: "1" });
  }
  if (rel === "/v1/board/actors") {
    return json(200, { actors: [{ id: "acct-1", name: "李娜" }], cursor: "1" });
  }
  if (rel === "/v1/board/tasks") {
    return json(200, {
      tasks: [{ message: taskMessage("809"), replies: 0 }, { message: taskMessage("812"), replies: 0 }],
      cursor: "812",
    });
  }
  if (rel.startsWith("/v1/board/messages/")) {
    const id = rel.slice("/v1/board/messages/".length);
    return json(200, { message: taskMessage(id), replies: [], cursor: id });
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

// The harness stands in for the product's app root: no boot probe may run
// against the default host origin and reset the transport's whoami answer.
store.skipBootForTest();
store.resetAuthForTest();
store.auth.set("ok");

const events = signal<string[]>([]);
const log = (text: string) => events.update((list) => [...list, text]);

function Harness() {
  const name = scenario();
  const transport = name === "no-transport" ? undefined : { baseUrl: BASE, fetch: fetchImpl };
  return (
    <View style={{ flex: 1, minHeight: 0, flexDirection: "column", backgroundColor: color.background }}>
      <View
        testID="harness-events"
        style={{ flexShrink: 0, gap: space.xxs, padding: space.sm, borderBottomWidth: 1, borderBottomColor: color.border }}
      >
        <Each of={events()} key="index">
          {(item) => (
            <Text testID={`harness-event-${item()}`} style={{ fontSize: typeScale.xs, color: color.foreground }}>
              {item()}
            </Text>
          )}
        </Each>
        <Text testID="harness-calls" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
          {`calls=${calls.length} phase=${store.boardTransportPhase()}`}
        </Text>
        {name === "whoami-error" ? (
          <Button testID="harness-retry" label="重新安装传输" onPress={() => log("client-retry")} />
        ) : null}
      </View>
      <View style={{ flex: 1, minWidth: 0, minHeight: 0 }}>
        <KeelHarnessBoardView
          view={name === "task" || name === "task-missing" ? "task" : "queue"}
          taskId={name === "task" ? "809" : undefined}
          channel={name === "channel" ? "work" : undefined}
          initialQuery={name === "channel" ? { channel: "tasks/777" } : undefined}
          data={transport ? { transport } : undefined}
          onOpenTask={(id) => log(`open:${id}`)}
          onBack={() => log("back")}
          onNavigate={(intent) => log(`nav:${intent.kind}`)}
        />
      </View>
    </View>
  );
}

mount(Harness);
