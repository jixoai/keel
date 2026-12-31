// Headless pixel geometry for the #760 approval card rework.
//
// The TUI lays out terminal cells and does not certify pixel sizes (see
// approval-layout.test.tsx); these cases run headless where `layout()` reports
// real rectangles and `spanStyle()`/`viewStyle()` report computed styles, and
// they report as skipped on the terminal grid rather than passing vacuously.
//
// Before #760 (base 983849172) every assertion below fails on the old card:
// the question rendered at 20px semibold touching the card edge (inset 0), the
// risk sentence was warning-coloured as a whole, the pause control and its hint
// were stacked, the cancelled body was 12px and the batch rows had no
// separator.
//
//   cd web && nsh test src/screens/approval-card-geometry.test.tsx
import { expect, open, test } from "nsh/test";
import { color } from "../ui/kit";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;

/** The fixture `demo-approval` session through the real App shell. */
async function openFixtureApproval(width: number, height: number) {
  const app = await open("../../App.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height,
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions", { timeout: 90_000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 90_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:approval-option-approve", { timeout: 60_000 });
  return app;
}

/** One decision state through the production Conversation harness. */
const openedHarness = (scenario: string, width = 1280, height = 900) =>
  open("./approval-conversation.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width,
    height,
    host: { params: { scenario } },
  });

pixelTest("HEADLESS: 1280 open approval card uses 15px body question and primary/outline options", async () => {
  const app = await openFixtureApproval(1280, 800);
  const card = app.layout("id:approval-card");
  const question = app.layout("id:approval-question");
  expect(card).toBeDefined();
  expect(question).toBeDefined();
  // The sg CardHeader/CardContent own the card's 16px inset: the question no
  // longer touches the card edge (base: question.x === card.x).
  expect(question!.x - card!.x).toBeGreaterThanOrEqual(16);
  expect(right(card!) - right(question!)).toBeGreaterThanOrEqual(16);

  // Body copy: 15px / 24 line height / medium, foreground ink.
  const qStyle = app.spanStyle("id:approval-question >> text:是否在 22:00–23:00 窗口发布 Keel 0.1.0？");
  expect(qStyle?.fontSize).toBe(15);
  expect(qStyle?.lineHeight).toBe(24);
  expect(qStyle?.fontWeight).toBe(500);
  expect(qStyle?.color).toBe(color.foreground);

  // The risk sentence reads as muted body copy; warning stays on its icon.
  const risk = app.layout("id:approval-risk");
  const riskText = app.spanStyle("id:approval-risk >> text:决定提交后立即生效，并写入审计记录。");
  expect(risk).toBeDefined();
  expect(riskText?.fontSize).toBe(12);
  expect(riskText?.color).toBe(color.mutedForeground);
  expect(riskText?.color).not.toBe(color.warning);

  // Pause control + hint share one row (base: stacked, hint.y >= button.y + h).
  const pause = app.layout("id:approval-deadline-pause");
  const hint = app.layout("id:approval-card >> text:暂停只停止计时，不会取消审批。");
  expect(pause).toBeDefined();
  expect(hint).toBeDefined();
  expect(hint!.x).toBeGreaterThanOrEqual(right(pause!) - 1);
  expect(hint!.y).toBeLessThanOrEqual(bottom(pause!) - 1);
  expect(bottom(hint!)).toBeGreaterThanOrEqual(pause!.y + 1);

  // The recommended option is the sg primary Button: primary ink on its
  // label and badge, a painted solid surface, 56px row. The others are the
  // sg outline surface (no solid fill).
  for (const optionId of ["approve", "hold", "notify"] as const) {
    const row = app.layout(`id:approval-option-${optionId}-row`);
    const button = app.layout(`id:approval-option-${optionId}`);
    expect(row).toBeDefined();
    expect(button).toBeDefined();
    expect(row!.height).toBeGreaterThanOrEqual(56);
    expect(button!.height).toBeGreaterThanOrEqual(56);
    expect(Math.abs(button!.height - row!.height)).toBeLessThanOrEqual(1);
    expect(button!.x - card!.x).toBeGreaterThanOrEqual(16);
  }
  const approveInk = app.spanStyle("id:approval-option-approve >> text:批准发布")?.color ?? null;
  const badgeInk = app.spanStyle("id:approval-option-approve >> text:推荐")?.color ?? null;
  const holdInk = app.spanStyle("id:approval-option-hold >> text:暂缓")?.color ?? null;
  expect(approveInk).toBe(color.primaryForeground);
  expect(badgeInk).toBe(color.primaryForeground);
  expect(holdInk).toBe(color.foreground);
  const approveBg = app.viewStyle("id:approval-option-approve")?.backgroundColor ?? null;
  const holdBg = app.viewStyle("id:approval-option-hold")?.backgroundColor ?? null;
  expect(approveBg).not.toBeNull();
  expect(holdBg).toBeNull();
}, 180_000);

pixelTest("HEADLESS: 1280 cancelled approval card is neutral muted, not warning", async () => {
  const app = await openedHarness("cancelled");
  await app.waitFor("id:approval-card", { timeout: 60_000 });
  const card = app.layout("id:approval-card");
  const question = app.layout("id:approval-question");
  expect(card).toBeDefined();
  expect(question).toBeDefined();
  expect(question!.x - card!.x).toBeGreaterThanOrEqual(16);

  expect(app.texts()).toContain("已取消");
  // The question stays body-size and drops to muted ink in a terminal state.
  const qStyle = app.spanStyle("id:approval-question >> text:Release Keel 0.1.0 to production?");
  expect(qStyle?.fontSize).toBe(15);
  expect(qStyle?.lineHeight).toBe(24);
  expect(qStyle?.color).toBe(color.mutedForeground);

  // The cancelled row is a neutral caption row: 13px muted ink, never the
  // warning family (base: 12px and the whole question at 20px foreground).
  const cancelled = app.layout("id:approval-cancelled");
  const body = app.spanStyle("id:approval-cancelled >> text:审批已取消。");
  expect(cancelled).toBeDefined();
  expect(body?.fontSize).toBe(13);
  expect(body?.lineHeight).toBe(21);
  expect(body?.color).toBe(color.mutedForeground);
  expect(body?.color).not.toBe(color.warning);
  expect(cancelled!.x - card!.x).toBeGreaterThanOrEqual(16);
  expect(right(cancelled!)).toBeLessThanOrEqual(right(card!) - 16 + 1);
}, 120_000);

pixelTest("HEADLESS: 390 timed-out approval card keeps muted body and fits the column", async () => {
  const app = await openedHarness("timeout", 390, 844);
  await app.waitFor("id:approval-card", { timeout: 60_000 });
  const card = app.layout("id:approval-card");
  const question = app.layout("id:approval-question");
  const timedOut = app.layout("id:approval-timed-out");
  expect(card).toBeDefined();
  expect(question).toBeDefined();
  expect(timedOut).toBeDefined();
  expect(card!.x).toBeGreaterThanOrEqual(0);
  expect(right(card!)).toBeLessThanOrEqual(390 + 1);
  expect(card!.clipped).toBe(false);
  expect(question!.clipped).toBe(false);
  expect(question!.x - card!.x).toBeGreaterThanOrEqual(16);

  expect(app.texts()).toContain("已超时");
  const qStyle = app.spanStyle("id:approval-question >> text:Release Keel 0.1.0 to production?");
  expect(qStyle?.fontSize).toBe(15);
  expect(qStyle?.color).toBe(color.mutedForeground);
  // The warning family is the status mark, not the body sentence (base: the
  // body text was drawn in warning ink at 12px).
  const body = app.spanStyle("id:approval-timed-out >> text:已超时，选项不再可用。");
  expect(body?.fontSize).toBe(13);
  expect(body?.color).toBe(color.mutedForeground);
  expect(body?.color).not.toBe(color.warning);
  expect(timedOut!.x - card!.x).toBeGreaterThanOrEqual(16);
}, 120_000);

pixelTest("HEADLESS: 1280 expired approval card disables options and mutes the body", async () => {
  const app = await openedHarness("expired");
  await app.waitFor("id:approval-card", { timeout: 60_000 });
  const card = app.layout("id:approval-card");
  const question = app.layout("id:approval-question");
  expect(card).toBeDefined();
  expect(question).toBeDefined();
  expect(question!.x - card!.x).toBeGreaterThanOrEqual(16);
  expect(app.texts()).toContain("已超时");
  // Expired is an open but non-answerable state: the question drops to muted
  // body ink at 15px and every option is a disabled sg button.
  const qStyle = app.spanStyle("id:approval-question >> text:Release Keel 0.1.0 to production?");
  expect(qStyle?.fontSize).toBe(15);
  expect(qStyle?.color).toBe(color.mutedForeground);
  for (const optionId of ["approve", "hold"] as const) {
    const option = app.layout(`id:approval-option-${optionId}`);
    expect(option).toBeDefined();
    expect(option!.height).toBeGreaterThanOrEqual(56);
    expect(app.accessibility(`id:approval-option-${optionId}`)?.disabled).toBe(true);
  }
}, 120_000);

pixelTest("HEADLESS: batch question rows are divided by an sg Separator", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1280,
    height: 900,
    host: { params: { scenario: "partial" } },
  });
  await app.waitFor("id:approval-batch", { timeout: 30_000 });
  const q1 = app.layout("id:approval-question-q1");
  const q2 = app.layout("id:approval-question-q2");
  const separator = app.layout("id:approval-batch-separator-1");
  expect(q1).toBeDefined();
  expect(q2).toBeDefined();
  // Base rendered the rows with no divider at all.
  expect(separator).toBeDefined();
  expect(separator!.hidden).toBe(false);
  expect(separator!.clipped).toBe(false);
  expect(separator!.y).toBeGreaterThanOrEqual(bottom(q1!) - 1);
  expect(bottom(separator!)).toBeLessThanOrEqual(q2!.y + 1);
  const card = app.layout("id:approval-card");
  expect(card).toBeDefined();
  expect(q1!.x - card!.x).toBeGreaterThanOrEqual(16);
}, 120_000);
