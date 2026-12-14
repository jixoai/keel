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
  // Issue #299: typing must stop the server countdown. The first edit sends
  // `pause`, so the control flips to 继续倒计时 and the badge says 已暂停.
  await app.waitFor("id:approval-deadline-resume", { timeout: 10_000 });
  await app.waitFor("text:/已暂停 · 剩余 \\d+:\\d{2}/");
  expect(app.enabled("id:approval-prompt-submit >> nth=0")).toBe(true);
  await app.press("id:approval-prompt-submit >> nth=0");
  await app.waitFor("text:已确认", { timeout: 10_000 });
  await app.waitFor("text:/值班团队已知晓发布窗口/", { timeout: 10_000 });
});

test("TUI: approval.prompt accepts ordinary free-text input", async () => {
  const app = await open("../../App.tsx", {
    host: { params: { fixture: true } },
  });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  expect(app.shows("id:approval-prompt-input >> nth=0")).toBe(true);
});

test("TUI: allowFreeText=false prompt does not render a text input", async () => {
  const app = await open("../../App.tsx", { host: { params: { fixture: true } } });
  await app.waitFor("label:打开会话 审批不可输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批不可输入");
  await app.waitFor("text:此请求不允许自由文本回答。");
  expect(app.shows("id:approval-prompt-input")).toBe(false);
  expect(app.texts().join(" ")).not.toContain("Enter 确认");
});
