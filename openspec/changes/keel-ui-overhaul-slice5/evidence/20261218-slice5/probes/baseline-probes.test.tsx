// Slice 5 baseline probes. Copy this file into a baseline worktree's
// `web/src/screens/` as `baseline-probes.test.tsx` and run:
//
//   cd web && nsh test --target tui src/screens/baseline-probes.test.tsx
//
// Every test must FAIL on the recorded baseline commit (the `baseCommit` in
// `report.json` / README) and pass on the Slice 5 head. The transcript is kept
// as `../fail-before.txt`.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { errorMessageOf, KeelApiError } from "../data/http";

const zh = { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } };
const en = () => setLocale("en");

test("baseline: Board error badge is not green Live", async () => {
  const view = await open("./board/harness.tsx", { ...zh, host: { params: { scenario: "error" } } });
  await view.waitFor("id:board-queue-error", { timeout: 20_000 });
  expect(view.accessibility("id:board-live")?.label).toBe("未连接");
});

test("baseline: Board has no second channel disclosure", async () => {
  const view = await open("./board/harness.tsx", { width: 1440, ...zh, host: { params: { scenario: "success" } } });
  await view.waitFor("id:board-row-798", { timeout: 20_000 });
  expect(view.shows("id:board-context-disclosure")).toBe(false);
});

test("baseline: English 500 drops the Chinese server sentence", () => {
  en();
  try {
    expect(errorMessageOf(new KeelApiError(500, "服务暂时没有响应"))).not.toContain("服务暂时没有响应");
  } finally {
    setLocale("zh-CN");
  }
});

test("baseline: one filter is singular in English", async () => {
  en();
  const view = await open("../../App.tsx", {
    width: 1440,
    locale: "en",
    localeSettings: { languages: ["en"] },
    host: { params: { fixture: true } },
  });
  await view.press("id:books-chapter-board");
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-bar", { timeout: 20_000 });
  await view.press("id:board-filter-archive");
  await view.press("id:board-filter-done");
  await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
  expect(view.texts().join("\n")).not.toContain("1 filters");
});

test("baseline: TUI board row has a selected glyph", async () => {
  const view = await open("./board/harness.tsx", { ...zh, host: { params: { scenario: "success" } } });
  await view.waitFor("id:board-row-798", { timeout: 20_000 });
  const bytes = await view.screenshot();
  const dump = JSON.parse(new TextDecoder().decode(bytes)) as { rows: Array<Array<{ symbol: string }>> };
  const text = dump.rows.map((row) => row.map((c) => c.symbol).join("")).join("\n");
  expect(text.includes("› #798") || text.includes("› # 798")).toBe(true);
});
