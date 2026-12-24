// English-locale walk of the Slice 2 surfaces: the conversation transcript
// (tool work, run summary, timestamps), the approval board and the session
// model picker. Fixture user content stays Chinese by design; the assertions
// below only address product chrome, so an English interface cannot quietly
// fall back to the hard-coded Chinese labels.
import { expect, open, test } from "nsh/test";

const openEnglish = async () => {
  const app = await open("../../App.tsx", {
    locale: "en",
    localeSettings: { languages: ["en"] },
    width: 1200,
    host: { params: { fixture: true } },
  });
  // Work's default Bots roster only renders an expanded employee's sessions;
  // these tests address the flat session list, which is the Sessions mode.
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  return app;
};

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

/** Approval states through the real Conversation component (not a card-only
 * harness): the store's decision feeds the production render path. */
const openApprovalState = (scenario: string) =>
  open("./approval-conversation.harness.tsx", {
    locale: "en",
    localeSettings: { languages: ["en"] },
    width: 1200,
    host: { params: { scenario } },
  });

test("TUI: English conversation chrome — tool group, summary and timestamps", async () => {
  const app = await openEnglish();
  await app.waitFor("label:Open session 并行工具检查", { timeout: 30_000 });
  await app.press("label:Open session 并行工具检查");
  await app.waitFor("text:/3 tools, 1 failed/", { timeout: 15_000 });
  const screen = screenOf(app);
  expect(screen).not.toContain("个工具");
  expect(screen).not.toContain("工作中");
  // Run summary and turn times follow the interface language.
  expect(screen).toMatch(/Completed ·/);
  expect(screen).toMatch(/Just now|min ago/);

  // The tool group and family handles are English accessible names; the result
  // body's headings are localized too.
  await app.press("label:Tool call group");
  await app.waitFor("label:Tool family: Explore", { timeout: 10_000 });
  await app.press("label:Tool family: Explore");
  // sg Tool rows paint their status word from statusLabels: English chrome
  // never falls back to the sg default or to the Chinese word.
  await app.waitFor("text:Done", { timeout: 10_000 });
  const familyScreen = screenOf(app);
  expect(familyScreen).toContain("Done");
  expect(familyScreen).toContain("Failed");
  expect(familyScreen).not.toContain("完成");
  expect(familyScreen).not.toContain("失败");
  await app.waitFor("label:Tool health.check >> nth=0", { timeout: 10_000 });
  await app.press("label:Tool health.check >> nth=0");
  await app.waitFor("text:Result", { timeout: 10_000 });
  expect(app.texts()).toContain("Arguments");
  expect(app.texts()).not.toContain("参数");
  // sg CodeBlock copy buttons take the localized labels.
  expect(app.shows("label:Copy")).toBe(true);
  expect(app.shows("label:复制")).toBe(false);
});

test("TUI: English approval board — state title, countdown and actions", async () => {
  const app = await openEnglish();
  await app.waitFor("label:Open session 发布审批", { timeout: 30_000 });
  await app.press("label:Open session 发布审批");
  await app.waitFor("id:approval-card", { timeout: 15_000 });
  await app.waitFor("text:Needs your confirmation");
  const screen = screenOf(app);
  expect(screen).not.toContain("需要你的确认");
  expect(screen).toContain("Pause countdown");
  expect(screen).toContain("Recommended");
  expect(screen).toContain("left");
  // The choices are fixture content; the action chrome is the product's.
  expect(app.shows("id:approval-option-approve")).toBe(true);
  expect(screen).not.toContain("暂停倒计时");
});

test("TUI: English model picker — chip a11y, current/tenant facts, reset", async () => {
  const app = await openEnglish();
  await app.waitFor("label:Open session 并行工具检查", { timeout: 30_000 });
  await app.press("label:Open session 并行工具检查");
  await app.waitFor("label:Session model: DeepSeek V4.1 Flash · High", { timeout: 15_000 });
  await app.press("label:Session model: DeepSeek V4.1 Flash · High");
  await app.waitFor("text:This session", { timeout: 10_000 });
  const screen = screenOf(app);
  expect(screen).toContain("Tenant default");
  expect(screen).toContain("Reset to default");
  expect(screen).toContain("Reasoning");
  expect(screen).toContain("Not selected · using tenant default");
  expect(screen).not.toContain("本会话当前");
  expect(screen).not.toContain("恢复默认");
  expect(app.shows("label:Choose model DeepSeek V4.1 Flash")).toBe(true);
});

test("TUI: English failure banner keeps summary, detail and retry", async () => {
  const app = await openEnglish();
  await app.waitFor("label:Open session 生成发布说明", { timeout: 30_000 });
  await app.press("label:Open session 生成发布说明");
  await app.waitFor("text:This run failed", { timeout: 15_000 });
  expect(screenOf(app)).toContain("The model service is rate-limited; retry in about 30s.");
  expect(screenOf(app)).not.toContain("这次运行失败了");
  await app.press("label:Turn failed >> label:Details");
  await app.waitFor("text:/upstream 429/");
  expect(app.shows("label:Retry this turn")).toBe(true);
});

test("TUI: English approval states through Conversation — timeout, read-only, submitting", async () => {
  const timedOut = await openApprovalState("timeout");
  await timedOut.waitFor("id:approval-timed-out", { timeout: 15_000 });
  const timedOutScreen = screenOf(timedOut);
  expect(timedOutScreen).toContain("Timed out; the options are no longer available.");
  expect(timedOutScreen).toContain("Timed out");
  expect(timedOutScreen).not.toContain("已超时");

  const readOnly = await openApprovalState("readonly");
  await readOnly.waitFor("id:approval-readonly", { timeout: 15_000 });
  const readOnlyScreen = screenOf(readOnly);
  expect(readOnlyScreen).toContain("Approval is read-only");
  expect(readOnlyScreen).toContain("This session is frozen or read-only, so answers cannot be submitted here.");
  expect(readOnly.shows("id:approval-option-approve")).toBe(true);
  expect(readOnlyScreen).not.toContain("审批只读");

  const submitting = await openApprovalState("submitting");
  await submitting.waitFor("id:approval-card", { timeout: 15_000 });
  await submitting.press("id:approval-option-approve");
  await submitting.waitFor("id:approval-submitting", { timeout: 10_000 });
  const submittingScreen = screenOf(submitting);
  expect(submittingScreen).toContain("Submitting…");
  expect(submittingScreen).not.toContain("提交中");
});

test("TUI: English command palette rows and empty search", async () => {
  const app = await openEnglish();
  await app.waitFor("id:work-mode-tabs", { timeout: 30_000 });
  await app.keyboard.press("mod+k");
  await app.waitFor("id:command-palette", { timeout: 10_000 });
  // sg's Command list is a 320pt native viewport (the old kit stretched it to
  // the window); rows past the fold are reached by query, as a palette is used.
  await app.type("id:command-palette", "settings");
  await app.waitFor("text:Open settings", { timeout: 10_000 });
  expect(screenOf(app)).not.toContain("打开设置");
  // English keywords, not just visible labels: "appearance" only exists in the
  // settings row's keywords.
  await app.clear("id:command-palette");
  await app.type("id:command-palette", "appearance");
  await app.waitFor("text:Open settings");
  await app.clear("id:command-palette");
  await app.type("id:command-palette", "automation");
  await app.waitFor("text:Open the task queue");
  await app.clear("id:command-palette");
  await app.type("id:command-palette", "plugin");
  await app.waitFor("text:Open the plugins page");
  await app.clear("id:command-palette");
  await app.type("id:command-palette", "zzzz-no-match");
  await app.waitFor("text:No matching command");
  expect(screenOf(app)).not.toContain("没有匹配的命令");
});
