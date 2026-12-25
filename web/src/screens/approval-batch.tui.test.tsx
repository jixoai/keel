import { expect, open, test } from "nsh/test";

test("TUI: batch card shows a locked skipped question and settles on the last answer", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "partial" } },
  });
  await app.waitFor("id:approval-batch");
  await app.waitFor("text:状态：open · 剩余 1");
  // q1 is locked as skipped: its answer is visible and its controls are gone.
  await app.waitFor("id:approval-answer-q1");
  expect(app.texts().join(" ")).toContain("已跳过");
  expect(app.shows("id:approval-question-q1-option-prod")).toBe(false);
  expect(app.shows("id:approval-question-q1-skip")).toBe(false);
  // q2 remains answerable and locks when answered; the last lock settles it.
  await app.waitFor("id:approval-question-q2-option-eu");
  await app.press("id:approval-question-q2-option-eu");
  await app.waitFor("text:状态：answered · 剩余 0");
  await app.waitFor("text:已确认");
  await app.waitFor("text:/发布环境？：跳过；目标区域？：EU/");
});

test("TUI: a batch question can be skipped to settle the decision", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "skip" } },
  });
  await app.waitFor("id:approval-batch");
  await app.waitFor("id:approval-question-q1-skip");
  expect(app.shows("id:approval-question-q2-option-eu")).toBe(false);
  await app.press("id:approval-question-q1-skip");
  await app.waitFor("text:状态：answered · 剩余 0");
  await app.waitFor("text:/发布环境？：跳过；目标区域？：EU/");
  expect(app.texts().join(" ")).toContain("发布环境？：跳过");
});

test("TUI: a single decision offers the skip control and renders skipped honestly", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "single" } },
  });
  await app.waitFor("id:approval-skip");
  await app.press("id:approval-skip");
  await app.waitFor("text:状态：answered · 剩余 0");
  await app.waitFor("text:/已跳过 · 已记录你的选择/");
});

test("TUI: approval loading state shows the submitting spinner", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "submitting" } },
  });
  await app.waitFor("id:approval-submitting");
  expect(app.texts().join(" ")).toContain("提交中…");
  expect(app.enabled("id:approval-question-q2-option-eu")).toBe(false);
});

test("TUI: approval permission state explains read-only and hides no options", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "readonly" } },
  });
  await app.waitFor("id:approval-readonly");
  expect(app.texts().join(" ")).toContain("审批只读");
  expect(app.shows("id:approval-question-q2-option-eu")).toBe(true);
  expect(app.enabled("id:approval-question-q2-option-eu")).toBe(false);
});

test("TUI: approval error state shows the timeout and locks the choices", async () => {
  const app = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "timeout" } },
  });
  await app.waitFor("id:approval-timed-out");
  expect(app.texts().join(" ")).toContain("已超时");
  expect(app.texts().join(" ")).toContain("选项不再可用");
  expect(app.shows("id:approval-question-q1-option-prod")).toBe(false);
});
