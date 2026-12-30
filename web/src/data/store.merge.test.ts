// Session-list refresh contract (issue #744, change keel-session-list-refresh):
// structural sharing in the list merge and row patches, snapshot replay not
// scheduling a list refresh, and the enrichment memo.
//
// These are store-boundary assertions: the store is the real singleton, the
// transport is a memory stub recording every request path.
import { expect, test } from "nsh/test";
import type { SessionSummary, WireEvent } from "./contract";
import { KeelHttp, type FetchLike } from "./http";
import { mergeSessionRows, store } from "./store";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const rowOf = (sessionId: string): SessionSummary | undefined =>
  store.sessions().find((row) => row.sessionId === sessionId);

test("mergeSessionRows: an identical refresh returns the same array and row refs", () => {
  const rows: SessionSummary[] = [
    { sessionId: "a", title: "A", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 3, lastMessage: "hello" },
    { sessionId: "b", title: "B", updatedAt: "2026-12-14T07:00:00Z", lastSeq: 1 },
  ];
  const merged = mergeSessionRows(rows, rows.map((row) => ({ ...row })));
  expect(merged).toBe(rows);
  expect(merged[0]).toBe(rows[0]);
  expect(merged[1]).toBe(rows[1]);
});

test("mergeSessionRows: one changed row is replaced, the others keep refs", () => {
  const rows: SessionSummary[] = [
    { sessionId: "a", title: "A", updatedAt: "2026-12-14T08:00:00Z", runStatus: "running" },
    { sessionId: "b", title: "B", updatedAt: "2026-12-14T07:00:00Z", runStatus: "idle" },
  ];
  const merged = mergeSessionRows(rows, [
    { sessionId: "a", title: "A", updatedAt: "2026-12-14T08:00:00Z", runStatus: "done" },
    { sessionId: "b", title: "B", updatedAt: "2026-12-14T07:00:00Z", runStatus: "idle" },
  ]);
  expect(merged).not.toBe(rows);
  expect(merged[0]).not.toBe(rows[0]);
  expect(merged[0]!.runStatus).toBe("done");
  expect(merged[1]).toBe(rows[1]);
});

test("mergeSessionRows: client-enriched lastMessage survives a server row that omits it", () => {
  const rows: SessionSummary[] = [
    { sessionId: "a", title: "A", updatedAt: "2026-12-14T08:00:00Z", lastMessage: "来自尾部", lastSeq: 5, pendingDecision: true },
  ];
  // The HTTP `sessionOf` always emits `lastMessage: undefined` / omits the key
  // for a server listing: neither may wipe the enriched copy.
  const merged = mergeSessionRows(rows, [
    { sessionId: "a", title: "A", updatedAt: "2026-12-14T08:00:00Z", lastMessage: undefined, lastSeq: 2 },
  ]);
  expect(merged[0]!.lastMessage).toBe("来自尾部");
  expect(merged[0]!.pendingDecision).toBe(true);
  // The server's newer lastSeq still wins over the client copy, so the row is
  // replaced (its content moved).
  expect(merged[0]!.lastSeq).toBe(2);
  expect(merged[0]).not.toBe(rows[0]);
});

test("mergeSessionRows: a new row is prepended newest first", () => {
  const rows: SessionSummary[] = [
    { sessionId: "a", updatedAt: "2026-12-14T08:00:00Z", lastMessageAt: "2026-12-14T08:00:00Z" },
  ];
  const merged = mergeSessionRows(rows, [
    ...rows,
    { sessionId: "new", updatedAt: "2026-12-14T09:00:00Z", lastMessageAt: "2026-12-14T09:00:00Z" },
  ]);
  expect(merged.map((row) => row.sessionId)).toEqual(["new", "a"]);
  expect(merged[1]).toBe(rows[0]);
});

test("mergeSessionRows: a non-queued server row still drops the client queue fact", () => {
  const rows: SessionSummary[] = [
    { sessionId: "q", runStatus: "queued", queue: { position: 1, etaKnown: false, etaSeconds: null } },
    { sessionId: "other", runStatus: "idle" },
  ];
  const merged = mergeSessionRows(rows, [{ sessionId: "q", runStatus: "running" }, { sessionId: "other", runStatus: "idle" }]);
  expect(merged[0]!.queue).toBeUndefined();
  expect(merged[1]).toBe(rows[1]);
});

test("store merge: an unchanged refresh does not write the sessions signal", () => {
  store.skipBootForTest();
  store.clearRefreshTimerForTest();
  const rows: SessionSummary[] = [
    { sessionId: "s-refresh-a", title: "A", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 4 },
    { sessionId: "s-refresh-b", title: "B", updatedAt: "2026-12-14T07:00:00Z", lastSeq: 2 },
  ];
  store.mergeSessionsForTest(rows);
  const before = store.sessions();
  const beforeRow = rowOf("s-refresh-a");
  const writes = store.sessionsWritesForTest();
  // The listing answer re-creates the row objects (as HTTP parsing does);
  // content is identical.
  store.mergeSessionsForTest(rows.map((row) => ({ ...row })));
  expect(store.sessions()).toBe(before);
  expect(rowOf("s-refresh-a")).toBe(beforeRow);
  expect(store.sessionsWritesForTest()).toBe(writes);
});

test("store merge: an unchanged refresh keeps a client-enriched lastMessage", () => {
  store.skipBootForTest();
  store.clearRefreshTimerForTest();
  const base: SessionSummary = { sessionId: "s-enrich-a", title: "A", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 4 };
  store.sessions.set([{ ...base, lastMessage: "尾部摘要", pendingDecision: true }]);
  const before = store.sessions();
  const beforeRow = before[0]!;
  // The server listing omits lastMessage/pendingDecision (sessionOf emits
  // `lastMessage: undefined`); neither may wipe the enriched copy.
  store.mergeSessionsForTest([{ ...base, lastMessage: undefined }]);
  expect(rowOf("s-enrich-a")).toBe(beforeRow);
  expect(rowOf("s-enrich-a")!.lastMessage).toBe("尾部摘要");
  expect(rowOf("s-enrich-a")!.pendingDecision).toBe(true);
  expect(store.sessions()).toBe(before);
});

test("store patch: a no-op patch writes nothing; a changed patch replaces only that row", () => {
  store.skipBootForTest();
  store.clearRefreshTimerForTest();
  store.sessions.set([
    { sessionId: "s-patch-a", pendingDecision: false },
    { sessionId: "s-patch-b", pendingDecision: false },
  ]);
  const before = store.sessions();
  const writes = store.sessionsWritesForTest();
  // No-op: the engine notifies with the same derived pendingDecision on every
  // partial token and hydration step.
  (store as unknown as { patchSession(id: string, patch: Partial<SessionSummary>): void }).patchSession("s-patch-a", { pendingDecision: false });
  expect(store.sessions()).toBe(before);
  expect(store.sessionsWritesForTest()).toBe(writes);
  // Real change: only that row gets a new object.
  (store as unknown as { patchSession(id: string, patch: Partial<SessionSummary>): void }).patchSession("s-patch-a", { pendingDecision: true });
  const after = store.sessions();
  expect(after).not.toBe(before);
  expect(after[0]).not.toBe(before[0]);
  expect(after[0]!.pendingDecision).toBe(true);
  expect(after[1]).toBe(before[1]);
  expect(store.sessionsWritesForTest()).toBe(writes + 1);
});

test("openSession: a snapshot decision event applies locally without scheduling a list refresh", async () => {
  const sessionId = "s-snap-decision";
  let listReads = 0;
  let decisionReads = 0;
  let streamCalls = 0;
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "hi", requestId: "r1" } },
    { seq: 2, kind: "decision", payload: { decisionId: "d-1", status: "open", question: "继续吗" } },
  ];
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === "/v1/sessions") {
      listReads += 1;
      return json(200, { sessions: [] });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events`) {
      const after = Number(url.searchParams.get("after") ?? 0);
      return json(200, { events: events.filter((event) => event.seq > after) });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/stream`) {
      streamCalls += 1;
      return new Response(new ReadableStream({ start() {} }), { status: 200, headers: { "content-type": "text/event-stream" } });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/decisions`) {
      decisionReads += 1;
      return json(200, { decisions: [] });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}`) {
      return json(200, { sessionId, pendingInputs: [], frozenRequestIds: [] });
    }
    return json(404, { error: "not found", path });
  };
  store.clearRefreshTimerForTest();
  store.closeSession();
  store.skipBootForTest();
  store.sessions.set([]);
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  store.mergeSessionsForTest([{ sessionId, title: "快照会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 2, pendingDecision: false }]);
  listReads = 0;
  const schedules = store.refreshSchedulesForTest();
  await store.openSession(sessionId);
  // The snapshot's decision event applied to the active row's badge...
  expect(rowOf(sessionId)?.pendingDecision).toBe(true);
  // ...without scheduling the 600ms list refresh: wait past the window and
  // no list read happened, and no refresh timer was scheduled.
  await new Promise((resolve) => setTimeout(resolve, 800));
  expect(listReads).toBe(0);
  expect(store.refreshSchedulesForTest()).toBe(schedules);
  expect(streamCalls).toBe(1);
  expect(decisionReads).toBeGreaterThanOrEqual(1);
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 10_000);

test("openSession: a live stream event still schedules the list refresh", async () => {
  const sessionId = "s-live-refresh";
  let listReads = 0;
  let push: ((event: WireEvent) => void) | null = null;
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === "/v1/sessions") {
      listReads += 1;
      return json(200, { sessions: [] });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events`) {
      return json(200, { events: [{ seq: 1, kind: "user.message", payload: { text: "hi", requestId: "r1" } }] });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/stream`) {
      const encoder = new TextEncoder();
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          push = (event) =>
            controller.enqueue(encoder.encode(`id: ${event.seq}\nevent: ${event.kind}\ndata: ${JSON.stringify(event.payload)}\n\n`));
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
    if (method === "GET" && path === `/v1/sessions/${sessionId}/decisions`) return json(200, { decisions: [] });
    if (method === "GET" && path === `/v1/sessions/${sessionId}`) return json(200, { sessionId, pendingInputs: [], frozenRequestIds: [] });
    return json(404, { error: "not found", path });
  };
  store.clearRefreshTimerForTest();
  store.closeSession();
  store.skipBootForTest();
  store.sessions.set([]);
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  store.mergeSessionsForTest([{ sessionId, title: "实时会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 1, runStatus: "idle" }]);
  listReads = 0;
  const schedules = store.refreshSchedulesForTest();
  await store.openSession(sessionId);
  expect(listReads).toBe(0);
  expect(store.refreshSchedulesForTest()).toBe(schedules);
  expect(push).not.toBeNull();
  push!({ seq: 2, kind: "assistant.message", payload: { content: [{ type: "text", text: "done" }], stopReason: "end_turn" } });
  const deadline = Date.now() + 2000;
  while (Date.now() < deadline && listReads === 0) await new Promise((resolve) => setTimeout(resolve, 25));
  expect(listReads).toBeGreaterThanOrEqual(1);
  expect(store.refreshSchedulesForTest()).toBeGreaterThan(schedules);
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 15_000);

test("enrich: two refreshes with the same lastSeq issue one tail read per row", async () => {
  const sessionId = "s-enrich-memo";
  let tailReads = 0;
  const fetchImpl: FetchLike = async (input) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    if (path === "/v1/sessions") {
      return json(200, {
        sessions: [{ sessionId, title: "补全会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 5 }],
      });
    }
    if (path === `/v1/sessions/${sessionId}/events`) {
      if (url.searchParams.get("limit") === "8") tailReads += 1;
      return json(200, {
        events: [
          { seq: 4, kind: "user.message", payload: { text: "问题" } },
          { seq: 5, kind: "assistant.message", payload: { content: [{ type: "text", text: "答案摘要" }], stopReason: "end_turn" } },
        ],
      });
    }
    return json(404, { error: "not found", path });
  };
  store.skipBootForTest();
  store.clearRefreshTimerForTest();
  store.sessions.set([]);
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  await store.refreshSessions();
  await new Promise((resolve) => setTimeout(resolve, 60));
  expect(tailReads).toBe(1);
  expect(rowOf(sessionId)?.lastMessage).toBe("答案摘要");
  // The second refresh carries the same lastSeq: no second tail read, and the
  // enriched row keeps its object.
  const before = rowOf(sessionId);
  await store.refreshSessions();
  await new Promise((resolve) => setTimeout(resolve, 60));
  expect(tailReads).toBe(1);
  expect(rowOf(sessionId)).toBe(before);
  expect(rowOf(sessionId)?.lastMessage).toBe("答案摘要");
  store.sessions.set([]);
  store.useHTTPForTest(null);
}, 10_000);
