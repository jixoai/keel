// Slice 5 terminal evidence: opens the real App root (via the evidence harness,
// which sets `?fixture=1` before App boots) at a desktop and a phone width,
// walks conversation/Board/Records/approval, and writes the nsh TUI cell dump
// for each face. The assertions read the same dump, so a screenshot can never
// show a layout the test did not assert.
//
//   cd web && nsh test --target tui src/screens/slice5-tui.evidence.test.tsx
//
// The files land in /tmp/keel-slice5-tui; the evidence capture script copies
// them into the change's evidence directory and renders the text view.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { openPrimaryNav, openSettings } from "./shell-test-helpers";
import { openSettingsSection } from "./settings-test-helpers";

setLocale("zh-CN");
const OUT = "/tmp/keel-slice5-tui";
const locale = { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] } };

/** A terminal cell array stores a wide glyph in one cell and a continuation
 * space in the next; a reader's text must drop that padding cell, not show one
 * space between every Chinese character. */
const WIDE = /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe4f\uff00-\uff60\uffe0-\uffe6]/u;

async function dumpText(app: Awaited<ReturnType<typeof open>>): Promise<string> {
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

async function writeShot(app: Awaited<ReturnType<typeof open>>, name: string): Promise<void> {
  try {
    await app.screenshot(`${OUT}/${name}.json`);
  } catch {
    // A host without a writable /tmp still keeps the assertions below; the
    // capture script fails loudly when a file is missing.
  }
}

async function openApp(width: number) {
  return open("./slice5-tui.evidence.harness.tsx", {
    width,
    height: width <= 390 ? 844 : 900,
    ...locale,
  });
}

async function openBoard(app: Awaited<ReturnType<typeof open>>, width: number) {
  await openPrimaryNav(app, "board");
  await app.waitFor("id:board-queue", { timeout: 30_000 });
}

async function openRecords(app: Awaited<ReturnType<typeof open>>) {
  await openSettings(app);
  await app.waitFor("id:settings-page", { timeout: 20_000 });
  await openSettingsSection(app, "team");
  await app.waitFor("id:settings-chapters", { timeout: 20_000 });
  await app.press("id:settings-open-records");
  await app.waitFor("id:records-head", { timeout: 20_000 });
  await app.waitFor("id:record-detail", { timeout: 20_000 });
}

test("TUI evidence: Board 1280 — selected glyph, two-level row, keyboard hint", async () => {
  const app = await openApp(1280);
  await openBoard(app, 1280);
  await app.waitFor("id:board-row-798", { timeout: 30_000 });
  await writeShot(app, "board-1280");
  const text = await dumpText(app);
  expect(text).toContain("› #798");
  expect(text).toContain("j/k 移动 · Enter 打开 · / 筛选");
  // The row's title and its meta band are separate lines, not one squeezed cell.
  const lines = text.split("\n");
  const rowIndex = lines.findIndex((line) => line.includes("› #798"));
  expect(rowIndex).toBeGreaterThanOrEqual(0);
  expect(lines[rowIndex] ?? "").toContain("上线新的渠道对账任务");
  expect(lines[rowIndex + 1] ?? "").toContain("work/release");
  // j moves the glyph to the next row.
  await app.keyboard.press("j");
  await app.waitFor("text:/› #809/", { timeout: 20_000 });
}, 120_000);

test("TUI evidence: Board 390 — Filters owns the channel control, no context row", async () => {
  const app = await openApp(390);
  await openBoard(app, 390);
  await app.waitFor("id:board-queue", { timeout: 30_000 });
  await app.press("id:board-filter-open");
  await app.waitFor("id:board-filter-channel", { timeout: 20_000 });
  await writeShot(app, "board-390-filters");
  const text = await dumpText(app);
  expect(text).toContain("频道");
  expect(app.shows("id:board-context-disclosure")).toBe(false);
  // The system bar keeps a right gutter: the last action never touches the
  // terminal's right edge.
  const bytes = await app.screenshot();
  const dump = JSON.parse(new TextDecoder().decode(bytes)) as {
    width: number;
    rows: Array<Array<{ symbol: string }>>;
  };
  const top = dump.rows[0] ?? [];
  let last = -1;
  top.forEach((cell, index) => {
    if (cell.symbol !== " ") last = WIDE.test(cell.symbol) ? index + 1 : index;
  });
  // A wide glyph occupies its own cell plus a continuation cell, so the
  // visual right edge is index+1, not the last non-space cell.
  expect(dump.width - 1 - last).toBeGreaterThanOrEqual(1);
}, 120_000);

test("TUI evidence: Records 1280 — selected glyph, event/meta rows, keyboard hint", async () => {
  const app = await openApp(1280);
  await openRecords(app);
  await writeShot(app, "records-1280");
  const text = await dumpText(app);
  expect(text).toMatch(/›\s+今天 14:35/);
  expect(text).toContain("↑↓ 选择 · Enter 打开 · Tab 进入筛选");
  expect(text).toContain("调用 Bot 被拒");
  // The event sentence stays on its own line; actor → object is the next one.
  const lines = text.split("\n");
  const eventIndex = lines.findIndex((line) => line.includes("调用 Bot 被拒"));
  expect(eventIndex).toBeGreaterThanOrEqual(0);
  expect(lines.slice(eventIndex, eventIndex + 3).join(" ")).toContain("客服一号");
}, 120_000);

test("TUI evidence: approval — cursor glyph and Enter hint", async () => {
  const app = await openApp(1280);
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:approval-option-hold", { timeout: 20_000 });
  await writeShot(app, "conversation-1280");
  const conversation = await dumpText(app);
  expect(conversation).toContain("Page Up/Down 翻页 · Home 最早 · End 最新");
  expect(conversation).toContain("Keel");
  expect(conversation).toContain("把 0.1.0 发布到生产环境");
  await app.keyboard.press("down");
  await app.waitFor("id:approval-option-marker-hold", { timeout: 20_000 });
  await writeShot(app, "approval-1280");
  const text = await dumpText(app);
  expect(text).toContain("›");
  expect(text).toContain("↑↓ 选择 · Enter 确认");
  expect(app.shows("id:approval-option-marker-approve")).toBe(false);
}, 120_000);
