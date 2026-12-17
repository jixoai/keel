// Headless pixel geometry for the approval decision board (DESIGN-LANGUAGE-V2 §4.3).
//
// The TUI lays out terminal cells and the branch's own coverage note says it
// does not certify pixel sizes: a 32px cell row cannot prove a 56px decision
// action. Registration is target-driven (#207's pattern), so these cases run
// headless, where `layout()` reports real pixels, and report as skipped on the
// terminal grid rather than failing there or passing vacuously.
//
//   cd web && nsh test src/screens/approval-layout.test.tsx
import { expect, open, test } from "nsh/test";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;

async function checkApprovalLayout(width: number, height: number) {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width,
    height,
    host: { params: { fixture: true } },
  });
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("text:需要你的确认");

  const viewport = app.layout("id:conversation-viewport");
  expect(viewport).toBeDefined();

  for (const optionId of ["approve", "hold", "notify"] as const) {
    const row = app.layout(`id:approval-option-${optionId}-row`);
    const button = app.layout(`id:approval-option-${optionId}`);
    expect(row).toBeDefined();
    expect(button).toBeDefined();
    expect(row!.height).toBeGreaterThanOrEqual(56);
    expect(button!.height).toBeGreaterThanOrEqual(56);
    expect(Math.abs(button!.height - row!.height)).toBeLessThanOrEqual(1);
    expect(row!.hidden).toBe(false);
    expect(button!.hidden).toBe(false);
    expect(row!.clipped).toBe(false);
    expect(button!.clipped).toBe(false);

    for (const box of [row!, button!]) {
      expect(box.x).toBeGreaterThanOrEqual(viewport!.x - 1);
      expect(box.y).toBeGreaterThanOrEqual(viewport!.y - 1);
      expect(right(box)).toBeLessThanOrEqual(viewport!.x + viewport!.width + 1);
      expect(bottom(box)).toBeLessThanOrEqual(viewport!.y + viewport!.height + 1);
    }
  }
}

pixelTest("HEADLESS: desktop approval actions have 56px rows inside the conversation viewport", async () => {
  await checkApprovalLayout(1280, 900);
});

pixelTest("HEADLESS: phone approval actions have 56px rows without clipping", async () => {
  await checkApprovalLayout(390, 844);
});
