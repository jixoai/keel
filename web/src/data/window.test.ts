// Windowed streaming at the web data layer (jixoai/keel#681):
//   - initial attach is one 100-turn range request (never the whole log);
//   - loadOlder / loadNewer issue turn-aligned cursors;
//   - the adapter's attachment / tool-result indexes stay bounded by the
//     retained window rather than the session length.
import { expect, test } from "nsh/test";
import { createCoreEngine } from "./core";
import { KeelHttp, type FetchLike } from "./http";
import { HttpEventSource } from "./http";
import type { AttachmentRef, WireEvent } from "./contract";

const buildTurns = (turns: number, startSeq = 0, withAttachments = false, toolBytes = 0): WireEvent[] => {
  const events: WireEvent[] = [];
  let seq = startSeq;
  for (let i = 0; i < turns; i += 1) {
    seq += 1;
    events.push({
      seq,
      kind: "user.message",
      payload: {
        text: `q ${i + 1}`,
        requestId: `req-${i + 1}`,
        delivery: "queue",
        ...(withAttachments ? { attachments: [{ fileId: `f-${i + 1}`, name: `a-${i + 1}.png`, mime: "image/png" }] } : {}),
      },
    });
    seq += 1;
    events.push({
      seq,
      kind: "assistant.message",
      payload: {
        role: "assistant",
        content: [
          { type: "text", text: `work ${i + 1}` },
          { type: "toolCall", id: `call-${i + 1}`, name: "echo", arguments: {} },
        ],
        inputSeqs: [seq - 1],
        stopReason: "tool_use",
      },
    });
    seq += 1;
    events.push({
      seq,
      kind: "tool.result",
      payload: {
        toolCallId: `call-${i + 1}`,
        toolName: "echo",
        content: [{ type: "text", text: toolBytes > 0 ? "x".repeat(toolBytes) : `ok ${i + 1}` }],
        details: { i },
        isError: false,
        durationMs: 1,
      },
    });
    seq += 1;
    events.push({
      seq,
      kind: "assistant.message",
      payload: { role: "assistant", content: [{ type: "text", text: `answer ${i + 1}` }], inputSeqs: [seq - 3], stopReason: "end_turn" },
    });
    seq += 1;
    events.push({ seq, kind: "run.finished", payload: { status: "done", stopReason: "done", turns: 1 } });
  }
  return events;
};

interface PagedSourceStats {
  rangeCalls: Array<{ before?: number; after?: number; turns?: number }>;
  listCalls: number;
}

const pagedSource = (events: WireEvent[]) => {
  const stats: PagedSourceStats = { rangeCalls: [], listCalls: 0 };
  const sorted = [...events].sort((a, b) => a.seq - b.seq);
  const boundaries = sorted
    .filter((e) => e.kind === "user.message")
    .filter((e) => (e.payload as { delivery?: unknown } | null)?.delivery !== "guide")
    .map((e) => e.seq);
  const source = {
    stats,
    async range(req: { before?: number; after?: number; turns?: number }) {
      stats.rangeCalls.push({ ...req });
      const turns = req.turns && req.turns > 0 ? req.turns : 100;
      if (req.after !== undefined && req.after > 0) {
        const startIdx = boundaries.findIndex((seq) => seq > req.after!);
        if (startIdx < 0) {
          return { events: [], nextBeforeSeq: 0, nextAfterSeq: 0, hasOlder: false, hasNewer: false };
        }
        const endIdx = startIdx + turns;
        const endSeq = endIdx < boundaries.length ? boundaries[endIdx]! : Number.MAX_SAFE_INTEGER;
        const page = sorted.filter((e) => e.seq > req.after! && e.seq < endSeq);
        return {
          events: page,
          nextBeforeSeq: page.length ? page[0]!.seq : 0,
          nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
          hasOlder: true,
          hasNewer: endIdx < boundaries.length,
          firstOrdinal: startIdx + 1,
          lastOrdinal: Math.min(startIdx + turns, boundaries.length),
        };
      }
      let startIdx: number;
      let endExclusive: number;
      if (req.before !== undefined && req.before > 0) {
        const below = boundaries.filter((seq) => seq < req.before!);
        startIdx = Math.max(0, below.length - turns);
        endExclusive = req.before!;
      } else {
        startIdx = Math.max(0, boundaries.length - turns);
        endExclusive = Number.MAX_SAFE_INTEGER;
      }
      const startSeq = boundaries[startIdx] ?? (sorted.length ? sorted[0]!.seq : 1);
      const page = sorted.filter((e) => e.seq >= startSeq && e.seq < endExclusive);
      return {
        events: page,
        nextBeforeSeq: page.length ? page[0]!.seq : 0,
        nextAfterSeq: page.length ? page[page.length - 1]!.seq : 0,
        hasOlder: startIdx > 0,
        hasNewer:
          endExclusive !== Number.MAX_SAFE_INTEGER && sorted.some((e) => e.seq >= endExclusive),
        firstOrdinal: startIdx + 1,
        lastOrdinal: Math.min(startIdx + turns, boundaries.length),
      };
    },
    async list(after: number, limit = 500) {
      stats.listCalls += 1;
      return sorted.filter((e) => e.seq > after).slice(0, limit);
    },
    stream(opts: {
      after: number;
      partials?: boolean;
      onEvent: (e: WireEvent) => void;
      onState: (s: "connecting" | "open" | "reconnecting" | "closed") => void;
    }) {
      opts.onState("open");
      return () => {};
    },
  };
  return source;
};

test("initial attach requests one 100-turn range page, not the whole log", async () => {
  const source = pagedSource(buildTurns(500));
  const engine = createCoreEngine("s-window");
  const detach = await engine.attach(source, false);
  expect(source.stats.rangeCalls).toEqual([{ turns: 100 }]);
  expect(source.stats.listCalls).toBe(0);
  const view = engine.view();
  expect(view.turns).toHaveLength(100);
  expect(view.turns[0]!.visibleInputs[0]!.text).toBe("q 401");
  expect(view.turns[99]!.visibleInputs[0]!.text).toBe("q 500");
  const state = engine.windowState();
  expect(state.loadedTurns).toBe(100);
  expect(state.windowTurns).toBe(300);
  expect(state.pageTurns).toBe(100);
  expect(state.hasOlder).toBe(true);
  expect(state.hasNewer).toBe(false);
  // Home goes to the oldest loaded page, whose ordinal stays true (401..500).
  expect(view.turns[0]!.ordinal).toBe(401);
  expect(view.turns[99]!.ordinal).toBe(500);
  detach();
  engine.detach();
});

test("loadOlder sends before=oldestSeq in 100-turn pages and bounds retained indexes", async () => {
  const source = pagedSource(buildTurns(10_000, 0, true, 4096));
  const engine = createCoreEngine("s-long", { windowTurns: 300, pageTurns: 100 });
  const detach = await engine.attach(source, false);
  // Initial: 100 turns, index entries limited to the window.
  expect(engine.indexSizes()).toEqual({ attachments: 100, toolResults: 100 });
  const initial = engine.windowState();
  const first = await engine.loadOlder();
  expect(source.stats.rangeCalls[1]).toEqual({ before: initial.oldestSeq, turns: 100 });
  expect(first.loadedTurns).toBe(100);
  expect(engine.view().turns).toHaveLength(200);
  expect(engine.windowState().oldestSeq).toBeLessThan(initial.oldestSeq);
  // Retained indexes grow with the retained window (200 turns), not the 10k session.
  expect(engine.indexSizes()).toEqual({ attachments: 200, toolResults: 200 });
  // A third page reaches the 300-turn window cap; the next prepend evicts the
  // newest closed turns and the indexes stay bounded by the cap.
  await engine.loadOlder();
  expect(engine.view().turns).toHaveLength(300);
  expect(engine.indexSizes()).toEqual({ attachments: 300, toolResults: 300 });
  await engine.loadOlder();
  expect(engine.view().turns).toHaveLength(300);
  expect(engine.indexSizes()).toEqual({ attachments: 300, toolResults: 300 });
  expect(engine.windowState().hasNewer).toBe(true);
  // Tool results for evicted calls are gone; retained ones still resolve.
  const retainedCall = engine.view().turns[299]!.workSegments[0]!.toolCalls[0]!.toolCallId;
  expect(engine.toolResultFor(retainedCall)).toBeDefined();
  expect(engine.toolResultFor("call-1")).toBeUndefined();
  expect(engine.attachmentsFor("req-1")).toBeUndefined();
  // Newer paging from the retained end restores the tail and stays bounded.
  const newer = await engine.loadNewer();
  expect(newer.skipped).toBe(false);
  expect(engine.view().turns).toHaveLength(300);
  expect(engine.indexSizes().attachments).toBeLessThanOrEqual(300);
  detach();
  engine.detach();
});

test("memory scaling: retained index entries are the same for 500 and 10k sessions", async () => {
  const measure = async (totalTurns: number) => {
    const source = pagedSource(buildTurns(totalTurns, 0, true, 4096));
    const engine = createCoreEngine(`s-scale-${totalTurns}`, { windowTurns: 300, pageTurns: 100 });
    const detach = await engine.attach(source, false);
    await engine.loadOlder();
    await engine.loadOlder();
    const sizes = engine.indexSizes();
    const turns = engine.view().turns.length;
    detach();
    engine.detach();
    return { sizes, turns };
  };
  const small = await measure(500);
  const large = await measure(10_000);
  expect(large).toEqual(small);
  expect(large.turns).toBe(300);
  expect(large.sizes).toEqual({ attachments: 300, toolResults: 300 });
});

test("a source without range keeps the legacy full-snapshot path", async () => {
  const events = buildTurns(20);
  let listCalls = 0;
  const legacy = {
    async list(after: number, limit = 500) {
      listCalls += 1;
      return events.filter((e) => e.seq > after).slice(0, limit);
    },
    stream(opts: { onState: (s: "connecting" | "open" | "reconnecting" | "closed") => void }) {
      opts.onState("open");
      return () => {};
    },
  };
  const engine = createCoreEngine("s-legacy");
  const detach = await engine.attach(legacy, false);
  expect(listCalls).toBeGreaterThan(0);
  expect(engine.view().turns).toHaveLength(20);
  expect(engine.windowState().hasOlder).toBe(false);
  detach();
  engine.detach();
});

test("attachment entries submitted optimistically survive until their turn evicts", async () => {
  const source = pagedSource(buildTurns(500));
  const engine = createCoreEngine("s-opt", { windowTurns: 100, pageTurns: 100 });
  const detach = await engine.attach(source, false);
  const attachment: AttachmentRef = { fileId: "f-new", name: "new.png", mime: "image/png" };
  engine.submit("new message", "queue", "req-new", [attachment]);
  expect(engine.attachmentsFor("req-new")).toEqual([attachment]);
  // Scrubbing indexes does not drop an uncommitted (seq 0) optimistic entry.
  await engine.loadOlder();
  expect(engine.attachmentsFor("req-new")).toEqual([attachment]);
  detach();
  engine.detach();
});

test("open tail keeps adapter indexes bounded by the window, not the watermark", async () => {
  const events = buildTurns(500, 0, true, 64);
  // Turn 500 is running: its run.finished has not committed.
  events.pop();
  const source = pagedSource(events);
  const engine = createCoreEngine("s-open-idx", { windowTurns: 300, pageTurns: 100 });
  const detach = await engine.attach(source, false);
  await engine.loadOlder();
  await engine.loadOlder();
  await engine.loadOlder();
  await engine.loadOlder();
  // The retained view holds 300 turns; evicted turns' attachments/tool
  // results must leave the adapter indexes even though the open tail keeps
  // the retained seq range non-contiguous (jixoai/keel#687 P1).
  expect(engine.view().turns).toHaveLength(300);
  expect(engine.windowState().loadedTurns).toBe(300);
  expect(engine.indexSizes().attachments).toBeLessThanOrEqual(300);
  expect(engine.indexSizes().toolResults).toBeLessThanOrEqual(300);
  const tailCall = engine.view().turns[299]!.workSegments[0]!.toolCalls[0]!.toolCallId;
  expect(engine.toolResultFor(tailCall)).toBeDefined();
  detach();
  engine.detach();
});

test("partials toggle reattaches in place: retained window and older pages survive", async () => {
  const source = pagedSource(buildTurns(500));
  const engine = createCoreEngine("s-partials", { windowTurns: 300, pageTurns: 100 });
  const first = await engine.attach(source, false);
  expect(engine.view().turns).toHaveLength(100);
  await engine.loadOlder();
  await engine.loadOlder();
  expect(engine.view().turns).toHaveLength(300);
  expect(engine.view().turns[0]!.visibleInputs[0]!.text).toBe("q 201");
  const callsBefore = source.stats.rangeCalls.length;
  // The store's setPartials creates a fresh source object for the same
  // session: that must not reset the window (jixoai/keel#687 P2-6).
  const freshSource = { ...source, stats: source.stats };
  // The store drops the previous cleanup (an in-place reattach cancels the
  // old stream inside the engine without closing the window).
  void first;
  const second = await engine.attach(freshSource, true);
  expect(source.stats.rangeCalls.length).toBe(callsBefore);
  expect(engine.view().turns).toHaveLength(300);
  expect(engine.view().turns[0]!.visibleInputs[0]!.text).toBe("q 201");
  expect(engine.windowState().loadedTurns).toBe(300);
  second();
  engine.detach();
});

test("server-shaped page without firstOrdinal keeps absolute ordinals", async () => {
  const base = pagedSource(buildTurns(500));
  const bare = {
    sessionId: "s-bare",
    async range(req: { before?: number; after?: number; turns?: number }) {
      const page = await base.range(req);
      const { firstOrdinal, ...rest } = page as typeof page & { firstOrdinal?: number; lastOrdinal?: number };
      void firstOrdinal;
      return rest;
    },
    list: base.list,
    stream: base.stream,
  };
  const engine = createCoreEngine("s-bare");
  const detach = await engine.attach(bare, false);
  expect(engine.view().turns[0]!.ordinal).toBe(401);
  expect(engine.view().turns[99]!.ordinal).toBe(500);
  await engine.loadOlder();
  expect(engine.view().turns[0]!.ordinal).toBe(301);
  detach();
  engine.detach();
});

test("HttpEventSource.range falls back to one bounded list page when /events/range is unavailable", async () => {
  // An older server (or a host stub) without the range route answers 404:
  // windowed attach must still open the session from the bounded list.
  const events = buildTurns(120);
  const calls: string[] = [];
  const fetchImpl: FetchLike = async (input) => {
    const url = new URL(String(input), "http://stub");
    calls.push(url.pathname + url.search);
    if (url.pathname.endsWith("/events/range")) {
      return new Response(JSON.stringify({ error: "not found" }), {
        status: 404,
        headers: { "content-type": "application/json" },
      });
    }
    if (url.pathname.endsWith("/events")) {
      const after = Number(url.searchParams.get("after") ?? 0);
      const limit = Number(url.searchParams.get("limit") ?? 500);
      return new Response(JSON.stringify({ events: events.filter((e) => e.seq > after).slice(0, limit) }), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    }
    return new Response(JSON.stringify({ error: "not found" }), {
      status: 404,
      headers: { "content-type": "application/json" },
    });
  };
  const source = new HttpEventSource(new KeelHttp("", fetchImpl), "s-fallback");
  const page = await source.range({ turns: 50 });
  expect(calls[0]).toContain("/events/range");
  expect(calls[1]).toContain("/events?");
  expect(page.hasOlder).toBe(false);
  expect(page.hasNewer).toBe(false);
  expect(page.events.length).toBe(50);
});
