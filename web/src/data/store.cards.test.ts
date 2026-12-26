// Pending input cards at the store boundary (change keel-message-cards, 2.1/2.3):
// the queue is the server projection, a frozen card refuses its send that
// sentence comes from the projection (not local state), an edit of another card
// does not drop text, and a withdraw propagates to the view.
import { expect, test } from "nsh/test";
import type { PendingInputCard, WireEvent } from "./contract";
import { KeelHttp, type FetchLike } from "./http";
import { store } from "./store";

const SESSION = "s-cards";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const card = (
  requestId: string,
  seq: number,
  text: string,
  extra: Partial<PendingInputCard> = {},
): PendingInputCard => ({
  requestId,
  seq,
  text,
  delivery: "queue",
  editing: false,
  frozen: false,
  ...extra,
});

interface Stub {
  /** The committed transcript the stub serves. */
  events: WireEvent[];
  /** The pending projection the stub's GET /v1/sessions/{id} answers. */
  pending: PendingInputCard[];
  frozen: string[];
  /** Card edits the store issued. */
  edits: Array<{ requestId: string; patch: Record<string, unknown> }>;
  withdrawals: string[];
  /** Push one committed event through the live SSE stream. */
  push: (event: WireEvent) => void;
  close: () => void;
}

function installStub(pending: PendingInputCard[], frozen: string[] = []): Stub {
  let pushFrame: ((event: WireEvent) => void) | null = null;
  let closeStream: (() => void) | null = null;
  const state: Stub = {
    events: [
      // The running turn: its opener (`starter`) is consumed by the assistant
      // message, so it is transcript, not a card. `a` and `b` are committed
      // while the run is active and are therefore still queued (unconsumed).
      { seq: 1, kind: "user.message", payload: { text: "turn opener", requestId: "starter", delivery: "queue" } },
      {
        seq: 2,
        kind: "assistant.message",
        payload: { content: [{ type: "text", text: "working" }], stopReason: "tool_use", inputSeqs: [1] },
      },
      { seq: 3, kind: "user.message", payload: { text: "first", requestId: "a", delivery: "queue" } },
      { seq: 4, kind: "user.message", payload: { text: "second", requestId: "b", delivery: "queue" } },
    ],
    pending,
    frozen,
    edits: [],
    withdrawals: [],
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
    const method = (init?.method ?? "GET").toUpperCase();
    if (method === "GET" && path === `/v1/sessions/${SESSION}/events`) {
      const after = Number(url.searchParams.get("after") ?? 0);
      return json(200, { events: state.events.filter((event) => event.seq > after) });
    }
    if (method === "GET" && path === `/v1/sessions/${SESSION}/events/stream`) return sse(init?.signal);
    if (method === "GET" && path === `/v1/sessions/${SESSION}`) {
      return json(200, {
        sessionId: SESSION,
        pendingInputs: state.pending,
        frozenRequestIds: state.frozen,
        runStatus: "running",
      });
    }
    if (method === "PATCH" && path.startsWith(`/v1/sessions/${SESSION}/inputs/`)) {
      const requestId = decodeURIComponent(path.split("/").pop() ?? "");
      const patch = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
      state.edits.push({ requestId, patch });
      const existing = state.pending.find((item) => item.requestId === requestId) ?? card(requestId, 0, "");
      const next: PendingInputCard = {
        ...existing,
        ...(typeof patch.text === "string" ? { text: patch.text } : {}),
        ...(patch.editing === true || patch.editing === false ? { editing: patch.editing } : {}),
      };
      state.pending = state.pending.map((item) => (item.requestId === requestId ? next : item));
      return json(200, { pendingInput: next });
    }
    if (method === "DELETE" && path.startsWith(`/v1/sessions/${SESSION}/inputs/`)) {
      const requestId = decodeURIComponent(path.split("/").pop() ?? "");
      state.withdrawals.push(requestId);
      state.pending = state.pending.filter((item) => item.requestId !== requestId);
      state.frozen = state.frozen.filter((id) => id !== requestId);
      return json(200, {
        pendingInputs: state.pending,
        frozenRequestIds: state.frozen,
      });
    }
    if (method === "GET" && path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  return state;
}

const open = async (): Promise<void> => {
  store.skipBootForTest();
  await store.openSession(SESSION);
};

/** Wait for a live-stream fact to land (the SSE pump is asynchronous). */
const waitFor = async (predicate: () => boolean, timeoutMs = 3000): Promise<void> => {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  throw new Error("condition did not settle in time");
};

test("the queue is the server projection: no local queue guessing", async () => {
  const stub = installStub([card("a", 1, "first"), card("b", 3, "second")]);
  try {
    await open();
    expect(store.pendingInputCards().map((item) => item.requestId)).toEqual(["a", "b"]);
    expect(store.conversation()?.queue.map((item) => item.requestId)).toEqual(["a", "b"]);
    // No card is frozen and no send is refused.
    expect(store.frozenInputs()).toEqual([]);
    expect(store.frozenSendRefusal()).toBeNull();
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("a frozen card refuses send with a sentence from the projection", async () => {
  const stub = installStub([card("a", 1, "first"), card("b", 2, "second"), card("c", 3, "third")], ["b", "c"]);
  try {
    await open();
    // The server froze b and c (b is being edited): a send is refused and the
    // sentence names the frozen card, not a local guess.
    const refusal = store.frozenSendRefusal();
    expect(refusal).not.toBeNull();
    expect(refusal).toContain("second");
    expect(store.frozenInputs()).toEqual(["b", "c"]);
    expect(store.isInputFrozen("a")).toBe(false);
    expect(store.isInputFrozen("b")).toBe(true);
    expect(store.isInputFrozen("c")).toBe(true);

    // Cancelling the edit (the server unfreezes) clears the refusal.
    stub.frozen = [];
    stub.pending = stub.pending.map((item) => ({ ...item, editing: false }));
    stub.push({
      seq: 5,
      kind: "input.edit",
      payload: { requestId: "b", editing: false },
    });
    await waitFor(() => store.frozenSendRefusal() === null);
    expect(store.frozenSendRefusal()).toBeNull();
    expect(store.isInputFrozen("b")).toBe(false);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("a frozen card refuses a send at the store boundary (the TUI path)", async () => {
  const stub = installStub([card("a", 1, "first"), card("b", 2, "second")], ["b"]);
  try {
    await open();
    // send() is the one path every host uses; a frozen projection refuses it
    // and the banner names the reason. Nothing is committed (no event appended).
    const committed = stub.events.filter((event) => event.kind === "user.message").length;
    const ok = await store.send("another", "queue");
    expect(ok).toBe(false);
    expect(store.turnError()?.text).toContain("second");
    expect(stub.events.filter((event) => event.kind === "user.message")).toHaveLength(committed);
    store.dismissTurnError();
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("editing one card does not drop another card's text; withdraw propagates", async () => {
  const stub = installStub([card("a", 1, "first"), card("b", 2, "second")]);
  try {
    await open();

    // A text-only edit of b: the request body omits attachments/delivery.
    const ok = await store.editPendingInput("b", { text: "second edited" });
    expect(ok).toBe(true);
    expect(stub.edits).toHaveLength(1);
    expect(stub.edits[0]!.patch).toEqual({ text: "second edited" });
    // Both cards keep their identity and order; only b's text moved.
    expect(store.conversation()?.queue.map((item) => [item.requestId, item.text])).toEqual([
      ["a", "first"],
      ["b", "second edited"],
    ]);

    // The withdraw removes b from the projection every reader sees.
    const withdrawn = await store.withdrawPendingInput("b");
    expect(withdrawn).toBe(true);
    expect(stub.withdrawals).toEqual(["b"]);
    expect(store.pendingInputCards().map((item) => item.requestId)).toEqual(["a"]);
    expect(store.conversation()?.queue.map((item) => item.requestId)).toEqual(["a"]);
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("a live input.edit freezes later cards without a re-read", async () => {
  const stub = installStub([card("a", 1, "first"), card("b", 2, "second")]);
  try {
    await open();
    // The server commits the marker; the stream carries it as a card fact.
    stub.push({ seq: 5, kind: "input.edit", payload: { requestId: "b", editing: true } });
    await waitFor(() => (store.conversation()?.queue ?? []).some((item) => item.requestId === "b" && item.frozen === true));
    expect(store.conversation()?.queue.map((item) => [item.requestId, item.frozen])).toEqual([
      ["a", undefined],
      ["b", true],
    ]);
    expect(store.frozenSendRefusal()).not.toBeNull();
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});

test("a rejected send leaves no optimistic card behind", async () => {
  // The stub answers POST /events with 404, so the transport rejects the send.
  // The optimistic card must disappear: leaving it would show a queue item the
  // server never accepted and that can never be sent or cancelled.
  const stub = installStub([card("server-card", 1, "already queued")]);
  try {
    await open();
    const before = store.conversation()?.queue.map((item) => item.requestId) ?? [];
    expect(before).toContain("server-card");

    const sent = await store.send("will be rejected", "queue");
    expect(sent).toBe(false);
    expect(store.turnError()?.text).toContain("发送失败");

    const after = store.conversation()?.queue.map((item) => item.requestId) ?? [];
    expect(after).toEqual(before);
    // The only card is the server's own; no ghost from the rejected send.
    expect(after).toEqual(["server-card"]);
    // A rejected send also clears the attachment index (core.removeOptimistic).
    // That map is keyed by the request id the store generates internally, which
    // this test cannot observe, so it is covered by inspection rather than a
    // synthetic assertion here: a fake one that queries an id never written
    // would pass either way, which is worse than no assertion.
  } finally {
    stub.close();
    store.closeSession();
    store.useHTTPForTest(null);
  }
});
