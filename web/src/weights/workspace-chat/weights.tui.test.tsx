// TUI gate for the workspace-chat Weight state rendering (issue #717).
//
// Each case mounts the production Weight in one state declared by its machine
// (see weights.harness.tsx) and asserts the visible face of that state. The
// negative control proves the assertions can fail: a state assertion against
// the wrong selector throws.
import { expect, open, test } from "nsh/test";

const openWeight = (weight: string, state: string, locale: "zh-CN" | "en" = "zh-CN", width?: number) =>
  open("./weights.harness.tsx", {
    locale,
    localeSettings: { languages: [locale] },
    ...(width ? { width } : {}),
    host: { params: { weight, state } },
  });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

test("TUI: negative control — a missing selector makes the case fail", async () => {
  const app = await openWeight("message-markdown", "settled");
  await app.waitFor("id:weights-harness");
  expect(app.shows("id:does-not-exist")).toBe(false);
  let threw = false;
  try {
    await app.waitFor("id:does-not-exist", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
}, 60_000);

test("TUI: MessageResponse — streaming vs settled", async () => {
  const streaming = await openWeight("message-markdown", "streaming");
  await streaming.waitFor("id:weights-harness");
  expect(screenOf(streaming)).toContain("发布检查清单");
  const settled = await openWeight("message-markdown", "settled");
  await settled.waitFor("id:weights-harness");
  expect(screenOf(settled)).toContain("签名");
});

// Issue #743: the conversation Markdown body aligns to the standard body scale
// (typeScale.base 15px / 24px leading) instead of the 17px prose role. The
// span style is read off the production Weight in both streaming and settled
// states; the pure helper is pinned in per-weight.machine.test.ts.
test("TUI: MessageResponse body uses the 15px standard body scale (issue #743)", async () => {
  for (const state of ["settled", "streaming"] as const) {
    const app = await openWeight("message-markdown", state);
    await app.waitFor("id:weights-harness");
    const body = app.spanStyle("text:构建");
    expect(`${state}:${body?.fontSize}`).toBe(`${state}:15`);
    expect(`${state}:${body?.lineHeight}`).toBe(`${state}:24`);
  }
});

// Issue #743 kept the heading/table/code style block byte-identical to base:
// measure the rendered heading, inline code and fenced code ranks off the
// production renderer too, so the spec delta's "Other Markdown block ranks keep
// their existing scale" rows are actually asserted, not just implied by the
// token mapping.
test("TUI: MessageResponse keeps heading, table and code ranks (issue #743)", async () => {
  const text = [
    "## 发布检查",
    "",
    "正文 `inline` 说明。",
    "",
    "```ts",
    "const ready = true;",
    "```",
    "",
    "| 项目 | 状态 |",
    "|---|---|",
    "| 构建 | 通过 |",
  ].join("\n");
  const app = await open("../../screens/message-markdown.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "response", text } },
  });
  await app.waitFor("text:/发布检查/");
  const heading = app.spanStyle("text:发布检查");
  const paragraph = app.spanStyle("text:/正文/");
  const inline = app.spanStyle("text:inline");
  const fenced = app.spanStyle("text:/const ready/");
  const cell = app.spanStyle("text:构建");
  expect(`${heading?.fontSize}/${heading?.lineHeight}`).toBe("20/24");
  expect(`${paragraph?.fontSize}/${paragraph?.lineHeight}`).toBe("15/24");
  expect(`${inline?.fontSize}`).toBe("13");
  expect(`${fenced?.fontSize}/${fenced?.lineHeight}`).toBe("13/21");
  expect(`${cell?.fontSize}/${cell?.lineHeight}`).toBe("13/21");
});

test("TUI: TurnRow — completed / failed / waiting / running / interrupted", async () => {
  const completed = await openWeight("turn-row", "completed");
  await completed.waitFor("text:发布检查通过。");
  expect(screenOf(completed)).toContain("请检查发布清单");

  const failed = await openWeight("turn-row", "failed");
  await failed.waitFor("id:weights-harness");
  expect(screenOf(failed)).toContain("失败");

  const waiting = await openWeight("turn-row", "waiting");
  await waiting.waitFor("id:weights-harness");
  expect(screenOf(waiting)).toContain("等待确认");

  const interrupted = await openWeight("turn-row", "interrupted");
  await interrupted.waitFor("id:weights-harness");
  expect(screenOf(interrupted)).toContain("已停止");
});

test("TUI: ReasoningBlock — collapsed/expanded and streaming/settled", async () => {
  const collapsed = await openWeight("reasoning-block", "settled-collapsed");
  await collapsed.waitFor("id:weights-harness");
  expect(screenOf(collapsed)).toContain("推理");
  expect(screenOf(collapsed)).toContain("思考 · 持续了 2 秒");

  const expanded = await openWeight("reasoning-block", "settled-expanded");
  await expanded.waitFor("text:/先检查发布清单/");

  const streaming = await openWeight("reasoning-block", "streaming-collapsed");
  await streaming.waitFor("id:weights-harness");
  expect(screenOf(streaming)).toContain("正在思考");
}, 60_000);

test("TUI: ToolRow — waiting/running/done/failed", async () => {
  for (const [state, word] of [
    ["waiting", "等待结果"],
    ["running", "运行中"],
    ["done", "完成"],
    ["failed", "失败"],
  ] as const) {
    const app = await openWeight("tool-row", state);
    await app.waitFor("id:weights-harness");
    if (state === "waiting") {
      await app.press("label:工具 health.check");
      await app.waitFor("text:/等待结果/");
      expect(screenOf(app)).toContain("等待结果");
    } else {
      expect(screenOf(app)).toContain(word);
    }
  }
}, 120_000);

test("TUI: GuideWaitingRow — waiting vs stopping", async () => {
  const waiting = await openWeight("guide-waiting-row", "waiting");
  await waiting.waitFor("id:weights-harness");
  expect(screenOf(waiting)).toContain("等待引导当前任务");
  const stopping = await openWeight("guide-waiting-row", "stopping");
  await stopping.waitFor("id:weights-harness");
  expect(screenOf(stopping)).toContain("停止中");
});

test("TUI: EmptyConversation — greeting vs no-suggestions", async () => {
  const greeting = await openWeight("empty-conversation", "greeting");
  await greeting.waitFor("id:conversation-welcome");
  expect(greeting.shows("id:conversation-welcome-suggestion-1")).toBe(true);
  const bare = await openWeight("empty-conversation", "no-suggestions");
  await bare.waitFor("id:conversation-welcome");
  expect(bare.shows("id:conversation-welcome-suggestion-1")).toBe(false);
});

test("TUI: ApprovalCard — open / paused / expired / submitting / readonly / conflict / answered / timeout / cancelled", async () => {
  const openApp = await openWeight("approval-card", "open");
  await openApp.waitFor("id:approval-card");
  expect(screenOf(openApp)).toContain("需要你的确认");
  expect(openApp.shows("id:approval-option-approve")).toBe(true);

  const paused = await openWeight("approval-card", "paused");
  await paused.waitFor("id:approval-card");
  expect(screenOf(paused)).toContain("已暂停");

  const expired = await openWeight("approval-card", "expired");
  await expired.waitFor("id:approval-card");
  expect(screenOf(expired)).toContain("已超时");

  const submitting = await openWeight("approval-card", "submitting");
  await submitting.waitFor("id:approval-card");
  expect(screenOf(submitting)).toContain("提交中");

  const readonly = await openWeight("approval-card", "readonly");
  await readonly.waitFor("id:approval-readonly");
  expect(screenOf(readonly)).toContain("审批只读");

  const conflict = await openWeight("approval-card", "conflict");
  await conflict.waitFor("id:approval-conflict");
  expect(screenOf(conflict)).toContain("该审批已在其他窗口处理");

  const answered = await openWeight("approval-card", "answered");
  await answered.waitFor("id:approval-answered");
  expect(screenOf(answered)).toContain("已记录你的选择");
  expect(screenOf(answered)).toContain("李娜");

  const timeout = await openWeight("approval-card", "timeout");
  await timeout.waitFor("id:approval-timed-out");
  const cancelled = await openWeight("approval-card", "cancelled");
  await cancelled.waitFor("id:approval-cancelled");
}, 120_000);

test("TUI: BatchQuestionRow — answerable / locked / disabled", async () => {
  const answerable = await openWeight("batch-question", "answerable");
  await answerable.waitFor("id:approval-question-q1-option-prod");
  expect(answerable.shows("id:approval-answer-q1")).toBe(false);

  const locked = await openWeight("batch-question", "locked");
  await locked.waitFor("id:approval-answer-q1");

  const disabled = await openWeight("batch-question", "disabled");
  await disabled.waitFor("id:approval-question-q1-option-prod");
  expect(disabled.enabled("id:approval-question-q1-option-prod")).toBe(false);
  expect(disabled.shows("id:approval-answer-q1")).toBe(false);
});

test("TUI: Composer — disabled / idle-empty / idle-ready / busy-queue / busy-guide / sending / stopping", async () => {
  const disabled = await openWeight("composer", "disabled");
  await disabled.waitFor("id:composer-surface");
  expect(disabled.enabled("id:composer-send")).toBe(false);

  const idle = await openWeight("composer", "idle-empty");
  await idle.waitFor("id:composer-input");
  expect(idle.enabled("id:composer-send")).toBe(false);

  const ready = await openWeight("composer", "idle-ready");
  await ready.waitFor("id:composer-input");
  expect(ready.enabled("id:composer-send")).toBe(true);

  const sending = await openWeight("composer", "sending");
  await sending.waitFor("id:composer-surface");
  expect(sending.enabled("id:composer-send")).toBe(false);

  const stopping = await openWeight("composer", "stopping");
  await stopping.waitFor("id:composer-stop");
  expect(stopping.shows("id:composer-stop")).toBe(true);
  expect(stopping.enabled("id:composer-send")).toBe(false);

  const busyQueue = await openWeight("composer", "busy-queue");
  await busyQueue.waitFor("id:composer-mode-queue");
  expect(busyQueue.shows("id:composer-stop")).toBe(true);
  const busyGuide = await openWeight("composer", "busy-guide");
  await busyGuide.waitFor("id:composer-mode-guide");
  expect(busyGuide.accessibility("id:composer-mode-guide")?.selected).toBe(true);
}, 120_000);

test("TUI: ComposerContextReadout — loading / known / unknown", async () => {
  const loading = await openWeight("composer-context", "loading");
  await loading.waitFor("id:composer-context");
  expect(screenOf(loading)).toContain("读取中");

  const known = await openWeight("composer-context", "known");
  await known.waitFor("id:composer-context-value");
  expect(screenOf(known)).toContain("1.6k / 128k");
  expect(screenOf(known)).toContain("1%");
  expect(known.shows("id:composer-context-meter")).toBe(true);
  expect(known.shows("id:composer-context-remaining")).toBe(true);
  expect(known.accessibility("id:composer-context")?.label ?? "").toContain("已用");
  expect(known.accessibility("id:composer-context")?.label ?? "").toContain("剩余");

  const unknown = await openWeight("composer-context", "unknown");
  await unknown.waitFor("id:composer-context-value");
  expect(unknown.texts("id:composer-context-value").join(" ")).toBe("—");
  expect(unknown.shows("id:composer-context-meter")).toBe(false);
  expect(screenOf(unknown)).toContain("上下文容量未知");
}, 120_000);

test("TUI: ComposerAccessModeControl — loading / editable / saving / error / unsupported / readonly", async () => {
  const loading = await openWeight("composer-access-mode", "loading");
  await loading.waitFor("id:composer-access-mode");
  expect(loading.enabled("id:composer-access-mode")).toBe(false);

  const editable = await openWeight("composer-access-mode", "editable");
  await editable.waitFor("id:composer-access-mode");
  expect(editable.enabled("id:composer-access-mode")).toBe(true);
  expect(screenOf(editable)).toContain("询问");
  await editable.press("id:composer-access-mode");
  await editable.waitFor("id:composer-access-mode-full");
  expect(screenOf(editable)).toContain("完全访问");
  expect(editable.shows("id:composer-access-mode-auto")).toBe(true);
  expect(editable.shows("id:composer-access-mode-ask")).toBe(true);

  const saving = await openWeight("composer-access-mode", "saving");
  await saving.waitFor("id:composer-access-mode");
  expect(saving.enabled("id:composer-access-mode")).toBe(false);

  const error = await openWeight("composer-access-mode", "error");
  await error.waitFor("id:composer-access-mode-error");
  expect(screenOf(error)).toContain("权限不足");

  // A failed open-session read is an honest retryable error face, never the
  // "unsupported" deployment message (change #745 P2).
  const loadError = await open("./weights.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { weight: "composer-access-mode", state: "error", loadError: "1" } },
  });
  await loadError.waitFor("id:composer-access-mode-error");
  expect(loadError.enabled("id:composer-access-mode")).toBe(true);
  expect(screenOf(loadError)).toContain("读取失败");
  expect(screenOf(loadError)).not.toContain("不支持");

  const unsupported = await openWeight("composer-access-mode", "unsupported");
  await unsupported.waitFor("id:composer-access-mode");
  expect(unsupported.enabled("id:composer-access-mode")).toBe(false);
  expect(screenOf(unsupported)).toContain("不支持");

  const readonly = await openWeight("composer-access-mode", "readonly");
  await readonly.waitFor("id:composer-access-mode");
  expect(readonly.enabled("id:composer-access-mode")).toBe(false);
}, 120_000);

// Issue #781: before the composer is measured (composerWidth = 0) the dock
// takes the narrow face — one compact row, icon-only model, stacked context
// readout — so a narrow device (390/768) never flashes the wide one-row
// layout on its first frame. This TUI case proves the STRUCTURAL narrow tier
// on the rendered production weight and must fail if width=0 regresses to
// wide:
//   · no row-top (rules out mid) AND no visible model label (rules out wide
//     and mid, which render the full `DeepSeek V4.1 Flash · High` chip — the
//     narrow icon-only control renders no label text);
//   · the stacked readout puts value + percent on the first line and the
//     meter + remaining strictly BELOW it (inline/wide shares one band, so
//     `meter.y > value.y` fails there).
// The 44 px touch floor on the icon-only model and access controls is NOT
// asserted here: the TUI layout engine reports the icon button's content box
// (height 16), not the `minHeight: 44` style; that pixel floor lives in the
// headless geometry test (composer-dock-layout-geometry.test.tsx) and the
// packaged Chrome evidence.
test("TUI: ComposerDockControls pre-measure (width 0) renders the narrow first frame", async () => {
  for (const locale of ["zh-CN", "en"] as const) {
    const app = await openWeight("composer-dock", "pre-measure", locale);
    await app.waitFor("id:composer-dock-controls");
    const controls = app.layout("id:composer-dock-controls");
    const row = app.layout("id:composer-dock-row");
    const rowTop = app.layout("id:composer-dock-row-top");
    const model = app.layout("id:composer-model-chip");
    expect(controls).toBeDefined();
    expect(row).toBeDefined();
    expect(rowTop).toBeNull();
    expect(model).toBeDefined();
    expect(app.shows("id:composer-model-chip")).toBe(true);
    expect(controls!.height).toBeLessThanOrEqual(44);
    expect(model!.height).toBeGreaterThan(0);
    // Icon-only model: the narrow face renders no visible model label text
    // (wide/mid render `DeepSeek V4.1 Flash · High` through the full chip).
    expect(screenOf(app)).not.toContain("DeepSeek V4.1 Flash");
    // The narrow tier's stacked readout: value and percent share the first
    // line, meter and remaining the second — strictly below the value line,
    // never the inline/wide one-band layout.
    const value = app.layout("id:composer-context-value");
    const percent = app.layout("id:composer-context-percent");
    const meter = app.layout("id:composer-context-meter");
    const remaining = app.layout("id:composer-context-remaining");
    expect(value).toBeDefined();
    expect(percent).toBeDefined();
    expect(meter).toBeDefined();
    expect(remaining).toBeDefined();
    expect(value!.y < percent!.y + percent!.height && percent!.y < value!.y + value!.height).toBe(true);
    expect(meter!.y).toBeGreaterThan(value!.y);
    expect(remaining!.y).toBeGreaterThan(value!.y);
  }
}, 120_000);

test("TUI: QueueCard — queued vs frozen vs hidden", async () => {
  const queued = await openWeight("queue-preview", "queued");
  await queued.waitFor("id:composer-queue");
  expect(screenOf(queued)).toContain("稍后发送这条");

  const frozen = await openWeight("queue-preview", "frozen");
  await frozen.waitFor("id:composer-queue");
  const hidden = await openWeight("queue-preview", "hidden");
  await hidden.waitFor("id:weights-harness");
  expect(hidden.shows("id:composer-queue")).toBe(false);
});

test("TUI: CommandMenu — loading / error / empty / nomatch / ready", async () => {
  const loading = await openWeight("composer-commands", "loading");
  await loading.waitFor("id:composer-commands-loading");
  expect(screenOf(loading)).toContain("正在读取命令目录");

  const error = await openWeight("composer-commands", "error");
  await error.waitFor("id:composer-commands-error");
  expect(screenOf(error)).toContain("命令目录读取失败");

  const empty = await openWeight("composer-commands", "empty");
  await empty.waitFor("id:composer-commands-empty");

  const nomatch = await openWeight("composer-commands", "nomatch");
  await nomatch.waitFor("id:composer-commands-nomatch");

  const ready = await openWeight("composer-commands", "ready");
  await ready.waitFor("id:composer-commands-group-builtin");
  expect(screenOf(ready)).toContain("/compact");
}, 120_000);

test("TUI: CommandForm — editing / invalid / executing / error", async () => {
  const editing = await openWeight("command-form", "editing");
  await editing.waitFor("id:composer-command-form");
  expect(editing.enabled("id:composer-command-execute")).toBe(true);

  const invalid = await openWeight("command-form", "invalid");
  await invalid.waitFor("id:composer-command-form");
  expect(screenOf(invalid)).toContain("必填");

  const executing = await openWeight("command-form", "executing");
  await executing.waitFor("id:composer-command-form");
  expect(executing.enabled("id:composer-command-execute")).toBe(false);

  const error = await openWeight("command-form", "error");
  await error.waitFor("id:composer-command-error");
  expect(screenOf(error)).toContain("执行被拒绝");
});

test("TUI: CompletionMenu — loading / empty / error / ready", async () => {
  const loading = await openWeight("composer-completion", "loading");
  await loading.waitFor("id:composer-completion");
  expect(screenOf(loading)).toContain("正在读取补全项");

  const empty = await openWeight("composer-completion", "empty");
  await empty.waitFor("id:composer-completion");
  expect(screenOf(empty)).toContain("没有匹配的技能、文件或任务");

  const error = await openWeight("composer-completion", "error");
  await error.waitFor("id:composer-completion-error");

  const ready = await openWeight("composer-completion", "ready");
  await ready.waitFor("id:composer-completion-group-skills");
  expect(screenOf(ready)).toContain("deploy-flow");
}, 120_000);

test("TUI: SessionModelPicker — open / loading / empty / error", async () => {
  const openState = await openWeight("model-picker", "open");
  await openState.waitFor("id:session-model-picker");
  expect(screenOf(openState)).toContain("本会话当前");

  const loading = await openWeight("model-picker", "loading");
  await loading.waitFor("id:session-model-picker");
  expect(screenOf(loading)).toContain("正在读取可执行模型");

  const empty = await openWeight("model-picker", "empty");
  await empty.waitFor("id:model-picker-empty");

  const error = await openWeight("model-picker", "error");
  await error.waitFor("id:model-registry-note");
  expect(screenOf(error)).toContain("真实模型暂未接入");
}, 120_000);

test("TUI: AttachmentRow — loading / forbidden / error / file-forbidden / ready", async () => {
  const loading = await openWeight("attachment-row", "loading");
  await loading.waitFor("id:attachment-state-loading");

  const forbidden = await openWeight("attachment-row", "forbidden");
  await forbidden.waitFor("id:attachment-state-forbidden");

  const error = await openWeight("attachment-row", "error");
  await error.waitFor("id:attachment-state-error");

  const fileForbidden = await openWeight("attachment-row", "file-forbidden");
  await fileForbidden.waitFor("id:attachment-state-file-forbidden");

  const ready = await openWeight("attachment-row", "ready");
  await ready.waitFor("id:attachment-weights-file");
  expect(screenOf(ready)).toContain("shot.png");
});

test("TUI: TurnErrorBanner — hidden / shown / detail-open", async () => {
  const hidden = await openWeight("turn-error-banner", "hidden");
  await hidden.waitFor("id:weights-harness");
  expect(hidden.shows("id:turn-error-banner")).toBe(false);

  const shown = await openWeight("turn-error-banner", "shown");
  await shown.waitFor("id:turn-error-banner");
  expect(screenOf(shown)).toContain("这次运行失败了");

  const detail = await openWeight("turn-error-banner", "detail-open");
  await detail.waitFor("id:turn-error-banner");
  expect(screenOf(detail)).toContain("详情");
});

test("TUI: OfflineBanner and Conversation page phase", async () => {
  const offline = await openWeight("offline-banner", "offline");
  await offline.waitFor("id:conversation-offline");
  const online = await openWeight("offline-banner", "online");
  await online.waitFor("id:weights-harness");
  expect(online.shows("id:conversation-offline")).toBe(false);

  const loading = await openWeight("conversation", "loading");
  await loading.waitFor("id:conversation-loading");

  const empty = await openWeight("conversation", "empty");
  await empty.waitFor("id:conversation-welcome");

  const ready = await openWeight("conversation", "ready");
  await ready.waitFor("id:conversation-list");
  expect(screenOf(ready)).toContain("请检查发布清单");
}, 120_000);
