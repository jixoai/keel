import { expect, open, test } from "nsh/test";
import { typingResumeRetry } from "./messages";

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

async function pausedByTypingApp(app: Awaited<ReturnType<typeof open>>) {
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  await app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓");
  await app.waitFor("id:approval-deadline-resume", { timeout: 10_000 });
  await app.waitFor("text:/已暂停 · 剩余 \\d+:\\d{2}/");
}

test("TUI: 审批输入 blur 自愈——typing pause 的倒计时恢复", async () => {
  const app = await open("../../App.tsx", { host: { params: { fixture: true } } });
  await pausedByTypingApp(app);
  // Moving focus to the composer blurs the approval input; the local typing
  // pause must not outlive the reader's attention.
  await app.type("id:composer-input", "继续");
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  expect(app.texts().some((text) => /^已暂停/.test(text))).toBe(false);
});

test("TUI: 审批卡片 unmount（返回会话列表）自愈——重开后倒计时已恢复", async () => {
  const app = await open("../../App.tsx", { host: { params: { fixture: true } } });
  await pausedByTypingApp(app);
  // Leave the conversation: the card unmounts while its decision is still open.
  await app.press("label:返回会话列表");
  await app.waitFor("label:打开会话 审批输入", { timeout: 10_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  // The old session's resume ran on unmount; the remounted card is running.
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  expect(app.texts().some((text) => /^已暂停/.test(text))).toBe(false);
});

test("TUI: 显式暂停不会被 blur 自动恢复", async () => {
  const app = await open("../../App.tsx", { host: { params: { fixture: true } } });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  await app.press("id:approval-deadline-pause");
  await app.waitFor("id:approval-deadline-resume", { timeout: 10_000 });
  await app.type("id:composer-input", "x");
  await new Promise((resolve) => setTimeout(resolve, 500));
  expect(app.shows("id:approval-deadline-resume")).toBe(true);
  expect(app.texts().some((text) => /^已暂停/.test(text))).toBe(true);
});

test("TUI: typing pause 的 resume 在另一 adjustment 进行中时等它结束后重试", async () => {
  const app = await open("../../App.tsx", {
    host: { params: { fixture: true, fixtureDecisionDelayMs: 600 } },
  });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  // Type and blur at once: the pause write is still in flight when the input
  // loses focus, so the resume must be remembered and retried after it settles.
  const typing = app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓");
  await new Promise((resolve) => setTimeout(resolve, 50));
  await app.type("id:composer-input", "x");
  await typing;
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
});

test("TUI: unmount 时 pause 仍在进行——结算后恢复该会话的倒计时", async () => {
  const app = await open("../../App.tsx", {
    host: { params: { fixture: true, fixtureDecisionDelayMs: 600 } },
  });
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  const typing = app.type("id:approval-prompt-input >> nth=0", "值班团队");
  await new Promise((resolve) => setTimeout(resolve, 50));
  // Leave while the pause write is still in flight. The card's cleanup must
  // wait for that write, then resume its own session.
  await app.press("label:返回会话列表");
  await typing;
  await app.waitFor("label:打开会话 审批输入", { timeout: 10_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  expect(app.texts().some((text) => /^已暂停/.test(text))).toBe(false);
});

test("TUI: unmount resume retry 每次重查 pausedByTyping/open（不重复 resume、不对已结算发 409）", () => {
  // Still paused, open and idle: send the resume.
  expect(typingResumeRetry({ pausedByTyping: true, open: true, adjusting: false })).toBe("resume");
  // Another countdown write is in flight: wait for it to settle.
  expect(typingResumeRetry({ pausedByTyping: true, open: true, adjusting: true })).toBe("wait");
  // A blur/background resume was accepted in the window: stop, no duplicate.
  expect(typingResumeRetry({ pausedByTyping: false, open: true, adjusting: false })).toBe("stop");
  // The decision settled in the window (answer/timeout/cancel): stop, no 409.
  expect(typingResumeRetry({ pausedByTyping: true, open: false, adjusting: false })).toBe("stop");
  expect(typingResumeRetry({ pausedByTyping: true, open: false, adjusting: true })).toBe("stop");
});
