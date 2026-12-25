// Headless pixel geometry and prefill semantics for the Editorial Workshop welcome rows.
//
// The TUI lays out terminal cells (a suggestion row measures one cell line,
// 16px here) and cannot certify the 56px row, so registration is target-driven
// (#207's pattern): these cases run headless, where `layout()` reports real
// pixels, and report as skipped on the terminal grid rather than failing there
// or passing vacuously. The prefill semantics are exercised by the same case on
// the target that runs it.
//
//   cd web && nsh test src/screens/conversation-welcome.layout.test.tsx
import { expect, open, test } from "nsh/test";
import { probeNativeTarget } from "./native-target";

const target = await probeNativeTarget();
/** `test` on a pixel-reporting target, `test.skip` on the terminal grid. */
const pixelTest = target.idiom === "terminal" ? test.skip : test;

const suggestions = [
  "先问我几句，再帮我梳理今天的优先事项",
  "把这段材料整理成清晰的行动项",
  "帮我检查一项工作，并说明结果依据",
];

pixelTest("HEADLESS: welcome suggestions are 56px rows and only prefill the composer", async () => {
  // Pin the interface language: the suggestions and their prefill labels are
  // keyed (`welcome.suggestion*`), so the machine locale must not change the
  // expected copy. The English copy is exercised by the layout/evidence run.
  const app = await open("./conversation-welcome.harness.tsx", {
    width: 390,
    height: 844,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
  });
  await app.waitFor("id:conversation-welcome");

  for (let index = 0; index < suggestions.length; index += 1) {
    const row = app.layout(`id:conversation-welcome-suggestion-${index + 1}`);
    expect(row).toBeDefined();
    expect(row!.height).toBeGreaterThanOrEqual(56);
    expect(row!.hidden).toBe(false);
    expect(row!.clipped).toBe(false);
    expect(row!.x).toBeGreaterThanOrEqual(0);
    expect(row!.x + row!.width).toBeLessThanOrEqual(391);
  }

  // Owner #604: the rows are the pinned sg `Suggestion` in its `rows` layout;
  // each row's accessible name is the suggestion text (sg's option label), and
  // the testID stays `conversation-welcome-suggestion-N` on the sg row.
  expect(app.accessibility("id:conversation-welcome-suggestion-1")?.name).toBe(suggestions[0]);
  expect(app.accessibility("id:conversation-welcome-suggestion-2")?.role).toBe("button");
  expect(app.accessibility("id:conversation-welcome-suggestion-3")?.role).toBe("button");

  await app.press("id:conversation-welcome-suggestion-1");
  await app.waitFor(`text:已填入：${suggestions[0]}`);
  expect(app.texts()).not.toContain("发送中");
});
