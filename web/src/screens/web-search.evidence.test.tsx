// TUI evidence capture for provider-native web search rendering (issue #777
// point 3, change keel-search-citations-render).
//
// Runs under `--target tui` (`nsh test --target tui src/screens/web-search.evidence.test.tsx`):
// opens the production TurnRow + ConversationProjection harness for the search,
// error, plain and English scenarios and writes the terminal cell dumps to
// `/tmp/keel-search-citations-evidence/` when that directory exists and is
// writable (the evidence capture creates it first). The capture script in the
// change's evidence directory copies those dumps (plus readable `.txt`
// projections) into `openspec/changes/keel-search-citations-render/evidence/tui/`.
//
// The file write is best-effort (same contract as slice5-tui.evidence.test.tsx
// `writeShot`): a missing/unwritable directory never fails the case, while the
// capture script fails loudly on a missing file. Every assertion reads the
// in-memory `app.screenshot()` dump, so it runs whether or not the file landed.
//
// Headless runs assert the same text (no file is written: a headless run draws
// nothing). Assertions read the same dump the screenshot shows, so a capture
// can never show a screen the test did not assert.
import { expect, open, test } from "nsh/test";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
const tui = target.idiom === "terminal";
const web = target.os === "web";
const OUT = "/tmp/keel-search-citations-evidence";
const WIDE = /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe4f\uff00-\uff60\uffe0-\uffe6]/u;

async function dumpText(app: Awaited<ReturnType<typeof open>>): Promise<string> {
  if (!tui) return app.texts().join("\n");
  const bytes = await app.screenshot();
  const dump = JSON.parse(new TextDecoder().decode(bytes)) as {
    rows: Array<Array<{ symbol: string }>>;
  };
  return dump.rows
    .map((row) => {
      let line = "";
      for (let index = 0; index < row.length; index += 1) {
        const symbol = row[index]!.symbol;
        line += symbol;
        if (WIDE.test(symbol) && row[index + 1]?.symbol === " ") index += 1;
      }
      return line.replace(/\s+$/u, "");
    })
    .join("\n");
}

const openScenario = (scenario: string, locale: "zh-CN" | "en", width = 1200) =>
  open("./web-search.harness.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width,
    host: { params: { scenario } },
  });

/** Best-effort evidence file write (slice5-tui's `writeShot` contract): a
 * missing or unwritable directory keeps the in-memory assertions running; the
 * capture script checks for the files and fails loudly when one is absent. */
async function writeShot(
  app: Awaited<ReturnType<typeof open>>,
  file: string,
): Promise<void> {
  try {
    await app.screenshot(file);
  } catch {
    // A host without a writable /tmp still keeps the assertions below.
  }
}

async function capture(
  app: Awaited<ReturnType<typeof open>>,
  name: string,
): Promise<string> {
  const text = await dumpText(app);
  if (tui) await writeShot(app, `${OUT}/${name}.json`);
  if (web) await writeShot(app, `${OUT}/${name}.png`);
  return text;
}

test("TUI evidence: search turn shows queries, sources, citations and the answer", async () => {
  const app = await openScenario("search", "zh-CN");
  await app.waitFor("id:web-search-t_1:s0");
  const text = await capture(app, "search-zh");
  expect(text).toContain("keel runtime");
  expect(text).toContain("keel web search");
  expect(text).toContain("Keel Runtime");
  expect(text).toContain("Keel Search");
  expect(text).toContain("Keel Guide");
  expect(text).toContain("Keel 是无状态运行时。");
  // replay and encrypted provider tokens never show.
  expect(text).not.toContain("REPLAY-TOOL-SENTINEL");
  expect(text).not.toContain("REPLAY-RESULT-SENTINEL");
  expect(text).not.toContain("ENCRYPTED-CONTENT-SENTINEL");
  expect(text).not.toContain("CITATION-ENCRYPTED-SENTINEL");
  if (tui) {
    // The terminal face is plain-text summary lines with the URL visible.
    expect(text).toContain("搜索：keel runtime");
    expect(text).toContain("来源：Keel Runtime（https://example.test/keel，2 days）");
    expect(text).toContain("引用：Keel Guide（https://docs.example.test/guide）");
  } else {
    // The graphical card: section headers, copy count, host, page-age badge.
    expect(text).toContain("联网搜索");
    expect(text).toContain("搜索词");
    expect(text).toContain("2 个来源");
    expect(text).toContain("example.test");
    expect(text).toContain("2 days");
    expect(text).toContain("引用");
    expect(text).toContain("docs.example.test");
  }
}, 60_000);

test("TUI evidence: provider error shows the failure line and no sources", async () => {
  const app = await openScenario("error", "zh-CN");
  await app.waitFor("id:web-search-t_1:s0");
  const text = await capture(app, "error-zh");
  expect(text).toContain("搜索失败：max_uses_exceeded");
  expect(text).toContain("搜索额度用完了，无法查证。");
  expect(text).not.toContain("来源：");
  expect(text).not.toContain("https://");
}, 60_000);

test("TUI evidence: ordinary answer renders no search block", async () => {
  const app = await openScenario("plain", "zh-CN");
  await app.waitFor("text:普通回答，没有搜索。");
  const text = await capture(app, "plain-zh");
  expect(text).not.toContain("联网搜索");
  expect(text).not.toContain("搜索：");
  expect(text).not.toContain("来源：");
}, 60_000);

test("TUI evidence: English terminal summary is localized", async () => {
  const app = await openScenario("search", "en");
  await app.waitFor("id:web-search-t_1:s0");
  const text = await capture(app, "search-en");
  expect(text).toContain("Web search");
  expect(text).toContain("Keel Runtime");
  expect(text).toContain("Keel Guide");
  expect(text).not.toContain("联网搜索");
  if (tui) {
    expect(text).toContain("Search: keel runtime");
    expect(text).toContain("Source: Keel Runtime (https://example.test/keel, 2 days)");
    expect(text).toContain("Citation: Keel Guide (https://docs.example.test/guide)");
    expect(text).not.toContain("来源：");
  } else {
    expect(text).toContain("Queries");
    expect(text).toContain("Sources");
    expect(text).toContain("2 sources");
    expect(text).toContain("Citations");
    expect(text).not.toContain("来源");
  }
}, 60_000);
