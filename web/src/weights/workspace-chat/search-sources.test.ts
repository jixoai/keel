// The web-search display model (issue #777 point 3), pinned without rendering.
//
// `search-sources.ts` is the renderer's only merge of `WorkSegment.webSearches`
// and `WorkSegment.citations`: it decides which sources exist, which query and
// error strings are listed once, and which URLs can leave the app. The TUI and
// graphical rows both read it, so its rules are asserted here directly.
import { expect, test } from "nsh/test";
import type { WorkSegment } from "../../data/contract";
import { hostOf, isOpenableSourceUrl, searchActivityOf } from "./search-sources";

const segment = (over: Partial<WorkSegment>): Pick<WorkSegment, "webSearches" | "citations"> => ({
  webSearches: over.webSearches,
  citations: over.citations,
});

test("a segment without searches or citations has no search activity (ordinary answer unchanged)", () => {
  expect(searchActivityOf(segment({}))).toBeNull();
  expect(searchActivityOf(segment({ webSearches: [], citations: [] }))).toBeNull();
});

test("searches and citations merge by url; queries, errors and urls are listed once", () => {
  const activity = searchActivityOf(
    segment({
      webSearches: [
        {
          provider: "anthropic",
          queries: ["keel runtime", "keel runtime", " "],
          results: [
            { url: "https://example.test/keel", title: "Keel Runtime", pageAge: "2 days" },
            { url: "https://example.test/keel", title: "Duplicate", pageAge: "9 days" },
          ],
        },
        {
          provider: "openai",
          queries: ["keel runtime", "second"],
          results: [{ url: "https://example.test/other", title: "Other" }],
          error: "max_uses_exceeded",
        },
      ],
      citations: [
        { url: "https://example.test/keel", title: "Keel Runtime" },
        { url: "https://docs.example.test/guide", title: "Keel Guide" },
      ],
    }),
  )!;
  expect(activity.searchCount).toBe(2);
  expect(activity.queries).toEqual(["keel runtime", "second"]);
  expect(activity.errors).toEqual(["max_uses_exceeded"]);
  expect(activity.empty).toBe(false);
  expect(activity.sources.map((source) => [source.url, source.title, source.pageAge, source.fromResult, source.cited])).toEqual([
    ["https://example.test/keel", "Keel Runtime", "2 days", true, true],
    ["https://example.test/other", "Other", undefined, true, false],
    ["https://docs.example.test/guide", "Keel Guide", undefined, false, true],
  ]);
  // The merged source row is one object, not a citation copy besides a result.
  expect(activity.sources[0]).toEqual({
    url: "https://example.test/keel",
    title: "Keel Runtime",
    pageAge: "2 days",
    host: "example.test",
    fromResult: true,
    cited: true,
  });
});

test("a citation fills in a missing title/pageAge from the result it cites", () => {
  const activity = searchActivityOf(
    segment({
      webSearches: [{ queries: ["q"], results: [{ url: "https://example.test/a", pageAge: "1 day" }] }],
      citations: [{ url: "https://example.test/a", title: "Filled Title" }],
    }),
  )!;
  expect(activity.sources).toHaveLength(1);
  expect(activity.sources[0]!.title).toBe("Filled Title");
  expect(activity.sources[0]!.pageAge).toBe("1 day");
  expect(activity.sources[0]!.fromResult).toBe(true);
  expect(activity.sources[0]!.cited).toBe(true);
});

test("a search with neither sources nor error reports empty; an error does not", () => {
  const empty = searchActivityOf(segment({ webSearches: [{ queries: ["q"], results: [] }] }));
  expect(empty?.empty).toBe(true);
  expect(empty?.sources).toEqual([]);
  const errored = searchActivityOf(
    segment({ webSearches: [{ queries: ["q"], results: [], error: "max_uses_exceeded" }] }),
  );
  expect(errored?.empty).toBe(false);
  expect(errored?.errors).toEqual(["max_uses_exceeded"]);
});

test("citations alone carry no searchCount and no empty face", () => {
  const activity = searchActivityOf(segment({ citations: [{ url: "https://example.test/a", title: "A" }] }));
  expect(activity).toEqual({
    searchCount: 0,
    queries: [],
    sources: [
      {
        url: "https://example.test/a",
        title: "A",
        host: "example.test",
        fromResult: false,
        cited: true,
      },
    ],
    errors: [],
    empty: false,
  });
});

test("only http(s) URLs open; host parsing tolerates malformed URLs", () => {
  expect(isOpenableSourceUrl("https://example.test/a")).toBe(true);
  expect(isOpenableSourceUrl("HTTP://example.test/a")).toBe(true);
  expect(isOpenableSourceUrl("http://example.test")).toBe(true);
  expect(isOpenableSourceUrl("mailto:team@example.test")).toBe(false);
  expect(isOpenableSourceUrl("javascript:alert(1)")).toBe(false);
  expect(isOpenableSourceUrl("keel://session/1")).toBe(false);
  expect(isOpenableSourceUrl("")).toBe(false);
  expect(hostOf("https://docs.example.test:8443/a?b=c")).toBe("docs.example.test");
  expect(hostOf("not a url")).toBe("");
});
