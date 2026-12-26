// #656 P1: the server's `pendingInputs[]` is "unconsumed", so the input of the
// currently running turn is still in that list. A card already attached to a
// turn (conversation bubble) must never be resurrected into the 待发送 stack by
// a hydrate read. Genuinely queued inputs (committed while busy, not in a
// turn) still hydrate in order with the frozen derivation intact.
import { describe, expect, test } from "bun:test";
import { ChatSurfaceEngine } from "../src/engine";
import type { PendingInputView } from "../src/types";
import { assistantMessage, runFinished, userMessage } from "./fixtures";

function engine(): ChatSurfaceEngine {
  return new ChatSurfaceEngine({ sessionId: "s-hydrate", now: () => 5_000, windowTurns: 0 });
}

const card = (requestId: string, seq: number, text: string): PendingInputView => ({
  requestId,
  seq,
  text,
  delivery: "queue",
});

describe("hydratePending reconcile with turns (#656)", () => {
  test("a running turn's input is not resurrected as a pending card", () => {
    const e = engine();
    // Idle send: user.message opens the turn and removes the card from the
    // local pending stack; the conversation shows the bubble.
    e.apply(userMessage(1, "你好", { requestId: "r1" }));
    expect(e.view().turns).toHaveLength(1);
    expect(e.view().turns[0]!.visibleInputs.map((i) => i.requestId)).toEqual(["r1"]);
    expect(e.view().queue).toEqual([]);

    // The server still lists the input because its turn has not been consumed
    // yet (`pendingInputs[]` = unconsumed). Hydration must not bring it back.
    e.hydratePending([card("r1", 1, "你好")], []);
    expect(e.view().queue).toEqual([]);
  });

  test("a busy-time queued input is still hydrated, in server order", () => {
    const e = engine();
    e.apply(userMessage(1, "first", { requestId: "r1" }));
    e.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));
    // r2 was committed while busy and is not attached to any turn.
    e.apply(userMessage(3, "later", { requestId: "r2" }));
    expect(e.view().queue.map((q) => q.requestId)).toEqual(["r2"]);

    // The server still lists the running input r1 plus the queued r2.
    e.hydratePending([card("r1", 1, "first"), card("r2", 3, "later")], []);
    expect(e.view().queue.map((q) => [q.requestId, q.text])).toEqual([["r2", "later"]]);
  });

  test("hydrate keeps the frozen derivation for remaining cards", () => {
    const e = engine();
    e.apply(userMessage(1, "first", { requestId: "r1" }));
    e.apply(userMessage(2, "later", { requestId: "r2" }));
    e.hydratePending(
      [
        card("r1", 1, "first"),
        card("r2", 2, "later"),
        { ...card("r3", 3, "third"), editing: true },
        card("r4", 4, "fourth"),
      ],
      ["r1", "r3", "r4"],
    );
    const queue = e.view().queue;
    expect(queue.map((q) => q.requestId)).toEqual(["r2", "r3", "r4"]);
    expect(queue.map((q) => [q.frozen, q.editing])).toEqual([
      [undefined, undefined],
      [true, true],
      [true, undefined],
    ]);
  });

  test("reconnect/replay does not duplicate or resurrect the running input", () => {
    // Live engine: idle r1 starts a turn, r2 queued while busy; then reconnect
    // replays the same committed facts and re-reads the server list.
    const e = engine();
    e.apply(userMessage(1, "first", { requestId: "r1" }));
    e.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));
    e.apply(userMessage(3, "later", { requestId: "r2" }));
    e.hydrate([
      userMessage(1, "first", { requestId: "r1" }),
      assistantMessage(2, { text: "working", inputSeqs: [1] }),
      userMessage(3, "later", { requestId: "r2" }),
    ]);
    expect(e.view().queue.map((q) => q.requestId)).toEqual(["r2"]);

    e.hydratePending([card("r1", 1, "first"), card("r2", 3, "later")], []);
    expect(e.view().queue.map((q) => q.requestId)).toEqual(["r2"]);
    expect(e.view().turns[0]!.visibleInputs.map((i) => i.requestId)).toEqual(["r1"]);
  });

  test("a consumed input can never re-enter the stack", () => {
    const e = engine();
    e.apply(userMessage(1, "first", { requestId: "r1" }));
    e.apply(assistantMessage(2, { text: "answer", inputSeqs: [1] }));
    e.apply(runFinished(3, { stopReason: "done" }));
    expect(e.view().turns[0]!.status).toBe("completed");

    e.hydratePending([card("r1", 1, "first")], []);
    expect(e.view().queue).toEqual([]);
  });

  test("a guide attached to the running turn via user.message is excluded", () => {
    const e = engine();
    e.apply(userMessage(1, "first", { requestId: "r1" }));
    e.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));
    e.apply(userMessage(3, "steer", { requestId: "r2", delivery: "guide" }));
    e.apply(assistantMessage(4, { text: "steered", inputSeqs: [1, 3] }));
    const turn = e.view().turns[0]!;
    expect(turn.visibleInputs.map((i) => i.requestId)).toContain("r2");
    expect(e.view().queue).toEqual([]);

    e.hydratePending(
      [card("r1", 1, "first"), { ...card("r2", 3, "steer"), delivery: "guide" }],
      [],
    );
    expect(e.view().queue).toEqual([]);
  });
});
