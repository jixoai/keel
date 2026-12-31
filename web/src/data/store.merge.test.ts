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

test("mergeSessionRows: an empty list folded with an empty listing keeps the same array", () => {
  const empty: SessionSummary[] = [];
  expect(mergeSessionRows(empty, [])).toBe(empty);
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

test("store merge: an empty account with an empty listing writes nothing", () => {
  store.skipBootForTest();
  store.clearRefreshTimerForTest();
  store.sessions.set([]);
  const writes = store.sessionsWritesForTest();
  store.mergeSessionsForTest([]);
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

/** Shared stub engine fixture for the snapshot/live origin cases: one session
 * whose transcript is `events`, with a live SSE stream sink. */
function installSessionStub(
  sessionId: string,
  events: WireEvent[],
  options: { openBody?: Record<string, unknown>; openStatus?: number } = {},
) {
  let push: ((event: WireEvent) => void) | null = null;
  let listReads = 0;
  let tailReads = 0;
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
      if (url.searchParams.get("limit") === "8") tailReads += 1;
      return json(200, { events: events.filter((event) => event.seq > after) });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/stream`) {
      return new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            const encoder = new TextEncoder();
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
        }),
        { status: 200, headers: { "content-type": "text/event-stream" } },
      );
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/decisions`) return json(200, { decisions: [] });
    if (method === "GET" && path === `/v1/sessions/${sessionId}`) {
      if (options.openStatus !== undefined && options.openStatus >= 400) {
        return json(options.openStatus, { error: "unavailable" });
      }
      return json(200, { sessionId, pendingInputs: [], frozenRequestIds: [], ...options.openBody });
    }
    return json(404, { error: "not found", path });
  };
  return {
    fetchImpl,
    listReads: () => listReads,
    tailReads: () => tailReads,
    push: (event: WireEvent) => push?.(event),
    setPush: (fn: ((event: WireEvent) => void) | null) => {
      push = fn;
    },
  };
}

const resetStoreForTest = (sessionId: string, summary: SessionSummary, fetchImpl: FetchLike): void => {
  store.clearRefreshTimerForTest();
  store.closeSession();
  store.skipBootForTest();
  store.sessions.set([]);
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  store.mergeSessionsForTest([summary]);
};

test("openSession: a snapshot decision event applies locally without scheduling a list refresh", async () => {
  const sessionId = "s-snap-decision";
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "hi", requestId: "r1" } },
    { seq: 2, kind: "decision", payload: { decisionId: "d-1", status: "open", question: "继续吗" } },
  ];
  const stub = installSessionStub(sessionId, events);
  resetStoreForTest(sessionId, { sessionId, title: "快照会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 2, pendingDecision: false }, stub.fetchImpl);
  const baseReads = stub.listReads();
  const schedules = store.refreshSchedulesForTest();
  await store.openSession(sessionId);
  // The snapshot's decision event applied to the active row's badge...
  expect(rowOf(sessionId)?.pendingDecision).toBe(true);
  // ...without scheduling the 600ms list refresh: wait past the window and
  // no list read happened, and no refresh timer was scheduled.
  await new Promise((resolve) => setTimeout(resolve, 800));
  expect(stub.listReads()).toBe(baseReads);
  expect(store.refreshSchedulesForTest()).toBe(schedules);
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 10_000);

test("openSession: a live stream event still schedules the list refresh", async () => {
  const sessionId = "s-live-refresh";
  const events: WireEvent[] = [{ seq: 1, kind: "user.message", payload: { text: "hi", requestId: "r1" } }];
  const stub = installSessionStub(sessionId, events);
  resetStoreForTest(sessionId, { sessionId, title: "实时会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 1, runStatus: "idle" }, stub.fetchImpl);
  const baseReads = stub.listReads();
  const schedules = store.refreshSchedulesForTest();
  await store.openSession(sessionId);
  expect(stub.listReads()).toBe(baseReads);
  expect(store.refreshSchedulesForTest()).toBe(schedules);
  stub.push({ seq: 2, kind: "assistant.message", payload: { content: [{ type: "text", text: "done" }], stopReason: "end_turn" } });
  const deadline = Date.now() + 2000;
  while (Date.now() < deadline && stub.listReads() === baseReads) await new Promise((resolve) => setTimeout(resolve, 25));
  expect(stub.listReads()).toBeGreaterThanOrEqual(baseReads + 1);
  expect(store.refreshSchedulesForTest()).toBeGreaterThan(schedules);
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 15_000);

// P1 regression (PR #751 review): loadOlder/history range pages must NOT apply
// control facts. An older page's `session.frozen` is superseded by a newer
// `session.unfrozen` in the tail; replaying the older page as live state
// permanently froze an unfrozen session.
test("loadOlder: an older page's stale session.frozen does not freeze an unfrozen session", async () => {
  const sessionId = "s-older-freeze";
  const at = "2026-12-14T09:00:00.000Z";
  // Tail page (turn 2): the session was frozen and later unfrozen; the last
  // state is unfrozen.
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "q1", requestId: "r1", delivery: "queue" } },
    { seq: 2, kind: "session.frozen", payload: { sessionId, actorAccountId: "acc-1", reason: "旧冻结", at: "2026-12-14T08:00:00Z" } },
    { seq: 3, kind: "assistant.message", payload: { content: [{ type: "text", text: "a1" }], stopReason: "end_turn", inputSeqs: [1] } },
    { seq: 4, kind: "run.finished", payload: { status: "done", stopReason: "done" } },
    { seq: 5, kind: "user.message", payload: { text: "q2", requestId: "r2", delivery: "queue" } },
    { seq: 6, kind: "assistant.message", payload: { content: [{ type: "text", text: "a2" }], stopReason: "end_turn", inputSeqs: [5] } },
    { seq: 7, kind: "run.finished", payload: { status: "done", stopReason: "done" } },
    { seq: 8, kind: "session.unfrozen", payload: { sessionId, actorAccountId: "acc-1", reason: "已恢复", at } },
  ];
  // The stub serves a real /events/range (the HTTP fallback list path is not
  // windowed); the initial tail page is turn 2, and loadOlder pages turn 1.
  const ranges: Array<{ before?: number; after?: number; turns?: number }> = [];
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === "/v1/sessions") return json(200, { sessions: [] });
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/range`) {
      const before = Number(url.searchParams.get("before") ?? 0);
      const after = Number(url.searchParams.get("after") ?? 0);
      const turns = Number(url.searchParams.get("turns") ?? 1);
      ranges.push({ ...(before ? { before } : {}), ...(after ? { after } : {}), turns });
      // One turn per page: the newest page is turn 2 (seq 5..8, the unfrozen
      // tail state) with an older page available; `before=5` pages turn 1
      // (seq 1..4, holding the stale session.frozen).
      const pageEvents = before > 0
        ? events.filter((event) => event.seq < before)
        : events.filter((event) => event.seq >= 5);
      const pageTurn = before > 0 ? 1 : 2;
      const body = pageEvents
        .map((event) => `id: ${event.seq}\nevent: ${event.kind}\ndata: ${JSON.stringify(event.payload)}\n\n`)
        .join("") + `event: range\ndata: ${JSON.stringify({
          nextBeforeSeq: pageEvents.length ? pageEvents[0]!.seq : 0,
          nextAfterSeq: pageEvents.length ? pageEvents[pageEvents.length - 1]!.seq : 0,
          hasOlder: before === 0,
          hasNewer: false,
          firstOrdinal: pageTurn,
          lastOrdinal: pageTurn,
        })}\n\n`;
      return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/stream`) {
      return new Response(new ReadableStream({ start(controller) { init?.signal?.addEventListener("abort", () => { try { controller.close(); } catch { /* closed */ } }); } }), {
        status: 200,
        headers: { "content-type": "text/event-stream" },
      });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/decisions`) return json(200, { decisions: [] });
    if (method === "GET" && path === `/v1/sessions/${sessionId}`) return json(200, { sessionId, pendingInputs: [], frozenRequestIds: [] });
    return json(404, { error: "not found", path });
  };
  resetStoreForTest(sessionId, { sessionId, title: "回滚冻结", updatedAt: at, lastSeq: 8, frozen: false }, fetchImpl);
  // Initial tail page: turn 2 only (seq 5..8): the unfrozen tail state.
  await store.openSession(sessionId);
  expect(store.sessionFreeze().frozen).toBe(false);
  expect(store.activeId()).toBe(sessionId);
  // Scroll back: loadOlder fetches turn 1 (seq 1..4) which holds the stale
  // session.frozen. It must NOT re-freeze the session.
  const state = await store.loadOlder();
  expect(state.skipped).toBe(false);
  await new Promise((resolve) => setTimeout(resolve, 100));
  expect(store.sessionFreeze().frozen).toBe(false);
  expect(rowOf(sessionId)?.frozen).not.toBe(true);
  expect(store.sessionFrozen()).toBe(false);
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 15_000);

// P2.3 regression (PR #751 review): applying a snapshot freeze fact must not
// rebuild the row / flip the active projection for a freeze already in the
// listing: the event `at` is RFC3339Nano of the commit clock while the listing
// projects the microsecond column, and the event carries no display name.
test("openSession: a frozen session's snapshot freeze fact is a no-op on the listing state", async () => {
  const sessionId = "s-snap-frozen";
  // The stored microsecond time (time.UnixMicro) vs the event's RFC3339Nano
  // spelling: the same instant, different strings.
  const listingAt = "2026-12-14T09:00:00.123456Z";
  const eventAt = "2026-12-14T09:00:00.123456789Z";
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "hi", requestId: "r1" } },
    {
      seq: 2,
      kind: "session.frozen",
      payload: { sessionId, actorAccountId: "acc-1", reason: "交接只读", at: eventAt },
    },
  ];
  const stub = installSessionStub(sessionId, events, {
    openBody: {
      frozen: true,
      frozenAt: listingAt,
      frozenByAccountId: "acc-1",
      frozenByDisplayName: "冻结者",
      freezeReason: "交接只读",
    },
  });
  resetStoreForTest(
    sessionId,
    {
      sessionId,
      title: "已冻结会话",
      updatedAt: listingAt,
      lastSeq: 2,
      frozen: true,
      frozenAt: listingAt,
      frozenByAccountId: "acc-1",
      frozenByDisplayName: "冻结者",
      freezeReason: "交接只读",
    },
    stub.fetchImpl,
  );
  const before = store.sessions();
  const beforeRow = before[0]!;
  const writes = store.sessionsWritesForTest();
  await store.openSession(sessionId);
  await new Promise((resolve) => setTimeout(resolve, 100));
  // The listing's microsecond spelling and display name stay; no row rebuild.
  expect(store.sessionsWritesForTest()).toBe(writes);
  expect(store.sessions()).toBe(before);
  expect(rowOf(sessionId)).toBe(beforeRow);
  expect(store.sessionFreeze().frozen).toBe(true);
  expect(store.sessionFreeze().frozenAt).toBe(listingAt);
  expect(store.sessionFreeze().frozenByDisplayName).toBe("冻结者");
  expect(store.sessionFreeze().freezeReason).toBe("交接只读");
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 15_000);

// P1 regression: an older page's historic open decision must not resurrect as a
// live question either (same root cause as the stale freeze replay).
test("loadOlder: an older page's historic decision does not apply as live", async () => {
  const sessionId = "s-older-decision";
  const at = "2026-12-14T09:00:00.000Z";
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "q1", requestId: "r1", delivery: "queue" } },
    { seq: 2, kind: "decision", payload: { decisionId: "d-old", status: "open", question: "旧问题" } },
    { seq: 3, kind: "decision", payload: { decisionId: "d-old", status: "answered", question: "旧问题", answer: { optionId: "ok" } } },
    { seq: 4, kind: "assistant.message", payload: { content: [{ type: "text", text: "a1" }], stopReason: "end_turn", inputSeqs: [1] } },
    { seq: 5, kind: "run.finished", payload: { status: "done", stopReason: "done" } },
    { seq: 6, kind: "user.message", payload: { text: "q2", requestId: "r2", delivery: "queue" } },
    { seq: 7, kind: "assistant.message", payload: { content: [{ type: "text", text: "a2" }], stopReason: "end_turn", inputSeqs: [6] } },
    { seq: 8, kind: "run.finished", payload: { status: "done", stopReason: "done" } },
  ];
  // The newest page is turn 2 (seq 6..8); loadOlder pages turn 1 (seq 1..5)
  // which holds the historic open decision (resolved in seq 3).
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === "/v1/sessions") return json(200, { sessions: [] });
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/range`) {
      const before = Number(url.searchParams.get("before") ?? 0);
      const pageEvents = before > 0 ? events.filter((event) => event.seq < before) : events.filter((event) => event.seq >= 6);
      const body = pageEvents
        .map((event) => `id: ${event.seq}\nevent: ${event.kind}\ndata: ${JSON.stringify(event.payload)}\n\n`)
        .join("") + `event: range\ndata: ${JSON.stringify({
          nextBeforeSeq: pageEvents.length ? pageEvents[0]!.seq : 0,
          nextAfterSeq: pageEvents.length ? pageEvents[pageEvents.length - 1]!.seq : 0,
          hasOlder: before === 0,
          hasNewer: false,
          firstOrdinal: before > 0 ? 1 : 2,
          lastOrdinal: before > 0 ? 1 : 2,
        })}\n\n`;
      return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/events/stream`) {
      return new Response(new ReadableStream({ start(controller) { init?.signal?.addEventListener("abort", () => { try { controller.close(); } catch { /* closed */ } }); } }), {
        status: 200,
        headers: { "content-type": "text/event-stream" },
      });
    }
    if (method === "GET" && path === `/v1/sessions/${sessionId}/decisions`) return json(200, { decisions: [] });
    if (method === "GET" && path === `/v1/sessions/${sessionId}`) return json(200, { sessionId, pendingInputs: [], frozenRequestIds: [] });
    return json(404, { error: "not found", path });
  };
  resetStoreForTest(sessionId, { sessionId, title: "回滚决策", updatedAt: at, lastSeq: 8, pendingDecision: false }, fetchImpl);
  await store.openSession(sessionId);
  expect(store.waiting(sessionId)).toBe(false);
  await store.loadOlder();
  await new Promise((resolve) => setTimeout(resolve, 100));
  // The historic question stayed history: not announced, not waiting.
  expect(store.waiting(sessionId)).toBe(false);
  expect(store.announcedDecisionsForTest().filter((key) => key.startsWith("s-older-decision:"))).toEqual([]);
  expect(rowOf(sessionId)?.pendingDecision).not.toBe(true);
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

test("enrich: a row that leaves the listing and returns with the same lastSeq is re-enriched", async () => {
  const sessionId = "s-enrich-return";
  let listed = true;
  let tailReads = 0;
  const fetchImpl: FetchLike = async (input) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    if (path === "/v1/sessions") {
      return json(200, {
        sessions: listed ? [{ sessionId, title: "回返会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq: 5 }] : [],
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
  // The row leaves the listing (archived / hidden / page boundary).
  listed = false;
  await store.refreshSessions();
  await new Promise((resolve) => setTimeout(resolve, 60));
  expect(rowOf(sessionId)).toBeUndefined();
  // It comes back with the same lastSeq: the memo must not skip the tail read
  // (the stale row was dropped, so its preview would be missing otherwise).
  listed = true;
  await store.refreshSessions();
  await new Promise((resolve) => setTimeout(resolve, 60));
  expect(tailReads).toBe(2);
  expect(rowOf(sessionId)?.lastMessage).toBe("答案摘要");
  store.sessions.set([]);
  store.useHTTPForTest(null);
}, 10_000);

// PR #751 follow-up P2: a stale listing frozen by A with A's display name must
// not lend A's name/reason to a newer snapshot freeze by B when the open read
// fails (the event carries the actor but no display name); the snapshot's
// actor and reason are applied, and the display name is cleared.
test("openSession: a snapshot freeze by another actor does not inherit the stale listing actor name", async () => {
  const sessionId = "s-actor-change";
  const listingAt = "2026-12-14T10:00:00.000000Z";
  const eventAt = "2026-12-14T12:00:00.000000000Z";
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "hi", requestId: "r1" } },
    {
      seq: 2,
      kind: "session.frozen",
      payload: { sessionId, actorAccountId: "b2", reason: "新原因", at: eventAt },
    },
  ];
  // The open read (GET /v1/sessions/{id}) fails: the only freeze truth is the
  // stale listing row plus the tail snapshot's newer session.frozen.
  const stub = installSessionStub(sessionId, events, { openStatus: 503 });
  resetStoreForTest(
    sessionId,
    {
      sessionId,
      title: "冻结换人",
      updatedAt: eventAt,
      lastSeq: 2,
      frozen: true,
      frozenAt: listingAt,
      frozenByAccountId: "a1",
      frozenByDisplayName: "Alice",
      freezeReason: "旧原因",
    },
    stub.fetchImpl,
  );
  await store.openSession(sessionId);
  await new Promise((resolve) => setTimeout(resolve, 100));
  // The newer freeze by b2 won: actor b2, new reason, and A's display name is
  // NOT carried over to describe b2.
  const freeze = store.sessionFreeze();
  expect(freeze.frozen).toBe(true);
  expect(freeze.frozenByAccountId).toBe("b2");
  expect(freeze.freezeReason).toBe("新原因");
  expect(freeze.frozenByDisplayName).toBeUndefined();
  expect(freeze.frozenAt).toBe(eventAt);
  expect(rowOf(sessionId)?.frozenByAccountId).toBe("b2");
  expect(rowOf(sessionId)?.frozenByDisplayName).toBeUndefined();
  store.closeSession();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(null);
}, 15_000);

test("enrich: the memo holds one entry per session when lastSeq moves across refreshes", async () => {
  const sessionId = "s-enrich-bounded";
  let lastSeq = 5;
  let tailReads = 0;
  const fetchImpl: FetchLike = async (input) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    if (path === "/v1/sessions") {
      return json(200, {
        sessions: [{ sessionId, title: "补全会话", updatedAt: "2026-12-14T08:00:00Z", lastSeq }],
      });
    }
    if (path === `/v1/sessions/${sessionId}/events`) {
      if (url.searchParams.get("limit") === "8") tailReads += 1;
      return json(200, {
        events: [
          { seq: lastSeq - 1, kind: "user.message", payload: { text: "问题" } },
          { seq: lastSeq, kind: "assistant.message", payload: { content: [{ type: "text", text: "答案摘要" }], stopReason: "end_turn" } },
        ],
      });
    }
    return json(404, { error: "not found", path });
  };
  store.skipBootForTest();
  store.clearRefreshTimerForTest();
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  for (let step = 0; step < 6; step += 1) {
    lastSeq = 5 + step;
    await store.refreshSessions();
    await new Promise((resolve) => setTimeout(resolve, 40));
    expect(tailReads).toBe(step + 1);
    expect(store.enrichedMemoSizeForTest()).toBe(1);
  }
  // A second refresh at the same lastSeq issues no tail read.
  await store.refreshSessions();
  await new Promise((resolve) => setTimeout(resolve, 40));
  expect(tailReads).toBe(6);
  expect(store.enrichedMemoSizeForTest()).toBe(1);
  store.sessions.set([]);
  store.useHTTPForTest(null);
}, 15_000);
