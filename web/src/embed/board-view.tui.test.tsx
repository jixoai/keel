// TUI matrix for the embeddable board view — change keel-embeddable-board-view,
// slice B4 (design §11.1). The harness (board-view.harness.tsx) mounts
// KeelHarnessBoardView (and, for chat-board, a sibling KeelHarnessChatView)
// against injected origins/fetches and renders the host event log + request
// summary above it.
//
// Every case names the scenario it drives; the face assertions are visible
// text/accessibility state, the intent assertions are the harness event log,
// and the write assertions are the injected fetch's own method log — never the
// component's internal flags.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const zh = () => setLocale("zh-CN");
afterEach(() => setLocale(null));
const harness = (scenario: string, width = 1440, height = 900) => {
  zh();
  return open("./board-view.harness.tsx", {
    width,
    height,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

const callsLine = (app: { texts: () => string[] }) => app.texts().find((text) => text.startsWith("phase=")) ?? "";
/** Read `key=value` from the harness summary line. Keys that appear as a
 * prefix of a later key (`read` / `rerender`, `route` / `route…`) are matched
 * at a word boundary so `read=1` is never `rerender=0`'s tail. */
const valueOf = (line: string, key: string): string => {
  const match = new RegExp(`(?:^|[ ])${key}=([^ ]*)`).exec(line);
  return match ? match[1]! : "";
};
const numOf = (app: { texts: () => string[] }, key: string): number => {
  const raw = valueOf(callsLine(app), key);
  return raw === "" ? -1 : Number(raw);
};
const callsOf = (app: { texts: () => string[] }) => numOf(app, "calls");
const writesOf = (app: { texts: () => string[] }) => numOf(app, "writes");
const messagesOf = (app: { texts: () => string[] }) => numOf(app, "messages");
const eventsOf = (app: { texts: () => string[] }) =>
  app.texts().filter((text) => /^(task:|nav:|back|workspace|view:|queue$|query:|seeded)/.test(text));

test("TUI: queue——注入传输渲染只读队列，whoami 与 /v1/board/* 都走注入 origin", async () => {
  const app = await harness("queue");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(app.shows("id:keel-board-view")).toBe(true);
  expect(app.shows("id:board-page")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(true);
  expect(app.shows("id:board-live")).toBe(true);
  expect(app.shows("id:board-state-tablist")).toBe(true);
  expect(app.shows("id:board-filter-open")).toBe(true);
  expect(app.texts().join("\n")).toContain("任务队列");
  // Read-only canvas: no new-task, no management faces or tabs.
  expect(app.shows("id:board-new-task")).toBe(false);
  expect(app.shows("id:board-channel-manage")).toBe(false);
  expect(app.shows("id:board-view-sync")).toBe(false);
  expect(app.shows("id:board-view-automation")).toBe(false);
  const line = callsLine(app);
  expect(valueOf(line, "phase")).toBe("ready");
  expect(valueOf(line, "read")).toBe("1");
  expect(valueOf(line, "writes")).toBe("0");
  expect(valueOf(line, "route")).toBe("workspace");
  expect(valueOf(line, "object")).toBe("");
  // whoami + me/channels/actors/tasks/events all hit the injected baseUrl.
  expect(valueOf(line, "paths")).toContain("/v1/auth/whoami");
  expect(valueOf(line, "paths")).toContain("/v1/board/me");
  expect(valueOf(line, "paths")).toContain("/v1/board/channels");
  expect(valueOf(line, "paths")).toContain("/v1/board/actors");
  expect(valueOf(line, "paths")).toContain("/v1/board/tasks");
  expect(valueOf(line, "paths")).toContain("/v1/board/events");
});

test("TUI: loading-gate——whoami 未落地先显示 board-view-loading，落地后渲染内容", async () => {
  const app = await harness("loading-gate");
  // The harness's whoami answers after 180ms; the first observation must be
  // the bootstrap loading face, not the queue.
  expect(app.shows("id:board-view-loading")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(false);
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(app.shows("id:board-view-loading")).toBe(false);
  expect(callsLine(app)).toContain("phase=ready");
});

test("TUI: task——taskId 打开线程（根与回复），onOpenTask/onBack 发出意图，队列不写", async () => {
  const app = await harness("task");
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  await app.waitFor("id:board-thread-root", { timeout: 20_000 });
  await app.waitFor("id:board-reply-8091", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("任务 #809 的标题");
  expect(app.texts().join("\n")).toContain("审计字段清单在文档末尾。");
  expect(messagesOf(app)).toBeGreaterThanOrEqual(1);
  expect(writesOf(app)).toBe(0);
  expect(valueOf(callsLine(app), "thread")).toBe("809");
  // The needs chip opens another task through onOpenTask (intent, no route).
  await app.press("id:board-need-812");
  await app.waitFor("text:task:812", { timeout: 20_000 });
  await app.press("id:board-task-back");
  await app.waitFor("text:back", { timeout: 20_000 });
  const events = eventsOf(app);
  expect(events).toContain("task:812");
  expect(events).toContain("back");
  expect(events).toContain("nav:back");
  // No queue mutation: the route and the queue query stay as opened.
  expect(valueOf(callsLine(app), "route")).toBe("workspace");
  expect(valueOf(callsLine(app), "query")).toBe("");
  expect(eventsOf(app).some((line) => line.startsWith("nav:task:809"))).toBe(false);
});

test("TUI: task-missing——view=task 无 taskId 显示缺任务面，不读线程", async () => {
  const app = await harness("task-missing");
  await app.waitFor("id:board-view-task-missing", { timeout: 20_000 });
  expect(app.shows("id:board-task-page")).toBe(false);
  expect(app.shows("id:board-queue")).toBe(false);
  expect(app.texts().join("\n")).toContain("没有指定任务");
  expect(messagesOf(app)).toBe(0);
  expect(valueOf(callsLine(app), "writes")).toBe("0");
});

test("TUI: channel——固定频道压过 initialQuery.channel，隐藏切换器，清空保留固定值", async () => {
  const app = await harness("channel");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  const line = callsLine(app);
  expect(valueOf(line, "query")).toBe("channel=tasks%2F777");
  expect(valueOf(line, "lastTasks")).toContain("channel=tasks%2F777");
  await app.press("id:board-filter-open");
  await app.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  expect(app.shows("id:board-channel-switcher")).toBe(false);
  expect(app.shows("id:board-filter-channel")).toBe(false);
  expect(app.shows("id:board-filter-label")).toBe(true);
  // Clear-all / reset keep the pinned channel.
  await app.press("id:board-filter-reset");
  await app.waitFor("text:/query:channel=tasks%2F777/", { timeout: 20_000 });
  expect(valueOf(callsLine(app), "query")).toBe("channel=tasks%2F777");
});

test("TUI: initial-query——initialQuery 只应用一次，project 被忽略；同属性重渲染不重放", async () => {
  const app = await harness("initial-query");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  const line = callsLine(app);
  // state all + label priority=high + archived wait for the first open; project
  // is forced empty even though initialQuery names one.
  expect(valueOf(line, "query")).toContain("state=all");
  expect(valueOf(line, "query")).toContain("label=priority%3Dhigh");
  expect(valueOf(line, "query")).toContain("archived=1");
  expect(valueOf(line, "query")).not.toContain("project");
  expect(app.shows("id:board-filter-project")).toBe(false);
  expect(eventsOf(app).some((entry) => entry.startsWith("query:state=all"))).toBe(true);
  // Change a filter, then re-render with the same props: the reader's choice
  // must stay (no re-application).
  await app.press("id:board-state-tab-completed");
  await app.waitFor("text:/query:state=completed/", { timeout: 20_000 });
  const completed = valueOf(callsLine(app), "query");
  expect(completed).toContain("state=completed");
  await app.press("id:harness-rerender");
  await app.waitFor("text:/rerender=1/", { timeout: 20_000 });
  await new Promise((resolve) => setTimeout(resolve, 120));
  expect(valueOf(callsLine(app), "query")).toBe(completed);
});

test("TUI: readonly（默认）——无回复框/动作/新建/管理面，零写入；种入的写入对话框不渲染", async () => {
  const app = await harness("readonly");
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  expect(app.shows("id:board-composer")).toBe(false);
  expect(app.shows("id:board-reply-input")).toBe(false);
  expect(app.shows("id:board-action-claim")).toBe(false);
  expect(app.shows("id:board-action-complete")).toBe(false);
  expect(app.shows("id:board-new-task")).toBe(false);
  expect(app.texts().join("\n")).toContain("任务 #809 的标题");
  // Shortcut help keeps navigation rows and omits write moves (the board
  // surface owns focus here, so its keymap is bound).
  await app.keyboard.press("shift+/");
  await app.waitFor("id:board-dialog-shortcuts", { timeout: 20_000 });
  const help = app.texts().join("\n");
  expect(help).toContain("下一行（队列）");
  expect(help).not.toContain("发送回复");
  await app.keyboard.press("escape");
  await app.waitFor("id:board-dialog-shortcuts", { state: "gone", timeout: 20_000 });
  // Even a seeded write dialog kind cannot render while readOnly.
  await app.press("id:harness-seed-dialog");
  await app.waitFor("text:seeded", { timeout: 20_000 });
  await new Promise((resolve) => setTimeout(resolve, 120));
  expect(app.shows("id:board-dialog-complete")).toBe(false);
  expect(writesOf(app)).toBe(0);
});

test("TUI: writable（readOnly:false）——回复与认领走注入传输并更新界面", async () => {
  const app = await harness("writable");
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  await app.waitFor("id:board-composer", { timeout: 20_000 });
  await app.waitFor("id:board-reply-input", { timeout: 20_000 });
  expect(app.shows("id:board-action-claim")).toBe(true);
  await app.type("id:board-reply-input", "可写路径走注入传输");
  await app.press("id:board-reply-send");
  await app.waitFor("text:/已回复：可写路径走注入传输/", { timeout: 20_000 });
  expect(writesOf(app)).toBeGreaterThanOrEqual(1);
  await app.press("id:board-action-claim");
  await app.waitFor("text:已认领 #809", { timeout: 20_000 });
  expect(writesOf(app)).toBeGreaterThanOrEqual(2);
});

test("TUI: empty/slots——默认空态，slots.empty 只替换默认零行分支，页头页脚带渲染", async () => {
  const empty = await harness("empty");
  await empty.waitFor("id:board-queue-empty", { timeout: 20_000 });
  expect(empty.texts().join("\n")).toContain("队列是空的");
  expect(empty.shows("id:board-queue-empty-new-task")).toBe(false);
  expect(empty.shows("id:host-slot-empty")).toBe(false);

  const slots = await harness("slots");
  await slots.waitFor("id:host-slot-header", { timeout: 20_000 });
  expect(slots.shows("id:host-slot-footer")).toBe(true);
  expect(slots.shows("id:host-slot-empty")).toBe(true);
  expect(slots.shows("id:board-queue-empty")).toBe(false);
  expect(slots.shows("id:board-state-tablist")).toBe(true);
  expect(slots.shows("id:board-slot-header")).toBe(true);
  expect(slots.shows("id:board-slot-footer")).toBe(true);

  // The filtered/archived/no-channel branches keep their own faces even when
  // slots.empty is supplied.
  const filtered = await harness("slots-filtered");
  await filtered.waitFor("id:board-queue-empty-filtered", { timeout: 20_000 });
  expect(filtered.shows("id:host-slot-empty")).toBe(false);
  expect(filtered.shows("id:board-queue-empty")).toBe(false);

  const archived = await harness("slots-archived");
  await archived.waitFor("id:board-queue-empty-archived", { timeout: 20_000 });
  expect(archived.shows("id:host-slot-empty")).toBe(false);

  const noChannels = await harness("slots-no-channels");
  await noChannels.waitFor("id:board-queue-empty-channels", { timeout: 20_000 });
  expect(noChannels.shows("id:host-slot-empty")).toBe(false);
});

test("TUI: error——队列 500 显示请求号与重试", async () => {
  const app = await harness("error");
  await app.waitFor("id:board-queue-error", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("req-embed-1");
  expect(app.shows("id:board-queue-retry")).toBe(true);
  expect(app.shows("id:board-state-tablist")).toBe(true);
});

test("TUI: board-401——只影响看板自身，store.auth 不变，同引擎 ChatView 仍渲染", async () => {
  const app = await harness("board-401");
  await app.waitFor("id:board-queue-error", { timeout: 20_000 });
  await app.waitFor("id:conversation-list", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("重新登录后回到这个页面");
  expect(callsLine(app)).toContain("auth=ok");
  expect(app.shows("id:board-page")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(true);
  // The sibling chat still renders its conversation.
  expect(app.texts().join("\n")).toContain("把 0.1.0 发布到生产环境。");
  expect(app.texts().join("\n")).toContain("需要你的确认");
});

test("TUI: permission-server-403——whoami 有 board.read，队列 403 显示 board.read 权限面", async () => {
  const app = await harness("permission-server-403");
  await app.waitFor("id:board-permission", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("board.read");
  expect(app.shows("id:board-queue")).toBe(false);
});

test("TUI: missing-board-read——有 task.read 时 DeniedGate 给迁移页，不是 board.read 权限面", async () => {
  const migrate = await harness("missing-board-read");
  await migrate.waitFor("id:board-migrate", { timeout: 20_000 });
  expect(migrate.shows("id:board-permission")).toBe(false);
  expect(migrate.texts().join("\n")).toContain("任务面已升级");
  const none = await harness("missing-board-read-none");
  await none.waitFor("id:board-not-found", { timeout: 20_000 });
  expect(none.shows("id:board-permission")).toBe(false);
  expect(none.texts().join("\n")).toContain("任务面不存在");
});

test("TUI: whoami-error——5xx 显示 board-view-error，无 board 读；重试后恢复", async () => {
  const app = await harness("whoami-error");
  await app.waitFor("id:board-view-error", { timeout: 20_000 });
  expect(app.shows("id:board-view-error-retry")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(false);
  let line = callsLine(app);
  expect(valueOf(line, "phase")).toBe("error");
  expect(valueOf(line, "read")).toBe("0");
  expect(Number(valueOf(line, "calls"))).toBe(1);
  // Retry installs again: this time whoami answers and the queue renders.
  await app.press("id:board-view-error-retry");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  line = callsLine(app);
  expect(valueOf(line, "phase")).toBe("ready");
  expect(valueOf(line, "read")).toBe("1");
  expect(valueOf(line, "paths")).toContain("/v1/board/tasks");
});

test("TUI: no-transport——无 data.transport 显示 no-transport 面，不发任何请求", async () => {
  const app = await harness("no-transport");
  await app.waitFor("id:board-view-no-transport", { timeout: 20_000 });
  expect(app.shows("id:board-queue")).toBe(false);
  expect(app.texts().join("\n")).toContain("这个视图没有任务面传输");
  expect(callsOf(app)).toBe(0);
  expect(valueOf(callsLine(app), "phase")).toBe("idle");
});

test("TUI: loading——队列读取未落地时显示骨架", async () => {
  const app = await harness("loading");
  await app.waitFor("id:board-queue-skeleton", { timeout: 20_000 });
  expect(app.shows("id:board-queue")).toBe(true);
});

test("TUI: no-nav——无处理器：行点击/返回/工作台都是 no-op，路由与事件日志不变", async () => {
  const app = await harness("no-nav");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  const routeBefore = valueOf(callsLine(app), "route");
  await app.press("id:board-row-809");
  await new Promise((resolve) => setTimeout(resolve, 150));
  expect(app.shows("id:board-queue")).toBe(true);
  expect(app.shows("id:board-task-page")).toBe(false);
  expect(eventsOf(app)).toEqual([]);
  expect(valueOf(callsLine(app), "route")).toBe(routeBefore);

  // A task view without handlers: the back button and Escape are no-ops too.
  const task = await harness("no-nav-task");
  await task.waitFor("id:board-task-card", { timeout: 20_000 });
  await task.press("id:board-task-back");
  await task.keyboard.press("escape");
  await new Promise((resolve) => setTimeout(resolve, 150));
  expect(eventsOf(task)).toEqual([]);
  expect(task.shows("id:board-task-page")).toBe(true);
  expect(valueOf(callsLine(task), "route")).toBe("workspace");

  // The permission face's workspace back is a no-op too when no handler is
  // supplied (the face still renders; the press emits nothing and stays put).
  const perm = await harness("no-nav-workspace");
  await perm.waitFor("id:board-permission", { timeout: 20_000 });
  await perm.press("id:page-permission-back");
  await new Promise((resolve) => setTimeout(resolve, 150));
  expect(eventsOf(perm)).toEqual([]);
  expect(perm.shows("id:board-permission")).toBe(true);
  expect(valueOf(callsLine(perm), "route")).toBe("workspace");
});

test("TUI: nav——处理器记录 task/back/workspace/query，路由不变；别名与 onNavigate 都跑", async () => {
  const app = await harness("nav");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.press("id:board-row-809");
  await app.waitFor("text:/task:809/", { timeout: 20_000 });
  await app.press("id:board-state-tab-completed");
  await app.waitFor("text:/query:state=completed/", { timeout: 20_000 });
  expect(callsLine(app)).toContain("route=workspace");
  expect(valueOf(callsLine(app), "object")).toBe("");
  // A task view: onOpenTask / onBack alias and onNavigate both fire; Escape
  // emits back only (no view:queue).
  const task = await harness("nav-task");
  await task.waitFor("id:board-task-card", { timeout: 20_000 });
  await task.keyboard.press("escape");
  await task.waitFor("text:back", { timeout: 20_000 });
  const events = eventsOf(task);
  expect(events).toContain("back");
  expect(events).toContain("nav:back");
  expect(events).not.toContain("view:queue");
  expect(events).not.toContain("queue");
  // The workspace CTA (permission back) emits workspace, no route change.
  const workspace = await harness("nav-workspace");
  await workspace.waitFor("id:board-permission", { timeout: 20_000 });
  await workspace.press("id:page-permission-back");
  await workspace.waitFor("text:workspace", { timeout: 20_000 });
  expect(eventsOf(workspace)).toContain("workspace");
  expect(valueOf(callsLine(workspace), "route")).toBe("workspace");
});

test("TUI: visibility——header:false 隐藏页头，filters:false 隐藏状态页签与筛选入口", async () => {
  const noHeader = await harness("visibility-header");
  await noHeader.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(noHeader.shows("id:board-header")).toBe(false);
  expect(noHeader.shows("id:board-view-tabs")).toBe(false);
  expect(noHeader.shows("id:board-queue")).toBe(true);

  const noFilters = await harness("visibility-filters");
  await noFilters.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(noFilters.shows("id:board-state-tablist")).toBe(false);
  expect(noFilters.shows("id:board-filter-open")).toBe(false);
  expect(noFilters.shows("id:board-header")).toBe(true);
  expect(noFilters.shows("id:board-row-809")).toBe(true);

  // visibility-all-on grants board.manage; the embed still hides management.
  const allOn = await harness("visibility-all-on");
  await allOn.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(valueOf(callsLine(allOn), "manage")).toBe("1");
  expect(allOn.shows("id:board-new-task")).toBe(false);
  expect(allOn.shows("id:board-channel-manage")).toBe(false);
  expect(allOn.shows("id:board-view-sync")).toBe(false);
  expect(allOn.shows("id:board-view-automation")).toBe(false);
});

test("TUI: theme——theme='dark' 设置方案，省略时保持宿主方案", async () => {
  const dark = await harness("theme-dark");
  await dark.waitFor("id:board-row-809", { timeout: 20_000 });
  await dark.waitFor("text:scheme=dark", { timeout: 20_000 });
  expect(dark.texts().join("\n")).toContain("scheme=dark");

  const omitted = await harness("theme-omitted");
  await omitted.waitFor("id:board-row-809", { timeout: 20_000 });
  await omitted.waitFor("text:scheme=light", { timeout: 20_000 });
  expect(omitted.texts().join("\n")).toContain("scheme=light");
  await omitted.press("id:harness-host-scheme-dark");
  await omitted.waitFor("text:scheme=dark", { timeout: 20_000 });
});

test("TUI: density——compact 收窄 chrome 间距，标签/行/内容不变", async () => {
  const comfortable = await harness("queue");
  await comfortable.waitFor("id:board-row-809", { timeout: 20_000 });
  const compact = await harness("density-compact");
  await compact.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(compact.texts().join("\n")).toContain("任务 #809 的标题");
  expect(compact.texts().join("\n")).toContain("任务队列");
  const rowA = comfortable.layout("id:board-row-809");
  const rowB = compact.layout("id:board-row-809");
  expect(rowA).toBeDefined();
  expect(rowB).toBeDefined();
  expect(rowB!.y).toBeLessThan(rowA!.y);
  expect(Math.abs(rowB!.height - rowA!.height)).toBeLessThanOrEqual(1);
});

test("TUI: layout——compact/wide 强制；600px 窗格在 1440 窗口按测量宽度走紧凑单栏", async () => {
  const forcedCompact = await harness("layout-compact");
  await forcedCompact.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(forcedCompact.shows("id:board-last-event")).toBe(false);

  const forcedWide = await harness("layout-wide", 390);
  await forcedWide.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(forcedWide.shows("id:board-last-event")).toBe(true);

  // auto: 390 viewport uses the measured width → compact.
  const autoNarrow = await harness("queue", 390);
  await autoNarrow.waitFor("id:board-row-809", { timeout: 20_000 });
  expect(autoNarrow.shows("id:board-last-event")).toBe(false);

  // 600px pane inside a 1440 window → measured compact (task page single column).
  const narrow = await harness("layout-narrow", 1440);
  await narrow.waitFor("id:board-task-page", { timeout: 20_000 });
  await narrow.waitFor("id:board-task-card", { timeout: 20_000 });
  const pane = narrow.layout("id:board-pane");
  const card = narrow.layout("id:board-task-card");
  expect(pane).toBeDefined();
  expect(card).toBeDefined();
  expect(pane!.width).toBeLessThanOrEqual(600);
  expect(card!.width).toBeLessThanOrEqual(600);
  expect(narrow.shows("id:board-task-card-scroll")).toBe(false);
  expect(narrow.layout("id:board-task-page")?.clipped).toBe(false);
});

test("TUI: chat-board——同引擎各有传输、whoami 只打到看板、按键只动焦点面、Escape 互不干扰", async () => {
  const app = await harness("chat-board");
  await app.waitFor("id:conversation-list", { timeout: 20_000 });
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.waitFor("text:需要你的确认", { timeout: 20_000 });
  const chatLine = app.texts().find((text) => text.startsWith("chat=")) ?? "";
  expect(chatLine).toContain("foreignBoard=0");
  expect(chatLine).toContain("foreignChat=0");
  expect(chatLine).toContain("chatBoard=0");
  expect(chatLine).toContain("boardSession=0");
  expect(chatLine).toContain("boardWhoami=1");
  expect(chatLine).toContain("chatWhoami=0");
  // Board opening a task emits the board intent only, never a chat nav.
  await app.press("id:board-row-809");
  await app.waitFor("text:/task:809/", { timeout: 20_000 });
  expect(app.texts().join("\n")).not.toContain("chat:nav:task");
  // Board owns focus: j moves its cursor (809 → 812).
  expect(app.texts().join("\n")).toContain("› #809");
  await app.keyboard.press("j");
  await app.waitFor("text:/› #812/", { timeout: 20_000 });
  // Focus the chat: a board key (j) and Escape in chat must not move the
  // board cursor or call board back.
  await app.press("id:transcript-keyboard-hint");
  const eventsBefore = eventsOf(app).length;
  await app.keyboard.press("j");
  await app.keyboard.press("shift+/");
  await app.keyboard.press("escape");
  await new Promise((resolve) => setTimeout(resolve, 200));
  expect(eventsOf(app).length).toBe(eventsBefore);
  expect(app.texts().join("\n")).toContain("› #812");
  expect(app.texts().join("\n")).not.toContain("› #809");
  expect(app.shows("id:board-dialog-shortcuts")).toBe(false);

  // Task view inside the same engine: Enter in the board thread does not
  // answer the chat decision; board Escape emits back only.
  const task = await harness("chat-board-task");
  await task.waitFor("id:conversation-list", { timeout: 20_000 });
  await task.waitFor("id:board-task-page", { timeout: 20_000 });
  await task.waitFor("text:需要你的确认", { timeout: 20_000 });
  await task.keyboard.press("enter");
  await new Promise((resolve) => setTimeout(resolve, 200));
  expect(task.texts().join("\n")).not.toContain("chat:decision:");
  await task.keyboard.press("escape");
  await task.waitFor("text:back", { timeout: 20_000 });
  const taskEvents = eventsOf(task);
  expect(taskEvents).toContain("back");
  expect(taskEvents).toContain("nav:back");
  expect(taskEvents).not.toContain("view:queue");
  expect(task.shows("id:approval-option-approve")).toBe(true);
}, 180_000);
