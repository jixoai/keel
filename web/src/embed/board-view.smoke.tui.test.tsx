// TUI matrix for the embeddable board view — change keel-embeddable-board-view,
// slices B3. The harness (board-view.smoke.harness.tsx) mounts
// KeelHarnessBoardView (and, for chat-board, a sibling KeelHarnessChatView)
// against injected origins/fetches and renders the host event log above it.
//
// Every case names the scenario it drives; the face assertions are visible
// text/accessibility state, the intent assertions are the harness event log,
// and the write assertions are the injected fetch's own method log — never the
// component's internal flags.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const zh = () => setLocale("zh-CN");
afterEach(() => setLocale(null));
const harness = (scenario: string, width = 1440) => {
  zh();
  return open("./board-view.smoke.harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

const callsLine = (app: { texts: () => string[] }) => app.texts().find((text) => text.startsWith("calls=")) ?? "";
const eventsOf = (app: { texts: () => string[] }) =>
  app.texts().filter((text) => /^(board:)?(open|nav|back|query|seeded)(:|$)/.test(text));
const writesOf = (app: { texts: () => string[] }) => {
  const match = /writes=(\d+)/.exec(callsLine(app));
  return match ? Number(match[1]) : -1;
};

test("TUI: board-view 队列——注入传输渲染只读队列，无写入口与管理面", async () => {
  const app = await harness("queue");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.waitFor("id:board-row-812", { timeout: 20_000 });
  // Read-only canvas: no composer, no task write actions, no new-task, no
  // channel management, no sync/automation tabs.
  expect(app.shows("id:board-new-task")).toBe(false);
  expect(app.shows("id:board-view-sync")).toBe(false);
  expect(app.shows("id:board-view-automation")).toBe(false);
  expect(app.shows("id:board-queue")).toBe(true);
  const texts = app.texts().join("\n");
  expect(texts).toContain("任务队列");
  expect(app.shows("id:keel-board-view")).toBe(true);
  expect(app.shows("id:board-page")).toBe(true);
});

test("TUI: board-view 可见性全开——embed 仍不渲染新建/频道管理/同步/自动化", async () => {
  const app = await harness("visibility-all-on");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  // board.manage is granted in this scenario (manage=1), so the visibility
  // gates — not a missing permission key — are what keeps management faces
  // out (design §2/§7).
  expect(callsLine(app)).toContain("manage=1");
  expect(app.shows("id:board-new-task")).toBe(false);
  expect(app.shows("id:board-channel-manage")).toBe(false);
  expect(app.shows("id:board-view-sync")).toBe(false);
  expect(app.shows("id:board-view-automation")).toBe(false);
  expect(app.texts().join("\n")).not.toContain("新建任务");
});

test("TUI: board-view 任务——行点击发出 open intent，任务页返回发出 back", async () => {
  const app = await harness("queue");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.press("id:board-row-809");
  await app.waitFor("text:open:809", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("nav:task");

  const task = await harness("task");
  await task.waitFor("id:board-task-page", { timeout: 20_000 });
  await task.waitFor("id:board-task-card", { timeout: 20_000 });
  await task.press("id:board-task-back");
  await task.waitFor("text:back", { timeout: 20_000 });
});

test("TUI: board-view task 无 taskId——显示 task-missing 面且不读线程", async () => {
  const app = await harness("task-missing");
  await app.waitFor("id:board-view-task-missing", { timeout: 20_000 });
  expect(app.shows("id:board-task-page")).toBe(false);
  const texts = app.texts().join("\n");
  expect(texts).toContain("没有指定任务");
});

test("TUI: board-view 无传输——显示 no-transport 面且不发任何请求", async () => {
  const app = await harness("no-transport");
  await app.waitFor("id:board-view-no-transport", { timeout: 20_000 });
  expect(app.shows("id:board-queue")).toBe(false);
  expect(app.texts().join("\n")).toContain("这个视图没有任务面传输");
  expect(callsLine(app)).toContain("calls=0");
});

test("TUI: board-view whoami 失败——显示 error 面与重试", async () => {
  const app = await harness("whoami-error");
  await app.waitFor("id:board-view-error", { timeout: 20_000 });
  expect(app.shows("id:board-view-error-retry")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(false);
  expect(callsLine(app)).toContain("phase=error");
});

test("TUI: board-view 频道固定——隐藏频道切换器，固定频道压过 initialQuery.channel", async () => {
  const app = await harness("channel");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.press("id:board-filter-open");
  await app.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  // The switcher is hidden when the host pins a channel; initialQuery.channel
  // never replaces the pin (the queue read still carries channel=tasks/777).
  expect(app.shows("id:board-channel-switcher")).toBe(false);
  expect(app.shows("id:board-filter-channel")).toBe(false);
  expect(app.shows("id:board-filter-label")).toBe(true);
  expect(app.texts().join("\n")).toContain("query:open:tasks/777::false:");
});

test("TUI: board-view initialQuery——一次应用，project 被忽略", async () => {
  const app = await harness("initial-query");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  const events = eventsOf(app);
  expect(events.some((line) => line.startsWith("query:all:"))).toBe(true);
  // The project filter is forced empty even when initialQuery names one.
  const texts = app.texts().join("\n");
  expect(texts).not.toContain("project-1");
  expect(app.shows("id:board-filter-project")).toBe(false);
});

test("TUI: board-view 只读——无回复框/动作/新建，零写入请求", async () => {
  const app = await harness("task");
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  // Read-only canvas: the composer, the write actions and the new-task entry
  // are absent; the task card and its history stay readable.
  expect(app.shows("id:board-composer")).toBe(false);
  expect(app.shows("id:board-reply-input")).toBe(false);
  expect(app.shows("id:board-action-claim")).toBe(false);
  expect(app.shows("id:board-action-complete")).toBe(false);
  expect(app.texts().join("\n")).toContain("任务 #809 的标题");
  expect(writesOf(app)).toBe(0);
  // The shortcut help keeps its read rows and omits the write moves.
  await app.keyboard.press("shift+/");
  await app.waitFor("id:board-dialog-shortcuts", { timeout: 20_000 });
  const help = app.texts().join("\n");
  expect(help).toContain("下一行（队列）");
  expect(help).toContain("打开任务");
  expect(help).not.toContain("标记失败");
  expect(help).not.toContain("发送回复");
});

test("TUI: board-view 只读状态翻转——已种入的写入对话框不渲染，不全写", async () => {
  const app = await harness("readonly-guard");
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  // Writable first: the action and the seeded dialog are real.
  await app.press("id:harness-seed-dialog");
  await app.waitFor("text:seeded", { timeout: 20_000 });
  await app.waitFor("id:board-dialog-complete", { timeout: 20_000 });
  expect(app.shows("id:board-dialog-complete")).toBe(true);
  // Close the dialog (its own scope owns Escape), then flip to readOnly:
  // resetBoardUi clears the dialog and the write kinds render structurally
  // only when !readOnly.
  await app.keyboard.press("escape");
  await app.waitFor("id:board-dialog-complete", { state: "gone", timeout: 20_000 });
  await app.press("id:harness-toggle-readonly");
  await app.waitFor("id:board-composer", { state: "gone", timeout: 20_000 });
  expect(app.shows("id:board-dialog-complete")).toBe(false);
  expect(app.shows("id:board-reply-input")).toBe(false);
  // No write dialog kind can render while readOnly, even if state is re-seeded.
  await app.press("id:harness-seed-dialog");
  await new Promise((resolve) => setTimeout(resolve, 120));
  expect(app.shows("id:board-dialog-complete")).toBe(false);
  // Flipping the prop back to writable restores the write surface: the
  // transition resets UI state (no dialog carried over), the composer
  // returns, and a fresh seed renders the write dialog again (the guard is
  // the readOnly prop, not a one-way latch).
  await app.press("id:harness-make-writable");
  await app.waitFor("id:board-composer", { timeout: 20_000 });
  expect(app.shows("id:board-dialog-complete")).toBe(false);
  await app.press("id:harness-seed-dialog");
  await app.waitFor("id:board-dialog-complete", { timeout: 20_000 });
  expect(writesOf(app)).toBe(0);
});

test("TUI: board-view 可写——认领/回复走注入传输并更新界面", async () => {
  const app = await harness("writable");
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  await app.waitFor("id:board-composer", { timeout: 20_000 });
  await app.waitFor("id:board-reply-input", { timeout: 20_000 });
  expect(app.shows("id:board-action-claim")).toBe(true);
  await app.type("id:board-reply-input", "只读之外的写入走注入传输");
  await app.press("id:board-reply-send");
  await app.waitFor("text:/已回复：只读之外的写入走注入传输/", { timeout: 20_000 });
  expect(writesOf(app)).toBeGreaterThanOrEqual(1);
  // A claim posts through the injected transport and updates the card state.
  await app.press("id:board-action-claim");
  await app.waitFor("text:已认领 #809", { timeout: 20_000 });
  expect(writesOf(app)).toBeGreaterThanOrEqual(2);
});

test("TUI: board-view 空态与 slots——默认空态被 slots.empty 替换，页头页脚带渲染", async () => {
  const empty = await harness("empty");
  await empty.waitFor("id:board-queue-empty", { timeout: 20_000 });
  expect(empty.texts().join("\n")).toContain("队列是空的");
  expect(empty.shows("id:board-queue-empty-new-task")).toBe(false);

  const slots = await harness("slots");
  await slots.waitFor("id:host-slot-header", { timeout: 20_000 });
  expect(slots.shows("id:host-slot-footer")).toBe(true);
  expect(slots.shows("id:host-slot-empty")).toBe(true);
  // The slot replaced the default zero-row face, not the whole queue chrome.
  expect(slots.shows("id:board-queue-empty")).toBe(false);
  expect(slots.shows("id:board-state-tablist")).toBe(true);
});

test("TUI: board-view 错误——队列 500 显示请求号与重试", async () => {
  const app = await harness("error");
  await app.waitFor("id:board-queue-error", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("req-embed-1");
  expect(app.shows("id:board-queue-retry")).toBe(true);
  expect(app.shows("id:board-state-tablist")).toBe(true);
});

test("TUI: board-view board 401——只影响看板自身，store.auth 不变", async () => {
  const app = await harness("board-401");
  await app.waitFor("id:board-queue-error", { timeout: 20_000 });
  // The board-local 401 is the board's own error/auth face (the auth sentence
  // and retry, never the host's login gate); store.auth is untouched.
  expect(app.texts().join("\n")).toContain("重新登录后回到这个页面");
  expect(callsLine(app)).toContain("auth=ok");
  expect(app.shows("id:board-page")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(true);
});

test("TUI: board-view 服务端 403——whoami 有 board.read，队列读 403 显示 board.read 权限面", async () => {
  const app = await harness("server-403");
  await app.waitFor("id:board-permission", { timeout: 20_000 });
  expect(app.texts().join("\n")).toContain("board.read");
  expect(app.shows("id:board-queue")).toBe(false);
});

test("TUI: board-view 缺 board.read——DeniedGate（有 task.read 给迁移页，否则 404）", async () => {
  const migrate = await harness("missing-read");
  await migrate.waitFor("id:board-migrate", { timeout: 20_000 });
  expect(migrate.shows("id:board-permission")).toBe(false);
  expect(migrate.texts().join("\n")).toContain("任务面已升级");

  const none = await harness("missing-read-none");
  await none.waitFor("id:board-not-found", { timeout: 20_000 });
  expect(none.shows("id:board-permission")).toBe(false);
  expect(none.texts().join("\n")).toContain("任务面不存在");
});

test("TUI: board-view 加载——队列读取未落地时显示骨架", async () => {
  const app = await harness("loading");
  await app.waitFor("id:board-queue-skeleton", { timeout: 20_000 });
  expect(app.shows("id:board-queue")).toBe(true);
});

test("TUI: board-view 无处理器——行点击/返回/工作台都是 no-op，路由不变", async () => {
  const app = await harness("no-nav");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  const before = app.texts().join("\n");
  await app.press("id:board-row-809");
  await new Promise((resolve) => setTimeout(resolve, 150));
  // No handler means no event and no navigation: the queue stays.
  expect(app.shows("id:board-queue")).toBe(true);
  expect(app.shows("id:board-task-page")).toBe(false);
  expect(app.texts().join("\n")).toBe(before);
});

test("TUI: board-view 查询事件——筛选变更通过 onQueryChange 通知，不写路由", async () => {
  const app = await harness("queue");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.press("id:board-state-tab-completed");
  await app.waitFor("text:/query:completed:/", { timeout: 20_000 });
  expect(eventsOf(app).some((line) => line.startsWith("query:completed:"))).toBe(true);
});

test("TUI: board-view 可见性——header:false 隐藏页头，filters:false 隐藏状态页签与筛选入口", async () => {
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
});

test("TUI: board-view 主题——theme='dark' 设置方案，省略时保持宿主方案", async () => {
  const dark = await harness("theme-dark");
  await dark.waitFor("id:board-row-809", { timeout: 20_000 });
  await dark.waitFor("text:scheme=dark", { timeout: 20_000 });
  expect(dark.texts().join("\n")).toContain("scheme=dark");

  const omitted = await harness("theme-omitted");
  await omitted.waitFor("id:board-row-809", { timeout: 20_000 });
  await omitted.waitFor("text:scheme=light", { timeout: 20_000 });
  expect(omitted.texts().join("\n")).toContain("scheme=light");
  // The omitted host keeps its own scheme live: a host-side switch lands.
  await omitted.press("id:harness-host-scheme-dark");
  await omitted.waitFor("text:scheme=dark", { timeout: 20_000 });
});

test("TUI: board-view 密度——compact 收窄 chrome 间距，行与文案不变", async () => {
  const comfortable = await harness("queue");
  await comfortable.waitFor("id:board-row-809", { timeout: 20_000 });
  const compact = await harness("density-compact");
  await compact.waitFor("id:board-row-809", { timeout: 20_000 });
  // Same rows and copy; the content column's vertical padding is tighter.
  expect(compact.texts().join("\n")).toContain("任务 #809 的标题");
  const rowA = comfortable.layout("id:board-row-809");
  const rowB = compact.layout("id:board-row-809");
  expect(rowA).toBeDefined();
  expect(rowB).toBeDefined();
  const contentA = comfortable.layout("id:board-content");
  const contentB = compact.layout("id:board-content");
  expect(contentA).toBeDefined();
  expect(contentB).toBeDefined();
  // Compact pulls the rows up while the row itself keeps its height (density
  // changes spacing only): content paddingTop 12→4 and gap 8→4 shift the first
  // row up by the difference, not by a rounding error.
  expect(rowB!.y).toBeLessThan(rowA!.y);
  expect(rowA!.y - rowB!.y).toBeGreaterThanOrEqual(8);
  expect(Math.abs(rowB!.height - rowA!.height)).toBeLessThanOrEqual(1);
});

test("TUI: board-view 布局——compact/wide 强制，auto 按测量宽度选单栏", async () => {
  const forcedCompact = await harness("layout-compact");
  await forcedCompact.waitFor("id:board-row-809", { timeout: 20_000 });
  // layout="compact" forces the phone layout on a wide viewport: the header
  // hides the desktop-only last-event line.
  expect(forcedCompact.shows("id:board-last-event")).toBe(false);

  const forcedWide = await harness("layout-wide", 390);
  await forcedWide.waitFor("id:board-row-809", { timeout: 20_000 });
  // layout="wide" forces the desktop layout on a phone viewport: the header
  // keeps the desktop-only last-event line.
  expect(forcedWide.shows("id:board-last-event")).toBe(true);
});

test("TUI: board-view 窄窗格——600px 窗格在 1440 窗口里按测量宽度走紧凑单栏", async () => {
  const app = await harness("layout-narrow");
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  const card = app.layout("id:board-task-card");
  expect(card).toBeDefined();
  // The measured 600px pane is narrower than the 1440 window: the compact
  // single-column task page renders (no inspector pane, no clipping).
  expect(card!.width).toBeLessThanOrEqual(600);
  expect(app.shows("id:board-task-card-scroll")).toBe(false);
  expect(app.layout("id:board-task-page")?.clipped).toBe(false);
});

test("TUI: 嵌入任务视图 Escape——发出 back，不发出 view:queue", async () => {
  const app = await harness("task");
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("id:board-task-card", { timeout: 20_000 });
  // A dialog owns Escape first: opening the shortcuts dialog and pressing
  // Escape must not emit back.
  await app.keyboard.press("shift+/");
  await app.waitFor("id:board-dialog-shortcuts", { timeout: 20_000 });
  await app.keyboard.press("escape");
  await new Promise((resolve) => setTimeout(resolve, 150));
  expect(app.texts().join("\n")).not.toContain("nav:back");
  // With the dialog closed, Escape on the task view emits back only.
  await app.waitFor("id:board-dialog-shortcuts", { state: "gone", timeout: 20_000 });
  await app.keyboard.press("escape");
  await app.waitFor("text:nav:back", { timeout: 20_000 });
  const events = eventsOf(app);
  expect(events).toContain("nav:back");
  expect(events).not.toContain("nav:view");
  expect(events).not.toContain("nav:queue");
});

test("TUI: 嵌入队列 Escape——无任务时是 no-op", async () => {
  const app = await harness("queue");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.keyboard.press("escape");
  await new Promise((resolve) => setTimeout(resolve, 150));
  expect(eventsOf(app)).toEqual([]);
});

test("TUI: board-view chat+board 同引擎——各自传输隔离、槽位互不清除、按键各自生效", async () => {
  const app = await harness("chat-board");
  await app.waitFor("id:conversation-list", { timeout: 20_000 });
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.waitFor("text:需要你的确认", { timeout: 20_000 });
  // Independent transports: each origin sees only its own paths, whoami hits
  // the board transport only, and neither view's requests leak to the other.
  const chatLine = app.texts().find((text) => text.startsWith("chat=")) ?? "";
  expect(chatLine).toContain("foreignBoard=0");
  expect(chatLine).toContain("foreignChat=0");
  expect(chatLine).toContain("chatBoard=0");
  expect(chatLine).toContain("boardSession=0");
  expect(chatLine).toContain("boardWhoami=1");
  expect(chatLine).toContain("chatWhoami=0");
  // Board opening a task emits its own intent only, never a chat nav.
  await app.press("id:board-row-809");
  await app.waitFor("text:board:open:809", { timeout: 20_000 });
  expect(app.texts().join("\n")).not.toContain("chat:nav:task");
  // While the board surface owns focus, j really moves its cursor (809 → 812);
  // the assertion below would be vacuous if j never worked on the board.
  expect(app.texts().join("\n")).toContain("› #809");
  await app.keyboard.press("j");
  await app.waitFor("text:/› #812/", { timeout: 20_000 });
  // Focus the chat view: a board key (j) and Escape in the chat must not move
  // the board cursor or call the board's back.
  // The terminal's keyboard hint puts focus on the chat transcript.
  await app.press("id:transcript-keyboard-hint");
  const eventsBefore = eventsOf(app).length;
  await app.keyboard.press("j");
  await app.keyboard.press("shift+/");
  await app.keyboard.press("escape");
  await new Promise((resolve) => setTimeout(resolve, 200));
  expect(eventsOf(app).length).toBe(eventsBefore);
  // Focus stayed in the chat: the board cursor is still on 812 (an unguarded
  // queue binding would wrap it back to 809).
  expect(app.texts().join("\n")).toContain("› #812");
  expect(app.texts().join("\n")).not.toContain("› #809");
  expect(app.shows("id:board-dialog-shortcuts")).toBe(false);
}, 180_000);

test("TUI: board-view chat+board 同引擎——看板任务视图 Escape 只发 back，不干扰聊天审批", async () => {
  const app = await harness("chat-board-task");
  await app.waitFor("id:conversation-list", { timeout: 20_000 });
  await app.waitFor("id:board-task-page", { timeout: 20_000 });
  await app.waitFor("text:需要你的确认", { timeout: 20_000 });
  // Enter in the board thread (its focus is on the surface) does not answer
  // the chat's approval card, and the chat's approval option still works.
  await app.keyboard.press("enter");
  await new Promise((resolve) => setTimeout(resolve, 200));
  expect(app.texts().join("\n")).not.toContain("chat:decision:");
  // The board task view's Escape emits back only (no view:queue intent).
  await app.keyboard.press("escape");
  await app.waitFor("text:board:back", { timeout: 20_000 });
  const events = eventsOf(app);
  expect(events).toContain("board:back");
  expect(events).toContain("board:nav:back");
  expect(events).not.toContain("board:nav:view");
  expect(events).not.toContain("board:nav:queue");
  // The sibling chat approval is still there and answerable.
  await app.press("id:approval-option-approve");
  await app.waitFor("text:/chat:decision:dec-release:approve/", { timeout: 20_000 });
}, 180_000);
