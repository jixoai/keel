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
import { resetCapabilitiesForTest, setDeploymentCapabilities } from "./capabilities";
import type { WireEvent } from "./contract";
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

/** One raw journal row as the server writes it (`harnessext.Decision`): the
 * stub must serve the wire shape, so the real `KeelHttp.decisions` parser
 * (status words included) is what the store sees. */
interface WireRow {
  decisionId: string;
  seq: number;
  prompt: string;
  options: Array<{ id: string; label: string }>;
  /** The backend vocabulary: open | answered | timed_out | cancelled. */
  status: string;
  kind?: string;
  allowFreeText?: boolean;
  /** The product wire's deadline: RFC3339 or epoch seconds/milliseconds. */
  deadline?: string | number;
  /** Compatible journal spellings of the same fact. */
  timeoutAt?: string | number;
  expiresAt?: string | number;
  answer?: { optionId?: string; text?: string; questionId?: string; skipped?: boolean };
  /** The server-owned countdown (change keel-decision-live-client). */
  paused?: boolean;
  pausedAt?: string | number;
  /** Multi-question shape (change keel-decision-batch-skip). */
  questions?: Array<{
    questionId: string;
    prompt: string;
    options: Array<{ id: string; label: string }>;
    allowFreeText?: boolean;
    skipAllowed?: boolean;
  }>;
  answers?: Record<string, { optionId?: string; text?: string; skipped?: boolean; questionId?: string }>;
  remaining?: number;
  skipAllowed?: boolean;
}

const decision = (status: WireRow["status"], seq = 1): WireRow => ({
  decisionId: "dec-approve",
  seq,
  prompt: "发布到生产环境？",
  options: [
    { id: "yes", label: "Yes" },
    { id: "no", label: "No" },
  ],
  status,
});

interface Stub {
  /** The durable journal the stub serves; the test mutates it in place. */
  journal: WireRow[];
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
    // This stub deliberately does NOT serve the decision stream: the cases
    // above pin the journal fallback (older deployment / unavailable push).
    // The stream cases below install `installStreamStub` instead.
    if (path === `/v1/sessions/${SESSION}/decisions/stream`) {
      return json(404, { error: "not found" });
    }
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  return state;
}

interface StreamStub {
  /** The snapshot the next connection serves (mutable between reconnects). */
  setSnapshot: (epoch: string, rows: WireRow[]) => void;
  /** The durable journal, read by `GET /decisions` (the fallback path). */
  journal: WireRow[];
  /** How many times the store read the journal. */
  journalReads: number;
  /** Every `/decisions/stream` connection: its Last-Event-ID (if any). */
  streamRequests: Array<{ after: string | null }>;
  /** Push one named frame on the live connection. */
  pushEvent: (id: string, type: string, row: WireRow) => void;
  /** Close the live connection (the client reconnects). */
  disconnect: () => void;
  /** How many stream responses were aborted/closed (transport replacement). */
  closedStreams: number;
  /** Answer the stream route with 503 + Retry-After (subscriber budget). */
  status503: boolean;
  /** 503 bodies the client drained (`body.cancel()`). */
  cancelled503: number;
}

/** The product wire's decision document for a stream frame. The fixture-style
 * `WireRow` carries `timeoutAt`; the stream carries `deadline`, `paused` and
 * `pausedAt`, so this is the shape the server writes. */
const streamDecision = (row: WireRow): Record<string, unknown> => {
  const instant = (value: string | number | undefined): string | undefined => {
    if (value === undefined) return undefined;
    if (typeof value === "string") return value;
    return new Date(value < 1e12 ? value * 1000 : value).toISOString();
  };
  return {
    decisionId: row.decisionId,
    seq: row.seq,
    ...(row.kind ? { kind: row.kind } : {}),
    prompt: row.prompt,
    options: row.options.map((option) => ({ id: option.id, label: option.label })),
    allowFreeText: row.allowFreeText === true,
    status: row.status,
    deadline: instant(row.deadline ?? row.timeoutAt ?? row.expiresAt) ?? new Date(Date.now() + 90_000).toISOString(),
    paused: row.paused === true,
    ...(row.pausedAt !== undefined ? { pausedAt: instant(row.pausedAt) } : {}),
    ...(row.answer !== undefined ? { answer: row.answer } : {}),
    ...(row.questions !== undefined ? { questions: row.questions } : {}),
    ...(row.answers !== undefined ? { answers: row.answers } : {}),
    ...(row.remaining !== undefined ? { remaining: row.remaining } : {}),
    ...(row.skipAllowed !== undefined ? { skipAllowed: row.skipAllowed } : {}),
  };
};

function makeStreamStub(events: WireEvent[] = transcript()): { state: StreamStub; fetchImpl: FetchLike } {
  let snapshotEpoch = "epoch-1";
  let snapshotRows: WireRow[] = [];
  let live: ReadableStreamDefaultController<Uint8Array> | null = null;
  const encoder = new TextEncoder();
  const state: StreamStub = {
    journal: [],
    journalReads: 0,
    streamRequests: [],
    status503: false,
    closedStreams: 0,
    cancelled503: 0,
    setSnapshot: (epoch, rows) => {
      snapshotEpoch = epoch;
      snapshotRows = rows;
    },
    pushEvent: (id, type, row) => {
      try {
        live?.enqueue(
          encoder.encode(
            `id: ${id}\nevent: decision.${type}\ndata: ${JSON.stringify({
              type,
              seq: row.seq,
              ...(row.answer !== undefined ? { answer: row.answer } : {}),
              decision: streamDecision(row),
            })}\n\n`,
          ),
        );
      } catch {
        /* the connection is gone; the reconnect snapshot will carry state */
      }
    },
    disconnect: () => {
      try {
        live?.close();
      } catch {
        /* already closed */
      }
      live = null;
    },
  };
  const sse = (init: RequestInit | undefined): Response => {
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        live = controller;
        controller.enqueue(
          encoder.encode(
            `event: decisions.snapshot\ndata: ${JSON.stringify({
              decisions: snapshotRows.map(streamDecision),
              epoch: snapshotEpoch,
            })}\n\n`,
          ),
        );
        init?.signal?.addEventListener("abort", () => {
          state.closedStreams += 1;
          try {
            controller.close();
          } catch {
            /* already closed */
          }
        });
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
      // A kernel event stream that stays open (the store's attach needs it).
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          init?.signal?.addEventListener("abort", () => {
            try {
              controller.close();
            } catch {
              /* already closed */
            }
          });
        },
      });
      return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
    }
    if (path === "/v1/sessions") {
      return json(200, {
        sessions: [
          {
            sessionId: SESSION,
            title: "审批直播",
            runStatus: "running",
            lastSeq: 2,
            updatedAt: new Date().toISOString(),
          },
        ],
      });
    }
    if (path === `/v1/sessions/${SESSION}/decisions/stream`) {
      const headers = (init?.headers ?? {}) as Record<string, string>;
      state.streamRequests.push({ after: headers["Last-Event-ID"] ?? null });
      if (state.status503) {
        const forbidden = new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(new TextEncoder().encode(JSON.stringify({ error: "decision stream saturated" })));
          },
          cancel() {
            state.cancelled503 += 1;
          },
        });
        return new Response(forbidden, {
          status: 503,
          headers: { "content-type": "application/json", "Retry-After": "1" },
        });
      }
      return sse(init);
    }
    if (path === `/v1/sessions/${SESSION}/decisions`) {
      state.journalReads += 1;
      return json(200, { decisions: state.journal });
    }
    return json(404, { error: "not found" });
  };
  return { state, fetchImpl };
}

function installStreamStub(events: WireEvent[] = transcript()): StreamStub {
  const { state, fetchImpl } = makeStreamStub(events);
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
    const deadline = new Date(Date.now() + 90_000).toISOString();
    stub.journal = [{ ...decision("open"), kind: "approval.prompt", allowFreeText: true, deadline }];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    expect(store.conversation()?.decisions[0]?.decisionId).toBe("dec-approve");
    expect(store.conversation()?.decisions[0]?.status).toBe("open");
    expect(store.decisionTimeout("dec-approve")).toBe(Date.parse(deadline));
    // The whole surface now says 等待确认 instead of 工作中.
    expect(conversationState(store.conversation())).toBe("waiting");
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("审批日志只写 timeoutAt：decisionTimeout 仍是真实截止时间", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    const timeoutAt = Date.now() + 91_000;
    // A compatible backend (the fixture's shape) names the fact `timeoutAt`;
    // the projection must normalize it into the same deadline map.
    stub.journal = [{ ...decision("open"), timeoutAt }];
    await waitFor(() => store.decisionTimeout("dec-approve") === timeoutAt, 5000);
    expect(store.decisionTimeout("dec-approve")).toBe(timeoutAt);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("审批日志没有截止时间：不造倒计时，卡片仍可作答", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    // No `deadline`, `timeoutAt` or `expiresAt`: the card must not invent a
    // countdown (the approval card only draws the badge when the ledger has
    // one), while the question itself stays answerable.
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("open");
    expect(store.decisionTimeout("dec-approve")).toBeUndefined();
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("审批日志的 deadline 优先，expiresAt 秒值也归一成毫秒", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    const deadline = Date.now() + 90_000;
    // `deadline` is the product wire's authority; the epoch-seconds
    // `expiresAt` alias must not override it.
    stub.journal = [
      {
        ...decision("open"),
        deadline: new Date(deadline).toISOString(),
        expiresAt: Math.floor((deadline + 60_000) / 1000),
        timeoutAt: deadline + 120_000,
      },
    ];
    await waitFor(() => store.decisionTimeout("dec-approve") === deadline, 5000);
    expect(store.decisionTimeout("dec-approve")).toBe(deadline);

    // Without `deadline`, an `expiresAt` in epoch seconds is normalized.
    const expiresAt = Math.floor((Date.now() + 95_000) / 1000);
    stub.journal = [{ ...decision("open"), expiresAt }];
    await waitFor(() => store.decisionTimeout("dec-approve") === expiresAt * 1000, 5000);
    expect(store.decisionTimeout("dec-approve")).toBe(expiresAt * 1000);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("决策事件用 RFC3339 deadline 也进入倒计时映射", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    const deadline = new Date(Date.now() + 80_000).toISOString();
    // The live decision event carries the same RFC3339 string as the journal;
    // a countdown must not depend on which of the two arrived first.
    stub.push({
      seq: 3,
      kind: "decision",
      payload: { decisionId: "dec-live", question: "发布到生产环境？", status: "open", deadline },
    });
    await waitFor(() => store.decisionTimeout("dec-live") === Date.parse(deadline), 4000);
    expect(store.decisionTimeout("dec-live")).toBe(Date.parse(deadline));
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("决策事件的 deadline 不可解析时逐字段回退到 timeoutAt", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    const fallback = Date.now() + 95_000;
    // `deadline` is PRESENT but unparseable (an older/corrupt payload). The
    // live path must try `timeoutAt` next, like the HTTP projection and the
    // journal sync, instead of treating the whole deadline fact as absent.
    stub.push({
      seq: 3,
      kind: "decision",
      payload: {
        decisionId: "dec-live-fallback",
        question: "发布到生产环境？",
        status: "open",
        deadline: "not-a-date",
        timeoutAt: fallback,
      },
    });
    await waitFor(() => store.decisionTimeout("dec-live-fallback") === fallback, 4000);
    expect(store.decisionTimeout("dec-live-fallback")).toBe(fallback);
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
    stub.journal = [{ ...decision("answered", 2), kind: "approval.prompt", allowFreeText: true, answer: { text: "值班团队已通知" } }];
    await waitFor(() => store.conversation()?.decisions[0]?.status === "answered", 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("answered");
    expect(store.conversation()?.decisions[0]?.answer).toEqual({ text: "值班团队已通知" });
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

test("日志里的 timed_out 是终态：卡片显示已超时，而不是继续等待确认", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    // The backend's durable status word is `timed_out`
    // (internal/harnessext/decisions.go); the chat contract word is `timeout`.
    // Only one spelling was mapped, so a timed-out row read as open forever.
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    expect(conversationState(store.conversation())).toBe("waiting");

    stub.journal = [decision("timed_out", 2)];
    await waitFor(() => store.conversation()?.decisions[0]?.status === "timeout", 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("timeout");
    expect(conversationState(store.conversation())).not.toBe("waiting");
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("日志发现的审批与实时事件一样会通知，且每个 decisionId 只通知一次", async () => {
  store.skipBootForTest();
  const stub = installStub();
  try {
    await store.openSession(SESSION);
    stub.journal = [decision("open")];
    await waitFor(() => (store.conversation()?.decisions.length ?? 0) === 1, 4000);
    // The journal projection is the only discovery path for a parked approval,
    // so it must announce the question (once), not just draw the card.
    const announced = store.announcedDecisionsForTest();
    expect(announced.filter((key) => key === `${SESSION}:dec-approve`).length).toBe(1);

    // The same question again (a later poll tick) must not announce twice.
    await new Promise((resolve) => setTimeout(resolve, 1500));
    const again = store.announcedDecisionsForTest();
    expect(again.filter((key) => key === `${SESSION}:dec-approve`).length).toBe(1);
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

    // Close while the chain's read may still be in flight, then reopen the
    // SAME session id at once. The old tick's `finally` must not reschedule
    // into the new opening (it would be a second chain reading every second).
    store.closeSession();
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


// ---- live decision stream (change keel-decision-live-client) --------------
//
// The stream is the live path; the journal poll is the fallback. These cases
// serve the real SSE frame shapes (`decisions.snapshot`, `decision.*`,
// `id: <epoch>:<seq>`) through the real `KeelHttp` parser.

test("stream: 快照直接画出审批；流 live 后不再轮询日志", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  const deadline = Date.now() + 90_000;
  stub.setSnapshot("epoch-1", [
    { ...decision("open"), kind: "approval.prompt", allowFreeText: true, deadline },
  ]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("open");
    expect(store.decisionTimeout("dec-approve")).toBe(deadline);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);
    // Give the stream's first frame time to stop the open-time poll chain.
    await new Promise((resolve) => setTimeout(resolve, 300));
    const reads = stub.journalReads;
    await new Promise((resolve) => setTimeout(resolve, 2200));
    expect(stub.journalReads).toBe(reads);
    expect(store.announcedDecisionsForTest().filter((key) => key === `${SESSION}:dec-approve`).length).toBe(1);
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: paused 冻结可见倒计时但保留服务端 deadline；resumed/extended 使用新 deadline", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  const deadline = Date.now() + 90_000;
  stub.setSnapshot("epoch-1", [{ ...decision("open"), deadline }]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);

    const pausedAt = Date.now() - 5_000;
    stub.pushEvent("epoch-1:2", "paused", {
      ...decision("open", 2),
      deadline,
      paused: true,
      pausedAt: new Date(pausedAt).toISOString(),
    });
    await waitFor(() => store.conversation()?.decisions[0]?.paused === true, 4000);
    // The durable deadline is unchanged; only pausedAt freezes the display.
    expect(store.decisionTimeout("dec-approve")).toBe(deadline);
    expect(store.conversation()?.decisions[0]?.pausedAt).toBe(pausedAt);

    const resumedAt = Date.now() + 30_000;
    stub.pushEvent("epoch-1:3", "resumed", {
      ...decision("open", 3),
      deadline: resumedAt,
      paused: false,
    });
    await waitFor(() => store.decisionTimeout("dec-approve") === resumedAt, 4000);
    expect(store.conversation()?.decisions[0]?.paused).not.toBe(true);
    expect(store.conversation()?.decisions[0]?.pausedAt).toBeUndefined();

    const extendedAt = resumedAt + 60_000;
    stub.pushEvent("epoch-1:4", "extended", {
      ...decision("open", 4),
      deadline: extendedAt,
      paused: false,
    });
    await waitFor(() => store.decisionTimeout("dec-approve") === extendedAt, 4000);
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: timed_out 帧直接结算，不需要日志读取", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  stub.setSnapshot("epoch-1", [{ ...decision("open"), deadline: Date.now() + 90_000 }]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);
    await new Promise((resolve) => setTimeout(resolve, 300));
    const reads = stub.journalReads;

    stub.pushEvent("epoch-1:2", "timed_out", { ...decision("timed_out", 2) });
    await waitFor(() => store.conversation()?.decisions[0]?.status === "timeout", 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("timeout");
    expect(conversationState(store.conversation())).not.toBe("waiting");
    // The terminal state arrived on the push channel: no journal read.
    expect(stub.journalReads).toBe(reads);
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: question_answered 帧锁定该题、其余题仍可答（P1 复审）", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  const batchRow = (seq: number, answers?: WireRow["answers"]): WireRow => ({
    ...decision("open", seq),
    decisionId: "dec-batch",
    prompt: "两个问题",
    questions: [
      { questionId: "q1", prompt: "发布环境？", options: [{ id: "prod", label: "Prod" }, { id: "stage", label: "Stage" }], skipAllowed: true },
      { questionId: "q2", prompt: "目标区域？", options: [{ id: "eu", label: "EU" }, { id: "us", label: "US" }], skipAllowed: true },
    ],
    ...(answers !== undefined ? { answers } : {}),
    remaining: answers === undefined ? 2 : 1,
    skipAllowed: true,
    deadline: Date.now() + 90_000,
  });
  stub.setSnapshot("epoch-1", [batchRow(1)]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);

    stub.pushEvent("epoch-1:2", "question_answered", {
      ...batchRow(2, { q1: { questionId: "q1", optionId: "prod" } }),
      answer: { questionId: "q1", optionId: "prod" },
    });
    await waitFor(() => store.conversation()?.decisions[0]?.answers?.q1 !== undefined, 4000);
    const row = store.conversation()?.decisions[0];
    // The frame type is preserved, the decision stays open, and the lock is
    // per question: q1 is answered, q2 is still open and answerable.
    expect(row?.status).toBe("open");
    expect(row?.transition).toBe("question_answered");
    expect(row?.lockedQuestionId).toBe("q1");
    expect(row?.remaining).toBe(1);
    expect(row?.answers?.q1?.optionId).toBe("prod");
    expect(row?.answers?.q2).toBeUndefined();
    // A second per-question answer is still accepted by the store's guard: the
    // batch is not marked "answered", so answering q2 is not a silent no-op.
    await store.answerDecision("dec-batch", "eu", undefined, { questionId: "q2" });
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: epoch 变化/重连快照替换状态，Last-Event-ID 带 epoch:seq", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  stub.setSnapshot("epoch-1", [{ ...decision("open"), deadline: Date.now() + 90_000 }]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);

    // An event advances the cursor to `epoch-1:9`, then the stream breaks.
    const extendedDeadline = Date.now() + 120_000;
    stub.pushEvent("epoch-1:9", "extended", {
      ...decision("open", 9),
      deadline: extendedDeadline,
    });
    await waitFor(() => store.decisionTimeout("dec-approve") === extendedDeadline, 4000);
    // The journal stays at the open row: the terminal state below can ONLY
    // arrive through the reconnect snapshot, not the fallback read (which the
    // reconnect window does run and which still answers this open row).
    stub.journal = [{ ...decision("open", 1), deadline: Date.now() + 90_000 }];
    stub.setSnapshot("epoch-2", [
      { ...decision("answered", 2), answer: { text: "值班团队已确认" } },
    ]);
    stub.disconnect();

    // The reconnect belongs to a new stream instance: the server answers a
    // fresh snapshot, and the client replaces its state from it.
    await waitFor(() => store.conversation()?.decisions[0]?.status === "answered", 6000);
    expect(store.conversation()?.decisions[0]?.status).toBe("answered");
    expect(stub.journal[0]?.status).toBe("open");
    expect(stub.streamRequests.length).toBeGreaterThanOrEqual(2);
    expect(stub.streamRequests[1]?.after).toBe("epoch-1:9");
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: 慢日志读的旧 seq 不能把 paused 行回退成 armed", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  const deadline = Date.now() + 90_000;
  stub.setSnapshot("epoch-1", [{ ...decision("open"), deadline }]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);

    const pausedAt = Date.now();
    stub.pushEvent("epoch-1:2", "paused", {
      ...decision("open", 2),
      deadline,
      paused: true,
      pausedAt: new Date(pausedAt).toISOString(),
    });
    await waitFor(() => store.conversation()?.decisions[0]?.paused === true, 4000);

    // A journal read that started before the pause lands late with the older
    // open/armed row (seq 1). Applying it would silently re-arm a paused safety
    // approval; the per-decision seq guard must ignore it.
    stub.journal = [{ ...decision("open", 1), deadline, paused: false }];
    const readsBefore = stub.journalReads;
    store.applyLiveEventForTest({
      seq: 3,
      kind: "run.finished",
      payload: { stopReason: "done", timestamp: Date.now() },
    });
    await waitFor(() => stub.journalReads > readsBefore, 4000);
    await new Promise((resolve) => setTimeout(resolve, 250));
    expect(store.conversation()?.decisions[0]?.paused).toBe(true);
    expect(store.decisionTimeout("dec-approve")).toBe(deadline);
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: transport 替换会停掉旧决策流并在新 transport 上重订阅", async () => {
  store.skipBootForTest();
  const first = installStreamStub();
  first.setSnapshot("epoch-old", [{ ...decision("open"), deadline: Date.now() + 90_000 }]);
  const second = makeStreamStub();
  second.state.setSnapshot("epoch-new", [{ ...decision("open"), deadline: Date.now() + 120_000 }]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);

    // A ChatView installs its own transport: the old stream must be aborted
    // and the same session resubscribed through the replacement, or a new
    // terminal frame would never reach this card.
    store.installChatTransport({ fetch: second.fetchImpl });
    await waitFor(() => second.state.streamRequests.length >= 1, 5000);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 5000);
    expect(first.closedStreams).toBeGreaterThanOrEqual(1);

    second.state.pushEvent("epoch-new:2", "timed_out", { ...decision("timed_out", 2) });
    await waitFor(() => store.conversation()?.decisions[0]?.status === "timeout", 4000);
    expect(store.conversation()?.decisions[0]?.status).toBe("timeout");
  } finally {
    first.disconnect();
    second.state.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: 数字 id 仍然投递（旧流兼容）", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  const deadline = Date.now() + 90_000;
  stub.setSnapshot("epoch-1", [{ ...decision("open"), deadline }]);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    stub.pushEvent("7", "paused", {
      ...decision("open", 2),
      deadline,
      paused: true,
      pausedAt: Date.now(),
    });
    await waitFor(() => store.conversation()?.decisions[0]?.paused === true, 4000);
    expect(store.conversation()?.decisions[0]?.paused).toBe(true);
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: 8 订阅者饱和 503 回落到日志轮询，卡片仍出现", async () => {
  store.skipBootForTest();
  const stub = installStreamStub();
  stub.status503 = true;
  try {
    await store.openSession(SESSION);
    // The stream is saturated; the parked-window journal read is the fallback.
    stub.journal = [{ ...decision("open"), deadline: Date.now() + 90_000 }];
    await waitFor(() => store.conversation()?.decisions.length === 1, 5000);
    expect(store.conversation()?.decisions[0]?.status).toBe("open");
    expect(stub.streamRequests.length).toBeGreaterThanOrEqual(1);
    expect(store.decisionStreamStateForTest()).not.toBe("live");
    // The refusal body is drained, not left holding the connection.
    await waitFor(() => stub.cancelled503 >= 1, 2000);
  } finally {
    stub.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: 半开 socket 的 idle watchdog 报非 live 并重连", async () => {
  const encoder = new TextEncoder();
  let connections = 0;
  const fetchImpl: FetchLike = async (input, init) => {
    const path = new URL(String(input), "http://stub").pathname;
    if (!path.endsWith("/decisions/stream")) return json(200, {});
    connections += 1;
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          encoder.encode(
            `event: decisions.snapshot\ndata: ${JSON.stringify({
              decisions: [],
              epoch: `epoch-${connections}`,
            })}\n\n`,
          ),
        );
        init?.signal?.addEventListener("abort", () => {
          try {
            controller.close();
          } catch {
            /* already closed */
          }
        });
        if (connections === 1) {
          // Half-open: the snapshot arrives, then the socket goes silent.
          return;
        }
        const heartbeat = setInterval(() => {
          try {
            controller.enqueue(encoder.encode(": heartbeat\n\n"));
          } catch {
            clearInterval(heartbeat);
          }
        }, 40);
        init?.signal?.addEventListener("abort", () => clearInterval(heartbeat));
      },
    });
    return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
  };
  const http = new KeelHttp("", fetchImpl);
  const states: string[] = [];
  let stop: (() => void) | null = null;
  try {
    stop = http.decisionStream(
      SESSION,
      {
        onSnapshot: () => {},
        onEvent: () => {},
        onState: (state) => states.push(state),
      },
      { idleMs: 150 },
    );
    await waitFor(() => connections >= 2, 4000);
    expect(states).toContain("live");
    expect(states).toContain("reconnecting");
  } finally {
    stop?.();
  }
});

test("stream: 服务端 retry 提示决定重连延迟", async () => {
  const encoder = new TextEncoder();
  const connectionTimes: number[] = [];
  const fetchImpl: FetchLike = async (input, init) => {
    const path = new URL(String(input), "http://stub").pathname;
    if (!path.endsWith("/decisions/stream")) return json(200, {});
    connectionTimes.push(Date.now());
    const index = connectionTimes.length;
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode("retry: 1200\n\n"));
        controller.enqueue(
          encoder.encode(
            `event: decisions.snapshot\ndata: ${JSON.stringify({
              decisions: [],
              epoch: `epoch-${index}`,
            })}\n\n`,
          ),
        );
        init?.signal?.addEventListener("abort", () => {
          try {
            controller.close();
          } catch {
            /* already closed */
          }
        });
        if (index === 1) {
          // A normal close: the client must honor the server's 1200ms hint.
          setTimeout(() => {
            try {
              controller.close();
            } catch {
              /* already closed */
            }
          }, 20);
        }
      },
    });
    return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
  };
  const http = new KeelHttp("", fetchImpl);
  let stop: (() => void) | null = null;
  try {
    stop = http.decisionStream(
      SESSION,
      { onSnapshot: () => {}, onEvent: () => {}, onState: () => {} },
      { idleMs: 5000 },
    );
    await waitFor(() => connectionTimes.length >= 2, 5000);
    const gap = connectionTimes[1]! - connectionTimes[0]!;
    expect(gap).toBeGreaterThanOrEqual(1000);
    expect(gap).toBeLessThan(4000);
  } finally {
    stop?.();
  }
});

test("stream: transport 替换后 connecting 窗口仍轮询日志（replacement fetch 挂起也不漏审批）", async () => {
  store.skipBootForTest();
  const first = installStreamStub();
  first.setSnapshot("epoch-old", []);
  const journalReads: number[] = [];
  let journal: WireRow[] = [];
  let streamRequests = 0;
  const secondFetch: FetchLike = async (input, init) => {
    const path = new URL(String(input), "http://stub").pathname;
    if (path === `/v1/sessions/${SESSION}/decisions/stream`) {
      streamRequests += 1;
      return await new Promise<Response>((_, reject) => {
        init?.signal?.addEventListener("abort", () => reject(new Error("aborted")));
      });
    }
    if (path === `/v1/sessions/${SESSION}/decisions`) {
      journalReads.push(Date.now());
      return json(200, { decisions: journal });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);
    // The replacement answers nothing before headers. A new approval opened on
    // the server can only be reached through the journal fallback, so Poll B
    // must already be armed for the connecting window.
    journal = [{ ...decision("open"), deadline: Date.now() + 90_000 }];
    store.installChatTransport({ fetch: secondFetch });
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    expect(streamRequests).toBeGreaterThanOrEqual(1);
    expect(journalReads.length).toBeGreaterThanOrEqual(1);
    expect(store.decisionStreamStateForTest()).not.toBe("live");
  } finally {
    first.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: transport 替换后部署不支持流时也武装日志轮询（不再只靠 onState）", async () => {
  store.skipBootForTest();
  const first = installStreamStub();
  first.setSnapshot("epoch-old", []);
  const { state: second, fetchImpl: secondFetch } = makeStreamStub();
  second.setSnapshot("epoch-new", []);
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.decisionStreamStateForTest() === "live", 4000);
    // The replacement deployment answers that it cannot serve the stream: the
    // resubscribe's startDecisionStream returns before emitting any state, so
    // the explicit connecting-window syncDecisionPoll is the only arming path.
    setDeploymentCapabilities({ features: { "decisions.stream": false } });
    second.journal = [{ ...decision("open"), deadline: Date.now() + 90_000 }];
    store.installChatTransport({ fetch: secondFetch });
    await waitFor(() => store.conversation()?.decisions.length === 1, 4000);
    expect(second.journalReads).toBeGreaterThanOrEqual(1);
    expect(store.decisionStreamStateForTest()).not.toBe("live");
  } finally {
    resetCapabilitiesForTest();
    first.disconnect();
    second.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("stream: 503 的 Retry-After 数值决定重连延迟", async () => {
  const encoder = new TextEncoder();
  const connectionTimes: number[] = [];
  const states: string[] = [];
  const fetchImpl: FetchLike = async (input, init) => {
    const path = new URL(String(input), "http://stub").pathname;
    if (!path.endsWith("/decisions/stream")) return json(200, {});
    connectionTimes.push(Date.now());
    if (connectionTimes.length === 1) {
      return new Response(JSON.stringify({ error: "decision stream saturated" }), {
        status: 503,
        headers: { "content-type": "application/json", "Retry-After": "2" },
      });
    }
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(
          encoder.encode(
            `event: decisions.snapshot\ndata: ${JSON.stringify({ decisions: [], epoch: "epoch-1" })}\n\n`,
          ),
        );
        init?.signal?.addEventListener("abort", () => {
          try {
            controller.close();
          } catch {
            /* already closed */
          }
        });
      },
    });
    return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
  };
  const http = new KeelHttp("", fetchImpl);
  let stop: (() => void) | null = null;
  try {
    stop = http.decisionStream(
      SESSION,
      { onSnapshot: () => {}, onEvent: () => {}, onState: (state) => states.push(state) },
      { idleMs: 5000 },
    );
    await waitFor(() => connectionTimes.length >= 2, 5000);
    const gap = connectionTimes[1]! - connectionTimes[0]!;
    // The numeric Retry-After (2s) overrides the 400ms default backoff and the
    // 1s floor; the 503 still reports unavailable/drains before reconnecting.
    expect(gap).toBeGreaterThanOrEqual(1800);
    expect(gap).toBeLessThan(4500);
    expect(states).toContain("unavailable");
  } finally {
    stop?.();
  }
});

test("resume 写 transient 失败：有界重试一次并沿用同一 requestId", async () => {
  store.skipBootForTest();
  const deadline = Date.now() + 90_000;
  const { state, fetchImpl } = makeStreamStub();
  state.setSnapshot("epoch-1", [{ ...decision("open"), deadline, paused: true }]);
  const posts: Array<{ mode?: string; requestId?: string }> = [];
  let failures = 1;
  const fetchWithRetry: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    if (url.pathname.endsWith("/deadline")) {
      const body = JSON.parse(String(init?.body ?? "{}")) as { mode?: string; requestId?: string };
      posts.push(body);
      if (failures > 0) {
        failures -= 1;
        throw new Error("network down");
      }
      return json(200, {
        decision: streamDecision({ ...decision("open", 2), deadline: deadline + 10_000, paused: false }),
      });
    }
    return fetchImpl(input, init);
  };
  store.useHTTPForTest(new KeelHttp("", fetchWithRetry));
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions[0]?.paused === true, 4000);
    const accepted = await store.adjustDecisionDeadline("dec-approve", "resume", { sessionId: SESSION });
    expect(accepted).toBe(true);
    expect(posts.length).toBe(2);
    expect(posts[0]?.mode).toBe("resume");
    expect(posts[1]?.requestId).toBe(posts[0]?.requestId);
    expect(store.conversation()?.decisions[0]?.paused).not.toBe(true);
    expect(store.decisionTimeout("dec-approve")).toBe(deadline + 10_000);
  } finally {
    state.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("resume 写 409 拒绝：不重试且给出冲突提示", async () => {
  store.skipBootForTest();
  const deadline = Date.now() + 90_000;
  const { state, fetchImpl } = makeStreamStub();
  state.setSnapshot("epoch-1", [{ ...decision("open"), deadline, paused: true }]);
  let posts = 0;
  const fetchRefuse: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    if (url.pathname.endsWith("/deadline")) {
      posts += 1;
      return json(409, { error: "decision is terminal" });
    }
    return fetchImpl(input, init);
  };
  store.useHTTPForTest(new KeelHttp("", fetchRefuse));
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions[0]?.paused === true, 4000);
    const accepted = await store.adjustDecisionDeadline("dec-approve", "resume", { sessionId: SESSION });
    expect(accepted).toBe(false);
    expect(posts).toBe(1);
    expect(store.decisionConflict("dec-approve")).toBeDefined();
  } finally {
    state.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("resume transient 重试窗口内决策已结算：不再补发 resume（无 409）", async () => {
  store.skipBootForTest();
  const deadline = Date.now() + 90_000;
  const { state, fetchImpl } = makeStreamStub();
  state.setSnapshot("epoch-1", [{ ...decision("open"), deadline, paused: true }]);
  let posts = 0;
  const fetchDrop: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    if (url.pathname.endsWith("/deadline")) {
      posts += 1;
      throw new Error("network down");
    }
    return fetchImpl(input, init);
  };
  store.useHTTPForTest(new KeelHttp("", fetchDrop));
  try {
    await store.openSession(SESSION);
    await waitFor(() => store.conversation()?.decisions[0]?.paused === true, 4000);
    const pending = store.adjustDecisionDeadline("dec-approve", "resume", { sessionId: SESSION });
    await waitFor(() => posts === 1, 1000);
    // The decision settles through the live stream inside the retry delay.
    state.pushEvent("epoch-1:2", "timed_out", { ...decision("timed_out", 2), deadline });
    await waitFor(() => store.conversation()?.decisions[0]?.status === "timeout", 4000);
    const accepted = await pending;
    await new Promise((resolve) => setTimeout(resolve, 700));
    expect(accepted).toBe(false);
    expect(posts).toBe(1);
    expect(store.decisionConflict("dec-approve")).toBeUndefined();
  } finally {
    state.disconnect();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});
