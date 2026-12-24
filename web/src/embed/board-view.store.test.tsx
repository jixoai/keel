// The embeddable BoardView's prop-driven store effects — change
// keel-embeddable-board-view, slice B1.
//
// Headless (no render): mounts KeelHarnessBoardView with a fake dedicated
// client injected through `data.transport`, then pins what the prop-driven
// effects do to the board store: open through the injected transport, the
// pinned channel / initial query (applied once, project ignored), task/view
// mapping to the queue+taskId surface contract, and the unmount cleanup
// (stopLive/closeThread/uninstall + UI reset).
import { mount, signal, type Component } from "nsh";
import { afterEach, beforeEach, expect, test } from "nsh/test";
import { boardStore } from "../data/board";
import type { FetchLike } from "../data/http";
import { store } from "../data/store";
import type { KeelHarnessBoardViewProps } from "./board-contract";
import { KeelHarnessBoardView, boardViewFace } from "./board-view";
import { boardViewResetMeasuredWidth, setBoardViewRuntime } from "./board-runtime";
import { boardDialog, openDialog } from "../screens/board/state";

const BOARD = "https://board.example";

const json = (status: number, body: unknown, headers: Record<string, string> = {}): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });

const whoami = (permissions: Record<string, string>) => ({
  tenantId: "t-1",
  account: { id: "acct-1", username: "acct-1", displayName: "李娜", kind: "human", isSuperAdmin: false },
  permissions,
});

const taskMessage = (id: string, channel = "work") => ({
  id,
  channel,
  text: `任务 ${id}`,
  createdAt: "2026-12-20T10:00:00.000Z",
  labels: {},
  task: { state: "ready", owner: "acct-1", by: "acct-1", needs: [], epoch: 1, moves: ["claim"] },
});

interface Call {
  url: string;
  method: string;
}

/** A fake dedicated client: records every request and answers the board reads
 * on the injected origin. The SSE body stays open until aborted so no timer
 * leaks; whoami and board reads settle immediately. */
function boardFetch(options: { whoamiStatus?: number; tasks?: Array<{ id: string; channel?: string }> } = {}) {
  const calls: Call[] = [];
  const tasks = options.tasks ?? [
    { id: "809", channel: "work" },
    { id: "810", channel: "tasks/777" },
  ];
  const fetchImpl: FetchLike = async (input, init) => {
    const url = String(input);
    const method = (init?.method ?? "GET").toUpperCase();
    calls.push({ url, method });
    const rel = new URL(url).pathname;
    if (rel === "/v1/auth/whoami") {
      const status = options.whoamiStatus ?? 200;
      if (status !== 200) return json(status, { error: "whoami failed" });
      return json(200, whoami({ "board.read": "tenant", "board.write": "tenant" }));
    }
    if (rel === "/v1/board/me") {
      return json(200, { actor: "acct-1", account: { id: "acct-1", username: "acct-1" }, can: { board: { read: true, write: true, manage: true } } });
    }
    if (rel === "/v1/board/channels") {
      return json(200, {
        channels: [
          { path: "work", lastIndex: 1, messages: 1, threads: 1 },
          { path: "tasks/777", lastIndex: 1, messages: 1, threads: 1 },
        ],
        cursor: "1",
      });
    }
    if (rel === "/v1/board/actors") {
      return json(200, { actors: [{ id: "acct-1", name: "李娜" }], cursor: "1" });
    }
    if (rel === "/v1/board/tasks") {
      return json(200, {
        tasks: tasks.map((entry) => ({ message: taskMessage(entry.id, entry.channel), replies: 0 })),
        cursor: tasks[tasks.length - 1]?.id ?? "",
      });
    }
    if (rel.startsWith("/v1/board/messages/")) {
      const id = rel.slice("/v1/board/messages/".length);
      return json(200, { message: taskMessage(id), replies: [], cursor: id });
    }
    if (rel === "/v1/board/events") {
      const signal = init?.signal;
      const body = {
        getReader: () => ({
          read: () =>
            new Promise<{ done: true; value: undefined }>((resolve) => {
              if (!signal) return;
              if (signal.aborted) resolve({ done: true, value: undefined });
              else signal.addEventListener("abort", () => resolve({ done: true, value: undefined }), { once: true });
            }),
          releaseLock: () => {},
          cancel: async () => {},
        }),
      };
      return { ok: true, status: 200, headers: { get: () => null }, body } as unknown as Response;
    }
    return json(404, { error: "not found" });
  };
  return { fetchImpl, calls };
}

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));
const waitFor = async (predicate: () => boolean, what: string, timeout = 3000): Promise<void> => {
  const start = Date.now();
  for (;;) {
    if (predicate()) return;
    if (Date.now() - start > timeout) throw new Error(`timed out waiting for ${what}`);
    await sleep(10);
  }
};

const prepare = () => {
  store.skipBootForTest();
  store.resetAuthForTest();
  store.auth.set("ok");
  boardStore.reset();
};

/** A reactive host around the view, so one mount can drive prop changes. */
interface HostState {
  view?: KeelHarnessBoardViewProps["view"];
  taskId?: string;
  channel?: string;
  initialQuery?: KeelHarnessBoardViewProps["initialQuery"];
  transport?: KeelHarnessBoardViewProps["data"];
}

function mountBoardView(initial: HostState) {
  const state = signal<HostState>(initial);
  const App: Component<Record<string, never>> = () => {
    const current = () => state();
    return (
      <KeelHarnessBoardView
        view={current().view}
        taskId={current().taskId}
        channel={current().channel}
        initialQuery={current().initialQuery}
        data={current().transport}
        onOpenTask={() => {}}
        onBack={() => {}}
      />
    );
  };
  const unmount = mount(App);
  return { update: (patch: Partial<HostState>) => state.update((prev) => ({ ...prev, ...patch })), unmount };
}

beforeEach(() => {
  prepare();
  boardViewResetMeasuredWidth();
  setBoardViewRuntime(null);
});

afterEach(() => {
  store.uninstallBoardTransport();
  boardStore.reset();
  boardViewResetMeasuredWidth();
  setBoardViewRuntime(null);
});

test("face mapping: view defaults to task with taskId, queue ignores taskId, task without taskId is task-missing", () => {
  expect(boardViewFace({})).toBe("queue");
  expect(boardViewFace({ taskId: "809" })).toBe("task");
  expect(boardViewFace({ view: "task" })).toBe("task");
  expect(boardViewFace({ view: "task", taskId: "809" })).toBe("task");
  expect(boardViewFace({ view: "queue", taskId: "809" })).toBe("queue");
});

test("mount opens the board through the injected transport and pins channel / initial query (project ignored)", async () => {
  const board = boardFetch();
  const view = mountBoardView({
    channel: "tasks/777",
    initialQuery: { state: "all", channel: "work", project: "project-1", archived: true },
    transport: { transport: { baseUrl: BOARD, fetch: board.fetchImpl } },
  });
  await waitFor(() => store.boardTransportPhase() === "ready", "transport ready");
  await waitFor(() => boardStore.phase() === "ready", "board ready");
  await waitFor(() => boardStore.channels().length === 2, "channels loaded");

  // Every request went to the injected origin only.
  expect(board.calls.length).toBeGreaterThan(0);
  expect(board.calls.every((call) => call.url.startsWith(BOARD))).toBe(true);

  // The effective query: pinned channel wins over initialQuery.channel, the
  // filter fields apply, and project is forced empty.
  const query = boardStore.query();
  expect(query.state).toBe("all");
  expect(query.channel).toBe("tasks/777");
  expect(query.archived).toBe(true);
  expect(query.project).toBe("");

  // The queue read carries the pinned channel.
  expect(board.calls.some((call) => call.url.includes("/v1/board/tasks") && call.url.includes("channel=tasks%2F777"))).toBe(true);

  view.unmount();
  await waitFor(() => store.boardTransportPhase() === "idle", "transport torn down");
});

test("initialQuery applies once; a later prop re-render or filter change does not reapply it", async () => {
  const board = boardFetch();
  const view = mountBoardView({
    initialQuery: { state: "all", archived: true },
    transport: { transport: { baseUrl: BOARD, fetch: board.fetchImpl } },
  });
  await waitFor(() => store.boardTransportPhase() === "ready", "transport ready");
  await waitFor(() => boardStore.phase() === "ready", "board ready");
  await waitFor(() => boardStore.query().state === "all" && boardStore.query().archived === true, "initial query applied");

  // The reader changes a filter: the initial query must not overwrite it.
  await boardStore.setQuery({ state: "open", archived: false });
  expect(boardStore.query().state).toBe("open");
  expect(boardStore.query().archived).toBe(false);

  // Re-render with the same props: no reapply.
  view.update({ channel: "" });
  await sleep(80);
  expect(boardStore.query().state).toBe("open");
  expect(boardStore.query().archived).toBe(false);

  view.unmount();
  await waitFor(() => store.boardTransportPhase() === "idle", "transport torn down");
});

test("task view opens the thread; view=queue ignores taskId; changing taskId reopens", async () => {
  const board = boardFetch();
  const view = mountBoardView({
    view: "task",
    taskId: "809",
    transport: { transport: { baseUrl: BOARD, fetch: board.fetchImpl } },
  });
  await waitFor(() => boardStore.threadId() === "809", "thread 809 open");
  await waitFor(() => boardStore.cache().tasks["809"] !== undefined, "task 809 loaded");
  expect(board.calls.some((call) => call.url.includes("/v1/board/messages/809"))).toBe(true);

  view.update({ taskId: "810" });
  await waitFor(() => boardStore.threadId() === "810", "thread 810 open");
  expect(board.calls.some((call) => call.url.includes("/v1/board/messages/810"))).toBe(true);

  // queue view closes the thread and ignores the taskId prop.
  view.update({ view: "queue" });
  await waitFor(() => boardStore.threadId() === null, "thread closed on queue face");
  const before = board.calls.filter((call) => call.url.includes("/v1/board/messages/")).length;
  view.update({ taskId: "809" });
  await sleep(80);
  expect(boardStore.threadId()).toBe(null);
  expect(board.calls.filter((call) => call.url.includes("/v1/board/messages/")).length).toBe(before);

  view.unmount();
  await waitFor(() => store.boardTransportPhase() === "idle", "transport torn down");
});

test("task view without taskId issues no thread or board read", async () => {
  const board = boardFetch();
  const view = mountBoardView({
    view: "task",
    transport: { transport: { baseUrl: BOARD, fetch: board.fetchImpl } },
  });
  await waitFor(() => store.boardTransportPhase() === "ready", "transport ready");
  await sleep(120);
  expect(boardStore.threadId()).toBe(null);
  expect(board.calls.some((call) => call.url.includes("/v1/board/messages/"))).toBe(false);
  expect(board.calls.some((call) => call.url.includes("/v1/board/tasks"))).toBe(false);
  view.unmount();
  await waitFor(() => store.boardTransportPhase() === "idle", "transport torn down");
});

test("unmount tears down the transport and store, and resets board UI state", async () => {
  const board = boardFetch();
  const view = mountBoardView({
    transport: { transport: { baseUrl: BOARD, fetch: board.fetchImpl } },
  });
  await waitFor(() => boardStore.phase() === "ready", "board ready");
  openDialog("shortcuts");
  expect(boardDialog()?.kind).toBe("shortcuts");

  view.unmount();
  await waitFor(() => store.boardTransportPhase() === "idle", "transport idle");
  expect(boardStore.phase()).toBe("idle");
  expect(boardStore.threadId()).toBe(null);
  expect(boardStore.api()).toBe(null);
  expect(boardDialog()).toBe(null);
});

test("whoami failure fails closed and keeps phase error until retry", async () => {
  const failing = boardFetch({ whoamiStatus: 503 });
  const view = mountBoardView({
    transport: { transport: { baseUrl: BOARD, fetch: failing.fetchImpl } },
  });
  await waitFor(() => store.boardTransportPhase() === "error", "transport error");
  expect(boardStore.phase()).toBe("idle");
  expect(failing.calls.filter((call) => call.url.includes("/v1/board/")).length).toBe(0);
  view.unmount();
});
