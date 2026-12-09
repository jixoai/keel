// Regression gate for issue #116 (P0): an approval opened WHILE a turn is
// parked must reach the open conversation without a reload.
//
// Decisions are product-layer state, not kernel event kinds
// (docs/CHAT-SURFACE.md §3): the real SSE stream never carries them, so the
// host projects the durable `GET /v1/sessions/{id}/decisions` journal. The
// store used to read that journal only at session open and at `run.finished`.
// The `approve` tool (and the MCP approval gate) BLOCKS the run until the human
// answers, so no `run.finished` arrives: the card was never drawn and the
// session sat on the tool row with no way to proceed. A reload re-read the
// journal and showed the card, which is exactly the "刷新才有" shape the chat
// contract forbids.
//
// These cases drive the real store + real `KeelHttp` over a stub `fetch` that
// serves the same shapes a live harness API does: the kernel transcript (with
// an unfinished `approve` tool call) and the decision journal.
import { expect, test } from "nsh/test";
import { conversationState } from "../ui/run-state";
import type { DecisionView, WireEvent } from "./contract";
import { KeelHttp, type FetchLike } from "./http";
import { store } from "./store";

const SESSION = "s-approve";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const waitFor = async (predicate: () => boolean, timeoutMs = 5000): Promise<void> => {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error("condition did not settle in time");
};

/** The committed transcript a parked `approve` call leaves behind: the user
 * input, then the assistant message carrying the tool call. No tool.result
 * exists while the tool waits for the human. */
const transcript = (start = 1): WireEvent[] => [
  {
    seq: start,
    kind: "user.message",
    payload: { text: "把发布包推到生产环境。", requestId: "req-approve-1", delivery: "queue", timestamp: Date.now() - 2000 },
  },
  {
    seq: start + 1,
    kind: "assistant.message",
    payload: {
      role: "assistant",
      content: [
        { type: "toolCall", id: "call-approve", name: "approve", arguments: { prompt: "发布到生产环境？", action: "confirm" } },
      ],
      inputSeqs: [start],
      stopReason: "tool_use",
      timestamp: Date.now() - 1000,
    },
  },
];

const decision = (status: DecisionView["status"], seq = 1): DecisionView => ({
  decisionId: "dec-approve",
  seq,
  question: "发布到生产环境？",
  options: [
    { optionId: "yes", label: "Yes" },
    { optionId: "no", label: "No" },
  ],
  status,
});

interface Stub {
  /** The durable journal the stub serves; the test mutates it in place. */
  journal: DecisionView[];
  /** How many times the store read the journal. */
  reads: number;
  /** When each journal read started (ms), for the cadence assertion. */
  readTimes: number[];
  /** Push one committed event through the live SSE stream. */
  push: (event: WireEvent) => void;
  /** Close the live stream (cleanup). */
  close: () => void;
}

function installStub(events: WireEvent[] = transcript()): Stub {
  let pushFrame: ((event: WireEvent) => void) | null = null;
  let closeStream: (() => void) | null = null;
  const state: Stub = {
    journal: [],
    reads: 0,
    readTimes: [],
    push: (event) => pushFrame?.(event),
    close: () => closeStream?.(),
  };
  const sse = (signal?: AbortSignal | null): Response => {
    const encoder = new TextEncoder();
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        pushFrame = (event) => {
          controller.enqueue(
            encoder.encode(`id: ${event.seq}\nevent: ${event.kind}\ndata: ${JSON.stringify(event.payload)}\n\n`),
          );
        };
        closeStream = () => {
          try {
            controller.close();
          } catch {
            /* already closed */
          }
        };
        signal?.addEventListener("abort", () => closeStream?.());
      },
    });
    return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
  };
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    if (path === `/v1/sessions/${SESSION}/events`) {
      const after = Number(url.searchParams.get("after") ?? 0);
      return json(200, { events: events.filter((event) => event.seq > after) });
    }
    if (path === `/v1/sessions/${SESSION}/events/stream`) {
      return sse(init?.signal);
    }
    if (path === `/v1/sessions/${SESSION}/decisions`) {
      state.reads += 1;
      state.readTimes.push(Date.now());
      return json(200, { decisions: state.journal });
    }
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  return state;
}

test("审批在回合进行中打开：无需刷新，确认卡出现在当前会话", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    const parked = store.conversation();
    expect(parked?.turns.length).toBe(1);
    expect(parked?.turns[0]?.status).toBe("running");
    // The tool call is committed and unfinished: this is what the reader sees
    // while the run is blocked on the human.
    expect(parked?.turns[0]?.workSegments[0]?.toolCalls[0]?.name).toBe("approve");
    expect(parked?.turns[0]?.workSegments[0]?.toolCalls[0]?.finishedAt).toBeUndefined();
    expect(parked?.decisions.length).toBe(0);
    expect(conversationState(parked)).toBe("running");

    // The tool opens the durable question a moment after the call is
    // committed. No kernel event is committed for it.
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    expect(store.conversation()?.decisions[0]?.decisionId).toBe("dec-approve");
    expect(store.conversation()?.decisions[0]?.status).toBe("open");
    // The whole surface now says 等待确认 instead of 工作中.
    expect(conversationState(store.conversation())).toBe("waiting");
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("审批在另一客户端作答：当前会话的卡随日志更新为已确认", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);

    // Another client answers: the journal row moves to answered with a new
    // journal seq. The open card must follow without a reload.
    stub.journal = [decision("answered", 2)];
    await waitFor(() => store.conversation()?.decisions[0]?.status === "answered", 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("answered");
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("日志 seq 不是会话 seq：卡片锚定在会话尾部，不排到历史开头", async () => {
  store.skipBootForTest();
  // A long session: the parked turn starts at ledger seq 101, while the
  // decision journal's own seq is 1 (it counts that decision's entries).
  const stub = installStub(transcript(101));
  try {
    await store.openSession(SESSION);
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    // The row sorts by this seq next to the turns; using the journal seq would
    // place it before the whole transcript (off-screen at the top).
    expect(store.conversation()?.decisions[0]?.seq).toBe(102);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("回合结束后停止读取审批日志（不留下轮询）", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);

    // The tool settles and the run finishes: the parked window is over.
    stub.push({ seq: 3, kind: "run.finished", payload: { stopReason: "done", turns: 1, timestamp: Date.now() } });
    await waitFor(() => store.busy() === false, 4000);
    // The finish itself re-reads the journal once; after that the poll is gone.
    await new Promise((resolve) => setTimeout(resolve, 300));
    const settled = stub.reads;
    await new Promise((resolve) => setTimeout(resolve, 2200));
    expect(stub.reads).toBe(settled);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("停驻窗口每秒只读一次：applyDecision 的通知不得再起一条链", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);

    // The first (open-time + immediate) reads are legitimate; after them the
    // chain must keep a 1s cadence. The regression this pins: `applyDecision`
    // notifies the engine, the store re-enters `syncDecisionPoll`, and the
    // second chain reads the journal again a few milliseconds later — every
    // second.
    await new Promise((resolve) => setTimeout(resolve, 400));
    const before = stub.reads;
    await new Promise((resolve) => setTimeout(resolve, 3000));
    const delta = stub.reads - before;
    expect(delta).toBeGreaterThanOrEqual(1);
    expect(delta).toBeLessThanOrEqual(4);
    const times = stub.readTimes.slice(2);
    for (let index = 1; index < times.length; index += 1) {
      expect(times[index]! - times[index - 1]!).toBeGreaterThanOrEqual(400);
    }
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("关闭后重开同一会话：旧 opening 的 tick 不会把轮询带进来", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);

    store.closeSession();
    const closed = stub.reads;
    await new Promise((resolve) => setTimeout(resolve, 1500));
    // Closed: no chain may keep reading (an already-started read may settle).
    expect(stub.reads - closed).toBeLessThanOrEqual(1);

    // Reopen the same session id: exactly one new chain, at the 1s cadence.
    await store.openSession(SESSION);
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    await new Promise((resolve) => setTimeout(resolve, 400));
    const before = stub.reads;
    await new Promise((resolve) => setTimeout(resolve, 3000));
    const delta = stub.reads - before;
    expect(delta).toBeGreaterThanOrEqual(1);
    expect(delta).toBeLessThanOrEqual(4);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

