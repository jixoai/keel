// TUI/web harness · #656: the running turn's input is a conversation bubble,
// never a 待发送 card. The view comes from the real chat-surface projection: the
// server's `pendingInputs[]` still lists the running (unconsumed) input, and
// `hydratePending` must reconcile it against the turn that already owns it.
// A genuinely queued input (`later`) stays a card, so the assertion is not
// vacuous: if the reconcile regresses, both texts render in the card stack.
import { mount, View } from "nsh";
import { restoreAppearance } from "../ui/appearance";
import { createSurfaceEngine } from "../../../packages/chat-surface/src/index";
import { Composer } from "./composer";

void restoreAppearance();

const engine = createSurfaceEngine({ sessionId: "s-queue-truth", now: () => 5_000 });
// The running turn: r1 opened it (idle user.message) and its assistant message
// consumed r1. r2 was queued while the run was active.
engine.apply({ seq: 1, kind: "user.message", payload: { text: "你好", requestId: "r1", delivery: "queue" } });
engine.apply({
  seq: 2,
  kind: "assistant.message",
  payload: {
    role: "assistant",
    content: [{ type: "text", text: "working" }],
    inputSeqs: [1],
    stopReason: "tool_use",
  },
});
engine.apply({ seq: 3, kind: "user.message", payload: { text: "later", requestId: "r2", delivery: "queue" } });
// The authoritative read: the server lists both unconsumed inputs; only r2 is
// not attached to a turn.
engine.hydratePending(
  [
    { requestId: "r1", seq: 1, text: "你好", delivery: "queue" },
    { requestId: "r2", seq: 3, text: "later", delivery: "queue" },
  ],
  [],
);

mount(function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <Composer view={engine.view()} />
    </View>
  );
});
