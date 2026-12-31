// Slice C acceptance for the approval card, the model picker and the context
// surface (issue #604 / change keel-ai-elements-adoption). This slice adopts
// nothing from the pinned sg AI kit: the components are evaluated in
// `openspec/changes/archive/2026-12-25-keel-ai-elements-adoption/slice-c-evaluation.md` and it
// records "keep unchanged" until an upstream capability lands. These cases pin
// that decision so a later edit cannot quietly swap in sg `Confirmation`
// /`AskCard`/`Questionnaire`/`ModelSelector` or fabricate a context ring.
import { expect, open, test } from "nsh/test";

const openApp = async (locale: "zh-CN" | "en" = "zh-CN", params: Record<string, unknown> = {}) => {
  const app = await open("../../App.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width: 1440,
    host: { params: { fixture: true, ...params } },
  });
  await app.waitFor("id:work-mode-sessions", { timeout: 30_000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list", { timeout: 30_000 });
  return app;
};

const openSession = async (app: Awaited<ReturnType<typeof open>>, title: string) => {
  await app.waitFor(`label:打开会话 ${title}`, { timeout: 30_000 });
  await app.press(`label:打开会话 ${title}`);
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
};

const openedHarness = (scenario: string, locale: "zh-CN" | "en" = "zh-CN") =>
  open("./approval-conversation.harness.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    width: 1200,
    host: { params: { scenario } },
  });

/** Every role and accessible name in one accessibility subtree. */
interface AccessibilityEntry {
  role?: string | null;
  label?: string | null;
  children?: unknown[];
}
function walkAccessibility(
  node: AccessibilityEntry | null,
  out: Array<{ role?: string | null; label?: string | null }> = [],
): Array<{ role?: string | null; label?: string | null }> {
  if (!node) return out;
  out.push({ role: node.role, label: node.label });
  for (const child of (node.children ?? []) as AccessibilityEntry[]) walkAccessibility(child, out);
  return out;
}

test("TUI: 审批卡保留 Keel 协议状态机，不替换为 sg Confirmation/AskCard/Questionnaire", async () => {
  // Open prompt: the real session fixture through Conversation -> ApprovalCard.
  const app = await openApp();
  await openSession(app, "审批输入");
  await app.waitFor("id:approval-prompt-input", { timeout: 15_000 });
  await app.waitFor("id:approval-deadline-pause", { timeout: 15_000 });
  expect(app.shows("id:approval-card")).toBe(true);
  // No sg Confirmation / AskCard / Questionnaire chrome is mounted in its place.
  expect(app.shows("id:ai-confirm-approve")).toBe(false);
  expect(app.shows("id:ai-confirm-deny")).toBe(false);
  expect(app.shows("label:Needs your decision")).toBe(false);
  expect(app.shows("text:需要你的确认")).toBe(true);

  // Typing pauses the server countdown, and the pause badge/control flip.
  await app.type("id:approval-prompt-input >> nth=0", "值班团队已知晓");
  await app.waitFor("id:approval-deadline-resume", { timeout: 15_000 });
  await app.waitFor("text:/已暂停 · 剩余 \\d+:\\d{2}/");

  // Explicit pause/resume keeps the same card and its protocol controls.
  await app.press("id:approval-deadline-resume");
  await app.waitFor("id:approval-deadline-pause", { timeout: 15_000 });
  await app.press("id:approval-deadline-pause");
  await app.waitFor("id:approval-deadline-resume", { timeout: 15_000 });

  // The multi-question card keeps independent locking, the remaining badge,
  // per-question skip and per-question test ids; its choices are action
  // buttons, not Questionnaire radio/checkbox cards.
  const batch = await open("./approval-batch.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "partial" } },
  });
  await batch.waitFor("id:approval-batch", { timeout: 15_000 });
  await batch.waitFor("text:状态：open · 剩余 1");
  expect(batch.shows("id:approval-answer-q1")).toBe(true);
  expect(batch.shows("id:approval-question-q2-option-eu")).toBe(true);
  expect(batch.shows("id:approval-question-q2-skip")).toBe(true);
  expect(batch.shows("text:共 2 题 · 剩余 1 题")).toBe(true);
  const batchRoles = walkAccessibility(batch.accessibility("id:approval-batch"));
  expect(batchRoles.some((entry) => entry.role === "radio" || entry.role === "checkbox")).toBe(false);

  // Timeout, cancelled, readonly and conflict stay Keel protocol states (the
  // last one comes from a real 409 through KeelHttp in the harness).
  for (const [scenario, id, text] of [
    ["timeout", "id:approval-timed-out", "已超时"],
    ["cancelled", "id:approval-cancelled", "审批已取消"],
    ["readonly", "id:approval-readonly", "审批只读"],
  ] as const) {
    const state = await openedHarness(scenario);
    await state.waitFor(id, { timeout: 15_000 });
    expect(state.texts().join(" ")).toContain(text);
  }
  const conflict = await openedHarness("conflict");
  await conflict.waitFor("id:approval-card", { timeout: 15_000 });
  await conflict.press("id:approval-option-approve");
  await conflict.waitFor("id:approval-conflict", { timeout: 10_000 });
  expect(conflict.texts().join(" ")).toContain("该审批已在其他窗口处理");
  expect(conflict.shows("label:Needs your decision")).toBe(false);
}, 120_000);

test("TUI: 已答回执保留服务端审批人与不可撤销事实，不降级为 AskCard 记录卡", async () => {
  const answered = await openedHarness("answered");
  await answered.waitFor("id:approval-answered-note", { timeout: 20_000 });
  expect(answered.shows("id:approval-answered")).toBe(true);
  expect(answered.shows("id:approval-answered-status")).toBe(true);
  expect(answered.texts().find((text) => text.includes("李娜")) ?? "").toContain("由 李娜 于");
  // The receipt is not a pressable option row (AskCard renders pressable
  // option buttons even as a record).
  expect(answered.accessibility("id:approval-answered")?.role ?? null).not.toBe("button");

  const noFacts = await openedHarness("answered-no-facts");
  await noFacts.waitFor("id:approval-answered-note", { timeout: 20_000 });
  expect(noFacts.texts().join("\n")).toContain("此决定不可撤销");
  expect(noFacts.texts().join("\n")).not.toContain("由 ");
}, 120_000);

test("TUI: 模型选择器保留会话/租户/重置/空态/错误态/切换确认，不替换为 sg ModelSelector", async () => {
  const app = await openApp();
  await openSession(app, "并行工具检查");
  await app.press("id:composer-model-chip");
  await app.waitFor("id:session-model-picker", { timeout: 15_000 });

  // Session vs tenant read-only comparison, facts and reset state.
  expect(app.shows("text:本会话当前")).toBe(true);
  expect(app.shows("text:未选择 · 使用租户默认")).toBe(true);
  expect(app.shows("text:租户默认")).toBe(true);
  expect(app.shows("text:只读")).toBe(true);
  expect(app.enabled("label:恢复默认")).toBe(false);
  // No sg ModelSelector popup (its rows are role=menuitem and trigger label Model).
  const dialogEntries = walkAccessibility(app.accessibility("id:session-model-picker"));
  expect(dialogEntries.some((entry) => entry.role === "menuitem")).toBe(false);
  expect(dialogEntries.some((entry) => entry.label === "Model")).toBe(false);

  // Choosing a session model marks the session current and enables reset;
  // resetting returns to the tenant default in force.
  await app.press("label:选择模型 DeepSeek V4.1 Flash >> nth=0");
  await app.waitFor("text:本会话使用中", { timeout: 15_000 });
  expect(app.enabled("label:恢复默认")).toBe(true);
  await app.press("label:恢复默认");
  await app.waitFor("text:未选择 · 使用租户默认", { timeout: 15_000 });
  expect(app.enabled("label:恢复默认")).toBe(false);
  await app.keyboard.press("escape");
  await app.waitFor("id:session-model-picker", { state: "gone", timeout: 10_000 });

  // Registry unavailable: a truthful note and no fake model list.
  const error = await openApp("zh-CN", { fixtureRegistryUnavailable: true });
  await openSession(error, "并行工具检查");
  await error.press("id:composer-model-chip");
  await error.waitFor("id:model-registry-note", { timeout: 15_000 });
  expect(error.shows("text:真实模型暂不可用")).toBe(true);
  expect(error.shows("label:选择模型 DeepSeek V4.1 Flash")).toBe(false);

  // Empty registry: the empty state and its settings action, no rows.
  const empty = await openApp("zh-CN", { fixtureEmptyProviders: true });
  await openSession(empty, "并行工具检查");
  await empty.press("id:composer-model-chip");
  await empty.waitFor("id:model-picker-empty", { timeout: 15_000 });
  expect(empty.shows("text:没有可执行的 Provider")).toBe(true);
  expect(empty.shows("id:model-picker-empty-action")).toBe(true);
  expect(empty.shows("label:选择模型 DeepSeek V4.1 Flash")).toBe(false);

  // Surface switch: choosing a realtime model opens the confirmation card and
  // never applies it to the open session.
  const swap = await openApp("zh-CN", { fixtureSurfaceSwitchModel: true });
  await openSession(swap, "并行工具检查");
  await swap.press("id:composer-model-chip");
  await swap.waitFor("id:session-model-picker", { timeout: 15_000 });
  await swap.press("label:选择模型 Fixture Realtime");
  await swap.waitFor("id:surface-switch-confirm", { timeout: 15_000 });
  expect(swap.shows("text:需要新建会话")).toBe(true);
  expect(swap.shows("label:新建会话并应用")).toBe(true);
}, 180_000);

test("TUI: 上下文环不在状态栏；上下文容量在对话框内来自真实数据（#745）", async () => {
  const app = await openApp();
  await openSession(app, "并行工具检查");

  // The status pane keeps its summed per-run usage fact only, never a
  // used/window context ratio (change keel-ai-elements-adoption); the context
  // capacity readout lives in the composer dock (#745).
  await app.press("label:展开右侧状态栏");
  await app.waitFor("id:session-status-pane", { timeout: 15_000 });
  const paneText = app.texts("id:session-status-pane").join("\n");
  expect(paneText).toContain("用量");
  expect(paneText).toContain("输入 2.2k · 输出 268");
  expect(paneText).not.toMatch(/上下文|Context window|Context usage/);

  // The composer dock readout joins the run's context.tokens with the model's
  // contextWindow: honest numbers, not a fabricated ring.
  await app.waitFor("id:composer-context-value", { timeout: 15_000 });
  expect(app.texts().join("\n")).toContain("2.5k / 128k");
  expect(app.shows("id:composer-context-meter")).toBe(true);
  // No sg ContextRing popover trigger is mounted anywhere in the app shell.
  const shell = walkAccessibility(app.accessibility());
  const contextEntries = shell.filter((entry) => /^(Context window|Context usage)\b|Context window \\d+%/.test(entry.label ?? ""));
  expect(contextEntries).toEqual([]);
  expect(app.shows("id:context-ring")).toBe(false);
  expect(app.shows("id:context-usage")).toBe(false);
}, 120_000);
