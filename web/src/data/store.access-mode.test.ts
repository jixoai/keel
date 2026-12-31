// Session access mode at the store boundary (change
// keel-composer-model-context-access, #745): the open-session read carries the
// server's persisted mode, a write PATCHes the real route and takes the
// server's echoed value, and a refusal keeps the previous value and surfaces
// the server's message (no optimistic claim).
import { expect, test } from "nsh/test";
import type { WireEvent } from "./contract";
import { KeelHttp, type FetchLike } from "./http";
import { store } from "./store";

const SESSION = "s-access-mode";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

interface Stub {
  mode: "ask" | "auto" | "full";
  reads: number;
  writes: Array<{ path: string; body: Record<string, unknown> }>;
  refuse: { status: number; body: Record<string, unknown> } | null;
  /** Whether GET /v1/sessions/{id} carries the `accessMode` field at all
   * (an older deployment omits it). */
  exposeMode: boolean;
  close: () => void;
}

function installStub(): Stub {
  let pushFrame: ((event: WireEvent) => void) | null = null;
  let closeStream: (() => void) | null = null;
  const state: Stub = {
    mode: "ask",
    reads: 0,
    writes: [],
    refuse: null,
    exposeMode: true,
    close: () => closeStream?.(),
  };
  const events: WireEvent[] = [
    { seq: 1, kind: "user.message", payload: { text: "opener", requestId: "starter", delivery: "queue" } },
    { seq: 2, kind: "assistant.message", payload: { content: [{ type: "text", text: "ok" }], stopReason: "end_turn", inputSeqs: [1] } },
    { seq: 3, kind: "run.finished", payload: { turns: 1, tokensIn: 10, tokensOut: 2, stopReason: "done", durationMs: 5, context: { tokens: 12, messages: 1 } } },
  ];
  const sse = (signal?: AbortSignal | null): Response => {
    const encoder = new TextEncoder();
    const body = new ReadableStream<Uint8Array>({
      start(controller) {
        pushFrame = (event) => {
          controller.enqueue(encoder.encode(`id: ${event.seq}\nevent: ${event.kind}\ndata: ${JSON.stringify(event.payload)}\n\n`));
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
  void pushFrame;
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === `/v1/sessions/${SESSION}/events`) {
      const after = Number(url.searchParams.get("after") ?? 0);
      return json(200, { events: events.filter((event) => event.seq > after) });
    }
    if (method === "GET" && path === `/v1/sessions/${SESSION}/events/stream`) return sse(init?.signal);
    if (method === "GET" && path === `/v1/sessions/${SESSION}`) {
      state.reads += 1;
      const body: Record<string, unknown> = {
        sessionId: SESSION,
        pendingInputs: [],
        frozenRequestIds: [],
        runStatus: "done",
      };
      if (state.exposeMode) body.accessMode = state.mode;
      return json(200, body);
    }
    if (method === "PATCH" && path === `/v1/sessions/${SESSION}/access-mode`) {
      const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
      state.writes.push({ path, body });
      if (state.refuse) return json(state.refuse.status, state.refuse.body);
      const requested = String(body.accessMode ?? "");
      if (requested !== "ask" && requested !== "auto" && requested !== "full") {
        return json(400, { code: "invalid_access_mode", error: "accessMode must be ask, auto or full" });
      }
      const changed = requested !== state.mode;
      state.mode = requested;
      return json(200, { sessionId: SESSION, accessMode: state.mode, changed });
    }
    if (method === "GET" && path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  return state;
}

test("access mode: the open-session read carries the server's value and a PATCH persists it", async () => {
  const stub = installStub();
  try {
    store.skipBootForTest();
    await store.openSession(SESSION);
    expect(stub.reads).toBeGreaterThanOrEqual(1);
    expect(store.sessionAccessMode()).toBe("ask");
    expect(store.sessionAccessModeLoaded()).toBe(true);

    const result = await store.setSessionAccessMode("full");
    expect(result).toBe("full");
    expect(stub.writes).toHaveLength(1);
    expect(stub.writes[0]!.path).toBe(`/v1/sessions/${SESSION}/access-mode`);
    expect(stub.writes[0]!.body).toEqual({ accessMode: "full" });
    expect(store.sessionAccessMode()).toBe("full");
    expect(store.sessionAccessModeLoaded()).toBe(true);

    // Reopening the session reads the persisted value back from the server.
    store.closeSession();
    await store.openSession(SESSION);
    expect(store.sessionAccessMode()).toBe("full");
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("access mode: a refused write keeps the previous value and rejects honestly", async () => {
  const stub = installStub();
  try {
    store.skipBootForTest();
    await store.openSession(SESSION);
    stub.refuse = { status: 403, body: { error: "missing session.write", requiredKey: "session.write" } };
    let rejected: unknown = null;
    try {
      await store.setSessionAccessMode("full");
    } catch (error) {
      rejected = error;
    }
    expect(rejected).not.toBeNull();
    expect(String((rejected as Error).message)).toContain("missing session.write");
    // The signal stays at the server's last persisted mode (never optimistic).
    expect(store.sessionAccessMode()).toBe("ask");
    expect(store.sessionAccessModeSaving()).toBe(false);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("access mode: a failed open-session read is an honest load error, not unsupported", async () => {
  const stub = installStub();
  try {
    store.skipBootForTest();
    store.useHTTPForTest(
      new KeelHttp("", async (input) => {
        const url = new URL(String(input), "http://stub");
        if (url.pathname === `/v1/sessions/${SESSION}`) {
          return new Response(JSON.stringify({ error: "boom" }), { status: 503 });
        }
        return new Response(JSON.stringify({ sessions: [] }), { status: 200, headers: { "content-type": "application/json" } });
      }),
    );
    await store.openSession(SESSION);
    expect(store.sessionAccessModeLoaded()).toBe(true);
    expect(store.sessionAccessMode()).toBeNull();
    expect(store.sessionAccessModeLoadError()).not.toBeNull();
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("access mode: a deployment without the field reports unsupported honestly", async () => {
  const stub = installStub();
  stub.exposeMode = false;
  try {
    store.skipBootForTest();
    await store.openSession(SESSION);
    expect(store.sessionAccessModeLoaded()).toBe(true);
    expect(store.sessionAccessMode()).toBeNull();
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});
