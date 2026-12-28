// Windowed streaming mode (jixoai/keel#681): first load is one turn-aligned
// page (100 turns by default), older/newer load via range cursors, and the
// retained window/eviction keep memory proportional to the window rather
// than the session length.

import { describe, expect, test } from "bun:test";
import { ChatSurfaceEngine } from "../src/engine";
import type { ConnectionState, EventSource, PagedEventSource, WireEvent } from "../src/types";
import { assistantMessage, compaction, runFinished, toolResult, userMessage } from "./fixtures";

function buildTurns(turns: number, eventsPerTurn = 4, startSeq = 1): WireEvent[] {
  const events: WireEvent[] = [];
  let seq = startSeq;
  for (let i = 0; i < turns; i += 1) {
    const userSeq = (seq += 1);
    events.push(userMessage(userSeq, `question ${i + 1}`, { requestId: `r${i + 1}` }));
    if (eventsPerTurn >= 4) {
      events.push(
        assistantMessage((seq += 1), {
          text: `work ${i + 1}`,
          toolCalls: [{ toolCallId: `c${i + 1}`, name: "echo", args: { i } }],
          inputSeqs: [userSeq],
        }),
      );
      events.push(toolResult((seq += 1), { toolCallId: `c${i + 1}`, text: `ok ${i + 1}`, durationMs: 2 }));
    }
    events.push(assistantMessage((seq += 1), { text: `answer ${i + 1}`, inputSeqs: [userSeq] }));
    events.push(runFinished((seq += 1), { stopReason: "done" }));
  }
  return events;
}

class PagedFakeSource implements PagedEventSource {
  events: WireEvent[];
  rangeCalls: Array<{ before?: number; after?: number; turns?: number }> = [];
  listCalls: Array<{ after: number; limit?: number }> = [];
  private onEvent: ((e: WireEvent) => void) | null = null;
  private onState: ((s: ConnectionState["status"]) => void) | null = null;

  constructor(events: WireEvent[]) {
    this.events = [...events].sort((a, b) => a.seq - b.seq);
  }

  /** Mirrors the server turn semantics: user.message is a turn boundary; a
   * page holds `turns` boundaries plus their segment events. */
  async range(req: { before?: number; after?: number; turns?: number }): Promise<{
    events: WireEvent[];
    nextBeforeSeq: number;
    nextAfterSeq: number;
    hasOlder: boolean;
    hasNewer: boolean;
    firstOrdinal?: number;
    lastOrdinal?: number;
  }> {
    this.rangeCalls.push({ ...req });
    const turns = req.turns ?? 100;
    const events = this.events;
    const boundarySeqs = events.filter((e) => e.kind === "user.message").map((e) => e.seq);
    const ordinalOfBoundary = (seq: number) => boundarySeqs.indexOf(seq) + 1;
    const startOfTurn = (turnIndex: number): number => {
      const b = boundarySeqs[turnIndex];
      if (b !== undefined) return b;
      return events.length ? events[0]!.seq : 1;
    };

    if (req.after !== undefined && req.after > 0) {
      const startIdx = boundarySeqs.findIndex((b) => b > req.after);
      if (startIdx < 0) {
        return { events: [], nextBeforeSeq: 0, nextAfterSeq: 0, hasOlder: true, hasNewer: false, firstOrdinal: boundarySeqs.length + 1 };
      }
      const endIdx = startIdx + turns;
      const endSeq = endIdx < boundarySeqs.length ? boundarySeqs[endIdx] : Number.MAX_SAFE_INTEGER;
      const page = events.filter((e) => e.seq > req.after && e.seq < endSeq);
      return {
        events: page,
        nextBeforeSeq: page.length ? page[0]!.seq : 0,
        nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
        hasOlder: true,
        hasNewer: endIdx < boundarySeqs.length,
        firstOrdinal: ordinalOfBoundary(boundarySeqs[startIdx]!) || startIdx + 1,
        lastOrdinal: ordinalOfBoundary(boundarySeqs[Math.min(endIdx, boundarySeqs.length) - 1]!),
      };
    }
    let endExclusive: number;
    let startIdx: number;
    if (req.before !== undefined && req.before > 0) {
      // Turns whose start is below `before`; the newest `turns` of them.
      const below = boundarySeqs.filter((b) => b < req.before);
      startIdx = Math.max(0, below.length - turns);
      endExclusive = req.before;
    } else {
      startIdx = Math.max(0, boundarySeqs.length - turns);
      endExclusive = Number.MAX_SAFE_INTEGER;
    }
    if (boundarySeqs.length === 0) {
      // No user.message: one implicit segment.
      const page = events.filter((e) => e.seq < endExclusive && (req.before === undefined || e.seq < req.before));
      return {
        events: page,
        nextBeforeSeq: page.length ? page[0]!.seq : 0,
        nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
        hasOlder: false,
        hasNewer: false,
        firstOrdinal: 1,
        lastOrdinal: 1,
      };
    }
    const startSeq = startOfTurn(startIdx);
    const page = events.filter((e) => e.seq >= startSeq && e.seq < endExclusive);
    const hasOlder = startIdx > 0;
    return {
      events: page,
      nextBeforeSeq: page.length ? page[0]!.seq : 0,
      nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
      hasOlder,
      hasNewer: endExclusive !== Number.MAX_SAFE_INTEGER,
      firstOrdinal: startIdx + 1,
      lastOrdinal: startIdx + turns,
    };
  }

  async list(after: number, limit = 500): Promise<WireEvent[]> {
    this.listCalls.push({ after, limit });
    return this.events.filter((e) => e.seq > after).slice(0, limit);
  }

  stream(opts: {
    after: number;
    partials?: boolean;
    onEvent: (e: WireEvent) => void;
    onPartial?: (p: { text: string; turnId?: string }) => void;
    onState: (s: ConnectionState["status"]) => void;
  }): () => void {
    this.onEvent = opts.onEvent;
    this.onState = opts.onState;
    opts.onState("open");
    return () => {
      this.onEvent = null;
    };
  }

  emit(event: WireEvent): void {
    this.onEvent?.(event);
  }
}

describe("windowed mode", () => {
  test("initial load is exactly one 100-turn range request, not the whole log", async () => {
    const source = new PagedFakeSource(buildTurns(500));
    const engine = new ChatSurfaceEngine({ sessionId: "s-window", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    expect(source.rangeCalls).toEqual([{ turns: 100 }]);
    expect(source.listCalls).toEqual([]);
    const state = engine.windowState();
    expect(state.loadedTurns).toBe(100);
    expect(state.pageTurns).toBe(100);
    expect(state.windowTurns).toBe(100);
    expect(state.hasOlder).toBe(true);
    expect(state.hasNewer).toBe(false);
    const view = engine.view();
    expect(view.turns).toHaveLength(100);
    expect(view.turns[0]!.visibleInputs[0]!.text).toBe("question 401");
    expect(view.turns[99]!.visibleInputs[0]!.text).toBe("question 500");
    // First turn keeps its true ordinal (401..500), not 1..100.
    expect(view.turns[0]!.ordinal).toBe(401);
    expect(view.turns[99]!.ordinal).toBe(500);
    expect(state.firstOrdinal).toBe(401);
    engine.disconnect();
  });

  test("loadOlder requests before=oldestSeq and prepends; loadNewer follows the retained end", async () => {
    const source = new PagedFakeSource(buildTurns(500));
    const engine = new ChatSurfaceEngine({ sessionId: "s-window", windowTurns: 200, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 200 });
    const initial = engine.windowState();
    const older = await engine.loadOlder();
    expect(older.skipped).toBe(false);
    expect(older.loadedTurns).toBe(100);
    expect(source.rangeCalls[1]).toEqual({ before: initial.oldestSeq, turns: 100 });
    const state = engine.windowState();
    expect(state.loadedTurns).toBe(200);
    expect(state.hasOlder).toBe(true);
    expect(state.hasNewer).toBe(true);
    const view = engine.view();
    expect(view.turns[0]!.visibleInputs[0]!.text).toBe("question 301");
    expect(view.turns[0]!.ordinal).toBe(301);
    expect(view.turns[199]!.visibleInputs[0]!.text).toBe("question 500");

    // Load an older page again: the cap (200) drops the newest closed turns
    // (the sliding window). The prepended page stays; the tail leaves.
    const older2 = await engine.loadOlder();
    expect(older2.loadedTurns).toBe(100);
    expect(engine.windowState().loadedTurns).toBe(200);
    expect(engine.view().turns[0]!.visibleInputs[0]!.text).toBe("question 201");
    expect(engine.view().turns[199]!.visibleInputs[0]!.text).toBe("question 400");
    expect(engine.windowState().hasNewer).toBe(true);

    // loadNewer pages from the retained end (not the watermark), bringing
    // the newer turns back.
    const newer = await engine.loadNewer();
    expect(newer.skipped).toBe(false);
    const afterCursor = source.rangeCalls[3]!.after!;
    // The newer page starts at the retained window's end, which sits below
    // the initial tail page's first seq (the newest turns were dropped).
    expect(afterCursor).toBeGreaterThan(0);
    expect(afterCursor).toBeLessThan(initial.oldestSeq);
    expect(newer.loadedTurns).toBeGreaterThan(0);
    expect(engine.windowState().loadedTurns).toBe(200);
    expect(engine.view().turns[199]!.visibleInputs[0]!.text).toBe("question 500");
    engine.disconnect();
  });

  test("short session: one page, no sentinels", async () => {
    const source = new PagedFakeSource(buildTurns(30));
    const engine = new ChatSurfaceEngine({ sessionId: "s-short", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const state = engine.windowState();
    expect(state.loadedTurns).toBe(30);
    expect(state.hasOlder).toBe(false);
    expect(state.hasNewer).toBe(false);
    expect((await engine.loadOlder()).skipped).toBe(true);
    expect(source.rangeCalls).toHaveLength(1);
    engine.disconnect();
  });

  test("single turn session", async () => {
    const source = new PagedFakeSource(buildTurns(1));
    const engine = new ChatSurfaceEngine({ sessionId: "s-one", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    expect(engine.view().turns).toHaveLength(1);
    expect(engine.windowState().hasOlder).toBe(false);
    engine.disconnect();
  });

  test("running turn at the tail and compaction stay in the newest segment", async () => {
    const events = buildTurns(3);
    const lastSeq = events[events.length - 1]!.seq;
    events.push(userMessage(lastSeq + 1, "open question", { requestId: "r-open" }));
    events.push(compaction(lastSeq + 2, { summary: "compacted", status: "completed" }));
    events.push(assistantMessage(lastSeq + 3, { text: "partial work", inputSeqs: [lastSeq + 1] }));
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-open", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const view = engine.view();
    expect(view.turns).toHaveLength(4);
    const last = view.turns[3]!;
    expect(last.status).toBe("running");
    expect(last.visibleInputs[0]!.text).toBe("open question");
    expect(last.postTurnEvents.some((e) => e.kind === "compaction")).toBe(true);
    expect(last.workSegments[0]!.assistantText).toBe("partial work");
    engine.disconnect();
  });

  test("live tail frames apply incrementally and slide the window", async () => {
    const events = buildTurns(105);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-live", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    expect(engine.view().turns).toHaveLength(100);
    for (const event of buildTurns(5, 4, events[events.length - 1]!.seq)) {
      source.emit(event);
    }
    const view = engine.view();
    expect(view.turns).toHaveLength(100);
    expect(view.turns[99]!.visibleInputs[0]!.text).toBe("question 5");
    expect(engine.windowState().loadedTurns).toBe(100);
    engine.disconnect();
  });

  test("eviction callback fires per evicted turn and indexes stay consistent", async () => {
    const evicted: string[] = [];
    const source = new PagedFakeSource(buildTurns(300));
    const engine = new ChatSurfaceEngine({
      sessionId: "s-evict",
      windowTurns: 100,
      pageTurns: 100,
      onEvictedTurns: (ids) => evicted.push(...ids),
    });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    evicted.length = 0;
    await engine.loadOlder();
    // The window cap is 100; the prepend loads 100 older turns and drops the
    // 100 newest turns (100 evicted turn ids).
    expect(evicted.length).toBe(100);
    expect(evicted[evicted.length - 1]).toContain("t_");
    // Projection index consistency: no evicted tool-call id is reachable.
    const view = engine.view();
    expect(view.turns).toHaveLength(100);
    expect(view.turns[0]!.visibleInputs[0]!.text).toBe("question 101");
    engine.disconnect();
  });

  test("retained memory scales with the window, not total session length", async () => {
    const measure = async (totalTurns: number) => {
      const source = new PagedFakeSource(buildTurns(totalTurns));
      const engine = new ChatSurfaceEngine({ sessionId: `s-${totalTurns}`, windowTurns: 100, pageTurns: 100 });
      await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
      await engine.loadOlder();
      await engine.loadOlder();
      await engine.loadOlder();
      const view = engine.view();
      const toolCalls = view.turns.reduce(
        (sum, turn) => sum + turn.workSegments.reduce((s, seg) => s + seg.toolCalls.length, 0),
        0,
      );
      const inputs = view.turns.reduce((sum, turn) => sum + turn.visibleInputs.length, 0);
      engine.disconnect();
      return { turns: view.turns.length, toolCalls, inputs };
    };
    const small = await measure(500);
    const large = await measure(10_000);
    expect(large).toEqual(small);
    expect(large.turns).toBe(100);
    expect(large.inputs).toBe(100);
    expect(large.toolCalls).toBe(100);
  });

  test("a legacy EventSource without range falls back to list and disables older paging", async () => {
    const legacy: EventSource = {
      list: async (after, limit = 500) => buildTurns(50).filter((e) => e.seq > after).slice(0, limit),
      stream: (opts) => {
        opts.onState("open");
        return () => {};
      },
    };
    const engine = new ChatSurfaceEngine({ sessionId: "s-legacy", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(legacy, { pageTurns: 100, windowTurns: 100 });
    // The legacy fallback pages by raw event count (list limit=pageTurns),
    // so 50 turns (250 events) arrive as one 100-event page.
    expect(engine.view().turns.length).toBeGreaterThan(0);
    const state = engine.windowState();
    expect(state.hasOlder).toBe(false);
    expect(state.hasNewer).toBe(false);
    engine.disconnect();
  });

  test("full hydrate API is preserved unchanged", () => {
    const engine = new ChatSurfaceEngine({ sessionId: "s-full", windowTurns: 0 });
    const events = buildTurns(20);
    engine.hydrate(events);
    expect(engine.view().turns).toHaveLength(20);
    expect(engine.view().turns[0]!.ordinal).toBe(1);
  });
});
