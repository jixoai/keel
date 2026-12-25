// The embeddable BoardView's dedicated transport — change
// keel-embeddable-board-view, slice B0.
//
// Pins the host seam without rendering: `installBoardTransport` builds a
// dedicated `KeelHttp` for one injected origin/fetch, attaches it only through
// `boardStore.setTransport`, reads whoami through it to apply identity and
// effective permissions (fail closed on error), leaves the chat transport and
// `store.auth` untouched (board 401 stays board-local), fences stale generations
// and tears everything down on uninstall with no host-origin fallback.
import { afterEach, beforeEach, expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { boardStore, defaultBoardQuery } from "./board";
import { KeelHttp, type FetchLike } from "./http";
import { can, effectivePermissions, permissionsLoaded, setEffectivePermissions } from "./permissions";
import { store } from "./store";

const BOARD = "https://board.example";
const BOARD2 = "https://board2.example";
const HOST = "https://host.example";

const json = (status: number, body: unknown, headers: Record<string, string> = {}): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });

const whoami = (accountId: string, permissions: Record<string, string>, isSuperAdmin = false) => ({
  tenantId: "t-1",
  account: { id: accountId, username: accountId, displayName: "李娜", kind: "human", isSuperAdmin },
  permissions,
});

const taskMessage = (id: string) => ({
  id,
  channel: "work",
  text: `任务 ${id}`,
  createdAt: "2026-12-20T10:00:00.000Z",
  labels: {},
  task: { state: "ready", owner: "acct-1", by: "acct-1", needs: [], epoch: 1, moves: ["claim"] },
});

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));
const waitFor = async (predicate: () => boolean, what: string, timeout = 2500): Promise<void> => {
  const start = Date.now();
  for (;;) {
    if (predicate()) return;
    if (Date.now() - start > timeout) throw new Error(`timed out waiting for ${what}`);
    await sleep(5);
  }
};

interface Call {
  url: string;
  method: string;
  headers: Record<string, string>;
}

/** A board-side fetch stub: records every request and answers the board reads
 * on the injected origin. The SSE body stays open until its abort signal fires,
 * so a test never leaves a timer behind. */
function boardFetch(options: {
  whoamiBody?: unknown;
  whoamiStatus?: number;
  channelsStatus?: number;
  tasksStatus?: number;
  holdWhoami?: Promise<void>;
  onWhoami?: () => void;
  holdBoard?: Promise<void>;
  onBoard?: () => void;
} = {}): { fetchImpl: FetchLike; calls: Call[] } {
  const calls: Call[] = [];
  const fetchImpl: FetchLike = async (input, init) => {
    const url = String(input);
    const method = (init?.method ?? "GET").toUpperCase();
    calls.push({
      url,
      method,
      headers: (init?.headers as Record<string, string> | undefined) ?? {},
    });
    const path = url.split("?")[0] ?? url;
    const rel = new URL(path).pathname;
    if (options.holdBoard && rel.startsWith("/v1/board/") && rel !== "/v1/board/events") {
      options.onBoard?.();
      await options.holdBoard;
    }
    if (rel === "/v1/auth/whoami") {
      options.onWhoami?.();
      if (options.holdWhoami) await options.holdWhoami;
      const status = options.whoamiStatus ?? 200;
      if (status !== 200) return json(status, { error: "whoami failed" });
      return json(200, options.whoamiBody ?? whoami("acct-1", { "board.read": "tenant", "board.write": "tenant" }));
    }
    if (rel === "/v1/board/me") {
      return json(200, { actor: "acct-1", account: { id: "acct-1", username: "lina" }, can: { board: { read: true, write: true, manage: true } } });
    }
    if (rel === "/v1/board/channels") {
      if (options.channelsStatus) return json(options.channelsStatus, { error: "refused" });
      return json(200, { channels: [{ path: "work", lastIndex: 1, messages: 1, threads: 1 }], cursor: "1" });
    }
    if (rel === "/v1/board/actors") {
      return json(200, { actors: [{ id: "acct-1", name: "李娜" }], cursor: "1" });
    }
    if (rel === "/v1/board/tasks") {
      if (options.tasksStatus) return json(options.tasksStatus, { error: "refused" });
      return json(200, { tasks: [{ message: taskMessage("809"), replies: 0 }], cursor: "809" });
    }
    if (rel === "/v1/board/messages/809") {
      return json(200, { message: taskMessage("809"), replies: [], cursor: "809" });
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

const prepare = () => {
  store.skipBootForTest();
  store.resetAuthForTest();
  store.auth.set("ok");
  boardStore.reset();
};

beforeEach(() => {
  setLocale("zh-CN");
  prepare();
});

afterEach(() => {
  store.uninstallBoardTransport();
  boardStore.reset();
  setLocale(null);
});

test("install: whoami and every board read/stream use the injected origin and apply permissions", async () => {
  const board = boardFetch({
    whoamiBody: whoami("acct-9", { "board.read": "tenant", "board.write": "own" }),
  });
  store.identity.set(null);
  setEffectivePermissions({}, false);

  const installing = store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
  expect(store.boardTransportPhase()).toBe("loading");
  await installing;

  expect(store.boardTransportPhase()).toBe("ready");
  expect(store.boardTransportError()).toBe(null);
  expect(store.identity()?.accountId).toBe("acct-9");
  expect(store.identity()?.username).toBe("acct-9");
  expect(can("board.read")).toBe(true);
  expect(can("board.write")).toBe(true);
  expect(can("board.manage")).toBe(false);
  expect(effectivePermissions()).toEqual({ "board.read": "tenant", "board.write": "own" });
  expect(permissionsLoaded()).toBe(true);

  // Board reads, the thread read and the SSE stream follow the dedicated client.
  await boardStore.open();
  await boardStore.openThread("809");
  await waitFor(
    () => board.calls.some((call) => call.url.startsWith(`${BOARD}/v1/board/events`)),
    "board SSE attempt on the injected origin",
  );

  const urls = board.calls.map((call) => call.url);
  expect(urls[0]).toBe(`${BOARD}/v1/auth/whoami`);
  expect(urls).toContain(`${BOARD}/v1/board/me`);
  expect(urls.some((url) => url.startsWith(`${BOARD}/v1/board/channels`))).toBe(true);
  expect(urls.some((url) => url.startsWith(`${BOARD}/v1/board/actors`))).toBe(true);
  expect(urls.some((url) => url.startsWith(`${BOARD}/v1/board/tasks`))).toBe(true);
  expect(urls.some((url) => url.startsWith(`${BOARD}/v1/board/messages/809`))).toBe(true);
  expect(urls.some((url) => url.startsWith(`${BOARD}/v1/board/events`))).toBe(true);
  // Nothing leaked to another origin.
  expect(urls.every((url) => url.startsWith(BOARD))).toBe(true);
  // The SSE request asks for the event stream on the same origin.
  const streamCall = board.calls.find((call) => call.url.startsWith(`${BOARD}/v1/board/events`));
  expect(streamCall?.headers.Accept).toBe("text/event-stream");
});

test("whoami 401 and 5xx fail closed: phase error, permissions cleared, no board read", async () => {
  for (const status of [401, 503]) {
    prepare();
    setEffectivePermissions({ "board.read": "tenant" }, false);
    expect(can("board.read")).toBe(true);
    const board = boardFetch({ whoamiStatus: status });
    await store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
    expect(store.boardTransportPhase()).toBe("error");
    expect(store.boardTransportError()).toBeTruthy();
    expect(store.identity()).toBe(null);
    expect(can("board.read")).toBe(false);
    expect(effectivePermissions()).toEqual({});
    expect(permissionsLoaded()).toBe(false);
    // Only whoami was attempted: the view renders the error face, not board reads.
    expect(board.calls.map((call) => call.url)).toEqual([`${BOARD}/v1/auth/whoami`]);
  }

  // A later uninstall clears the error state; a subsequent retry can recover.
  store.uninstallBoardTransport();
  expect(store.boardTransportPhase()).toBe("idle");
  expect(store.boardTransportError()).toBe(null);

  const healthy = boardFetch({});
  await store.installBoardTransport({ baseUrl: BOARD, fetch: healthy.fetchImpl });
  expect(store.boardTransportPhase()).toBe("ready");
  expect(can("board.read")).toBe(true);
});

test("stale generation: a whoami answer from an uninstalled or replaced transport is dropped", async () => {
  // Case 1: uninstall while whoami is in flight; the late success must not
  // commit identity/permissions or revive a ready phase.
  prepare();
  let releaseFirst!: () => void;
  const firstGate = new Promise<void>((resolve) => {
    releaseFirst = resolve;
  });
  let firstWhoami = false;
  const first = boardFetch({
    whoamiBody: whoami("acct-old", { "board.read": "all" }),
    holdWhoami: firstGate,
    onWhoami: () => {
      firstWhoami = true;
    },
  });
  const pendingFirst = store.installBoardTransport({ baseUrl: BOARD, fetch: first.fetchImpl });
  await waitFor(() => firstWhoami, "first install whoami in flight");
  store.identity.set(null);
  setEffectivePermissions({ "board.read": "own" }, false);
  store.uninstallBoardTransport();
  expect(store.boardTransportPhase()).toBe("idle");
  releaseFirst();
  await pendingFirst;
  expect(store.boardTransportPhase()).toBe("idle");
  expect(store.identity()).toBe(null);
  expect(effectivePermissions()).toEqual({ "board.read": "own" });

  // Case 2: a second install replaces the first; the first's late answer must
  // not overwrite the replacement's identity or phase.
  prepare();
  let releaseOld!: () => void;
  const oldGate = new Promise<void>((resolve) => {
    releaseOld = resolve;
  });
  let oldWhoami = false;
  const oldFetch = boardFetch({
    whoamiBody: whoami("acct-old", { "board.read": "all" }),
    holdWhoami: oldGate,
    onWhoami: () => {
      oldWhoami = true;
    },
  });
  const oldInstall = store.installBoardTransport({ baseUrl: BOARD, fetch: oldFetch.fetchImpl });
  await waitFor(() => oldWhoami, "old install whoami in flight");

  const newFetch = boardFetch({ whoamiBody: whoami("acct-new", { "board.read": "tenant" }) });
  await store.installBoardTransport({ baseUrl: BOARD2, fetch: newFetch.fetchImpl });
  expect(store.boardTransportPhase()).toBe("ready");
  expect(store.identity()?.accountId).toBe("acct-new");

  releaseOld();
  await oldInstall;
  expect(store.boardTransportPhase()).toBe("ready");
  expect(store.identity()?.accountId).toBe("acct-new");
  expect(effectivePermissions()).toEqual({ "board.read": "tenant" });
  // The attached transport is the replacement: a board read honours BOARD2.
  await boardStore.open();
  expect(boardStore.channels()[0]?.path).toBe("work");
  const oldBoardHits = oldFetch.calls.filter((call) => call.url.startsWith(`${BOARD}/v1/board/`));
  expect(oldBoardHits).toEqual([]);
});

test("board 401 stays board-local: store.auth and identity are unchanged and no session handler runs", async () => {
  const board = boardFetch({ whoamiBody: whoami("acct-1", { "board.read": "tenant" }) });
  await store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
  store.auth.set("ok");
  store.authNotice.set(null);
  const identityBefore = store.identity();
  const epochBefore = store.currentSessionEpoch();
  const generationBefore = store.currentTransportGeneration();

  // The queue read answers 401 while the board transport is healthy.
  const refused = boardFetch({ tasksStatus: 401 });
  await store.installBoardTransport({ baseUrl: BOARD, fetch: refused.fetchImpl });
  store.auth.set("ok");
  store.authNotice.set(null);
  const identityAfterInstall = store.identity();
  await boardStore.open();
  expect(boardStore.queueError()?.kind).toBe("auth");
  expect(boardStore.phase()).not.toBe("disabled");
  // No fallback to the app's login gate.
  expect(store.auth()).toBe("ok");
  expect(store.authNotice()).toBe(null);
  expect(store.identity()).toEqual(identityAfterInstall);
  expect(store.boardTransportPhase()).toBe("ready");
  expect(store.currentSessionEpoch()).toBe(epochBefore);
  expect(store.currentTransportGeneration()).toBe(generationBefore);
  expect(identityBefore === null ? identityAfterInstall !== null : identityBefore.accountId === identityAfterInstall?.accountId).toBe(true);

  // A channels 401 stops the open with the board's error face, same result.
  boardStore.reset();
  const channelsRefused = boardFetch({ channelsStatus: 401 });
  await store.installBoardTransport({ baseUrl: BOARD, fetch: channelsRefused.fetchImpl });
  store.auth.set("ok");
  const identityAfterSecond = store.identity();
  await boardStore.open();
  expect(boardStore.phase()).toBe("error");
  expect(boardStore.failure()?.kind).toBe("auth");
  expect(store.auth()).toBe("ok");
  expect(store.identity()).toEqual(identityAfterSecond);
});

test("chat/host transport is untouched: generations, epoch and the host client's origin stay as installed", async () => {
  prepare();
  const hostCalls: Call[] = [];
  const hostFetch: FetchLike = async (input, init) => {
    const url = String(input);
    hostCalls.push({ url, method: (init?.method ?? "GET").toUpperCase(), headers: {} });
    if (url.startsWith(`${HOST}/v1/sessions`)) return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp(HOST, hostFetch));
  store.auth.set("ok");
  const epochBefore = store.currentSessionEpoch();
  const generationBefore = store.currentTransportGeneration();
  const hostClient = store.boardApi();
  expect(hostClient).not.toBe(null);

  const board = boardFetch({ whoamiBody: whoami("acct-board", { "board.read": "tenant" }) });
  await store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
  expect(store.boardTransportPhase()).toBe("ready");
  expect(store.currentSessionEpoch()).toBe(epochBefore);
  expect(store.currentTransportGeneration()).toBe(generationBefore);
  expect(store.boardApi()).toBe(hostClient);

  await boardStore.open();
  await waitFor(() => board.calls.some((call) => call.url.startsWith(`${BOARD}/v1/board/events`)), "board stream");
  // No board request leaked to the host/chat client.
  expect(hostCalls.filter((call) => call.url.includes("/v1/board/") || call.url.includes("/v1/auth/"))).toEqual([]);

  hostCalls.length = 0;
  await store.refreshSessions();
  expect(hostCalls.some((call) => call.url.startsWith(`${HOST}/v1/sessions`))).toBe(true);
  expect(board.calls.filter((call) => call.url.includes("/v1/sessions"))).toEqual([]);
  expect(store.boardApi()).toBe(hostClient);
  expect(store.currentSessionEpoch()).toBe(epochBefore);
  expect(store.currentTransportGeneration()).toBe(generationBefore);
});

test("uninstall clears phase/error/generation and detaches with no boardApi fallback", async () => {
  const hostFetch: FetchLike = async (input) => {
    const url = String(input);
    if (url.startsWith(`${HOST}/v1/sessions`)) return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp(HOST, hostFetch));
  store.auth.set("ok");
  const board = boardFetch({});
  await store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
  await boardStore.open();
  await boardStore.openThread("809");
  await waitFor(() => board.calls.some((call) => call.url.startsWith(`${BOARD}/v1/board/events`)), "board stream");
  expect(boardStore.phase()).toBe("ready");
  expect(boardStore.threadId()).toBe("809");
  expect(boardStore.channels().length).toBe(1);
  expect(boardStore.api()).not.toBe(null);
  const beforeCalls = board.calls.length;

  store.uninstallBoardTransport();

  expect(store.boardTransportPhase()).toBe("idle");
  expect(store.boardTransportError()).toBe(null);
  expect(boardStore.phase()).toBe("idle");
  expect(boardStore.failure()).toBe(null);
  expect(boardStore.cache().channels).toEqual({});
  expect(boardStore.query()).toEqual(defaultBoardQuery());
  expect(boardStore.channels()).toEqual([]);
  expect(boardStore.threadId()).toBe(null);
  // `reset()` returns the live badge to its fresh default and drops the stream.
  expect(boardStore.liveStatus()).not.toBe("live");
  // Explicit detach: no read goes to the host origin's board client.
  expect(store.boardApi()).not.toBe(null);
  expect(boardStore.api()).toBe(null);

  await boardStore.open();
  expect(boardStore.phase()).toBe("error");
  expect(boardStore.failure()?.message).toBeTruthy();
  expect(board.calls.length).toBe(beforeCalls);
});

test("stale open(): a boot read in flight across uninstall/reinstall cannot commit or set ready", async () => {
  // Uninstall while open() is awaiting its boot reads: the held answer must
  // not commit channels/actors/me, set phase ready or start a stream.
  prepare();
  let releaseBoard!: () => void;
  const boardGate = new Promise<void>((resolve) => {
    releaseBoard = resolve;
  });
  let boardStarted = false;
  const first = boardFetch({
    whoamiBody: whoami("acct-old", { "board.read": "tenant" }),
    holdBoard: boardGate,
    onBoard: () => {
      boardStarted = true;
    },
  });
  await store.installBoardTransport({ baseUrl: BOARD, fetch: first.fetchImpl });
  const opening = boardStore.open();
  await waitFor(() => boardStarted, "old open boot read in flight");
  store.uninstallBoardTransport();
  expect(store.boardTransportPhase()).toBe("idle");
  releaseBoard();
  await opening;
  expect(boardStore.phase()).toBe("idle");
  expect(boardStore.failure()).toBe(null);
  expect(boardStore.channels()).toEqual([]);
  expect(boardStore.actors()).toEqual([]);
  expect(boardStore.me()).toBe(null);
  expect(boardStore.cache().channels).toEqual({});
  expect(boardStore.liveStatus()).not.toBe("live");
  expect(first.calls.filter((call) => call.url.startsWith(`${BOARD}/v1/board/events`))).toEqual([]);

  // Reinstall replaces the held open: the old transport's answer is dropped
  // and the replacement's open owns the state.
  prepare();
  let releaseOld!: () => void;
  const oldGate = new Promise<void>((resolve) => {
    releaseOld = resolve;
  });
  let oldBoardStarted = false;
  const old = boardFetch({
    whoamiBody: whoami("acct-old", { "board.read": "all" }),
    holdBoard: oldGate,
    onBoard: () => {
      oldBoardStarted = true;
    },
  });
  await store.installBoardTransport({ baseUrl: BOARD, fetch: old.fetchImpl });
  const oldOpening = boardStore.open();
  await waitFor(() => oldBoardStarted, "old transport boot read in flight");

  const fresh = boardFetch({ whoamiBody: whoami("acct-new", { "board.read": "tenant" }) });
  await store.installBoardTransport({ baseUrl: BOARD2, fetch: fresh.fetchImpl });
  await boardStore.open();
  expect(boardStore.phase()).toBe("ready");
  expect(boardStore.channels().map((channel) => channel.path)).toEqual(["work"]);

  releaseOld();
  await oldOpening;
  expect(boardStore.phase()).toBe("ready");
  expect(boardStore.channels().map((channel) => channel.path)).toEqual(["work"]);
  expect(old.calls.filter((call) => call.url.startsWith(`${BOARD}/v1/board/events`))).toEqual([]);
});

test("dedicated board client never borrows the app's ambient session bearer", async () => {
  // The app client captures a host bearer (the ambient token the app and the
  // embedded ChatView share in this engine).
  const hostLogin: FetchLike = async (input) => {
    const url = String(input);
    if (url.startsWith(`${HOST}/v1/auth/login`)) {
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_host",
        tenantId: "t-1",
        account: { id: "host-acct", username: "host", displayName: "Host", kind: "human", isSuperAdmin: false },
      });
    }
    return json(404, { error: "not found" });
  };
  const hostClient = new KeelHttp(HOST, hostLogin);
  try {
    const session = await hostClient.login("host", "host-password");
    expect(session.token).toBe("keel_sess_host");

    const board = boardFetch({ whoamiBody: whoami("acct-board", { "board.read": "tenant" }) });
    await store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
    await boardStore.open();
    await waitFor(
      () => board.calls.some((call) => call.url.startsWith(`${BOARD}/v1/board/events`)),
      "board stream on the injected origin",
    );
    const boardRequests = board.calls.filter((call) => call.url.startsWith(BOARD));
    expect(boardRequests.length).toBeGreaterThanOrEqual(6);
    for (const call of boardRequests) {
      expect(call.headers.Authorization).toBeUndefined();
      expect(call.headers.authorization).toBeUndefined();
    }

    // The host fetch may still add its own credential; the board transport
    // passes that header through untouched.
    const authed = boardFetch({});
    const wrapped: FetchLike = (input, init) =>
      authed.fetchImpl(input, {
        ...init,
        headers: { ...((init?.headers as Record<string, string> | undefined) ?? {}), Authorization: "Bearer host-added" },
      });
    await store.installBoardTransport({ baseUrl: BOARD2, fetch: wrapped });
    const whoamiCall = authed.calls.find((call) => call.url === `${BOARD2}/v1/auth/whoami`);
    expect(whoamiCall?.headers.Authorization).toBe("Bearer host-added");

    // The app client still attaches the ambient token (unchanged behavior).
    const appCalls: Call[] = [];
    const ambientClient = new KeelHttp(HOST, async (input, init) => {
      appCalls.push({ url: String(input), method: (init?.method ?? "GET").toUpperCase(), headers: (init?.headers as Record<string, string> | undefined) ?? {} });
      return json(200, { sessions: [] });
    });
    await ambientClient.listSessions(10);
    expect(appCalls[0]?.headers.Authorization).toBe("Bearer keel_sess_host");
  } finally {
    hostClient.clearAuth();
  }
});

test("explicit detach is not sticky: reset or a stray uninstall restores the app fallback", async () => {
  const hostFetch: FetchLike = async (input) => {
    const url = String(input);
    if (url.startsWith(`${HOST}/v1/sessions`)) return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp(HOST, hostFetch));
  store.auth.set("ok");
  const fallback = store.boardApi();
  expect(fallback).not.toBe(null);

  // A stray uninstall with nothing installed never disables the fallback.
  store.uninstallBoardTransport();
  expect(boardStore.api()).toBe(fallback);

  // Install then uninstall with no host client would detach; with a host client
  // the explicit detach yields null until reset() restores the fallback.
  const board = boardFetch({});
  await store.installBoardTransport({ baseUrl: BOARD, fetch: board.fetchImpl });
  await boardStore.open();
  expect(boardStore.api()).not.toBe(null);
  store.uninstallBoardTransport();
  expect(boardStore.api()).toBe(null);
  boardStore.reset();
  expect(boardStore.api()).toBe(fallback);
});

test("a throwing/erroring fetch fails whoami closed without host fallback", async () => {
  const networkFail: FetchLike = async () => {
    throw new Error("connection refused");
  };
  await store.installBoardTransport({ baseUrl: BOARD, fetch: networkFail });
  expect(store.boardTransportPhase()).toBe("error");
  expect(store.boardTransportError()).toContain("connection refused");
  expect(can("board.read")).toBe(false);
  expect(permissionsLoaded()).toBe(false);
});
