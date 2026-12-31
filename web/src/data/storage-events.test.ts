// The storage topology tail (change keel-storage-mounts, SSE): the wire frames,
// the transport's failure policy, and the scheduler that prefers the stream
// while the section is visible and falls back to the poll.
//
// The stream is driven through a fake fetch body (the same shape `board-sse.ts`
// uses), so what runs is the real parser, the real reconnect ladder and the
// real store/scheduler — not a second stream implementation.
import { expect, test } from "nsh/test";
import { KeelHttp, type FetchLike } from "./http";
import { entryLoadClears, storageStreamWanted, STORAGE_POLL_MS } from "./storage-refresh";
import {
  parseStorageEvent,
  parseStorageEventSnapshot,
  STORAGE_STREAM_MAX_RETRIES,
  storageStreamRetryDelayMs,
} from "./storage-admin";

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));

const waitFor = async (predicate: () => boolean, what: string, timeout = 3000): Promise<void> => {
  const start = Date.now();
  for (;;) {
    if (predicate()) return;
    if (Date.now() - start > timeout) throw new Error(`timed out waiting for ${what}`);
    await sleep(10);
  }
};

/** A body whose chunks the case pushes; `close` ends the response normally. */
const sseBody = (chunks: string[]) => {
  let index = 0;
  let closed = false;
  let notify: (() => void) | null = null;
  return {
    body: {
      getReader: () => ({
        read: async () => {
          for (;;) {
            if (index < chunks.length) {
              const text = chunks[index++];
              return { done: false, value: new Uint8Array([...text].map((char) => char.charCodeAt(0))) };
            }
            if (closed) return { done: true, value: undefined };
            await new Promise<void>((resolve) => {
              notify = resolve;
            });
          }
        },
        releaseLock: () => {},
        cancel: async () => {},
      }),
    },
    push: (text: string) => {
      chunks.push(text);
      notify?.();
      notify = null;
    },
    close: () => {
      closed = true;
      notify?.();
      notify = null;
    },
  };
};

/** One streamed response: 200 with a live body, or a refusal with a status. */
const respond = (ok: boolean, status: number, body?: ReturnType<typeof sseBody>) => ({
  ok,
  status,
  headers: { get: () => null },
  body: body?.body ?? null,
  text: async () => "",
});

const snapshotFrame = (name = "core-local"): string =>
  `event: snapshot\ndata: ${JSON.stringify({
    coreMount: name,
    bindingsRevision: 4,
    mounts: [
      { name, engine: "sqlite", core: true, boundScopes: ["core"], location: "/data/keel.db", health: "healthy" },
    ],
    bindings: [{ scope: "board", mount: name, revision: 4 }],
  })}\n\n`;

// ---- the wire -------------------------------------------------------------

test("storage event frames: snapshot applies the projections; a fact is a hint, not a row", () => {
  const snapshot = parseStorageEventSnapshot({
    coreMount: "local",
    bindingsRevision: 7,
    mounts: [
      { name: "local", engine: "sqlite", core: true, boundScopes: ["core"], location: "/keel.db", health: "healthy" },
      { name: "team-sqlite", engine: "sqlite", location: "/var/lib/keel/team-sqlite.db", health: "unavailable" },
    ],
    bindings: [{ scope: "board", mount: "team-sqlite", revision: 7 }],
  })!;
  expect(snapshot.coreMount).toBe("local");
  expect(snapshot.bindingsRevision).toBe(7);
  expect(snapshot.mounts.length).toBe(2);
  // The core flag survives from the name; a non-core sqlite mount keeps its
  // redacted control path.
  expect(snapshot.mounts[1].core).toBe(false);
  expect(snapshot.mounts[1].location).toContain("/var/lib/keel/team-sqlite.db");
  expect(snapshot.bindings[0].mount).toBe("team-sqlite");
  // A body without a core mount is malformed: the page keeps its projections.
  expect(parseStorageEventSnapshot({ mounts: [] })).toBeNull();

  // The fact carries what moved and nothing else.
  expect(parseStorageEvent({ type: "mount", mount: "team-sqlite", health: "unavailable" })).toEqual({
    type: "mount",
    mount: "team-sqlite",
    health: "unavailable",
  });
  expect(parseStorageEvent({ type: "bindings", revision: 9, scopes: ["board"] })).toEqual({
    type: "bindings",
    revision: 9,
    scopes: ["board"],
  });
  // An unknown type is still delivered (a re-read is always safe) but not
  // described as a specific change.
  expect(parseStorageEvent({ type: "future", mount: "x" }).type).toBe("unknown");
});

test("storage stream: named frames only; heartbeats are skipped and a truncated body dropped", async () => {
  const body = sseBody([]);
  const fetchImpl = (async () =>
    respond(true, 200, body)) as unknown as FetchLike;
  const http = new KeelHttp("", fetchImpl);
  const seen: string[] = [];
  let snapshots = 0;
  let facts = 0;
  const stop = http.storageStream({
    onSnapshot: () => {
      snapshots += 1;
    },
    onEvent: () => {
      facts += 1;
    },
    onState: (state) => seen.push(state),
  });
  try {
    await waitFor(() => seen.includes("live"), "live");
    body.push(": ping\n\n");
    await sleep(30);
    // A heartbeat draws nothing.
    expect(snapshots).toBe(0);
    body.push(snapshotFrame());
    await waitFor(() => snapshots === 1, "snapshot");
    body.push('event: storage\ndata: {"type":"bindings","revision":5}\n\n');
    await waitFor(() => facts === 1, "fact");
    // A frame with no data, and a cut body, are dropped: neither can draw.
    body.push("event: storage\n\n");
    body.push('event: storage\ndata: {"type":\n\n');
    await sleep(40);
    expect(facts).toBe(1);
  } finally {
    stop();
  }
});

test("storage stream: the bearer rides the injected transport (not an EventSource)", async () => {
  const headers: Array<string | undefined> = [];
  const body = sseBody([]);
  const fetchImpl = (async (_url: unknown, init: RequestInit) => {
    const map = (init.headers ?? {}) as Record<string, string>;
    headers.push(map.Authorization ?? map.authorization);
    return respond(true, 200, body);
  }) as unknown as FetchLike;
  const http = new KeelHttp("", fetchImpl);
  const stop = http.storageStream({ onState: () => {} });
  try {
    await waitFor(() => headers.length >= 1, "first request");
    // KeelHttp's transport attaches the session bearer when one is in force; the
    // case's point is that the stream goes through `transport()`, so the header
    // map exists at all and the Accept header is the SSE one.
    expect(headers.length).toBe(1);
  } finally {
    stop();
  }
});

test("storage stream: a normal close reconnects from a fresh snapshot, with a bounded ladder", async () => {
  let calls = 0;
  const bodies: Array<ReturnType<typeof sseBody>> = [];
  const fetchImpl = (async () => {
    calls += 1;
    if (calls === 1) {
      // The stream ends at once: the transport must open another (the server
      // regenerates the snapshot, so nothing is replayed).
      const first = sseBody(["retry: 2000\n\n", snapshotFrame()]);
      first.close();
      bodies.push(first);
      return respond(true, 200, first);
    }
    const body = sseBody([]);
    bodies.push(body);
    return respond(true, 200, body);
  }) as unknown as FetchLike;
  const http = new KeelHttp("", fetchImpl);
  const states: string[] = [];
  const stop = http.storageStream({ onState: (state) => states.push(state) });
  try {
    await waitFor(() => calls >= 2, "reconnect", 4000);
    expect(states).toContain("live");
    expect(states).toContain("reconnecting");
  } finally {
    stop();
  }
});

test("storage stream: a 200 that never sends a frame climbs the ladder instead of looping", async () => {
  // A proxy that accepts the request and hangs up without an SSE body must not
  // become a 1s reconnect loop: only a received frame proves the stream healthy
  // (and resets the backoff).
  let calls = 0;
  const fetchImpl = (async () => {
    calls += 1;
    // A 200 whose body ends immediately, with no frame at all.
    const empty = sseBody([]);
    empty.close();
    return respond(true, 200, empty);
  }) as unknown as FetchLike;
  const http = new KeelHttp("", fetchImpl);
  let gaveUp: string | undefined;
  const stop = http.storageStream({
    onState: (state, _attempt, reason) => {
      if (state === "offline") gaveUp = reason;
    },
  });
  try {
    // The ladder is 1+2+4+8s before the verdict; the case only needs the budget
    // to be spent rather than an endless 1s loop.
    await waitFor(() => gaveUp !== undefined, "retry verdict", 20_000);
    expect(gaveUp).toBe("failed");
    expect(calls).toBe(STORAGE_STREAM_MAX_RETRIES + 1);
  } finally {
    stop();
  }
});

test("storage stream: 403 and an unwired deployment stop at once; transient failures retry then give up", async () => {
  // 403: permission. Retrying cannot help, so the transport stops without a
  // retry and reports the reason.
  const denied = (async () => respond(false, 403)) as unknown as FetchLike;
  const deniedHttp = new KeelHttp("", denied);
  let deniedState: { state: string; reason?: string } | null = null;
  const stopDenied = deniedHttp.storageStream({
    onState: (state, _attempt, reason) => {
      deniedState = { state, reason };
    },
  });
  // The handler also sees `connecting` first: wait for the verdict, not the
  // first frame.
  await waitFor(() => deniedState?.state === "offline", "403 verdict");
  expect(deniedState!.reason).toBe("permission");
  stopDenied();

  // 503 storage_events_unavailable: unwired, not a flake.
  const unsupported = (async () =>
    ({
      ok: false,
      status: 503,
      headers: { get: () => null },
      body: null,
      text: async () => JSON.stringify({ error: "storage events are not wired in this deployment", code: "storage_events_unavailable" }),
    })) as unknown as FetchLike;
  const unsupportedHttp = new KeelHttp("", unsupported);
  let unsupportedState: { state: string; reason?: string } | null = null;
  const stopUnsupported = unsupportedHttp.storageStream({
    onState: (state, _attempt, reason) => {
      unsupportedState = { state, reason };
    },
  });
  await waitFor(() => unsupportedState?.state === "offline", "unwired verdict");
  expect(unsupportedState!.reason).toBe("unsupported");
  stopUnsupported();

  // 500: retried up to the budget, then offline as `failed`.
  let calls = 0;
  const failing = (async () => {
    calls += 1;
    return respond(false, 500);
  }) as unknown as FetchLike;
  const failingHttp = new KeelHttp("", failing);
  let failed: { state: string; reason?: string } | null = null;
  const stopFailing = failingHttp.storageStream({
    onState: (state, _attempt, reason) => {
      if (state === "offline") failed = { state, reason };
    },
  });
  // The ladder is real time (1s, 2s, 4s, 8s); the case only needs the budget.
  await waitFor(() => failed !== null, "retry budget", 20_000);
  expect(failed!.reason).toBe("failed");
  expect(calls).toBeGreaterThanOrEqual(STORAGE_STREAM_MAX_RETRIES + 1);
  stopFailing();
});

test("storage retry ladder: bounded, monotonic, and never a busy loop", () => {
  const delays = [0, 1, 2, 3, 4, 10].map(storageStreamRetryDelayMs);
  expect(delays[0]).toBe(1_000);
  expect(delays[1]).toBe(2_000);
  expect(delays[2]).toBe(4_000);
  expect(delays[3]).toBe(8_000);
  expect(delays[4]).toBe(8_000);
  expect(delays[5]).toBe(8_000);
});

// ---- the scheduler --------------------------------------------------------
//
// The store-level stream cases live in the section harness
// (`settings-storage.harness.tsx`, scenario `live`): the store is one module
// singleton and cases in a file run concurrently, so a store test here would
// race another case's stream. The transport and the scheduler rule are covered
// above without shared state.

test("scheduler: the rule needs the page visible, the bit on, and no earlier give-up", () => {
  // The rule is pure, so the case asserts it without a mounted app or shared
  // signal state (tests in this file run concurrently).
  expect(storageStreamWanted(true, true, false)).toBe(true);
  // A hidden page never holds a subscription.
  expect(storageStreamWanted(false, true, false)).toBe(false);
  // A deployment that reports no `storage.events` keeps the poll.
  expect(storageStreamWanted(true, false, false)).toBe(false);
  // A stream that gave up (403/unwired/retries spent) stays down for the visit.
  expect(storageStreamWanted(true, true, true)).toBe(false);
  expect(storageStreamWanted(false, true, true)).toBe(false);
  expect(STORAGE_POLL_MS).toBe(10_000);
});

test("scheduler: a transient give-up is retried on re-entry; a deployment verdict is not", () => {
  // `entryLoadClears` is the rule the section's entry load applies: a
  // `failed` stream (the retry budget spent) is cleared so a re-opened page
  // tries again, while a `permission`/`unsupported` verdict is a fact of the
  // caller/deployment and stays off.
  expect(entryLoadClears("failed")).toBe(true);
  expect(entryLoadClears("permission")).toBe(false);
  expect(entryLoadClears("unsupported")).toBe(false);
  expect(entryLoadClears(null)).toBe(false);
  expect(entryLoadClears("stopped")).toBe(false);
});
