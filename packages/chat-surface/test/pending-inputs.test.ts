// Pending input cards (change keel-message-cards): the projection derives the
// card stack and the frozen set from the ledger's editing markers, and a
// `pendingInputs[]` read hydrates the same stack from the server's projection.
//
// The frozen refusal is asserted here, at the data layer: a card the server
// froze must refuse its send even when nothing else in the view says so, and
// the derivation must be identical whether the set arrived from the wire or
// from live events.
import { describe, expect, test } from "bun:test";
import { ChatSurfaceEngine } from "../src/engine";
import type { PendingInputView } from "../src/types";
import { assistantMessage, runFinished, userMessage } from "./fixtures";

function engine(): ChatSurfaceEngine {
  return new ChatSurfaceEngine({ sessionId: "s-cards", now: () => 5_000, windowTurns: 0 });
}

const card = (requestId: string, seq: number, text: string): PendingInputView => ({
  requestId,
  seq,
  text,
  delivery: "queue",
});

describe("pending input cards", () => {
  test("hydratePending replaces the local stack with the server's list", () => {
    const e = engine();
    // A local optimistic card that the server never saw must not survive the
    // read: the projection is the single queue source.
    e.submit("phantom", "queue", "phantom");
    expect(e.view().queue.map((q) => q.requestId)).toEqual(["phantom"]);

    e.hydratePending([card("a", 3, "first"), card("b", 4, "second")], []);
    expect(e.view().queue.map((q) => q.requestId)).toEqual(["a", "b"]);
    expect(e.view().queue.map((q) => q.text)).toEqual(["first", "second"]);
    expect(e.view().queue.every((q) => q.frozen !== true)).toBe(true);
  });

  test("an editing card freezes itself and every later card (seq order)", () => {
    const e = engine();
    e.hydratePending(
      [card("a", 1, "first"), card("b", 2, "second"), card("c", 3, "third")],
      [],
    );
    e.applyPendingCard("input.edit", { requestId: "b", editing: true });
    expect(e.view().queue.map((q) => [q.requestId, q.frozen, q.editing])).toEqual([
      ["a", undefined, undefined],
      ["b", true, true],
      ["c", true, undefined],
    ]);

    // Cancelling unfreezes without losing the texts.
    e.applyPendingCard("input.edit", { requestId: "b", editing: false });
    expect(e.view().queue.every((q) => q.frozen !== true)).toBe(true);
    expect(e.view().queue.map((q) => q.text)).toEqual(["first", "second", "third"]);
  });

  test("the server's frozen set is honoured even before the markers arrive", () => {
    const e = engine();
    // The wire carries `frozen` as the server's answer: a client that has not
    // yet received the edit marker must still refuse the frozen sends.
    e.hydratePending(
      [card("a", 1, "first"), card("b", 2, "second")],
      ["b"],
    );
    const queue = e.view().queue;
    expect(queue[0]!.frozen).toBeUndefined();
    expect(queue[1]!.frozen).toBe(true);
  });

  test("withdraw removes the card from every reader and never re-adds it", () => {
    const e = engine();
    e.hydratePending([card("keep", 1, "keep"), card("drop", 2, "drop")], []);
    e.apply({ seq: 5, kind: "input.withdraw", payload: { requestId: "drop" } });
    expect(e.view().queue.map((q) => q.requestId)).toEqual(["keep"]);
    // A replay of the committed facts does not resurrect the card: the
    // withdraw is a terminal fact of the same requestId.
    e.apply(userMessage(6, "drop", { requestId: "drop" }));
    expect(e.view().queue.map((q) => q.requestId)).not.toContain("drop");
  });

  test("editing another card does not drop its text, attachments or delivery", () => {
    const e = engine();
    e.hydratePending(
      [
        { ...card("a", 1, "原始"), attachments: [{ fileId: "f-1", name: "pic.png" }], delivery: "guide" },
        card("b", 2, "second"),
      ],
      [],
    );
    e.applyPendingCard("input.edit", {
      requestId: "a",
      text: "改后",
      editing: true,
      attachments: [{ fileId: "f-1", name: "pic.png" }],
      delivery: "guide",
    });
    const a = e.view().queue.find((q) => q.requestId === "a")!;
    expect(a.text).toBe("改后");
    expect(a.delivery).toBe("guide");
    expect(a.attachments).toEqual([{ fileId: "f-1", name: "pic.png" }]);
    expect(a.editing).toBe(true);
    // The other card's text is untouched by the edit.
    expect(e.view().queue.find((q) => q.requestId === "b")!.text).toBe("second");
  });

  test("a consumed card leaves the stack, so its send is no longer refused", () => {
    const e = engine();
    e.hydratePending([card("a", 1, "hello")], []);
    e.applyPendingCard("input.edit", { requestId: "a", editing: true });
    expect(e.view().queue[0]!.frozen).toBe(true);

    e.apply(userMessage(1, "hello", { requestId: "a" }));
    e.apply(assistantMessage(2, { text: "answer", inputSeqs: [1] }));
    e.apply(runFinished(3, { stopReason: "done" }));
    expect(e.view().queue).toHaveLength(0);
  });

  test("a reconnect snapshot reproduces the same pending set", () => {
    // The server's projection for a session whose first input is answered and
    // whose second input is being edited: one card, frozen by its own marker.
    const hydrated = engine();
    hydrated.hydratePending([card("b", 3, "two")], ["b"]);
    const hydratedQueue = hydrated.view().queue;

    // A fresh engine (a reload) folds the same committed facts: the answer that
    // consumed "a", the queued "b", and the editing marker. No client state
    // participates, so the two views must agree card for card.
    const replayed = engine();
    replayed.apply(userMessage(1, "one", { requestId: "a" }));
    replayed.apply(assistantMessage(2, { text: "answer", inputSeqs: [1] }));
    replayed.apply(userMessage(3, "two", { requestId: "b" }));
    replayed.apply({ seq: 4, kind: "input.edit", payload: { requestId: "b", editing: true } });
    replayed.apply(runFinished(5, { stopReason: "done" }));

    expect(replayed.view().queue.map((q) => [q.requestId, q.text, q.frozen])).toEqual(
      hydratedQueue.map((q) => [q.requestId, q.text, q.frozen]),
    );
  });
});
