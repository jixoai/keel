// Pixel geometry for the answered decision chip (issue #314).
//
// The TUI lays out terminal cells and never cuts at a pixel edge, so a chip
// that runs past the phone's right edge is "visible" there. These cases run
// headless, where `layout()` reports the real rectangles and `clipped` flags,
// and report as skipped on the terminal grid rather than passing vacuously.
//
// The regression: at 390 the answered chip is one row with
// `alignSelf: "flex-start"`, so a long answer sizes it wider than the
// conversation column; the viewport clips the trailing `· 已记录你的选择` and
// the chip's right corner. The fix lets the status line wrap inside the
// column (the chip caps at `maxWidth: "100%"`, the status text shrinks) while
// the desktop keeps the same one-line shrink-to-fit chip.
//
//   cd web && nsh test src/screens/approval-answered-layout.test.tsx
import { expect, open, test } from "nsh/test";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

/** Long enough to need two lines in the phone's conversation column (the
 * answer alone is wider than the 390 column), and long enough that the old
 * one-row chip also clips the answer body, not only the status tail. */
const LONG_ANSWER =
  "我批准在 22:00–23:00 窗口发布 0.1.0，请值班团队在发布完成后立即执行冒烟验证并回报结果。";
const STATUS_TEXT = `${LONG_ANSWER} · 已记录你的选择`;

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;

/** Opens the free-text approval fixture, submits the long answer and returns
 * the app parked on the answered card. */
async function answerWithLongText(width: number, height: number) {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width,
    height,
    host: { params: { fixture: true } },
  });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  await app.type("id:approval-prompt-input >> nth=0", LONG_ANSWER);
  await app.press("id:approval-prompt-submit >> nth=0");
  await app.waitFor("text:已确认", { timeout: 15_000 });
  await app.waitFor(`text:${STATUS_TEXT}`, { timeout: 10_000 });
  return app;
}

pixelTest("HEADLESS: 390 answered chip wraps a long status line without clipping", async () => {
  const app = await answerWithLongText(390, 844);
  const viewport = app.layout("id:conversation-viewport");
  expect(viewport).toBeDefined();
  // The status leaf is the whole answered line: the answer body and its
  // `· 已记录你的选择` tail are one text node. Check the leaf first: the old
  // one-row chip has no chip test id and must fail on the clipping itself.
  const status = app.layout(`text:${STATUS_TEXT}`);
  expect(status).toBeDefined();
  expect(status!.hidden).toBe(false);
  expect(status!.clipped).toBe(false);
  expect(status!.x).toBeGreaterThanOrEqual(viewport!.x - 1);
  expect(right(status!)).toBeLessThanOrEqual(right(viewport!) + 1);
  expect(bottom(status!)).toBeLessThanOrEqual(bottom(viewport!) + 1);

  // The chip (the muted surface with the corner radius) is inside the column
  // too, so its right corner is not cut.
  const chip = app.layout("id:approval-answered");
  expect(chip).toBeDefined();
  expect(chip!.hidden).toBe(false);
  expect(chip!.clipped).toBe(false);
  expect(chip!.x).toBeGreaterThanOrEqual(viewport!.x - 1);
  expect(right(chip!)).toBeLessThanOrEqual(right(viewport!) + 1);
  expect(bottom(chip!)).toBeLessThanOrEqual(bottom(viewport!) + 1);
  // The full status text is still one leaf, inside the chip's padding box.
  expect(status!.x).toBeGreaterThanOrEqual(chip!.x);
  expect(right(status!)).toBeLessThanOrEqual(right(chip!) + 1);
  // Wrapping, not squeezing: a one-line 12px status box is ~15px, so the
  // phone's long answer must be taller than one line.
  expect(status!.height).toBeGreaterThan(20);
  expect(app.texts()).toContain(STATUS_TEXT);
});

pixelTest("HEADLESS: 1280 answered chip keeps its compact single line", async () => {
  const app = await answerWithLongText(1280, 900);
  const viewport = app.layout("id:conversation-viewport");
  expect(viewport).toBeDefined();
  const status = app.layout(`text:${STATUS_TEXT}`);
  expect(status).toBeDefined();
  expect(status!.hidden).toBe(false);
  expect(status!.clipped).toBe(false);
  expect(status!.x).toBeGreaterThanOrEqual(viewport!.x - 1);
  expect(right(status!)).toBeLessThanOrEqual(right(viewport!) + 1);

  const chip = app.layout("id:approval-answered");
  expect(chip).toBeDefined();
  expect(chip!.hidden).toBe(false);
  expect(chip!.clipped).toBe(false);
  expect(chip!.x).toBeGreaterThanOrEqual(viewport!.x - 1);
  expect(right(chip!)).toBeLessThanOrEqual(right(viewport!) + 1);
  // Unchanged desktop: one status line and a shrink-to-fit chip. A stretched
  // full-width row would span the column; the compact chip leaves the same
  // empty row it did before the fix.
  expect(status!.height).toBeLessThanOrEqual(20);
  expect(chip!.width).toBeLessThan(viewport!.width - 40);
  expect(app.texts()).toContain(STATUS_TEXT);
});
