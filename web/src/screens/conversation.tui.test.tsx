// TUI cases for the conversation clip box (batch3 P1-1).
//
// The terminal lays the same app out on a cell grid, so these cases verify the
// structure and the keyboard/scroll paths the web geometry test cannot see:
// the viewport starts at the header's bottom edge, the dock is outside it, a
// long session's "回到底部" still works, and the read-only surface states why
// the composer is absent. The pixel clipping itself is proven by
// `conversation.web.test.tsx` on a real browser viewport.
import { expect, open, test } from "nsh/test";
import type { DecisionView } from "../data/contract";
import { store } from "../data/store";

import { decisionTimeoutOf } from "./conversation";

const openApp = async (
  stress = 0,
  width = 1200,
  fixtureParams: Record<string, boolean | number> = {},
) => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width,
    host: { params: { fixture: true, ...(stress > 0 ? { stress } : {}), ...fixtureParams } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  // Work's default Bots roster only renders an expanded employee's sessions;
  // these cases address the flat session list.
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  return app;
};

const bottom = (box: { y: number; height: number }) => box.y + box.height;

test("TUI: 长会话——视口在表头下沿，dock 在视口外，列表是唯一滚动", async () => {
  // The geometry under test is the shell column plus the conversation, not the
  // workspace's session index: opening the 1,000-message session through the
  // full app shell spent the test's 30s budget inside the shell's list
  // transaction on CI runners. The harness mounts the real NativeShell
  // (contentMode="fill") around the same chat view, so the header/viewport/dock
  // hand-off and the bottom-of-history state are still the product's.
  const app = await open("../embed/chat-view.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { session: "stress-1000", fixture: true, stress: 1000, shell: true } },
  });
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  const header = app.layout("id:native-toolbar");
  const viewport = app.layout("id:conversation-viewport");
  const dock = app.layout("id:composer-dock");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  expect(dock).toBeDefined();
  // The clip box begins at the header's bottom edge and ends at the dock.
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  expect(bottom(viewport!)).toBeLessThanOrEqual(dock!.y + 1);
  // The list is the only vertical scroller and it lives inside the viewport;
  // at the bottom the recovery affordance stays hidden (following state).
  expect(app.shows("id:conversation-list")).toBe(true);
  expect(app.shows("label:回到底部")).toBe(false);
});

test("TUI: 全量 shell 打开 1000 条消息——首帧只挂载视口附近的行", async () => {
  // Issue #303: the full shell's transcript used to pay a per-message store
  // patch while the snapshot hydrated; a 1,000-message session mounted
  // 142,783 items on its first frame (13–20s locally, 36.9s on CI). The
  // ledger keeps all 1,000 messages; the native tree must hold a window
  // around the viewport, and the opening step must fit a CI budget.
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { fixture: true, stress: 1000 } },
  });
  await app.waitFor("id:work-mode-sessions", { timeout: 30_000 });
  await app.press("id:work-mode-sessions");
  await app.waitFor("id:session-list", { timeout: 30_000 });
  await app.waitFor("id:session-row-stress-1000", { timeout: 30_000 });

  const started = Date.now();
  // The row's trailing menu owns the middle of the terminal row; press the
  // title area a reader uses to open the session.
  await app.press("id:session-row-stress-1000", { position: { x: 20, y: 16 } });
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.waitFor("id:conversation-list >> text:/压测消息 500/", { timeout: 30_000 });
  const elapsed = Date.now() - started;

  // The mounted transcript is a window, not the tree: 500 user turns exist,
  // but only about a screen (and its overscan) is in the native tree. The
  // session-list row carries the same tail text, so it is excluded.
  const stressRows = app
    .texts()
    .filter((text) => /^压测消息 \d+：/.test(text) && !text.startsWith("压测消息 500"));
  expect(stressRows.length).toBeGreaterThan(0);
  expect(stressRows.length).toBeLessThanOrEqual(64);

  // A wall-clock guard for CI, where the regressed step outgrew the test
  // budget (36.9s). The count above is the primary assertion; this budget is
  // deliberately loose (the fixed step is under 1s locally) so a slower CI
  // runner cannot fail it while a whole-tree mount cannot pass it.
  expect({ elapsed, withinBudget: elapsed < 10_000 }).toEqual({ elapsed, withinBudget: true });
}, 60_000);

test("TUI: 短会话——贴底、无回到底部，视口仍在表头下沿", async () => {
  const app = await openApp();
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布准备周报", { timeout: 30_000 });
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("id:conversation-viewport", { timeout: 30_000 });
  const header = app.layout("id:native-toolbar");
  const viewport = app.layout("id:conversation-viewport");
  expect(header).toBeDefined();
  expect(viewport).toBeDefined();
  expect(viewport!.y).toBeGreaterThanOrEqual(header!.y + header!.height - 1);
  expect(app.shows("label:回到底部")).toBe(false);
  expect(app.shows("id:composer-input")).toBe(true);
});

test("TUI: 只读会话——徽标在视口之上，历史仍可滚动", async () => {
  const app = await open("../embed/chat-view.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 390,
    host: { params: { scenario: "readonly", session: "stress-1000", fixture: true, stress: 1000 } },
  });
  await app.waitFor("id:conversation-readonly", { timeout: 30_000 });
  await app.waitFor("id:conversation-viewport", { timeout: 30_000 });
  const badge = app.layout("id:conversation-readonly");
  const viewport = app.layout("id:conversation-viewport");
  expect(badge).toBeDefined();
  expect(viewport).toBeDefined();
  expect(bottom(badge!)).toBeLessThanOrEqual(viewport!.y + 1);
  expect(app.texts()).toContain("只读");
  expect(app.shows("id:composer-input")).toBe(false);
  expect(app.shows("id:conversation-list")).toBe(true);
});

test("TUI: 工具工作默认收束，展开后仍能读到结果与失败细节", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 并行工具检查");
  // The project chip's height keeps the row at 64px; a 48px row put the label
  // activation point inside the row dots button and opened its ContextMenu.
  expect(app.layout("id:session-row-demo-tools")?.height).toBe(64);
  expect(app.layout("id:session-row-demo-tools >> id:project-chip-685a2d53-1111-4111-8111-685a2d53685a")?.height).toBe(32);
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("text:/api 与 worker 正常/");

  const screen = () => app.texts().join("\\n");
  expect(screen()).toContain("3 个工具，1 个失败");
  expect(screen()).toContain("api 与 worker 正常");
  expect(screen()).not.toContain("status=ok version=0.1.0 p95=42ms");

  await app.press("label:工具调用组");
  await app.press("label:工具家族 探索");
  await app.press("id:conversation-list >> text:health.check >> nth=0");
  await app.waitFor("text:/status=ok version/");
  await app.press("id:conversation-list >> text:health.check >> nth=2");
  await app.waitFor("text:/status=degraded upstream=503 retry=2/");
  expect(screen()).toContain("status=degraded upstream=503 retry=2");
});

test("TUI: 审批到期后显示不可作答状态", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    clock: {},
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("text:需要你的确认");
  const clock = app.clock;
  expect(clock).not.toBeNull();
  await clock!.runFor(120_000);
  await app.waitFor("text:已超时");
  expect(app.texts()).toContain("已超时");
  expect(app.shows("label:批准发布")).toBe(true);
  expect(app.enabled("label:批准发布")).toBe(false);
});

test("TUI: 开放审批显示真实剩余时间并按秒走表", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    clock: {},
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("text:需要你的确认");
  // The fixture decision carries `timeoutAt` (not `deadline`): the card must
  // still render the server's remaining window as m:ss — a missing deadline
  // must not fake one. The store's deadline map itself is pinned by
  // `store.decisions-live.test.ts`; this app runs as its own bundle, so it
  // cannot read that module instance here.
  await app.waitFor("text:/剩余 \\d+:\\d{2}/");
  const first = app.texts().find((line) => /^剩余 \d+:\d{2}$/.test(line));
  expect(first).toBeDefined();
  // The waiting interval advances the card's clock once a second.
  await app.clock!.runFor(1_000);
  await app.waitFor("text:/剩余 1:\\d{2}/");
  const second = app.texts().find((line) => /^剩余 \d+:\d{2}$/.test(line));
  expect(second).toBeDefined();
  expect(second).not.toBe(first);
});

test("TUI: 暂停倒计时冻结可见剩余时间，继续后重新按秒走表", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    clock: {},
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("text:需要你的确认");
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  await app.waitFor("text:/剩余 \\d+:\\d{2}/");
  const before = app.texts().find((line) => /^剩余 \d+:\d{2}$/.test(line));
  expect(before).toBeDefined();

  // The explicit control maps to the server pause: the decision stays open and
  // the durable deadline does not move; the visible countdown freezes.
  await app.press("id:approval-deadline-pause");
  await app.waitFor("id:approval-deadline-resume", { timeout: 10_000 });
  await app.waitFor("text:/已暂停 · 剩余 \\d+:\\d{2}/");
  const frozen = app.texts().find((line) => /^已暂停 · 剩余 \d+:\d{2}$/.test(line));
  expect(frozen).toBeDefined();
  await app.clock!.runFor(5_000);
  expect(app.texts().find((line) => /^已暂停 · 剩余 \d+:\d{2}$/.test(line))).toBe(frozen);

  // Continue: the server re-arms from the remaining time, and the clock ticks
  // again (the badge returns to the running form).
  await app.press("id:approval-deadline-resume");
  await app.waitFor("id:approval-deadline-pause", { timeout: 10_000 });
  await app.waitFor("text:/^剩余 \\d+:\\d{2}$/");
  const resumed = app.texts().find((line) => /^剩余 \d+:\d{2}$/.test(line));
  expect(resumed).toBeDefined();
  await app.clock!.runFor(1_000);
  await app.waitFor("text:/^剩余 \\d+:\\d{2}$/");
  expect(app.texts().find((line) => /^剩余 \d+:\d{2}$/.test(line))).not.toBe(resumed);
});

test("TUI: 开放审批使用 15px 正文问题与 kit Button 动作行，作答回显权威状态", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("text:需要你的确认");
  await app.waitFor("id:approval-option-approve");
  await app.waitFor("id:approval-option-hold");

  // #760: the question is body copy (typeScale.base 15px), not a 20px display
  // heading that overpowers the decision card; the state title owns the header.
  expect(app.spanStyle("id:approval-question >> text:是否在 22:00–23:00 窗口发布 Keel 0.1.0？").fontSize).toBe(15);
  // TUI layout is a terminal-cell grid; these checks cover presence and
  // readability only. Pixel row height is certified by approval-layout.test.tsx.
  for (const optionId of ["approve", "hold", "notify"] as const) {
    const option = app.layout(`id:approval-option-${optionId}`);
    expect(option).toBeDefined();
    expect(option!.hidden).toBe(false);
    expect(option!.clipped).toBe(false);
    expect(option!.width).toBeGreaterThan(0);
  }

  await app.press("id:approval-option-approve");
  await app.waitFor("text:已确认");
  await app.waitFor("text:批准发布 · 已记录你的选择");
  await app.waitFor("text:/已记录你的选择，我会继续执行并汇报结果/", { timeout: 10_000 });
});

test("TUI: 审批箭头游标与 Enter 保持终端快捷作答", async () => {
  const app = await openApp();
  await app.waitFor("label:打开会话 发布审批", { timeout: 30_000 });
  await app.press("label:打开会话 发布审批");
  await app.waitFor("id:approval-option-hold");

  // The recommendation is the default Enter target. One arrow moves the
  // local cursor to the second action; only the subsequent Enter answers it.
  await app.keyboard.press("down");
  // The terminal draws no selected fill; the cursor option carries a glyph.
  await app.waitFor("id:approval-option-marker-hold", { timeout: 10_000 });
  expect(app.shows("id:approval-option-marker-approve")).toBe(false);
  await app.keyboard.press("enter");
  await app.waitFor("text:已确认");
  await app.waitFor("text:暂缓 · 已记录你的选择");
  await app.waitFor("text:/已暂缓发布，当前版本保持不变。/");
});

test("TUI: 运行中的队列、引导与停止保留明确状态", async () => {
  const app = await openApp();
  // The work surface has one session index; open the fixture session by its
  // row, after selecting Sessions so the row is not chased through the Bots
  // grouping while that grouping settles from identity enrichment.
  await app.press("id:work-mode-sessions");
  // The row's trailing menu button owns the middle of the terminal row (an
  // icon-only press target there is wider than its glyph), so press the title
  // area the reader uses to open the session.
  await app.waitFor("id:session-row-demo-guide", { timeout: 30_000 });
  await app.press("id:session-row-demo-guide", { position: { x: 20, y: 16 } });
  await app.waitFor("id:composer-input");
  await app.waitFor("text:/等待引导当前任务/");
  await app.waitFor("id:composer-stop");

  await app.type("id:composer-input", "queue while running");
  await app.press("id:composer-send");
  await app.waitFor("id:composer-queue");
  expect(app.texts()).toContain("queue while running");

  await app.press("id:composer-mode-guide");
  await app.type("id:composer-input", "guide the current run");
  await app.press("id:composer-send");
  await app.waitFor("text:/guide the current run/");

  await app.press("id:composer-stop");
  await app.waitFor("text:已停止");
  expect(app.texts()).toContain("queue while running");
  expect(app.texts()).toContain("guide the current run");
});

test("TUI: 模型选择区分会话与租户默认，状态栏随当前会话更新", async () => {
  // 1440: the card content (1232 px TUI) holds the 296 px list, the 480 px
  // reading floor, the 240 px pane floor and 2 separators (1018 px gate).
  const app = await openApp(0, 1440);
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 并行工具检查", { timeout: 30_000 });
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("id:conversation-list", { timeout: 30_000 });

  await app.press("label:本会话模型：DeepSeek V4.1 Flash · 高");
  await app.waitFor("id:session-model-picker");
  await app.waitFor("text:未选择 · 使用租户默认");
  expect(app.texts()).toContain("租户默认");
  expect(app.texts()).toContain("只读");
  await app.waitFor("label:选择模型 DeepSeek V4.1 Flash");
  await app.press("label:选择模型 DeepSeek V4.1 Flash >> nth=0");
  await app.waitFor("text:本会话使用中");
  await app.press("label:恢复默认");
  await app.waitFor("text:未选择 · 使用租户默认");
  await app.keyboard.press("escape");
  await app.waitFor("id:session-model-picker", { state: "gone" });

  await app.press("label:展开右侧状态栏");
  await app.waitFor("id:session-status-pane");
  await app.waitFor("text:服务已连接");
  await app.waitFor("text:3 次");
  await app.press("label:打开会话 发布准备周报");
  await app.waitFor("text:服务已连接");
  expect(app.texts()).not.toContain("工具调用");
});

test("TUI: 长历史可聚焦翻页，Home/End 跳转且编辑器保留自身按键", async () => {
  // The embed harness mounts the same chat view on the fixture transport, so
  // the 1,000-message transcript and its composer are the product's; only the
  // workspace shell (whose session list is covered elsewhere) is skipped.
  const app = await open("../embed/chat-view.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    width: 1200,
    host: { params: { session: "stress-1000", fixture: true, stress: 1000, switch: true } },
  });
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  expect(app.texts()).toContain("Page Up/Down 翻页 · Home 最早 · End 最新");

  // `app.texts()` is the mounted terminal transcript. A recycled list keeps
  // rows above and below the clip box, so it is cheap for reading the visible
  // page but not proof of it; page movement is measured by layout below.
  const stressRows = () =>
    [...new Set(app.texts())].filter(
      (text) => /^压测消息 \d+：/.test(text) && !text.startsWith("压测消息 500"),
    );
  const newestRows = stressRows();
  /** The mounted rows the viewport actually shows: a recycled list keeps rows
   * above and below the clip box, and those are not the reader's place. */
  const visibleStressRows = () => {
    const box = app.layout("id:conversation-list");
    if (!box) return [];
    return stressRows().filter((text) => {
      const laid = app.layout(`id:conversation-list >> text:${text}`);
      return !!laid && !laid.clipped && laid.y >= box.y - 1 && laid.y + laid.height <= box.y + box.height + 1;
    });
  };

  // The terminal's keyboard hint is the focus entry: pressing it puts the
  // focus on the list, which mounts the transcript key scope. Home is the
  // proof that the focus landed (the oldest turn replaces the tail).
  const transcriptFocus = "id:transcript-keyboard-hint";
  await app.press(transcriptFocus);
  await app.keyboard.press("home");
  const oldestPage = stressRows();
  expect(oldestPage.some((text) => text.startsWith("压测消息 1："))).toBe(true);
  expect(oldestPage).not.toEqual(newestRows);
  expect(app.shows("label:回到底部")).toBe(true);

  // The list recycles a window of rows larger than the viewport, so the text
  // set can stay the same across one page; the anchor's laid-out y is what
  // proves the page key moved the transcript.
  const pageAnchor = oldestPage[0];
  const pageAnchorTop = app.layout(`id:conversation-list >> text:${pageAnchor}`);
  expect(pageAnchorTop).toBeDefined();
  await app.keyboard.press("pagedown");
  const pageAnchorDown = app.layout(`id:conversation-list >> text:${pageAnchor}`);
  expect(pageAnchorDown).toBeDefined();
  expect(pageAnchorDown!.y).toBeLessThan(pageAnchorTop!.y - 100);

  await app.keyboard.press("pageup");
  const pageAnchorUp = app.layout(`id:conversation-list >> text:${pageAnchor}`);
  expect(pageAnchorUp).toBeDefined();
  expect(pageAnchorUp!.y).toBeGreaterThan(pageAnchorDown!.y + 100);
  const anchorText = pageAnchor;
  const anchorBefore = pageAnchorUp;
  const listBefore = app.layout("id:conversation-list");
  expect(listBefore).toBeDefined();
  const relativeBefore = anchorBefore!.y - listBefore!.y;

  // A host session change (the harness switches its `sessionId` prop) opens
  // another session and comes back; the transcript must restore the reader's
  // detached place, not silently jump to the bottom.
  await app.press("id:harness-switch-short");
  await app.waitFor("text:/本周发布准备已基本就绪/");
  await app.press("id:harness-switch-stress");
  await app.waitFor("label:回到底部");
  const anchorRestored = app.layout(`id:conversation-list >> text:${anchorText}`);
  expect(anchorRestored).toBeDefined();
  const listRestored = app.layout("id:conversation-list");
  expect(listRestored).toBeDefined();
  // The harness's event log above the view can grow between the two readings;
  // the place that must survive the session change is the anchor's position
  // inside the transcript, not its page coordinate.
  const relativeRestored = anchorRestored!.y - listRestored!.y;
  expect(Math.abs(relativeRestored - relativeBefore)).toBeLessThanOrEqual(1);

  await app.type("id:composer-input", "draft stays in the editor");
  await app.keyboard.press("end");
  expect(app.value("id:composer-input")).toBe("draft stays in the editor");
  expect(app.shows("label:回到底部")).toBe(true);

  await app.press(transcriptFocus);
  await app.keyboard.press("end");
  await app.waitFor("label:回到底部", { state: "gone" });

  await app.type("id:composer-input", "detached live update");
  await app.submit("id:composer-input");
  await app.waitFor("text:/正在思考/");
  await app.press(transcriptFocus);
  await app.keyboard.press("pageup");
  await app.waitFor("label:回到底部");
  const liveVisible = visibleStressRows();
  const liveAnchor = liveVisible[liveVisible.length - 1];
  expect(liveAnchor).toBeDefined();
  const liveAnchorBefore = app.layout(`id:conversation-list >> text:${liveAnchor}`);
  expect(liveAnchorBefore).toBeDefined();
  expect(liveAnchorBefore!.clipped).toBe(false);

  await app.waitFor("text:/同一份界面直接消费 Harness API/", { timeout: 10_000 });
  expect(app.shows("label:回到底部")).toBe(true);
  const liveAnchorAfter = app.layout(`id:conversation-list >> text:${liveAnchor}`);
  expect(liveAnchorAfter).toBeDefined();
  // The list is bottom-aligned, so content appended at the tail moves every
  // earlier row up by the appended height. An unchanged y is therefore the
  // wrong invariant (measured drift: one to two estimated rows). The reader's
  // real property is that their place is still under their eyes: the anchor
  // must still be laid out inside the viewport (not clipped) and the newest
  // tail must not have replaced the page.
  expect(liveAnchorAfter!.clipped).toBe(false);
  const listBox = app.layout("id:conversation-list");
  expect(listBox).toBeDefined();
  expect(liveAnchorAfter!.y).toBeGreaterThanOrEqual(listBox!.y - 1);
  expect(liveAnchorAfter!.y + liveAnchorAfter!.height).toBeLessThanOrEqual(listBox!.y + listBox!.height + 1);
  // The 1,000 messages are 500 user turns: the newest tail is user turn 500.
  // The mounted window may still hold it while scrolled up, so the property is
  // that it is outside the viewport, not absent from the native tree.
  const tailText = "压测消息 500：检查长会话的滚动位置与离屏创建。";
  const tailBox = app.layout(`id:conversation-list >> text:${tailText}`);
  expect(tailBox === null || tailBox.clipped || tailBox.y >= listBox!.y + listBox!.height - 1).toBe(true);
  await app.press("label:回到底部");
  await app.waitFor("label:回到底部", { state: "gone" });
  await app.waitFor("text:/同一份界面直接消费 Harness API/");
}, 60_000);

test("TUI: 模型服务端注册表不可用时给出明确恢复说明，不展示假模型列表", async () => {
  const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true, fixtureRegistryUnavailable: true } },
  });
  await app.waitFor("id:work-mode-sessions");
  await app.press("id:work-mode-sessions");
  await app.waitFor("label:打开会话 并行工具检查", { timeout: 30_000 });
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("label:本会话模型：DeepSeek V4.1 Flash · 高");
  await app.press("label:本会话模型：DeepSeek V4.1 Flash · 高");
  await app.waitFor("id:session-model-picker");
  await app.waitFor("id:model-registry-note");
  expect(app.texts()).toContain("真实模型暂不可用");
  expect(app.texts().join("\\n")).toContain("确认服务运行后重试。");
  expect(app.shows("label:选择模型 DeepSeek V4.1 Flash")).toBe(false);
});

test("TUI: 跨面板模型先要求确认，多员工租户按既有规则转到员工页", async () => {
  const app = await openApp(0, 1200, { fixtureSurfaceSwitchModel: true });
  await app.waitFor("label:打开会话 并行工具检查", { timeout: 30_000 });
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("id:conversation-list");
  // The session identity is observed through the rendered UI, not the test
  // module's store: the NSH harness gives the test its own store instance, so
  // store.activeId() here is null and comparing it would be vacuous (B-axis
  // P1-4).
  const headerTitle = () =>
    app.texts().find((text) => text === "并行工具检查") ?? "";
  await app.press("label:本会话模型：DeepSeek V4.1 Flash · 高");
  await app.waitFor("id:session-model-picker");
  await app.waitFor("label:选择模型 Fixture Realtime");
  await app.press("label:选择模型 Fixture Realtime");
  // The change is not applied to the open session: the confirm card owns it.
  await app.waitFor("id:surface-switch-confirm");
  expect(headerTitle()).toBe("并行工具检查");
  expect(app.texts()).toContain("需要新建会话");

  // Cancel leaves the open session and its model untouched.
  await app.press("label:取消");
  await app.waitFor("id:surface-switch-confirm", { state: "gone" });
  expect(headerTitle()).toBe("并行工具检查");
  expect(app.shows("label:本会话模型：DeepSeek V4.1 Flash · 高")).toBe(true);

  // Confirming starts a new Session under the same Bot (the open session's
  // owner), then applies the surface model. The employee roster is not the
  // destination: a Bot is already known.
  await app.press("label:选择模型 Fixture Realtime");
  await app.waitFor("id:surface-switch-confirm");
  await app.press("label:新建会话并应用");
  await app.waitFor("text:实时语音", { timeout: 30_000 });
  expect(app.texts()).not.toContain("这个租户还没有可用的员工（Bot）：先到「员工」页创建或选择一位。");
});

test("TUI: store 的 deadline map 为空时，卡片回退 projection 自己的 deadline", () => {
  const decision: DecisionView = {
    decisionId: "decision-projection-fallback",
    seq: 1,
    question: "发布？",
    options: [],
    status: "open",
    deadline: 1_700_000_000_000,
  };
  // This test process owns its own store instance; the ledger map has no entry
  // for this id, so the fallback is the only source the card can read.
  expect(store.decisionTimeout(decision.decisionId)).toBeUndefined();
  expect(decisionTimeoutOf(decision)).toBe(1_700_000_000_000);
});

test("TUI: 状态栏插件读取失败可重试并恢复成功清单", async () => {
  const app = await openApp(0, 1440, { fixturePluginsFailStatus: 503 });
  await app.waitFor("label:打开会话 并行工具检查", { timeout: 30_000 });
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.press("label:展开右侧状态栏");
  await app.waitFor("id:session-status-pane");
  await app.waitFor("id:session-status-plugins-error");
  expect(app.texts()).toContain("插件信息暂不可用");
  expect(app.texts()).toContain("当前无法读取插件事实；连接恢复后可以重试。");
  expect(app.shows("id:session-status-plugins-retry")).toBe(true);
  expect(app.texts().join("\\n")).not.toContain("/v1/plugins");

  // The retry is a real re-read; a still-failing fixture keeps the honest
  // error (and the retry stays reachable) rather than claiming recovery.
  await app.press("id:session-status-plugins-retry");
  await app.waitFor("id:session-status-plugins-error");
});

test("TUI: 插件清单 403 只说明权限且不显示无效重试", async () => {
  const app = await openApp(0, 1440, { fixturePluginsFailStatus: 403 });
  await app.waitFor("label:打开会话 并行工具检查", { timeout: 30_000 });
  await app.press("label:打开会话 并行工具检查");
  await app.waitFor("id:conversation-list", { timeout: 30_000 });
  await app.press("label:展开右侧状态栏");
  await app.waitFor("id:session-status-pane");
  await app.waitFor("id:session-status-plugins-error");
  expect(app.texts()).toContain("权限不足");
  expect(app.texts()).toContain("当前账号没有读取插件清单的权限。");
  expect(app.shows("id:session-status-plugins-retry")).toBe(false);
});

// P2 from S2-C review (#573): the badge on the recommended CTA used the
// secondary ink (opposite scheme), which collapses to ~1:1 on the dark
// primary and ~1.07:1 on the light one. The ink and the surface must clear
// WCAG AA (4.5:1) in both appearances. One app per test (sg-v2.13.1
// `check-test-practice`): each scheme is its own declared case.
for (const scheme of ["light", "dark"] as const) {
  test(`TUI: 推荐徽标在推荐选项的实心面上保持可读对比度 @${scheme}`, async () => {
    const app = await open("../../App.tsx", { locale: "zh-CN", localeSettings: { languages: ["zh-CN"] },
      width: 1280,
      storage: { "keel:appearance": scheme },
      host: { params: { fixture: true } },
    });
    await app.waitFor("id:work-mode-sessions");
    await app.press("id:work-mode-sessions");
    await app.waitFor("id:session-row-demo-approval", { timeout: 30_000 });
    await app.press("id:session-row-demo-approval");
    await app.waitFor("text:需要你的确认");
    await app.waitFor("id:approval-option-approve");
    // #760: the recommended option is the sg primary Button as-is, so its
    // label and the badge on it both take the primary ink (primaryForeground)
    // while the other options take the foreground ink. A secondary-ink badge
    // (the pre-#573 bug) would render in the opposite scheme's ink and equal
    // the outline option's ink. The drawn surface itself is read on a
    // pixel-reporting target (approval-card-geometry.test.tsx): on the
    // terminal the sg primary fill is a gradient over the opaque background
    // token, which `viewStyle` does not report.
    const optionInk = app.spanStyle("id:approval-option-approve >> text:批准发布")?.color ?? null;
    const badgeInk = app.spanStyle("id:approval-option-approve >> text:推荐")?.color ?? null;
    const otherInk = app.spanStyle("id:approval-option-hold >> text:暂缓")?.color ?? null;
    expect({ scheme, optionInk: optionInk !== null }).toEqual({ scheme, optionInk: true });
    expect({ scheme, badgeInk: badgeInk !== null }).toEqual({ scheme, badgeInk: true });
    expect({ scheme, badgeMatchesOption: badgeInk === optionInk }).toEqual({ scheme, badgeMatchesOption: true });
    expect({ scheme, badgeOppositeScheme: badgeInk !== otherInk }).toEqual({ scheme, badgeOppositeScheme: true });
  }, 120_000);
}
