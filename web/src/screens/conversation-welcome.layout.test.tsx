// Headless/web geometry and prefill semantics for the Editorial Workshop welcome rows.
import { expect, open, test } from "nsh/test";

const suggestions = [
  "先问我几句，再帮我梳理今天的优先事项",
  "把这段材料整理成清晰的行动项",
  "帮我检查一项工作，并说明结果依据",
];

test("HEADLESS: welcome suggestions are 56px rows and only prefill the composer", async () => {
  const app = await open("./conversation-welcome.harness.tsx", { width: 390, height: 844 });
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

  await app.press("id:conversation-welcome-suggestion-1");
  await app.waitFor(`text:已填入：${suggestions[0]}`);
  expect(app.texts()).not.toContain("发送中");
});
