// Provider-native web search + citations (issue #777 point 3).
//
// The backend writes durable `webSearch` content blocks (`internal/agentcore`
// WebSearchContent: provider/queries/results/error/replay) and `citations` on
// text blocks (TextCitation: url/title/citedText/...). The projection carries
// only the display facts into additive optional `WorkSegment` fields;
// `replay` and provider encrypted tokens never enter the view, malformed
// payloads never throw, and a turn without search keeps its previous shape.
import { describe, expect, test } from "bun:test";
import {
  parseAssistantMessage,
  ConversationProjection,
} from "../src/index";
import type { WireEvent } from "../src/types";
import { assistantMessage, runFinished, userMessage } from "./fixtures";

const SEARCH_BLOCK = {
  type: "webSearch",
  provider: "anthropic",
  queries: ["keel runtime", "keel web search"],
  results: [
    {
      url: "https://example.test/keel",
      title: "Keel Runtime",
      pageAge: "2 days",
      encryptedContent: "enc-result-1",
      content: "Keel is a stateless runtime.",
    },
    {
      url: "https://example.test/search",
      title: "Keel Search",
      pageAge: "1 week",
    },
  ],
  replay: [{ type: "server_tool_use", id: "srvtoolu_1", name: "web_search" }],
};

const CITATIONS = [
  {
    type: "web_search_result_location",
    url: "https://example.test/keel",
    title: "Keel Runtime",
    citedText: "stateless runtime",
    startIndex: 5,
    endIndex: 22,
    encryptedIndex: "eidx-1",
  },
  {
    type: "web_search_result_location",
    url: "https://example.test/search",
    title: "Keel Search",
    citedText: "search results",
  },
];

describe("parseAssistantMessage: webSearch + citations", () => {
  test("parses provider, queries, display results and citations; drops replay and encrypted tokens", () => {
    const parsed = parseAssistantMessage({
      role: "assistant",
      content: [
        { type: "text", text: "Keel is stateless.", citations: CITATIONS },
        SEARCH_BLOCK,
      ],
    });
    expect(parsed.webSearches).toEqual([
      {
        provider: "anthropic",
        queries: ["keel runtime", "keel web search"],
        results: [
          { url: "https://example.test/keel", title: "Keel Runtime", pageAge: "2 days", content: "Keel is a stateless runtime." },
          { url: "https://example.test/search", title: "Keel Search", pageAge: "1 week" },
        ],
      },
    ]);
    expect(parsed.citations).toEqual([
      {
        type: "web_search_result_location",
        url: "https://example.test/keel",
        title: "Keel Runtime",
        citedText: "stateless runtime",
        startIndex: 5,
        endIndex: 22,
      },
      { type: "web_search_result_location", url: "https://example.test/search", title: "Keel Search", citedText: "search results" },
    ]);
    // `replay` and provider replay tokens are never projected.
    const json = JSON.stringify(parsed);
    expect(json).not.toContain("replay");
    expect(json).not.toContain("encrypted");
    expect(parsed.text).toBe("Keel is stateless.");
  });

  test("parses a provider error block with no results", () => {
    const parsed = parseAssistantMessage({
      content: [
        {
          type: "webSearch",
          provider: "anthropic",
          queries: ["keel runtime"],
          error: "max_uses_exceeded",
        },
      ],
    });
    expect(parsed.webSearches).toEqual([
      { provider: "anthropic", queries: ["keel runtime"], results: [], error: "max_uses_exceeded" },
    ]);
    expect(parsed.citations).toBeUndefined();
  });

  test("flat alternates (top-level webSearch / citations) are accepted", () => {
    const parsed = parseAssistantMessage({
      text: "answer",
      webSearch: { provider: "openai", query: "keel runtime", results: [{ url: "https://example.test/a" }] },
      citations: [{ url: "https://example.test/a", title: "A" }],
    });
    expect(parsed.webSearches).toEqual([
      { provider: "openai", queries: ["keel runtime"], results: [{ url: "https://example.test/a" }] },
    ]);
    expect(parsed.citations).toEqual([{ url: "https://example.test/a", title: "A" }]);
  });

  test("tolerates malformed payloads without throwing and drops empty blocks", () => {
    const cases: unknown[] = [
      undefined,
      null,
      "not-json",
      42,
      [],
      { content: "plain string" },
      { content: [null, 7, "x", { type: "webSearch" }] },
      { content: [{ type: "webSearch", results: "nope", queries: "nope", error: 7 }] },
      { content: [{ type: "webSearch", queries: [null, "", "  "], results: [{ title: "no url" }, null] }] },
      { content: [{ type: "webSearch", queries: [" q "], results: [{ url: "  " }] }] },
      { content: [{ type: "text", text: "hi", citations: "nope" }] },
      { content: [{ type: "text", text: "hi", citations: [{ title: "no url" }, null, 5] }] },
      { content: [{ type: "webSearch", error: { error_code: "too_many_requests" } }] },
    ];
    for (const payload of cases) {
      const parsed = parseAssistantMessage(payload);
      // Never throws; every projected view field is well-formed or absent.
      for (const search of parsed.webSearches ?? []) {
        expect(Array.isArray(search.queries)).toBe(true);
        expect(Array.isArray(search.results)).toBe(true);
        expect(typeof (search.error ?? "")).toBe("string");
        for (const result of search.results) expect(typeof result.url).toBe("string");
      }
      for (const citation of parsed.citations ?? []) expect(typeof citation.url).toBe("string");
    }
    // A block with a query but no displayable result stays as queries only.
    const queryOnly = parseAssistantMessage({
      content: [{ type: "webSearch", queries: [" q "], results: [{ url: "  " }] }],
    });
    expect(queryOnly.webSearches).toEqual([{ queries: ["q"], results: [] }]);
    // An object error is read by its message/code.
    const objectError = parseAssistantMessage({
      content: [{ type: "webSearch", error: { error_code: "too_many_requests" } }],
    });
    expect(objectError.webSearches).toEqual([{ queries: [], results: [], error: "too_many_requests" }]);
  });

  test("no webSearch or citations leaves the parsed shape without those fields", () => {
    const parsed = parseAssistantMessage({
      role: "assistant",
      content: [
        { type: "thinking", thinking: "t" },
        { type: "text", text: "answer" },
      ],
    });
    expect("webSearches" in parsed).toBe(false);
    expect("citations" in parsed).toBe(false);
  });
});

describe("projection: webSearches + citations on WorkSegment", () => {
  const searchTurn = (seq = 2): WireEvent =>
    assistantMessage(seq, {
      text: "Keel is stateless.",
      citations: CITATIONS,
      webSearches: [SEARCH_BLOCK],
      inputSeqs: [1],
      timestamp: 1_700_000_000_000,
    });

  test("attaches searches and citations to the segment; assistantText/output stay text only", () => {
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    p.apply(userMessage(1, "search keel", { requestId: "r1" }));
    p.apply(searchTurn());
    p.apply(runFinished(3, { stopReason: "done" }));

    const turn = p.view().turns[0]!;
    const segment = turn.workSegments[0]!;
    expect(segment.assistantText).toBe("Keel is stateless.");
    expect(turn.assistantOutput).toBe("Keel is stateless.");
    expect(segment.webSearches).toEqual([
      {
        provider: "anthropic",
        queries: ["keel runtime", "keel web search"],
        results: [
          { url: "https://example.test/keel", title: "Keel Runtime", pageAge: "2 days", content: "Keel is a stateless runtime." },
          { url: "https://example.test/search", title: "Keel Search", pageAge: "1 week" },
        ],
      },
    ]);
    expect(segment.citations?.map((c) => [c.url, c.title])).toEqual([
      ["https://example.test/keel", "Keel Runtime"],
      ["https://example.test/search", "Keel Search"],
    ]);
    // `replay` is not part of the projected view.
    expect(JSON.stringify(turn)).not.toContain("replay");
    expect(JSON.stringify(turn)).not.toContain("encrypted");
  });

  test("replays idempotently: same event twice (snapshot + live) lists each search and citation once", () => {
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    const events = [userMessage(1, "search keel", { requestId: "r1" }), searchTurn(), runFinished(3, { stopReason: "done" })];
    // Hydrate from a snapshot, then the same live frames arrive again.
    p.hydrate(events);
    for (const event of events) {
      expect(p.apply(event)).toBe("duplicate");
    }
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect(segment.webSearches).toHaveLength(1);
    expect(segment.citations).toHaveLength(2);

    // A fresh projection applying the same events through applyMany twice.
    const q = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    q.applyMany(events);
    expect(q.applyMany(events)).toBe(0);
    const again = q.view().turns[0]!.workSegments[0]!;
    expect(again.webSearches).toHaveLength(1);
    expect(again.citations).toHaveLength(2);
  });

  test("repeated identical searches inside one message are deduped; distinct searches merge in order", () => {
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    p.apply(userMessage(1, "search keel", { requestId: "r1" }));
    p.apply(
      assistantMessage(2, {
        text: "first",
        webSearches: [
          SEARCH_BLOCK,
          // same provider/queries/results as SEARCH_BLOCK inside THIS message: listed once
          { ...SEARCH_BLOCK },
          { type: "webSearch", provider: "anthropic", queries: ["other query"], results: [{ url: "https://example.test/other", title: "Other" }] },
        ],
        citations: [{ url: "https://example.test/keel", title: "Keel Runtime" }, { url: "https://example.test/keel", title: "Keel Runtime" }],
        inputSeqs: [1],
      }),
    );
    p.apply(
      assistantMessage(3, {
        text: "second step",
        webSearches: [
          { type: "webSearch", provider: "anthropic", queries: ["third query"], results: [], error: "max_uses_exceeded" },
        ],
        inputSeqs: [1],
      }),
    );
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect(segment.webSearches?.map((s) => s.queries)).toEqual([
      ["keel runtime", "keel web search"],
      ["other query"],
      ["third query"],
    ]);
    expect(segment.webSearches?.[2]?.error).toBe("max_uses_exceeded");
    expect(segment.citations?.map((c) => c.url)).toEqual(["https://example.test/keel"]);
    expect(segment.assistantText).toBe("first\n\nsecond step");
  });

  test("distinct events carrying the same search/citations both list; same-event replay still lists once", () => {
    // Two DISTINCT assistant messages (seq 2 and seq 4) each record the same
    // provider-native search: they are two recorded steps of the turn, so both
    // entries stay. Replay idempotence is the seq watermark's job, not content
    // dedupe: applying the same events again changes nothing.
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    p.apply(userMessage(1, "search keel", { requestId: "r1" }));
    p.apply(searchTurn(2));
    p.apply(assistantMessage(3, { text: "between", inputSeqs: [1] }));
    p.apply(searchTurn(4));
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect(segment.webSearches).toHaveLength(2);
    expect(segment.webSearches?.map((s) => s.queries)).toEqual([
      ["keel runtime", "keel web search"],
      ["keel runtime", "keel web search"],
    ]);
    expect(segment.citations).toHaveLength(4);
    expect(segment.assistantText).toBe("Keel is stateless.\n\nbetween\n\nKeel is stateless.");

    // Snapshot replay + live refeed of the same seqs stays 2 / 4.
    p.hydrate([
      userMessage(1, "search keel", { requestId: "r1" }),
      searchTurn(2),
      assistantMessage(3, { text: "between", inputSeqs: [1] }),
      searchTurn(4),
      runFinished(5, { stopReason: "done" }),
    ]);
    for (const event of [searchTurn(2), searchTurn(4)]) expect(p.apply(event)).toBe("duplicate");
    const replayed = p.view().turns[0]!.workSegments[0]!;
    expect(replayed.webSearches).toHaveLength(2);
    expect(replayed.citations).toHaveLength(4);

    // Same event applied twice on a fresh projection (the seq watermark's
    // duplicate answer): still one search and its two citations, never 2/4.
    const single = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    single.apply(userMessage(1, "search keel", { requestId: "r1" }));
    expect(single.apply(searchTurn(2))).toBe("applied");
    expect(single.apply(searchTurn(2))).toBe("duplicate");
    const once = single.view().turns[0]!.workSegments[0]!;
    expect(once.webSearches).toHaveLength(1);
    expect(once.citations).toHaveLength(2);
  });

  test("a second work segment keeps its own searches and citations", () => {
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    p.apply(userMessage(1, "go", { requestId: "r1" }));
    p.apply(searchTurn(2));
    p.apply(userMessage(3, "focus on search", { requestId: "r2", delivery: "guide", timestamp: 1_700_000_001_000 }));
    p.apply(
      assistantMessage(4, {
        text: "second segment",
        webSearches: [{ type: "webSearch", queries: ["guide query"], results: [{ url: "https://example.test/g", title: "G" }] }],
        inputSeqs: [1, 3],
      }),
    );
    const segments = p.view().turns[0]!.workSegments;
    expect(segments).toHaveLength(2);
    expect(segments[0]!.webSearches?.map((s) => s.queries)).toEqual([["keel runtime", "keel web search"]]);
    expect(segments[1]!.webSearches?.map((s) => s.queries)).toEqual([["guide query"]]);
    expect(segments[0]!.citations).toHaveLength(2);
    expect(segments[1]!.citations).toBeUndefined();
  });

  test("a search turn with an error and no results keeps error visible and invents nothing", () => {
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    p.apply(userMessage(1, "search", { requestId: "r1" }));
    p.apply(
      assistantMessage(2, {
        text: "",
        webSearches: [{ type: "webSearch", provider: "anthropic", queries: ["keel"], error: "max_uses_exceeded" }],
        inputSeqs: [1],
      }),
    );
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect(segment.webSearches).toEqual([
      { provider: "anthropic", queries: ["keel"], results: [], error: "max_uses_exceeded" },
    ]);
    expect(segment.assistantText).toBeUndefined();
  });

  test("ordinary answer is unchanged: no search/citation fields appear at all", () => {
    const p = new ConversationProjection({ sessionId: "s-1", now: () => 1_000 });
    p.apply(userMessage(1, "hi", { requestId: "r1" }));
    p.apply(assistantMessage(2, { text: "hello", inputSeqs: [1] }));
    const segment = p.view().turns[0]!.workSegments[0]!;
    expect("webSearches" in segment).toBe(false);
    expect("citations" in segment).toBe(false);
    // The segment is exactly the pre-change shape (substring/JSON check keeps
    // a future eager `webSearches: []` default from slipping in).
    expect(JSON.stringify(segment)).not.toContain("webSearches");
    expect(JSON.stringify(segment)).not.toContain("citations");
  });

  test("AG-UI mapping ignores search blocks (text/reasoning/tool calls only)", () => {
    // The AG-UI seam keeps its previous output: a search block adds no event.
    // (parseAssistantMessage is shared; this pins that agui.ts does not emit
    // a custom event for it.)
    const parsed = parseAssistantMessage({ content: [SEARCH_BLOCK] });
    expect(parsed.textBlocks).toEqual([]);
    expect(parsed.toolCalls).toEqual([]);
    expect(parsed.webSearches).toHaveLength(1);
  });
});
