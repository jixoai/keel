// The app-background leg of the approval typing-pause self-healing. NSH's
// `setLifecycle` is headless-only today, so this case runs on the default
// (headless) test target; the TUI shard runs it too, sees the unsupported
// lifecycle API and exits without asserting (the TUI blur/unmount cases cover
// the same `resumeOnLeave` path).
import { expect, open, test } from "nsh/test";

test("HEADLESS: 应用进入后台恢复 typing pause 的倒计时", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  // The Bots roster shows sessions only under an expanded employee; this
  // approval case addresses the flat session list.
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  await app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓");
  await app.waitFor("id:approval-deadline-resume", { timeout: 10_000 });
  await app.waitFor("text:/已暂停 · 剩余 \\d+:\\d{2}/");
  try {
    await app.setLifecycle("background");
  } catch {
    // `--target tui` reports this API as headless-only.
    return;
  }
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  expect(app.texts().some((text) => /^已暂停/.test(text))).toBe(false);
  await app.setLifecycle("active");
});
