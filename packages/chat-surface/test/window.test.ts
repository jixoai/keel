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
    const boundarySeqs = events
      .filter((e) => e.kind === "user.message")
      .filter((e) => (e.payload as { delivery?: unknown } | null)?.delivery !== "guide")
      .map((e) => e.seq);
    const ordinalOfBoundary = (seq: number) => boundarySeqs.indexOf(seq) + 1;
    const startOfTurn = (turnIndex: number): number => {
      const b = boundarySeqs[turnIndex];
      if (b !== undefined) return b;
      return events.length ? events[0]!.seq : 1;
    };

    if (req.after !== undefined && req.after > 0) {
      const startIdx = boundarySeqs.findIndex((b) => b > req.after);
      if (startIdx < 0) {
        // Server-shaped empty newer page past the tail: no existence flags.
        return { events: [], nextBeforeSeq: 0, nextAfterSeq: 0, hasOlder: false, hasNewer: false };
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
        firstOrdinal: boundarySeqs[startIdx] !== undefined ? ordinalOfBoundary(boundarySeqs[startIdx]!) : startIdx + 1,
        lastOrdinal: Math.min(endIdx, boundarySeqs.length),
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
      lastOrdinal: Math.min(startIdx + turns, boundarySeqs.length),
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

  test("open tail turn keeps the retained window bounded across repeated loadOlder", async () => {
    const events = buildTurns(500);
    // Turn 500 is still running: its run.finished has not committed.
    events.pop();
    const evicted: string[] = [];
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({
      sessionId: "s-open-window",
      windowTurns: 100,
      pageTurns: 100,
      onEvictedTurns: (ids) => evicted.push(...ids),
    });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const loaded: number[] = [engine.windowState().loadedTurns];
    for (let i = 0; i < 5; i += 1) {
      await engine.loadOlder();
      loaded.push(engine.windowState().loadedTurns);
    }
    expect(loaded.every((n) => n <= 100)).toBe(true);
    expect(engine.windowState().loadedTurns).toBeLessThanOrEqual(100);
    expect(engine.view().turns).toHaveLength(100);
    // The open tail turn is never evicted, although closed Turns newer than
    // the cap leave the window and eviction is reported to the host.
    const texts = engine.view().turns.map((turn) => turn.visibleInputs[0]?.text);
    expect(texts).toContain("question 500");
    expect(evicted.length).toBeGreaterThan(0);
    engine.disconnect();
  });

  test("open tail keeps the retained event cache bounded across many loadOlder pages", async () => {
    const events = buildTurns(8000);
    // Turn 8000 is still running: its run.finished has not committed.
    events.pop();
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-open-cache", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    const cacheSize = () =>
      engine.windowState().retainedEventCount ??
      ((engine as unknown as { retainedEventCache?: { length: number } }).retainedEventCache?.length ?? 0);
    await engine.loadOlder();
    const afterOne = cacheSize();
    for (let i = 0; i < 10; i += 1) await engine.loadOlder();
    const capped = cacheSize();
    for (let i = 0; i < 20; i += 1) await engine.loadOlder();
    const afterMany = cacheSize();
    // 300 retained turns x 5 events = 1500 max; the pre-fix cache grew with
    // every prepend (30 extra pages -> tens of thousands of evicted events).
    expect(afterOne).toBeLessThanOrEqual(200 * 5);
    expect(capped).toBeLessThanOrEqual(300 * 5 + 10);
    expect(afterMany).toBeLessThanOrEqual(300 * 5 + 10);
    expect(afterMany).toBe(capped);
    expect(engine.view().turns).toHaveLength(300);
    // The retained window holds the oldest 300 turns (windowed prepend keeps
    // the anchor) and the open tail turn 8000 stays the last entry.
    expect(engine.view().turns[0]!.visibleInputs[0]!.text).toBe("question 4801");
    expect(engine.view().turns[298]!.visibleInputs[0]!.text).toBe("question 5099");
    expect(engine.view().turns[299]!.visibleInputs[0]!.text).toBe("question 8000");
    // The retained open tail keeps its true absolute ordinal (8000), even
    // while it sits beyond the retained prefix cut.
    expect(engine.view().turns[299]!.ordinal).toBe(8000);
    engine.disconnect();
  });

  test("live tail event beyond a retained cut reports the gap and loadNewer fills it", async () => {
    const events = buildTurns(500);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-live-gap", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    for (let i = 0; i < 4; i += 1) await engine.loadOlder();
    expect(engine.windowState().loadedTurns).toBe(300);
    const lastSeq = events[events.length - 1]!.seq;
    source.emit(userMessage(lastSeq + 1, "question 501", { requestId: "r501" }));
    const state = engine.windowState();
    // The live event landed, but turns between the retained prefix and it are
    // missing: that gap must be visible to the host (hasNewer + boundary).
    expect(state.hasNewer).toBe(true);
    expect(state.tailBoundarySeq).toBeGreaterThan(0);
    expect(state.loadedTurns).toBeLessThanOrEqual(300);
    const filled = await engine.loadNewer();
    expect(filled.skipped).toBe(false);
    const texts = engine.view().turns.map((turn) => turn.visibleInputs[0]?.text);
    expect(texts).toContain("question 301");
    expect(texts).toContain("question 501");
    engine.disconnect();
  });

  test("ordinals stay absolute and unique across live slide and gap fill", async () => {
    const events = buildTurns(500);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-ordinal-slide", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    for (let i = 0; i < 4; i += 1) await engine.loadOlder();
    const lastSeq = events[events.length - 1]!.seq;
    // A new live turn after the older-loaded window: its true ordinal is 501,
    // not a replay position from the window's first ordinal.
    const live = [
      userMessage(lastSeq + 1, "question 501", { requestId: "r501" }),
      assistantMessage(lastSeq + 2, { text: "answer 501", inputSeqs: [lastSeq + 1] }),
      runFinished(lastSeq + 3, { stopReason: "done" }),
    ];
    for (const event of live) {
      source.events.push(event);
      source.emit(event);
    }
    expect(engine.view().turns[engine.view().turns.length - 1]!.visibleInputs[0]!.text).toBe("question 501");
    expect(engine.view().turns[engine.view().turns.length - 1]!.ordinal).toBe(501);
    // Fill the gap: retained q301 and q501 keep distinct absolute ordinals.
    for (let i = 0; i < 5 && engine.windowState().hasNewer; i += 1) await engine.loadNewer();
    const found = engine.view().turns.filter((t) => ["question 301", "question 501"].includes(t.visibleInputs[0]?.text ?? ""));
    expect(found.map((t) => [t.visibleInputs[0]!.text, t.ordinal])).toEqual([
      ["question 301", 301],
      ["question 501", 501],
    ]);
    const seen = new Set<number>();
    for (const turn of engine.view().turns) {
      expect(seen.has(turn.ordinal)).toBe(false);
      seen.add(turn.ordinal);
    }
    engine.disconnect();
  });

  test("resync-applied turns keep absolute ordinals without duplicates after gap fill", async () => {
    const events = buildTurns(500);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-ordinal-resync", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    await engine.loadOlder();
    await engine.loadOlder();
    await engine.loadOlder();
    const lastSeq = events[events.length - 1]!.seq;
    const missed = buildTurns(5).map((event, index) => ({ ...event, seq: lastSeq + 1 + index }));
    source.events.push(...missed);
    engine.applyMany(missed);
    const tail = engine.view().turns.slice(-5);
    expect(tail.map((t) => t.ordinal)).toEqual([501, 502, 503, 504, 505]);
    for (let i = 0; i < 10 && engine.windowState().hasNewer; i += 1) await engine.loadNewer();
    const seen = new Set<number>();
    for (const turn of engine.view().turns) {
      expect(seen.has(turn.ordinal)).toBe(false);
      seen.add(turn.ordinal);
    }
    const q501 = engine.view().turns.find((t) => t.visibleInputs[0]?.text === "question 1" && t.ordinal === 501);
    expect(q501).toBeDefined();
    engine.disconnect();
  });

  test("manual compaction after the tail keeps non-session ordinals and live q501 gets 501", async () => {
    const events = buildTurns(500);
    const lastSeq = events[events.length - 1]!.seq;
    events.push(compaction(lastSeq + 1, { summary: "manual compact", status: "completed", manual: true, operationId: "op-1" }));
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-compact-live", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    const view = engine.view();
    const q500 = view.turns.find((t) => t.visibleInputs[0]?.text === "question 500");
    const compact = view.turns.find((t) => t.origin === "manual_compact");
    expect(q500?.ordinal).toBe(500);
    // A maintenance turn is not a server turn boundary: it takes a non-session
    // display value instead of consuming session ordinal 501.
    expect(compact).toBeDefined();
    expect(compact!.ordinal).toBeLessThanOrEqual(0);
    // A live queue input after the compaction is server boundary 501.
    const live = buildTurns(1).map((event, index) => ({ ...event, seq: lastSeq + 2 + index }));
    for (const event of live) {
      source.events.push(event);
      source.emit(event);
    }
    const liveTurn = engine.view().turns[engine.view().turns.length - 1]!;
    expect(liveTurn.visibleInputs[0]!.text).toBe("question 1");
    expect(liveTurn.ordinal).toBe(501);
    engine.disconnect();
  });

  test("manual compaction inside a gap fill does not shift session ordinals", async () => {
    const events = buildTurns(500);
    const lastSeq = events[events.length - 1]!.seq;
    events.push(compaction(lastSeq + 1, { summary: "manual compact", status: "completed", manual: true, operationId: "op-2" }));
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-compact-gap", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    for (let i = 0; i < 4; i += 1) await engine.loadOlder();
    const live = buildTurns(1).map((event, index) => ({ ...event, seq: lastSeq + 2 + index }));
    for (const event of live) {
      source.events.push(event);
      source.emit(event);
    }
    for (let i = 0; i < 5 && engine.windowState().hasNewer; i += 1) await engine.loadNewer();
    const view = engine.view();
    const ord = (text: string) => view.turns.find((t) => t.visibleInputs[0]?.text === text)?.ordinal;
    expect([ord("question 349"), ord("question 350"), ord("question 351"), ord("question 500"), ord("question 1")]).toEqual([
      349, 350, 351, 500, 501,
    ]);
    const compact = view.turns.find((t) => t.origin === "manual_compact");
    expect(compact?.ordinal).toBeLessThanOrEqual(0);
    // Session ordinals are strictly increasing and unique.
    const sessionOrdinals = view.turns.map((t) => t.ordinal).filter((n) => n > 0);
    for (let i = 1; i < sessionOrdinals.length; i += 1) {
      expect(sessionOrdinals[i]).toBeGreaterThan(sessionOrdinals[i - 1]);
    }
    engine.disconnect();
  });

  test("implicit no-user-message session keeps the server's ordinal 1", async () => {
    const events: WireEvent[] = [
      assistantMessage(1, { text: "only answer", inputSeqs: [] }),
      runFinished(2, { stopReason: "done" }),
    ];
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-implicit", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const turns = engine.view().turns;
    expect(turns).toHaveLength(1);
    expect(turns[0]!.turnId).toBe("t_1");
    expect(turns[0]!.ordinal).toBe(1);
    engine.disconnect();
  });

  test("assistant-only continuation turn gets a non-session ordinal and does not shift the next live turn", async () => {
    // A retry/run endpoint can commit assistant.message with no new user.message
    // (owedTurn): the turn has inputs=[] and is not a server turn boundary.
    const events: WireEvent[] = [
      userMessage(1, "question 1", { requestId: "r1" }),
      assistantMessage(2, { text: "attempt failed", inputSeqs: [1], stopReason: "error" }),
      runFinished(3, { stopReason: "error" }),
      assistantMessage(4, { text: "recovered answer", inputSeqs: [1] }),
      runFinished(5, { stopReason: "done" }),
    ];
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-goal-cont", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const recovery = engine.view().turns.find((t) => t.assistantOutput === "recovered answer");
    expect(recovery).toBeDefined();
    expect(recovery!.origin).toBe("goal_continuation");
    // Non-session value (the UI omits the `#N` header detail for ordinal <= 0).
    expect(recovery!.ordinal).toBeLessThanOrEqual(0);
    expect(engine.view().turns[0]!.ordinal).toBe(1);
    // A live queue turn after the recovery is still server turn 2, not shifted.
    const live = [
      userMessage(6, "question 2", { requestId: "r2" }),
      assistantMessage(7, { text: "answer 2", inputSeqs: [6] }),
      runFinished(8, { stopReason: "done" }),
    ];
    for (const event of live) {
      source.events.push(event);
      source.emit(event);
    }
    const q2 = engine.view().turns.find((t) => t.visibleInputs.some((input) => input.text === "question 2"));
    expect(q2?.ordinal).toBe(2);
    engine.disconnect();
  });

  test("implicit multi-run session keeps non-session ordinals for later assistant-only runs", async () => {
    const events: WireEvent[] = [
      assistantMessage(1, { text: "first implicit", inputSeqs: [] }),
      runFinished(2, { stopReason: "done" }),
      assistantMessage(3, { text: "second implicit", inputSeqs: [] }),
      runFinished(4, { stopReason: "done" }),
    ];
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-implicit-multi", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const turns = engine.view().turns;
    expect(turns).toHaveLength(2);
    // The server reports one implicit segment (firstOrdinal=lastOrdinal=1): the
    // first turn keeps ordinal 1, the second assistant-only run is not a
    // boundary and takes a non-session value instead of colliding with #1.
    expect(turns[0]!.ordinal).toBe(1);
    expect(turns[1]!.ordinal).toBeLessThanOrEqual(0);
    engine.disconnect();
  });

  test("guide inputs merge into the running turn and do not shift session ordinals", async () => {
    const events: WireEvent[] = [
      userMessage(1, "question 1", { requestId: "r1" }),
      assistantMessage(2, { text: "working", inputSeqs: [1], stopReason: "tool_use" }),
      userMessage(3, "guide 1", { requestId: "rg", delivery: "guide" }),
      assistantMessage(4, { text: "steered", inputSeqs: [1, 3] }),
      runFinished(5, { stopReason: "done" }),
      userMessage(6, "question 2", { requestId: "r2" }),
      assistantMessage(7, { text: "answer 2", inputSeqs: [6] }),
      runFinished(8, { stopReason: "done" }),
    ];
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-guide-ordinal", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    const view = engine.view();
    expect(view.turns).toHaveLength(2);
    expect(view.turns.map((t) => t.visibleInputs.map((input) => input.text).join("+"))).toEqual([
      "question 1+guide 1",
      "question 2",
    ]);
    // The guide is not a server turn boundary: q2 is turn 2, not 3.
    expect(view.turns.map((t) => t.ordinal)).toEqual([1, 2]);
    engine.disconnect();
  });

  test("reconnect/resync applied turn stays in the retained cache for the next loadOlder", async () => {
    const events = buildTurns(500);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-resync-cache", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    const lastSeq = events[events.length - 1]!.seq;
    const turn501 = buildTurns(1).map((event, index) => ({ ...event, seq: lastSeq + 1 + index }));
    source.events.push(...turn501);
    // The reconnect resync applies the missed turn through applyMany.
    engine.applyMany(turn501);
    expect(engine.view().turns[engine.view().turns.length - 1]!.visibleInputs[0]!.text).toBe("question 1");
    await engine.loadOlder();
    const view = engine.view();
    expect(view.turns[view.turns.length - 1]!.visibleInputs[0]!.text).toBe("question 1");
    expect(engine.windowState().watermarkSeq).toBe(lastSeq + turn501.length);
    engine.disconnect();
  });

  test("gap-buffer flushed live events enter the retained cache and survive loadOlder", async () => {
    const events = buildTurns(500);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-gap-cache", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 300 });
    const baseline = engine.retainedEventCount();
    expect(baseline).toBe(500);

    const baseSeq = events[events.length - 1]!.seq;
    // Out-of-order live delivery: the assistant message is buffered, then the
    // user.message fills the gap and flushes it out of the projection's gap
    // buffer (jixoai/keel#695).
    const user = userMessage(baseSeq + 1, "q501", { requestId: "r501" });
    const assistant = assistantMessage(baseSeq + 2, { text: "a501", inputSeqs: [baseSeq + 1] });
    source.events.push(user, assistant);
    source.emit(assistant);
    expect(engine.windowState().watermarkSeq).toBe(baseSeq);
    source.emit(user);

    let tail = engine.view().turns[engine.view().turns.length - 1]!;
    expect(tail.visibleInputs[0]!.text).toBe("q501");
    expect(tail.assistantOutput).toBe("a501");
    // Both the trigger event and the flushed event entered the cache.
    expect(engine.retainedEventCount()).toBe(baseline + 2);

    await engine.loadOlder();
    tail = engine.view().turns[engine.view().turns.length - 1]!;
    expect(tail.visibleInputs[0]!.text).toBe("q501");
    expect(tail.assistantOutput).toBe("a501");
    engine.disconnect();
  });

  test("loadNewer at the live tail retains gap-buffer flushed live events", async () => {
    const events = buildTurns(500);
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-newer-gap-cache", windowTurns: 400, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 400 });
    await engine.loadOlder();
    // The cap is not reached yet (200 < 400): no cut and no gap cursor, but
    // the older page reported hasNewer=true so loadNewer runs at the live
    // tail through the non-cut applyNewerPage path.
    expect(engine.windowState().loadedTurns).toBe(200);
    expect(engine.windowState().hasNewer).toBe(true);
    expect(engine.windowState().tailBoundarySeq).toBe(0);
    const baseline = engine.retainedEventCount();
    expect(baseline).toBe(1000);

    // The newer page carries turn 501's user.message (2502). Before the range
    // response resolves, the live stream delivers a later assistant.message
    // (2503), which the projection buffers as a gap (jixoai/keel#695).
    source.events.push(userMessage(2502, "q501", { requestId: "r501" }));
    const pending = engine.loadNewer();
    const liveAssistant = assistantMessage(2503, { text: "a501", inputSeqs: [2502] });
    source.emit(liveAssistant);
    expect(engine.windowState().watermarkSeq).toBe(2501);
    await pending;

    let tail = engine.view().turns[engine.view().turns.length - 1]!;
    expect(tail.visibleInputs[0]!.text).toBe("q501");
    expect(tail.assistantOutput).toBe("a501");
    // The page's applyMany flushed the buffered live event; it must enter the
    // retained cache alongside the page event.
    expect(engine.retainedEventCount()).toBe(baseline + 2);

    await engine.loadOlder();
    tail = engine.view().turns[engine.view().turns.length - 1]!;
    expect(tail.visibleInputs[0]!.text).toBe("q501");
    expect(tail.assistantOutput).toBe("a501");
    engine.disconnect();
  });

  test("ordinals derive from server metadata (lastOrdinal fallback) for a real-server-shaped page", async () => {
    const source = new PagedFakeSource(buildTurns(500));
    const bare = {
      list: source.list.bind(source),
      stream: source.stream.bind(source),
      eventCount: 0,
      async range(req: { before?: number; after?: number; turns?: number }) {
        const page = await source.range(req);
        // The pre-fix server sent no ordinals at all; a page with only
        // lastOrdinal still lets the client keep true display ordinals.
        const last = page.lastOrdinal;
        return {
          events: page.events,
          nextBeforeSeq: page.nextBeforeSeq,
          nextAfterSeq: page.nextAfterSeq,
          hasOlder: page.hasOlder,
          hasNewer: page.hasNewer,
          ...(typeof last === "number" ? { lastOrdinal: last } : {}),
        };
      },
    };
    const engine = new ChatSurfaceEngine({ sessionId: "s-ordinals", windowTurns: 300, pageTurns: 100 });
    await engine.attachWindowed(bare, { pageTurns: 100, windowTurns: 300 });
    expect(engine.view().turns[0]!.ordinal).toBe(401);
    expect(engine.view().turns[99]!.ordinal).toBe(500);
    await engine.loadOlder();
    expect(engine.view().turns[0]!.ordinal).toBe(301);
    engine.disconnect();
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

describe("projection open tail cap", () => {
  test("dropNewestTurns counts the open tail and still caps the window", async () => {
    const events = buildTurns(500);
    events.pop(); // last turn stays open
    const source = new PagedFakeSource(events);
    const engine = new ChatSurfaceEngine({ sessionId: "s-drop-open", windowTurns: 100, pageTurns: 100 });
    await engine.attachWindowed(source, { pageTurns: 100, windowTurns: 100 });
    await engine.loadOlder();
    expect(engine.view().turns).toHaveLength(100);
    const texts = engine.view().turns.map((t) => t.visibleInputs[0]?.text);
    expect(texts).toContain("question 500");
  });
});
