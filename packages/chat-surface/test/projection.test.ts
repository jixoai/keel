import { describe, expect, test } from "bun:test";
import { ConversationProjection } from "../src/projection";
import type { WireEvent } from "../src/types";
import {
  assistantMessage,
  compaction,
  decision,
  goalEvent,
  runFinished,
  toolResult,
  userMessage,
} from "./fixtures";

function projection(windowTurns = 0): ConversationProjection {
  return new ConversationProjection({ sessionId: "s-1", now: () => 1_000, windowTurns });
}

describe("turn projection", () => {
  test("user prompt + tool round trip + final answer", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(
      assistantMessage(2, {
        text: "Let me check.",
        toolCalls: [{ toolCallId: "c1", name: "echo", args: { x: 1 } }],
        inputSeqs: [1],
      }),
    );
    p.apply(toolResult(3, { toolCallId: "c1", text: "ok", durationMs: 12, timestamp: 1_700_000_000_003 }));
    p.apply(assistantMessage(4, { text: "Done", inputSeqs: [1] }));
    p.apply(runFinished(5, { stopReason: "done", turns: 2, tokensIn: 10, tokensOut: 5, durationMs: 200 }));

    const view = p.view();
    expect(view.turns).toHaveLength(1);
    const turn = view.turns[0]!;
    expect(turn.turnId).toBe("t_1");
    expect(turn.origin).toBe("user_prompt");
    expect(turn.status).toBe("completed");
    expect(turn.visibleInputs.map((i) => i.requestId)).toEqual(["r1"]);
    expect(turn.workSegments).toHaveLength(1);
    const segment = turn.workSegments[0]!;
    expect(segment.segmentId).toBe("t_1:s0");
    expect(segment.triggerInput?.requestId).toBe("r1");
    expect(segment.toolCalls).toHaveLength(1);
    expect(segment.toolCalls[0]!.name).toBe("echo");
    expect(segment.toolCalls[0]!.result).toBe("ok");
    expect(segment.toolCalls[0]!.finishedAt).toBe(1_700_000_000_003);
    expect(segment.toolCalls[0]!.startedAt).toBe(1_699_999_999_991);
    expect(turn.assistantOutput).toBe("Let me check.\n\nDone");
    expect(turn.runSummary).toEqual({
      turns: 2,
      tokensIn: 10,
      tokensOut: 5,
      stopReason: "done",
      durationMs: 200,
    });
    expect(view.busy).toBe(false);
    expect(view.queue).toHaveLength(0);
  });

  test("a guide injection opens a second work segment inside the same turn", () => {
    const p = projection();
    p.apply(userMessage(1, "first", { requestId: "r1" }));
    p.apply(
      assistantMessage(2, {
        text: "step one",
        toolCalls: [{ toolCallId: "c1", name: "echo" }],
        inputSeqs: [1],
      }),
    );
    p.apply(userMessage(3, "guide me", { requestId: "r2", delivery: "guide" }));
    expect(p.view().queue.map((q) => [q.requestId, q.delivery])).toEqual([["r2", "guide"]]);

    p.apply(assistantMessage(4, { text: "step two", inputSeqs: [1, 3] }));

    const view = p.view();
    expect(view.turns).toHaveLength(1);
    const turn = view.turns[0]!;
    expect(turn.visibleInputs.map((i) => i.requestId)).toEqual(["r1", "r2"]);
    expect(turn.workSegments).toHaveLength(2);
    expect(turn.workSegments[1]!.triggerInput?.requestId).toBe("r2");
    expect(turn.workSegments[1]!.assistantText).toBe("step two");
    expect(turn.assistantOutput).toBe("step one\n\nstep two");
    expect(view.queue).toHaveLength(0);
  });

  test("queue consumption at the ready boundary opens an origin=queue_drain turn", () => {
    const p = projection();
    p.apply(userMessage(1, "first", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));

    p.submit("queued", "queue", "r2");
    p.apply(userMessage(3, "queued", { requestId: "r2" }));
    expect(p.view().queue.map((q) => q.requestId)).toEqual(["r2"]);

    p.apply(runFinished(4, { stopReason: "done" }));
    expect(p.view().busy).toBe(false);
    expect(p.view().queue.map((q) => q.requestId)).toEqual(["r2"]);

    // inputSeqs is the whole model transcript: the old input repeats.
    p.apply(assistantMessage(5, { text: "answer to the queue", inputSeqs: [1, 3] }));

    const view = p.view();
    expect(view.turns).toHaveLength(2);
    const second = view.turns[1]!;
    expect(second.origin).toBe("queue_drain");
    expect(second.turnId).toBe("t_3");
    expect(second.visibleInputs.map((i) => i.requestId)).toEqual(["r2"]);
    expect(second.assistantOutput).toBe("answer to the queue");
    expect(view.queue).toHaveLength(0);
  });

  test("queue and guide mixed: guide lands in the current turn, queue in the next", () => {
    const p = projection();
    p.apply(userMessage(1, "first", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));

    p.submit("queued", "queue", "r2");
    p.apply(userMessage(3, "queued", { requestId: "r2" }));
    p.submit("steer", "guide", "r3");
    p.apply(userMessage(4, "steer", { requestId: "r3", delivery: "guide" }));

    p.apply(assistantMessage(5, { text: "steered", inputSeqs: [1, 4] }));
    let view = p.view();
    expect(view.turns).toHaveLength(1);
    expect(view.turns[0]!.visibleInputs.map((i) => i.requestId)).toEqual(["r1", "r3"]);
    expect(view.turns[0]!.workSegments).toHaveLength(2);
    expect(view.queue.map((q) => q.requestId)).toEqual(["r2"]);

    p.apply(runFinished(6, { stopReason: "done" }));
    p.apply(assistantMessage(7, { text: "queue answered", inputSeqs: [1, 3] }));
    view = p.view();
    expect(view.turns).toHaveLength(2);
    expect(view.turns[1]!.origin).toBe("queue_drain");
    expect(view.turns[1]!.visibleInputs.map((i) => i.requestId)).toEqual(["r2"]);
    expect(view.queue).toHaveLength(0);
  });

  test("a guide waits for the tool-result boundary (projection follows inputSeqs)", () => {
    const p = projection();
    p.apply(userMessage(1, "first", { requestId: "r1" }));
    p.apply(assistantMessage(2, { toolCalls: [{ toolCallId: "c1", name: "echo" }], inputSeqs: [1] }));
    p.apply(userMessage(3, "steer", { requestId: "r2", delivery: "guide" }));
    p.apply(toolResult(4, { toolCallId: "c1", text: "ok" }));
    expect(p.view().queue.map((q) => q.requestId)).toEqual(["r2"]);
    expect(p.view().turns[0]!.workSegments).toHaveLength(1);

    p.apply(assistantMessage(5, { text: "steered after the tool batch", inputSeqs: [1, 3] }));
    expect(p.view().queue).toHaveLength(0);
    expect(p.view().turns[0]!.workSegments).toHaveLength(2);
    expect(p.view().turns[0]!.workSegments[1]!.triggerInput?.requestId).toBe("r2");
  });

  test("explicit origin wins", () => {
    const p = projection();
    p.apply(userMessage(1, "goal", { requestId: "r1", origin: "goal_continuation" }));
    p.apply(runFinished(2, { stopReason: "done" }));
    expect(p.view().turns[0]!.origin).toBe("goal_continuation");
  });

  test("cancelled and failed runs interrupt/fail the turn but keep content", () => {
    for (const [reason, status] of [
      ["cancelled", "interrupted"],
      ["error", "failed"],
    ] as const) {
      const p = projection();
      p.apply(userMessage(1, "hi", { requestId: "r1" }));
      p.apply(assistantMessage(2, { text: "partial answer", inputSeqs: [1] }));
      p.apply(runFinished(3, { stopReason: reason }));
      const turn = p.view().turns[0]!;
      expect(turn.status).toBe(status);
      expect(turn.assistantOutput).toBe("partial answer");
    }
  });

  test("assistant stopReason=error fails the turn immediately", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "", inputSeqs: [1], stopReason: "error" }));
    expect(p.view().turns[0]!.status).toBe("failed");
    expect(p.view().busy).toBe(false);
  });
});

describe("compaction / goal maintenance", () => {
  test("active compaction keeps the session busy and blocks auto-drain", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));
    p.submit("later", "queue", "r2");
    p.apply(userMessage(3, "later", { requestId: "r2" }));

    p.apply(compaction(4, { status: "started", summary: "summarizing" }));
    expect(p.isBusy()).toBe(true);
    expect(p.view().turns[0]!.postTurnEvents[0]).toMatchObject({ kind: "compaction", seq: 4 });
    expect(p.canAutoDrain()).toBe(false);

    p.apply(compaction(5, { status: "completed", summary: "short summary" }));
    expect(p.isBusy()).toBe(true); // the turn itself is still running

    p.apply(runFinished(6, { stopReason: "done" }));
    expect(p.isBusy()).toBe(false);
    expect(p.canAutoDrain()).toBe(true);
    expect(p.view().turns[0]!.postTurnEvents).toHaveLength(2);
  });

  test("goal verification started sets settling and blocks ready", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "answer", inputSeqs: [1] }));
    p.apply(goalEvent(3, "goal.verification.started", { status: "started", targetId: "g1" }));
    expect(p.view().turns[0]!.status).toBe("settling");
    expect(p.isBusy()).toBe(true);
    p.apply(goalEvent(4, "goal.verification.completed", { status: "completed", passed: true }));
    expect(p.isBusy()).toBe(true); // run.finished is the ready boundary
    p.apply(runFinished(5, { stopReason: "done" }));
    expect(p.isBusy()).toBe(false);
    expect(p.view().turns[0]!.status).toBe("completed");
  });

  test("manual compaction without a turn creates a manual_compact turn", () => {
    const p = projection();
    p.apply(compaction(1, { status: "started", manual: true, summary: "manual compact" }));
    let turn = p.view().turns[0]!;
    expect(turn.origin).toBe("manual_compact");
    expect(turn.status).toBe("running");
    p.apply(compaction(2, { status: "completed", manual: true, summary: "manual compact" }));
    turn = p.view().turns[0]!;
    expect(turn.status).toBe("completed");
  });
});

describe("decisions in the projection", () => {
  test("decision rows update in place", () => {
    const p = projection();
    p.apply(decision(1, { decisionId: "d1", question: "Ship it?" }));
    expect(p.view().decisions).toHaveLength(1);
    expect(p.view().decisions[0]!.status).toBe("open");

    p.apply(decision(2, { decisionId: "d1", status: "answered", answer: "yes" }));
    expect(p.view().decisions).toHaveLength(1);
    expect(p.view().decisions[0]).toMatchObject({ status: "answered", answer: "yes", seq: 1 });
  });
});

describe("determinism and bounds", () => {
  test("the same fixture projects byte-identical views", () => {
    const events: WireEvent[] = [
      userMessage(1, "hi", { requestId: "r1" }),
      assistantMessage(2, {
        text: "checking",
        thinking: "hmm",
        toolCalls: [{ toolCallId: "c1", name: "echo", args: { a: 1 } }],
        inputSeqs: [1],
      }),
      toolResult(3, { toolCallId: "c1", text: "ok", durationMs: 2 }),
      compaction(4, { status: "completed", summary: "s" }),
      assistantMessage(5, { text: "done", inputSeqs: [1] }),
      runFinished(6, { stopReason: "done", turns: 2, tokensIn: 3, tokensOut: 4, durationMs: 10 }),
      decision(7, { decisionId: "d1" }),
    ];
    const a = projection();
    const b = projection();
    a.hydrate(events);
    b.hydrate(events);
    expect(JSON.stringify(a.view())).toBe(JSON.stringify(b.view()));
  });

  test("the render window keeps only the newest turns", () => {
    const p = projection(50);
    let seq = 0;
    for (let i = 0; i < 300; i += 1) {
      p.apply(userMessage((seq += 1), `m${i}`, { requestId: `r${i}` }));
      p.apply(runFinished((seq += 1), { stopReason: "done" }));
    }
    const view = p.view();
    expect(view.turns).toHaveLength(50);
    expect(view.turns[0]!.ordinal).toBe(251);
    expect(view.turns[49]!.ordinal).toBe(300);
    expect(view.turns[49]!.visibleInputs[0]!.text).toBe("m299");
  });

  test("unknown and external events are kept as post-turn facts", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "x", inputSeqs: [1] }));
    p.apply({ seq: 3, kind: "external.event", payload: { type: "backend.note", text: "hello" } });
    p.apply({ seq: 4, kind: "future.kind", payload: { anything: true } });
    const turn = p.view().turns[0]!;
    expect(turn.postTurnEvents.map((e) => e.kind)).toEqual(["external.event", "future.kind"]);
  });
});

describe("event timestamp plausibility (issue #601)", () => {
  test("a zero payload timestamp never claims the segment or tool timeline", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1", timestamp: 0 }));
    p.apply(
      assistantMessage(2, {
        text: "answer",
        thinking: "thought",
        toolCalls: [{ toolCallId: "c1", name: "echo" }],
        inputSeqs: [1],
        timestamp: 0,
      }),
    );
    p.apply(toolResult(3, { toolCallId: "c1", text: "ok", durationMs: 12, timestamp: 0 }));
    p.apply(runFinished(4, { stopReason: "done", turns: 1, durationMs: 6_400, timestamp: 0 }));
    const turn = p.view().turns[0]!;
    const segment = turn.workSegments[0]!;
    expect(segment.startedAt).toBeUndefined();
    expect(segment.endedAt).toBeUndefined();
    expect(segment.toolCalls[0]!.startedAt).toBeUndefined();
    expect(segment.toolCalls[0]!.finishedAt).toBeUndefined();
    // The run summary is still the settled fallback the renderer reads.
    expect(turn.runSummary?.durationMs).toBe(6_400);
  });

  test("second-precision and pre-2000 timestamps are treated as absent", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1", timestamp: 1_700_000_000 }));
    p.apply(assistantMessage(2, { text: "answer", inputSeqs: [1], timestamp: 1_700_000_001 }));
    p.apply(toolResult(3, { toolCallId: "c1", text: "ok", timestamp: 1_700_000_002 }));
    p.apply(runFinished(4, { stopReason: "done", durationMs: 1_234 }));
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect(segment.startedAt).toBeUndefined();
    expect(segment.endedAt).toBeUndefined();
    expect(segment.toolCalls[0]!.startedAt).toBeUndefined();
    expect(segment.toolCalls[0]!.finishedAt).toBeUndefined();
  });

  test("a real millisecond timestamp still sets the segment and tool window", () => {
    const p = projection();
    const t0 = 1_800_000_000_000;
    p.apply(userMessage(1, "hi", { requestId: "r1", timestamp: t0 }));
    p.apply(
      assistantMessage(2, {
        text: "answer",
        toolCalls: [{ toolCallId: "c1", name: "echo" }],
        inputSeqs: [1],
        timestamp: t0 + 500,
      }),
    );
    p.apply(toolResult(3, { toolCallId: "c1", text: "ok", durationMs: 120, timestamp: t0 + 2_000 }));
    p.apply(assistantMessage(4, { text: "Done", inputSeqs: [1], timestamp: t0 + 3_000 }));
    p.apply(runFinished(5, { stopReason: "done", durationMs: 3_000, timestamp: t0 + 3_000 }));
    const segment = p.view().turns[0]!.workSegments[0]!;
    // The trigger input's commit time seeds the segment: the thinking/latency
    // window starts when the user sent the input, not when the model answered.
    expect(segment.startedAt).toBe(t0);
    expect(segment.endedAt).toBe(t0 + 3_000);
    // The measured execution timing wins over the assistant commit time.
    expect(segment.toolCalls[0]!.startedAt).toBe(t0 + 1_880);
    expect(segment.toolCalls[0]!.finishedAt).toBe(t0 + 2_000);
  });

  test("real ledger order seeds the segment from the user input commit time", () => {
    // The producer stamps commit time at the MessageEndEvent and tool end, so
    // a real log is: user ts T0 -> assistant commit T0+Δ (after thinking ran)
    // -> tool.result T0+Δ+ε with durationMs ε (execution started right after
    // the assistant commit). Without the input seed the segment would start
    // at T0+Δ and the thinking window (tool start - segment start) would be
    // empty.
    const p = projection();
    const t0 = 1_800_000_000_000;
    const delta = 4_200;
    const toolMs = 300;
    p.apply(userMessage(1, "hi", { requestId: "r1", timestamp: t0 }));
    p.apply(
      assistantMessage(2, {
        text: "",
        thinking: "let me check",
        toolCalls: [{ toolCallId: "c1", name: "echo" }],
        inputSeqs: [1],
        timestamp: t0 + delta,
      }),
    );
    p.apply(
      toolResult(3, {
        toolCallId: "c1",
        text: "ok",
        durationMs: toolMs,
        timestamp: t0 + delta + toolMs,
      }),
    );
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect(segment.startedAt).toBe(t0);
    expect(segment.endedAt).toBe(t0 + delta + toolMs);
    expect(segment.toolCalls[0]!.startedAt).toBe(t0 + delta);
    expect(segment.toolCalls[0]!.finishedAt).toBe(t0 + delta + toolMs);
    // Thinking ran from the input commit to the first tool execution.
    const firstToolStart = Math.min(...segment.toolCalls.map((call) => call.startedAt!));
    expect(firstToolStart - segment.startedAt!).toBe(delta);
  });

  test("a guide segment starts at the boundary, not at the guide's arrival", () => {
    // Guide committed at T0+3s while the previous tool runs until T0+6s, then
    // the guided assistant commits at T0+8s: s0 spans T0..T0+6s, s1 starts at
    // the boundary T0+6s (no overlap), and the thinking window is T0+6s..
    // T0+8s = 2s rather than 5s.
    const p = projection();
    const t0 = 1_800_000_000_000;
    p.apply(userMessage(1, "first", { requestId: "r1", timestamp: t0 }));
    p.apply(
      assistantMessage(2, {
        text: "step one",
        toolCalls: [{ toolCallId: "c1", name: "echo" }],
        inputSeqs: [1],
        timestamp: t0 + 1_000,
      }),
    );
    p.apply(toolResult(3, { toolCallId: "c1", text: "ok", durationMs: 5_000, timestamp: t0 + 6_000 }));
    p.apply(userMessage(4, "guide me", { requestId: "r2", delivery: "guide", timestamp: t0 + 3_000 }));
    p.apply(assistantMessage(5, { text: "step two", inputSeqs: [1, 4], timestamp: t0 + 8_000 }));
    const turn = p.view().turns[0]!;
    expect(turn.workSegments[0]!.startedAt).toBe(t0);
    expect(turn.workSegments[0]!.endedAt).toBe(t0 + 6_000);
    expect(turn.workSegments[1]!.startedAt).toBe(t0 + 6_000);
    // No overlap: the second segment starts where the first ended.
    expect(turn.workSegments[1]!.startedAt!).toBeGreaterThanOrEqual(turn.workSegments[0]!.endedAt!);
  });

  test("a queued turn starts at the previous turn's settle time, not its input arrival", () => {
    // Queued input committed at T0+120s while turn 1 is still running; turn 1
    // settles at T0+130s; the queued turn's answer commits at T0+131s with
    // runSummary.durationMs=1000. s0 of turn 2 must start at T0+130s so the
    // settled span is 1s, not 11s (the input's arrival-to-answer span).
    const p = projection();
    const t0 = 1_800_000_000_000;
    p.apply(userMessage(1, "first", { requestId: "r1", timestamp: t0 }));
    p.apply(assistantMessage(2, { text: "working", inputSeqs: [1], timestamp: t0 + 1_000 }));
    p.submit("queued", "queue", "r2");
    p.apply(userMessage(3, "queued", { requestId: "r2", timestamp: t0 + 120_000 }));
    expect(p.view().queue.map((q) => q.requestId)).toEqual(["r2"]);
    p.apply(assistantMessage(4, { text: "done", inputSeqs: [1], timestamp: t0 + 130_000 }));
    p.apply(runFinished(5, { stopReason: "done", durationMs: 100_000, timestamp: t0 + 130_000 }));
    expect(p.view().busy).toBe(false);

    p.apply(assistantMessage(6, { text: "answer to the queue", inputSeqs: [1, 3], timestamp: t0 + 131_000 }));
    p.apply(runFinished(7, { stopReason: "done", durationMs: 1_000, timestamp: t0 + 131_000 }));

    const turn = p.view().turns[1]!;
    expect(turn.origin).toBe("queue_drain");
    const segment = turn.workSegments[0]!;
    expect(segment.startedAt).toBe(t0 + 130_000);
    expect(segment.endedAt).toBe(t0 + 131_000);
    expect(turn.runSummary?.durationMs).toBe(1_000);
  });

  test("an unstamped user_prompt after a settled timestamped turn stays undated", () => {
    // Legacy/mixed log: the idle prompt has no plausible timestamp (createdAt
    // falls back to its seq), while the earlier turn is timestamped. The new
    // segment must NOT inherit the old turn's end as its start (that would show
    // the 3-hour idle gap as elapsed work); it stays undated for the local
    // clock fallback.
    const p = projection();
    const t0 = 1_800_000_000_000;
    p.apply(userMessage(1, "first", { requestId: "r1", timestamp: t0 }));
    p.apply(assistantMessage(2, { text: "done", inputSeqs: [1], timestamp: t0 + 1_000 }));
    p.apply(runFinished(3, { stopReason: "done", durationMs: 1_000, timestamp: t0 + 1_000 }));
    p.apply(userMessage(4, "later", { requestId: "r2" }));
    expect(p.view().queue).toHaveLength(0);
    const turn = p.view().turns[1]!;
    expect(turn.origin).toBe("user_prompt");
    expect(turn.workSegments[0]!.startedAt).toBeUndefined();
    expect(turn.workSegments[0]!.triggerInput!.createdAt).toBe(4);
    p.apply(assistantMessage(5, { text: "later answer", inputSeqs: [1, 4] }));
    p.apply(runFinished(6, { stopReason: "done", durationMs: 500 }));
    // A stamped idle prompt later than the previous end seeds from its own time.
    p.apply(userMessage(7, "stamped", { requestId: "r3", timestamp: t0 + 10_000_000 }));
    const stamped = p.view().turns[2]!;
    expect(stamped.origin).toBe("user_prompt");
    expect(stamped.workSegments[0]!.startedAt).toBe(t0 + 10_000_000);
  });

  test("a queued turn with no plausible previous end is not seeded from input arrival", () => {
    const p = projection();
    const t0 = 1_800_000_000_000;
    p.apply(userMessage(1, "first", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "working", inputSeqs: [1] }));
    p.submit("queued", "queue", "r2");
    p.apply(userMessage(3, "queued", { requestId: "r2", timestamp: t0 + 120_000 }));
    // The prior turn settled without any plausible end timestamp.
    p.apply(runFinished(4, { stopReason: "done", timestamp: 0 }));
    p.apply(assistantMessage(5, { text: "answer", inputSeqs: [1, 3], timestamp: t0 + 131_000 }));
    const turn = p.view().turns[1]!;
    expect(turn.origin).toBe("queue_drain");
    const segment = turn.workSegments[0]!;
    // No boundary end -> the input's arrival must not be invented as the start.
    expect(segment.startedAt).not.toBe(t0 + 120_000);
    expect(segment.startedAt).toBe(t0 + 131_000);
  });
});

describe("run summary context tokens", () => {
  test("context.tokens from run.finished survives into runSummary.contextTokens", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "ok", inputSeqs: [1] }));
    p.apply(runFinished(3, { stopReason: "done", turns: 1 } as never));
    // A run without context usage leaves the field absent, never zero.
    expect(p.view().turns[0]!.runSummary?.contextTokens).toBeUndefined();
  });

  test("a run.finished context block lands as runSummary.contextTokens", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "ok", inputSeqs: [1] }));
    p.apply({ seq: 3, kind: "run.finished", payload: { status: "done", turns: 1, stopReason: "done", durationMs: 10, context: { tokens: 1640, messages: 6 } } });
    expect(p.view().turns[0]!.runSummary?.contextTokens).toBe(1640);
  });

  test("a completed answer's own usage is the fallback context size", () => {
    const p = projection();
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "ok", inputSeqs: [1], tokensIn: 900, tokensOut: 120 }));
    expect(p.view().turns[0]!.workSegments[0]!.contextTokens).toBe(1020);
    // An error answer's usage is not a usable context size.
    const failed = projection();
    failed.apply(userMessage(1, "hi", { requestId: "r1" }));
    failed.apply(assistantMessage(2, { text: "", inputSeqs: [1], stopReason: "error", tokensIn: 900, tokensOut: 120 }));
    expect(failed.view().turns[0]!.workSegments[0]!.contextTokens).toBeUndefined();
    // A run summary's context.tokens beats the answer's own usage.
    p.apply({ seq: 3, kind: "run.finished", payload: { status: "done", turns: 1, stopReason: "done", durationMs: 10, context: { tokens: 1640, messages: 6 } } });
    expect(p.view().turns[0]!.runSummary?.contextTokens).toBe(1640);
  });
});
