import { expect, open, test } from "nsh/test";

test("TUI: prompt approval accepts free text and reaches answered state", async () => {
  const app = await open("../../App.tsx", {
    host: { params: { fixture: true } },
  });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  expect(app.shows("id:approval-prompt-input >> nth=0")).toBe(true);
  expect(app.enabled("id:approval-prompt-submit >> nth=0")).toBe(false);
  await app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓发布窗口");
  expect(app.enabled("id:approval-prompt-submit >> nth=0")).toBe(true);
  await app.press("id:approval-prompt-submit >> nth=0");
  await app.waitFor("text:已确认", { timeout: 10_000 });
});

test("TUI: sensitive prompt approval uses masked input", async () => {
  const app = await open("../../App.tsx", {
    host: { params: { fixture: true } },
  });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input >> nth=1", { timeout: 10_000 });
  await app.type("id:approval-prompt-input >> nth=1", "super-secret");
  // A masked native input must never expose the entered secret in the TUI tree.
  expect(app.texts()).not.toContain("super-secret");
});
