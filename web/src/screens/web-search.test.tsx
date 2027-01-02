// Provider-native web search blocks and citations in the conversation row
// (issue #777 point 3, change keel-search-citations-render).
//
// The harness mounts the production `TurnRow` over a `TurnView` produced by
// the production `ConversationProjection` from real wire payloads, so these
// cases read the same parsed/projected facts the app renders. Both targets run:
// headless renders the graphical card, `--target tui` renders the plain-text
// summary lines (assertions branch on the probed idiom, never on a guess).
import { expect, open, test } from "nsh/test";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
const graphical = target.idiom !== "terminal";

const openSearch = (scenario: string, locale: "zh-CN" | "en" = "zh-CN") =>
  open("./web-search.harness.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width: 760,
    host: { params: { scenario } },
  });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");
const countOf = (text: string, needle: string) => text.split(needle).length - 1;

test("search turn shows queries, sources and citations; replay and provider tokens never render", async () => {
  const app = await openSearch("search");
  await app.waitFor("id:web-search-t_1:s0");
  const screen = screenOf(app);

  // The segment carries the search block and the text citations.
  expect(app.shows("id:web-search-queries-t_1:s0")).toBe(graphical);
  expect(screen).toContain("keel runtime");
  expect(screen).toContain("keel web search");
  // Results: clickable title, host and the provider's page age.
  expect(app.shows("id:web-search-source-t_1:s0-0")).toBe(true);
  expect(app.shows("id:web-search-source-t_1:s0-1")).toBe(true);
  expect(screen).toContain("Keel Runtime");
  expect(screen).toContain("Keel Search");
  expect(screen).toContain("example.test");
  expect(screen).toContain("2 days");
  expect(screen).toContain("1 week");
  // The citation-only URL is listed under citations, not dropped.
  expect(screen).toContain("Keel Guide");
  // A citation whose URL is already a result is the same source: listed once.
  expect(countOf(screen, "Keel Runtime")).toBe(1);
  expect(countOf(screen, "Keel Search")).toBe(1);
  // replay and encrypted provider tokens never reach the rendered tree.
  expect(screen).not.toContain("REPLAY-TOOL-SENTINEL");
  expect(screen).not.toContain("REPLAY-RESULT-SENTINEL");
  expect(screen).not.toContain("ENCRYPTED-CONTENT-SENTINEL");
  expect(screen).not.toContain("CITATION-ENCRYPTED-SENTINEL");
  expect(screen).not.toContain("web_search_tool_result");
  expect(screen).not.toContain("server_tool_use");
  // The answer text stays in the same row below the sources.
  expect(screen).toContain("Keel 是无状态运行时。");
  // Chrome is localized on both targets (no English section headers in zh).
  expect(screen).toContain(graphical ? "搜索词" : "搜索：keel runtime");
  expect(screen).not.toContain("Queries");
  expect(screen).not.toContain("Sources");
});

test("multiple distinct searches merge and list every query, source and count", async () => {
  const app = await openSearch("multi");
  await app.waitFor("id:web-search-t_1:s0");
  const screen = screenOf(app);
  expect(screen).toContain("keel runtime");
  expect(screen).toContain("second query");
  expect(screen).toContain("Second Source");
  expect(screen).toContain("second.example.test");
  expect(screen).toContain("3 hours");
  expect(graphical ? screen.includes("3 个来源") : screen.includes("来源：Second Source（https://second.example.test/page，3 hours）")).toBe(true);
  expect(screen).toContain("两次搜索的答案。");
});

test("provider search error is shown and invents no sources", async () => {
  const app = await openSearch("error");
  await app.waitFor("id:web-search-t_1:s0");
  const screen = screenOf(app);
  // The error line names the provider's code rather than faking a result.
  expect(screen).toContain("搜索失败：max_uses_exceeded");
  expect(app.shows("id:web-search-sources-t_1:s0")).toBe(false);
  expect(app.shows("id:web-search-source-t_1:s0-0")).toBe(false);
  expect(screen).toContain("搜索额度用完了，无法查证。");
});

test("negative control: dropping the results makes the source assertion fail", async () => {
  const app = await openSearch("dropped");
  await app.waitFor("id:web-search-t_1:s0");
  const screen = screenOf(app);
  // The query still shows, but no source row exists and the empty face is
  // honest. The same source waitFor that passes for a real result rejects.
  expect(screen).toContain("dropped query");
  expect(app.shows("id:web-search-source-t_1:s0-0")).toBe(false);
  expect(screen).toContain("没有返回来源");
  let threw = false;
  try {
    await app.waitFor("id:web-search-source-t_1:s0-0", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});

test("ordinary answer without search renders unchanged (no search block at all)", async () => {
  const app = await openSearch("plain");
  await app.waitFor("text:普通回答，没有搜索。");
  const screen = screenOf(app);
  expect(app.shows("id:web-search-t_1:s0")).toBe(false);
  expect(app.shows("id:web-search-queries-t_1:s0")).toBe(false);
  expect(screen).not.toContain("联网搜索");
  expect(screen).not.toContain("搜索词");
});

test("citations alone render their own block with every citation", async () => {
  const app = await openSearch("citations");
  await app.waitFor("id:web-search-t_1:s0");
  const screen = screenOf(app);
  expect(screen).toContain("引用");
  expect(screen).toContain("Keel Runtime");
  expect(screen).toContain("Keel Search");
  expect(screen).toContain("Keel Guide");
  expect(app.shows("id:web-search-source-t_1:s0-0")).toBe(false);
  expect(app.shows("id:web-search-citation-t_1:s0-2")).toBe(true);
  expect(screen).toContain("引用回答。");
});

test("source links open through openUrl exactly once and only http(s) links are links", async () => {
  const app = await openSearch("search");
  await app.waitFor("id:web-search-source-t_1:s0-0");
  // The link is a link role (kit Link) and opens the url once.
  expect(app.accessibility("id:web-search-source-t_1:s0-0")?.role).toBe("link");
  await app.press("id:web-search-source-t_1:s0-0");
  expect(app.openedUrls()).toEqual(["https://example.test/keel"]);

  // A non-http(s) source is text, not a link: pressing links never opens it.
  const nonopenable = await openSearch("nonopenable");
  await nonopenable.waitFor("id:web-search-source-t_1:s0-0");
  expect(nonopenable.accessibility("id:web-search-source-t_1:s0-0")?.role).not.toBe("link");
  expect(nonopenable.shows("label:打开来源：邮件来源")).toBe(false);
  await nonopenable.press("id:web-search-source-t_1:s0-1");
  expect(nonopenable.openedUrls()).toEqual(["https://example.test/ok"]);
}, 60_000);

test("a failed open reports through store.flash instead of vanishing (headless)", async () => {
  const app = await openSearch("search");
  await app.waitFor("id:web-search-source-t_1:s0-0");
  try {
    await app.failOpenUrls("https://example.test/keel");
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") {
      // `--target tui` has no failOpenUrls; the TUI press case above still
      // proves the open path, and the flash path stays headless-covered.
      return;
    }
    throw error;
  }
  await app.press("id:web-search-source-t_1:s0-0");
  await app.waitUntil(() => app.texts("id:web-search-notice").join("").includes("没有应用能打开链接"), { timeout: 3000 });
  const notice = app.texts("id:web-search-notice").join("");
  expect(notice).toContain("https://example.test/keel");
  // The url was still recorded (opened=false, not silently swallowed).
  expect(app.openedUrls()).toEqual(["https://example.test/keel"]);
}, 60_000);

test("English locale shows English search chrome on both targets", async () => {
  const app = await openSearch("search", "en");
  await app.waitFor("id:web-search-t_1:s0");
  const screen = screenOf(app);
  expect(screen).toContain("Web search");
  expect(screen).toContain("Keel Runtime");
  expect(screen).toContain("2 days");
  expect(screen).toContain("Keel Guide");
  expect(screen).not.toContain("联网搜索");
  expect(screen).not.toContain("搜索词");
  expect(screen).not.toContain("来源");
  expect(screen).not.toContain("引用");
  // The terminal's plain-text line is English too.
  if (!graphical) {
    expect(screen).toContain("Search: keel runtime");
    expect(screen).toContain("Source: Keel Runtime (https://example.test/keel, 2 days)");
    expect(screen).toContain("Citation: Keel Guide (https://docs.example.test/guide)");
  }
});
