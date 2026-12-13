// Session-level freeze at the store boundary (change keel-session-freeze):
// the open read projects the lock, realtime control facts flip it without
// entering the transcript, the freeze actions write through, and a 409
// session_frozen is the lock rather than a permission failure.
import { expect, test } from "nsh/test";
import type { WireEvent } from "./contract";
import { KeelHttp, type FetchLike } from "./http";
import { store } from "./store";

const SESSION = "s-freeze";
const ACTOR = "11111111-1111-1111-1111-111111111111";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

interface Stub {
  frozen: boolean;
  freezeRequests: Array<{ action: string; reason: string }>;
  pushes: Array<{ seq: number; kind: string; payload: unknown }>;
  push: (event: WireEvent) => void;
  close: () => void;
}

function installStub(): Stub {
  let pushFrame: ((event: WireEvent) => void) | null = null;
  let closeStream: (() => void) | null = null;
  const state: Stub = {
    frozen: false,
    freezeRequests: [],
    pushes: [],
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
  const freezeBody = () => ({
    sessionId: SESSION,
    frozen: state.frozen,
    ...(state.frozen
      ? {
          frozenAt: "2026-12-13T10:00:00Z",
          frozenByAccountId: ACTOR,
          frozenByDisplayName: "冻结者",
          freezeReason: "交接只读",
        }
      : {}),
  });
  const fetchImpl: FetchLike = async (input, init) => {
    const url = new URL(String(input), "http://stub");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === "/v1/sessions") {
      return json(200, {
        sessions: [
          {
            title: "冻结测试",
            createdAt: "2026-12-13T09:00:00Z",
            updatedAt: "2026-12-13T10:00:00Z",
            ownerAccountId: "owner",
            ...freezeBody(),
          },
        ],
      });
    }
    if (method === "GET" && path === `/v1/sessions/${SESSION}`) {
      return json(200, {
        pendingInputs: [
          { requestId: "p1", seq: 1, text: "待发送", delivery: "queue", editing: false, frozen: false },
        ],
        frozenRequestIds: [],
        runStatus: "idle",
        ...freezeBody(),
      });
    }
    if (method === "GET" && path === `/v1/sessions/${SESSION}/events`) {
      return json(200, {
        events: [
          { seq: 1, kind: "user.message", payload: { text: "历史消息", requestId: "m1" } },
          {
            seq: 2,
            kind: "assistant.message",
            payload: { content: [{ type: "text", text: "历史回复" }], stopReason: "end_turn", inputSeqs: [1] },
          },
        ],
      });
    }
    if (method === "GET" && path === `/v1/sessions/${SESSION}/events/stream`) return sse(init?.signal);
    if (method === "POST" && path === `/v1/sessions/${SESSION}/input`) {
      if (state.frozen) return json(409, { error: "session is frozen", code: "session_frozen" });
      return json(200, { created: true, seq: 3, requestId: "r1" });
    }
    if (method === "POST" && (path === `/v1/sessions/${SESSION}/freeze` || path === `/v1/sessions/${SESSION}/unfreeze`)) {
      const action = path.endsWith("/freeze") ? "freeze" : "unfreeze";
      const body = JSON.parse(String(init?.body ?? "{}")) as { reason?: string };
      state.freezeRequests.push({ action, reason: body.reason ?? "" });
      state.frozen = action === "freeze";
      return json(200, { ...freezeBody(), changed: true });
    }
    return json(404, { error: "not found", path });
  };
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  return state;
}

const open = async (): Promise<void> => {
  store.skipBootForTest();
  await store.openSession(SESSION);
};

const waitFor = async (predicate: () => boolean, timeoutMs = 3000): Promise<void> => {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  throw new Error("condition did not settle in time");
};

const cleanup = (stub: Stub) => {
  stub.close();
  store.closeSession();
  store.useHTTPForTest(null);
};

test("the open read projects the durable freeze actor and reason", async () => {
  const stub = installStub();
  stub.frozen = true;
  try {
    await open();
    const freeze = store.sessionFreeze();
    expect(freeze.frozen).toBe(true);
    expect(freeze.frozenByDisplayName).toBe("冻结者");
    expect(freeze.freezeReason).toBe("交接只读");
    expect(store.sessionFrozen()).toBe(true);
    // The pending card stack is still readable.
    expect(store.pendingInputCards().map((item) => item.requestId)).toEqual(["p1"]);
  } finally {
    cleanup(stub);
  }
});

test("session.frozen and session.unfrozen flip the open surface without entering chat", async () => {
  const stub = installStub();
  try {
    await open();
    const turns = store.conversation()?.turns.length ?? 0;
    stub.push({
      seq: 3,
      kind: "session.frozen",
      payload: { sessionId: SESSION, actorAccountId: ACTOR, reason: "实时冻结", at: "2026-12-13T10:01:00Z" },
    });
    await waitFor(() => store.sessionFreeze().frozen);
    expect(store.sessionFreeze().frozenByAccountId).toBe(ACTOR);
    expect(store.sessionFreeze().freezeReason).toBe("实时冻结");
    // A control fact is not a turn/message.
    expect(store.conversation()?.turns.length ?? 0).toBe(turns);
    expect(store.sessionFrozen()).toBe(true);

    stub.push({
      seq: 4,
      kind: "session.unfrozen",
      payload: { sessionId: SESSION, actorAccountId: ACTOR, reason: "恢复", at: "2026-12-13T10:02:00Z" },
    });
    await waitFor(() => !store.sessionFreeze().frozen);
    expect(store.sessionFrozen()).toBe(false);
    expect(store.conversation()?.turns.length ?? 0).toBe(turns);
  } finally {
    cleanup(stub);
  }
});

test("freeze and unfreeze actions write the reason and update the projection", async () => {
  const stub = installStub();
  try {
    await open();
    const frozen = await store.freezeSession(SESSION, "交接");
    expect(frozen.changed).toBe(true);
    expect(stub.freezeRequests).toEqual([{ action: "freeze", reason: "交接" }]);
    expect(store.sessionFreeze().frozen).toBe(true);
    expect(store.sessionFreeze().freezeReason).toBe("交接只读");

    const unfrozen = await store.unfreezeSession(SESSION, "恢复");
    expect(unfrozen.changed).toBe(true);
    expect(stub.freezeRequests).toEqual([
      { action: "freeze", reason: "交接" },
      { action: "unfreeze", reason: "恢复" },
    ]);
    expect(store.sessionFreeze().frozen).toBe(false);
  } finally {
    cleanup(stub);
  }
});

test("a 409 session_frozen write refusal flips the lock, not a permission error", async () => {
  const stub = installStub();
  try {
    await open();
    // Another client freezes between the open read and this send.
    stub.frozen = true;
    const ok = await store.send("不能写入", "queue");
    expect(ok).toBe(false);
    await waitFor(() => store.sessionFreeze().freezeReason === "交接只读");
    expect(store.sessionFreeze().frozen).toBe(true);
    expect(store.turnError()).toBeNull();
  } finally {
    cleanup(stub);
  }
});