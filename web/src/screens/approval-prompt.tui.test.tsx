import { expect, open, test } from "nsh/test";
import { typingResumeRetry } from "./messages";

test("TUI: prompt approval accepts free text and reaches answered state", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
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
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  expect(app.shows("id:approval-prompt-input >> nth=0")).toBe(true);
});

test("TUI: 审批输入 opens while the work-list icons settle", async () => {
  // Regression from #344: hiding or recreating the work rows while their icon
  // tickets settle lost this press. The row must stay present and pressable
  // while the list is still settling.
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
});

test("TUI: allowFreeText=false prompt does not render a text input", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 审批不可输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批不可输入");
  await app.waitFor("text:此请求不允许自由文本回答。");
  expect(app.shows("id:approval-prompt-input")).toBe(false);
  expect(app.texts().join(" ")).not.toContain("Enter 确认");
});

test("TUI: kind=prompt with allowFreeText=false still offers no text input", async () => {
  // The `prompt` kind is not itself a free-text grant: only the server's
  // boolean is (issue #313). A fallback like `allowFreeText || kind === "prompt"`
  // would wrongly draw the editor here.
  const app = await open("./approval-sensitive.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "prompt-no-text" } },
  });
  await app.waitFor("id:approval-sensitive-harness");
  await app.waitFor("text:此请求不允许自由文本回答。");
  expect(app.shows("id:approval-prompt-input")).toBe(false);
});

// Issue #307: masking is driven only by the server's `sensitive` marker. The
// TUI screenshot is the cell dump: a masked field draws bullets, a revealed
// field draws the value, and the answered chip never draws the answer body.
const SENSITIVE_VALUE = "sk-live-307-never-rendered";

/** The TUI screenshot (a `nsh-tui-cells` JSON document) as one string per row.
 * `app.texts()` deliberately excludes input values, so a masking assertion
 * MUST look at the cells the platform actually drew. */
async function screenshotText(app: Awaited<ReturnType<typeof open>>): Promise<string> {
  const bytes = await app.screenshot();
  const dump = JSON.parse(new TextDecoder().decode(bytes)) as {
    rows: Array<Array<{ symbol: string }>>;
  };
  return dump.rows.map((row) => row.map((cell) => cell.symbol).join("")).join("\n");
}

test("TUI: sensitive decision masks the free-text input", async () => {
  const app = await open("./approval-sensitive.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "sensitive" } },
  });
  await app.waitFor("id:approval-prompt-input");
  await app.waitFor("id:approval-sensitive-toggle");
  await app.type("id:approval-prompt-input", SENSITIVE_VALUE);
  // The native field holds the value; the drawn cells show bullets instead.
  expect(app.value("id:approval-prompt-input")).toBe(SENSITIVE_VALUE);
  const masked = await screenshotText(app);
  expect(masked).toContain("•");
  expect(masked).not.toContain(SENSITIVE_VALUE);
});

test("TUI: sensitive decision has an accessible show/hide toggle", async () => {
  const app = await open("./approval-sensitive.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "sensitive" } },
  });
  await app.waitFor("id:approval-prompt-input");
  await app.type("id:approval-prompt-input", SENSITIVE_VALUE);
  await app.press("label:显示输入");
  await app.waitFor("label:隐藏输入");
  expect(app.value("id:approval-prompt-input")).toBe(SENSITIVE_VALUE);
  // Revealed: the cells draw the value (the reader asked for it).
  expect(await screenshotText(app)).toContain(SENSITIVE_VALUE);
  await app.press("label:隐藏输入");
  await app.waitFor("label:显示输入");
  const hiddenAgain = await screenshotText(app);
  expect(hiddenAgain).toContain("•");
  expect(hiddenAgain).not.toContain(SENSITIVE_VALUE);
});

test("TUI: answered sensitive decision never echoes the value", async () => {
  const app = await open("./approval-sensitive.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "sensitive" } },
  });
  await app.waitFor("id:approval-prompt-input");
  await app.type("id:approval-prompt-input", SENSITIVE_VALUE);
  await app.press("id:approval-prompt-submit");
  await app.waitFor("text:已确认");
  await app.waitFor("id:approval-answered");
  expect(app.shows("id:approval-prompt-input")).toBe(false);
  expect(app.texts().join("\n")).not.toContain(SENSITIVE_VALUE);
  expect(await screenshotText(app)).not.toContain(SENSITIVE_VALUE);
});

test("TUI: a password-looking kind without the marker stays plain", async () => {
  const app = await open("./approval-sensitive.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "kind-password" } },
  });
  await app.waitFor("id:approval-prompt-input");
  // `kind=approval.password` is a name, not a masking signal.
  expect(app.shows("id:approval-sensitive-toggle")).toBe(false);
  expect(app.shows("label:显示输入")).toBe(false);
  await app.type("id:approval-prompt-input", "plain-note");
  expect(app.value("id:approval-prompt-input")).toBe("plain-note");
  // The plain field draws the typed value; nothing pretends to mask it.
  expect(await screenshotText(app)).toContain("plain-note");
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
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await pausedByTypingApp(app);
  // Moving focus to the composer blurs the approval input; the local typing
  // pause must not outlive the reader's attention.
  await app.type("id:composer-input", "继续");
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  expect(app.texts().some((text) => /^已暂停/.test(text))).toBe(false);
});

test("TUI: 审批卡片 unmount（返回会话列表）自愈——重开后倒计时已恢复", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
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
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] }, host: { params: { fixture: true } } });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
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
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureDecisionDelayMs: 600 } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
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
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureDecisionDelayMs: 600 } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 审批输入", { timeout: 30_000 });
  await app.press("label:打开会话 审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 10_000 });
  const typing = app.type("id:approval-prompt-input >> nth=0", "值班团队");
  await new Promise((resolve) => setTimeout(resolve, 50));
  // Leave while the pause write is still in flight. The card's cleanup must
  // wait for that write, then resume its own session.
  await app.press("label:返回会话列表");
  await typing;
  await app.waitFor("id:session-row-demo-approval-prompt", { timeout: 10_000 });
  // The pause write's settlement re-renders the list; a row can be present in
  // the projection yet not pressable for one frame. Retry the row's two
  // accessible handles instead of a coordinate press.
  for (let attempt = 0; attempt < 8 && !app.shows("id:approval-prompt-input"); attempt += 1) {
    try {
      await app.press("label:打开会话 审批输入");
    } catch {
      try {
        await app.press("id:session-row-demo-approval-prompt >> nth=0");
      } catch {
        /* the list is between projections; retry */
      }
    }
    await app.waitFor("id:approval-prompt-input", { timeout: 2_000 }).catch(() => {});
  }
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
