// TUI verification for the board — keel-board-v1 tasks 15.1–15.7/16.1.
//
// The success flows run on the app's own fixture transport (`?fixture=1`), so
// the real route, data layer, permissions and write paths are exercised. The
// five states and permission faces run in `harness.tsx` inside the app's
// module graph (a test's graph is not the app's). Every assertion is on
// visible text/accessibility state or a real transition, never on sample data.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { mobileItem, moreButton, openMoreSheet, openPrimaryNav, sidebarItem } from "../shell-test-helpers";

const zh = () => setLocale("zh-CN");
afterEach(() => setLocale(null));
const app = (width = 1440) => {
  zh();
  return open("../../../App.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};
const harness = (width: number, scenario: string) => {
  zh();
  return open("./harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};
/** The board harness with arbitrary launch params (a deep-linked task or the
 * actor-avatar image-path scenario). */
const harnessWith = (width: number, params: Record<string, unknown>) => {
  zh();
  return open("./harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params },
  });
};

async function openBoard(width = 1440) {
  const view = await app(width);
  await openPrimaryNav(view, "board");
  await view.waitFor("id:board-page", { timeout: 20_000 });
  return view;
}

/** The five Select controls live behind the one Filters entry at every width. */
async function openFilters(view: Awaited<ReturnType<typeof openBoard>>) {
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
}

async function closeFilters(view: Awaited<ReturnType<typeof openBoard>>) {
  // sg-v2.9.10's Sheet renders on the native Dialog layer; under the TUI host
  // its pane takes its content's height (macOS/web keep the full-height
  // panel), so a late Project row inside the sheet grows the body and moves
  // the Done footer down. Press only once Done's rect has held still for two
  // reads; if the press still raced a relayout (the rect moved after the
  // press and the sheet stayed open), press once more at the settled rect —
  // never blindly, so a genuinely dead Done control still fails the test.
  await view.waitFor("id:board-filter-done", { timeout: 20_000 });
  let settled = "";
  for (let i = 0; i < 40; i += 1) {
    const at = JSON.stringify(view.layout("id:board-filter-done"));
    if (at !== "" && at === settled) break;
    settled = at;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  await view.press("id:board-filter-done");
  await new Promise((resolve) => setTimeout(resolve, 100));
  if (view.shows("id:board-filter-sheet-body")) {
    const moved = JSON.stringify(view.layout("id:board-filter-done"));
    if (moved !== "" && moved !== settled) await view.press("id:board-filter-done");
  }
  await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
}

/** The same route at an exact viewport height, with a seeded device store:
 * the board's layout preference must be restored from `nsh/storage`. */
async function openBoardAt(width: number, height: number, storage?: Record<string, string>) {
  zh();
  const view = await open("../../../App.tsx", {
    width,
    height,
    // Explicit even when empty: every launch starts from a known device store,
    // so one test's disclosure preference cannot leak into the next.
    storage: storage ?? {},
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await openPrimaryNav(view, "board");
  await view.waitFor("id:board-page", { timeout: 20_000 });
  return view;
}

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;

async function openTask(view: Awaited<ReturnType<typeof open>>, id: string) {
  await view.press(`id:board-row-${id}`);
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
}

test("TUI: 手动快照入口称为重新读取；队列与任务页不显示该动作", async () => {
  const view = await openBoard(1440);
  await view.waitFor("id:board-header");
  expect(view.shows("id:board-refresh")).toBe(false);
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-header");
  expect(view.texts()).toContain("重新读取");
  await view.press("id:board-view-automation");
  await view.waitFor("id:board-header");
  expect(view.texts()).toContain("重新读取");
});

test("TUI: board 页头保持 28/34 紧凑标题（1280 与 390）", async () => {
  // #304 compacted the board title from 40/48 to 28/34; SheetHead now uses the
  // same title role by default, so both widths must stay on that scale.
  for (const width of [1280, 390] as const) {
    const view = await openBoard(width);
    await view.waitFor("id:board-header-title");
    expect(view.spanStyle("id:board-header-title >> text:任务队列").fontSize).toBe(28);
    expect(view.spanStyle("id:board-header-title >> text:任务队列").lineHeight).toBe(34);
  }
}, 120_000);

test("TUI: 任务队列——状态 tabs、最早优先、行内状态/依赖/租约，筛选与分页保留", async () => {
  const view = await openBoard(1440);
  await view.waitFor("id:board-queue");
  const texts = view.texts().join("\n");
  expect(texts).toContain("任务队列");
  expect(texts).toContain("最早优先");
  // The fixture's roots are 798/809/812/814/816/818/820/822/824; the open tab
  // keeps the four working states and hides terminal rows.
  expect(view.shows("id:board-row-798")).toBe(true);
  expect(view.shows("id:board-row-812")).toBe(true);
  expect(view.shows("id:board-row-818")).toBe(false);
  expect(view.accessibility("id:board-row-state-812")?.label).toBe("已认领");
  expect(view.accessibility("id:board-row-state-798")?.label).toBe("等待依赖");
  // The terminal has no hover or background wash: the selected row carries a
  // glyph prefix, and the keyboard hint names the keys.
  expect(texts).toContain("› #798");
  expect(texts).toContain("j/k 移动 · Enter 打开 · / 筛选");
  expect(view.accessibility("id:board-keyboard-hint")?.role).toBe("button");
  await view.keyboard.press("j");
  await view.waitFor("text:/› #809/", { timeout: 20_000 });
  await view.keyboard.press("k");
  await view.waitFor("text:/› #798/", { timeout: 20_000 });
  expect(texts).toContain("前置 0/2");
  expect(texts).toContain("已认领");
  // The claimed row's countdown is local text, not a server "live" claim.
  expect(texts).toMatch(/剩余 \d/);
  // Filters are real controls behind the one Filters entry; the archived
  // toggle shows the archived row and no open rows.
  await openFilters(view);
  await view.press("id:board-filter-archive");
  await view.waitFor("id:board-row-826", { timeout: 20_000 });
  await view.waitUntil(() => !view.shows("id:board-row-812"), { timeout: 20_000 });
  expect(view.shows("id:board-row-812")).toBe(false);
  expect(view.accessibility("id:board-row-state-826")?.label).toBe("已完成");
  await view.press("id:board-filter-clear");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  await closeFilters(view);
  // Completed is one state tab away; the row shows its terminal badge.
  await view.press("id:board-state-tab-completed");
  await view.waitFor("id:board-row-818", { timeout: 20_000 });
  await view.waitUntil(() => !view.shows("id:board-row-812"), { timeout: 20_000 });
  expect(view.shows("id:board-row-812")).toBe(false);
}, 120_000);

test("TUI: Project 筛选只显示项目 Bot 的任务，打开任务保留筛选并可返回项目", async () => {
  const view = await harness(1440, "project-filter");
  await view.waitFor("id:board-row-798", { timeout: 20_000 });
  // The sample Project includes bot-support; #798 (for) and #824 (for) are
  // its Board work. #812 is the same viewer's claim but not this Project's Bot.
  expect(view.shows("id:board-row-824")).toBe(true);
  expect(view.shows("id:board-row-812")).toBe(false);
  expect(view.shows("id:board-row-809")).toBe(false);
  await openFilters(view);
  expect(view.shows("id:board-filter-project")).toBe(true);
  await closeFilters(view);
  expect(view.texts().join("\n")).toContain("项目：发布准备");
  // A task thread keeps the Project filter in the address, and Back returns to
  // the filtered queue (not an unfiltered one).
  await view.press("id:board-row-824");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  await view.press("id:board-task-back");
  await view.waitFor("id:board-row-824", { timeout: 20_000 });
  expect(view.shows("id:board-row-812")).toBe(false);
  // 返回项目 selects Projects mode and expands the Project.
  await view.press("id:board-project-back");
  await view.waitFor("text:/route=workspace project=project-filter/", { timeout: 20_000 });
}, 120_000);

test("TUI: Project 筛选空态说明已读取窗口，并给出返回项目", async () => {
  const view = await harness(1440, "project-empty");
  await view.waitFor("id:board-queue-empty-project", { timeout: 20_000 });
  const texts = view.texts().join("\n");
  expect(texts).toContain("当前已读取的任务里没有这个项目的工作");
  expect(view.shows("id:board-project-empty-back")).toBe(true);
  // The project filter itself is available; only the intersection is empty.
  await openFilters(view);
  expect(view.shows("id:board-filter-project")).toBe(true);
  await closeFilters(view);
}, 120_000);

test("TUI: 归档 + Project 同时筛选的空队列只显示归档空态 (issue #747 review P2)", async () => {
  // Both filters are on and the queue is empty. `boardQueueStateOf` gives the
  // archived face priority over the Project window; the rendered branches
  // must agree, or two zero-row empty states appear at once.
  const view = await harness(1440, "project-empty-archived");
  await view.waitFor("id:board-queue-empty-archived", { timeout: 20_000 });
  expect(view.shows("id:board-queue-empty-project")).toBe(false);
  expect(view.shows("id:board-queue-empty-filtered")).toBe(false);
  expect(view.shows("id:board-queue-empty")).toBe(false);
  expect(view.texts().join("\n")).toContain("还没有归档任务");
}, 120_000);

test("TUI: 新建任务禁用原因覆盖无频道/未选频道/缺说明/label 非法（文案不重复）(issue #747 review P3)", async () => {
  // Each disabled face names why Create is stopped; the label error is shown
  // once at the field, not repeated in the reason note.
  const noChannel = await harness(1440, "new-task-no-channel");
  await noChannel.waitFor("id:board-new-task-reason", { timeout: 20_000 });
  expect(noChannel.texts().join("\n")).toContain("当前没有可用的任务频道");
  expect(noChannel.enabled("id:board-new-task-submit")).toBe(false);

  const missing = await harness(1440, "new-task-channel-missing");
  await missing.waitFor("id:board-new-task-reason", { timeout: 20_000 });
  expect(missing.texts().join("\n")).toContain("还没有选择频道");
  expect(missing.enabled("id:board-new-task-submit")).toBe(false);

  const label = await harness(1440, "success");
  await label.waitFor("id:board-queue", { timeout: 20_000 });
  await label.press("id:board-new-task");
  await label.waitFor("id:board-new-task-text", { timeout: 20_000 });
  expect(label.texts().join("\n")).toContain("请先用一句话描述任务");
  expect(label.enabled("id:board-new-task-submit")).toBe(false);
  await label.type("id:board-new-task-text", "一句话任务");
  await label.type("id:board-new-task-label-key", "board.read");
  await label.waitFor("id:board-new-task-label-error", { timeout: 20_000 });
  expect(label.texts().join("\n")).toContain("系统标签由任务状态维护");
  expect(label.shows("id:board-new-task-reason")).toBe(false);
  expect(label.enabled("id:board-new-task-submit")).toBe(false);
}, 120_000);

test("TUI: Project 筛选缺少 project.read 时给权限面，不显示未过滤队列", async () => {
  const view = await harness(1440, "project-permission");
  await view.waitFor("id:board-project-permission", { timeout: 20_000 });
  await openFilters(view);
  expect(view.shows("id:board-filter-project")).toBe(false);
  await closeFilters(view);
  expect(view.shows("id:board-row-798")).toBe(false);
  // The permission face states the consequence and keeps raw keys out of the
  // reader's copy; the clear action is the next step.
  expect(view.texts().join("\n")).toContain("当前账号没有按项目筛选的权限；清除筛选后可继续查看全部任务。");
  expect(view.texts().join("\n")).not.toContain("project.read");
  await view.press("id:board-project-clear-permission");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
}, 120_000);

test("TUI: Project 筛选读取失败时给错误面与重试", async () => {
  const view = await harness(1440, "project-error");
  await view.waitFor("id:board-project-error", { timeout: 20_000 });
  expect(view.shows("id:board-project-retry")).toBe(true);
  expect(view.shows("id:board-row-798")).toBe(false);
}, 120_000);

test("TUI: 冷启动 /board 也提供 Project 筛选（无需先访问工作页）", async () => {
  const view = await harness(1440, "project-cold");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  await openFilters(view);
  await view.waitFor("id:board-filter-project", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("全部项目");
}, 120_000);

test("TUI: 没有 project.read 时不出现 Project 筛选", async () => {
  const noRead = await harness(1440, "project-cold-no-read");
  await noRead.waitFor("id:board-row-812", { timeout: 20_000 });
  await openFilters(noRead);
  expect(noRead.shows("id:board-filter-project")).toBe(false);
  await closeFilters(noRead);
  expect(noRead.texts().join("\n")).not.toContain("全部项目");
}, 120_000);

test("TUI: Board actor 晚到后 Project 筛选重新推导，不冻结为空窗口", async () => {
  const view = await harness(1440, "project-late-actors");
  await openFilters(view);
  await view.waitFor("id:board-filter-project", { timeout: 20_000 });
  await closeFilters(view);
  // The delayed actor derivation must resolve into the Project window rather
  // than freezing the first (empty) pass: the row appears and the debug line
  // reaches projectActors=1.
  await view.waitFor("id:board-row-824", { timeout: 20_000 });
  await view.waitFor("text:/projectActors=1/", { timeout: 10_000 });
  expect(view.shows("id:board-queue-empty-project")).toBe(false);
}, 120_000);

test("TUI: 冷启动 ?project= 先显示加载面，读取完成后才显示筛选结果", async () => {
  const view = await harness(1440, "project-slow");
  await view.waitFor("id:board-project-loading", { timeout: 10_000 });
  expect(view.shows("id:board-project-error")).toBe(false);
  expect(view.shows("id:board-row-824")).toBe(false);
  await view.waitFor("id:board-row-824", { timeout: 20_000 });
  expect(view.shows("id:board-project-loading")).toBe(false);
  expect(view.shows("id:board-project-error")).toBe(false);
}, 120_000);

test("TUI: Filters 的 Escape 关闭后保留已选筛选（1280 + 390）", async () => {
  for (const width of [1280, 390]) {
    const view = await openBoardAt(width, width === 390 ? 844 : 900);
    await view.waitFor("id:board-queue", { timeout: 20_000 });
    await view.press("id:board-filter-open");
    await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
    await view.press("id:board-filter-archive");
    await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
    await view.keyboard.press("escape");
    await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
    await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
    expect(view.shows("id:board-filter-chip-archived")).toBe(true);
  }
}, 120_000);

test("TUI: closed Filters releases Escape — Sync Escape returns to the queue", async () => {
  const view = await openBoardAt(1280, 900);
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  const bindings = () => view.accessibility("id:board-keyboard-hint")?.description?.split("filters-escape:")[1];
  expect(bindings()).toBe("0");
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  expect(bindings()).toBe("1");
  await view.press("id:board-filter-archive");
  await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
  await view.press("id:board-filter-done");
  await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
  // The sheet's Escape binding must be removed with the sheet, not left behind
  // to own the key in another view. The hidden accessibility value is the live
  // bind count, so a missing cleanup turns this red.
  expect(bindings()).toBe("0");
  await new Promise((resolve) => setTimeout(resolve, 400));
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  // If the sheet's Escape binding leaked past its unmount, that modal-scope
  // binding wins and the page's "Escape returns to the queue" never runs.
  await view.keyboard.press("escape");
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  expect(view.shows("id:board-sync")).toBe(false);
  expect(bindings()).toBe("0");
}, 120_000);

test("TUI: 1280 频道入口只在 Filters 内，页头不再有「频道与视图」折叠行", async () => {
  const view = await openBoardAt(1280, 900);
  await view.waitFor("id:board-queue");
  expect(view.shows("id:board-view-queue")).toBe(true);
  expect(view.shows("id:board-context-disclosure")).toBe(false);
  expect(view.shows("id:board-context-toggle")).toBe(false);
  expect(view.shows("id:board-channel-switcher")).toBe(false);
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-channel-switcher", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("全部频道");
  await view.press("text:完成");
  await view.waitFor("id:board-channel-switcher", { state: "gone", timeout: 20_000 });
}, 120_000);

test("TUI: 1280/390 首屏——工作区占比达标，频道入口在 Filters 内且无溢出", async () => {
  // The work surface must own the first screen at both accepted sizes. The
  // channel control moved from a second header disclosure to the one Filters
  // sheet; the first screen gains that band back instead of losing it.
  for (const [width, height, queueShareFloor] of [
    [1280, 900, 0.65],
    [390, 844, 0.58],
  ] as const) {
    const view = await openBoardAt(width, height);
    await view.waitFor("id:board-queue", { timeout: 20_000 });
    const page = view.layout("id:board-page");
    const queue = view.layout("id:board-queue");
    expect(page).toBeDefined();
    expect(queue).toBeDefined();
    expect(page!.clipped).toBe(false);
    expect(queue!.clipped).toBe(false);
    // No horizontal overflow: the work surface must stay inside the page. The
    // terminal host draws a 2px gutter (CI measured 392 for a 390 viewport),
    // so 4px is the bounded tolerance; anything past that is a product
    // overflow, not host rounding.
    const edgeLimit = width + 4;
    expect(page!.x).toBeGreaterThanOrEqual(0);
    expect(right(page!)).toBeLessThanOrEqual(edgeLimit);
    expect(queue!.x).toBeGreaterThanOrEqual(0);
    expect(right(queue!)).toBeLessThanOrEqual(edgeLimit);
    expect(right(queue!)).toBeLessThanOrEqual(right(page!));
    expect(queue!.height / page!.height).toBeGreaterThanOrEqual(queueShareFloor);

    // The header has no second channel disclosure at either width.
    expect(view.shows("id:board-context-disclosure")).toBe(false);
    expect(view.shows("id:board-channel-switcher")).toBe(false);
    await view.press("id:board-filter-open");
    await view.waitFor("id:board-filter-channel", { timeout: 20_000 });
    expect(view.shows("id:board-channel-switcher")).toBe(true);
    await view.press("text:完成");
    await view.waitFor("id:board-filter-channel", { state: "gone", timeout: 20_000 });
    const restored = view.layout("id:board-queue");
    expect(restored).toBeDefined();
    expect(restored!.height / page!.height).toBeGreaterThanOrEqual(queueShareFloor);

    // The task page is the other work surface: it must not clip, and the
    // 390 card's copy-link stays a complete target inside the card and page
    // (no half-line cut at the card bottom). Share floors are browser-only
    // (see the comment above).
    await openTask(view, "809");
    await view.waitFor("id:board-task-card", { timeout: 20_000 });
    const taskRoot = view.layout("id:board-page");
    const taskPage = view.layout("id:board-task-page");
    const taskCard = view.layout("id:board-task-card");
    const copyLink = view.layout("id:board-task-copy-link");
    expect(taskRoot).toBeDefined();
    expect(taskPage).toBeDefined();
    expect(taskCard).toBeDefined();
    expect(copyLink).toBeDefined();
    expect(taskPage!.clipped).toBe(false);
    expect(right(taskPage!)).toBeLessThanOrEqual(edgeLimit);
    expect(right(taskPage!)).toBeLessThanOrEqual(right(taskRoot!));
    expect(copyLink!.clipped).toBe(false);
    expect(copyLink!.x).toBeGreaterThanOrEqual(taskPage!.x);
    expect(right(copyLink!)).toBeLessThanOrEqual(right(taskPage!));
    expect(copyLink!.y).toBeGreaterThanOrEqual(taskPage!.y);
    expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(taskPage!));
    expect(copyLink!.x).toBeGreaterThanOrEqual(taskCard!.x);
    expect(right(copyLink!)).toBeLessThanOrEqual(right(taskCard!));
    expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(taskCard!) + 1);
  }
}, 180_000);

test("TUI: 任务队列断线——无刷新按钮，显示断线与重连，重连恢复实时", async () => {
  const view = await harness(1440, "stream-disconnect");
  await view.waitFor("id:board-queue");
  // The realtime queue never offers a manual refresh control.
  expect(view.shows("id:board-refresh")).toBe(false);
  await view.waitFor("id:board-connection", { timeout: 20_000 });
  const texts = view.texts().join("\n");
  expect(texts).toContain("实时连接已断开");
  expect(texts).toContain("断开前的数据");
  expect(view.shows("id:board-reconnect")).toBe(true);
  expect(view.accessibility("id:board-live")?.label).not.toBe("实时");
  const rowWasThere = view.shows("id:board-row-812");
  await view.press("id:board-reconnect");
  await view.waitUntil(() => !view.shows("id:board-connection"), { timeout: 20_000 });
  expect(view.accessibility("id:board-live")?.label).toBe("实时");
  expect(view.texts()).toContain("已恢复实时更新");
  expect(view.shows("id:board-refresh")).toBe(false);
  expect(view.shows("id:board-row-812")).toBe(rowWasThere);
}, 120_000);

test("TUI: 任务队列断线——传输自行恢复后自动清掉断线态", async () => {
  const view = await harness(1440, "stream-auto-recover");
  await view.waitFor("id:board-queue");
  await view.waitFor("id:board-connection", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("实时连接已断开");
  await view.waitUntil(() => !view.shows("id:board-connection"), { timeout: 20_000 });
  expect(view.accessibility("id:board-live")?.label).toBe("实时");
  expect(view.texts()).toContain("已恢复实时更新");
  expect(view.shows("id:board-refresh")).toBe(false);
}, 120_000);

test("TUI: 任务队列断线——offline 态显示已断开，重连恢复", async () => {
  const view = await harness(1440, "stream-offline");
  await view.waitFor("id:board-queue");
  await view.waitFor("id:board-connection", { timeout: 20_000 });
  const texts = view.texts().join("\n");
  expect(texts).toContain("实时连接已断开");
  expect(texts).toContain("断开前的数据");
  expect(view.accessibility("id:board-live")?.label).toBe("已断开");
  expect(view.shows("id:board-reconnect")).toBe(true);
  await view.press("id:board-reconnect");
  await view.waitUntil(() => !view.shows("id:board-connection"), { timeout: 20_000 });
  expect(view.accessibility("id:board-live")?.label).toBe("实时");
}, 120_000);

test("TUI: 任务页缓存根 stale——页内重试可恢复", async () => {
  const view = await harnessWith(1440, { scenario: "task-stale", task: "809" });
  await view.waitFor("id:board-task-page");
  await view.waitFor("id:board-task-stale", { timeout: 20_000 });
  expect(view.shows("id:board-task-retry")).toBe(true);
  const staleTexts = view.texts().join("\n");
  expect(staleTexts).toContain("本次任务读取失败");
  expect(staleTexts).toContain("任务读取失败");
  expect(staleTexts).not.toContain("实时更新中断");
  // A failed thread read is not proof that the SSE stream is down.
  expect(view.accessibility("id:board-live")?.label).toBe("实时");
  await view.press("id:board-task-retry");
  await view.waitUntil(() => !view.shows("id:board-task-stale"), { timeout: 20_000 });
  expect(view.shows("id:board-task-page")).toBe(true);
  expect(view.shows("id:board-task-error")).toBe(false);
}, 120_000);

test("TUI: 队列翻页失败且传输没有 message 时显示兜底「读取失败」", async () => {
  const view = await harness(1440, "queue-stale-empty-message");
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  await view.waitFor("id:board-load-more", { timeout: 20_000 });
  await view.press("id:board-load-more");
  await view.waitFor("id:board-queue-stale", { timeout: 20_000 });
  // The rejection carried no message (`throw ""`): the banner must name the
  // failed read with its own fallback instead of rendering a dangling colon.
  expect(view.texts().join("\n")).toContain("读取失败");
}, 120_000);

test("TUI: 任务页——claim 丢失单一真相，正常任务完成与回复", async () => {
  const view = await openBoard(1440);
  await openTask(view, "812");
  await view.waitFor("id:board-task-card");
  const texts = view.texts().join("\n");
  expect(texts).toContain("修复结算页偶发重复扣款");
  // The fixture's #812 is held by this account, but this tab has no token:
  // one truth, no countdown/progress, and no token-bearing or endpoint-less
  // action. takeover/force release have no board v0.1.1 endpoint.
  expect(view.shows("id:board-claim-lost")).toBe(true);
  expect(view.shows("id:board-task-lease")).toBe(false);
  expect(view.shows("id:board-task-lease-progress")).toBe(false);
  expect(texts).not.toContain("剩余");
  expect(view.shows("id:board-action-complete")).toBe(false);
  expect(view.shows("id:board-action-renew")).toBe(false);
  expect(view.shows("id:board-action-fail")).toBe(false);
  expect(view.shows("id:board-action-block")).toBe(false);
  expect(view.shows("id:board-action-takeover")).toBe(false);
  expect(view.shows("id:board-action-release.force")).toBe(false);
  expect(texts).not.toContain("收回认领");
  expect(texts).toContain("等待租约到期后可重新认领");
  // A ready task keeps the normal journey: claim, complete, reply.
  await view.press("id:board-task-back");
  await view.waitFor("id:board-queue");
  await openTask(view, "809");
  await view.waitFor("id:board-task-card");
  await view.keyboard.press("c");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("已认领 #809");
  await view.keyboard.press("e");
  await view.waitFor("id:board-dialog-complete");
  await view.type("id:board-dialog-complete-input", "已修复并压测通过。");
  await view.press("id:board-dialog-complete-submit");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("已完成 #809");
  expect(view.accessibility("id:board-task-state")?.label).toBe("已完成");
  // A finished task leaves the complete/renew actions; reply remains.
  expect(view.shows("id:board-action-complete")).toBe(false);
  // The reply composer is a real write; its draft clears on success.
  await view.type("id:board-reply-input", "完成记录：压测 200 次无重复扣款。");
  await view.press("id:board-reply-send");
  await view.waitFor("text:/压测 200 次无重复扣款/", { timeout: 20_000 });
  expect(view.value("id:board-reply-input")).toBe("");
}, 120_000);

test("TUI: 可认领任务——认领后出现续租/完成，释放回到 ready", async () => {
  const view = await openBoard(1440);
  await openTask(view, "809");
  await view.waitFor("id:board-task-card");
  expect(view.shows("id:board-action-claim")).toBe(true);
  expect(view.shows("id:board-action-complete")).toBe(false);
  // The card's action row can sit below the terminal viewport; the keyboard
  // path is the accessible one and is what a TUI operator uses.
  await view.keyboard.press("c");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("已认领 #809");
  expect(view.accessibility("id:board-task-state")?.label).toBe("已认领");
  expect(view.shows("id:board-action-complete")).toBe(true);
  expect(view.shows("id:board-action-renew")).toBe(true);
  await view.keyboard.press("l");
  await view.waitFor("id:board-dialog-release");
  await view.press("label:释放");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("已释放 #809");
  expect(view.accessibility("id:board-task-state")?.label).toBe("可认领");
}, 120_000);

test("TUI: 回复空态、筛选无结果、完成筛选与返回队列", async () => {
  const view = await openBoard(1440);
  await openTask(view, "816");
  await view.waitFor("id:board-thread-empty");
  expect(view.texts()).toContain("还没有回复");
  expect(view.shows("id:board-action-claim")).toBe(true);
  await view.press("id:board-task-back");
  await view.waitFor("id:board-queue");
  await view.press("id:board-state-tab-all");
  await view.waitFor("id:board-row-822", { timeout: 20_000 });
  expect(view.accessibility("id:board-row-state-822")?.label).toBe("已取消");
  expect(view.texts()).toContain("已取消");
}, 120_000);

test("TUI: 同步——入口、lag/凭据/死信、重试与收件箱", async () => {
  const view = await openBoard(1440);
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  const texts = view.texts().join("\n");
  expect(texts).toContain("同步");
  expect(view.shows("id:board-sync-entry-slack")).toBe(true);
  expect(view.shows("id:board-sync-entry-github")).toBe(true);
  expect(view.shows("id:board-sync-credential-github")).toBe(true);
  expect(texts).toContain("凭据失效");
  expect(texts).toContain("凭据缺失");
  // board v0.1.2 sends real targets, lag and 24h failures, so there is no
  // backend-gap note and no repeated "unknown" metric.
  expect(texts).not.toContain("滞后未知");
  expect(texts).not.toContain("目标 · 未知");
  expect(texts).toContain("最老");
  expect(texts).toContain("24h 失败");
  expect(view.shows("id:board-sync-lag-slack")).toBe(true);
  expect(view.shows("id:board-sync-backend-gap-slack")).toBe(false);
  expect(view.shows("id:board-sync-targets-empty-slack")).toBe(false);
  // Raw provider errors are not product copy.
  expect(texts).toContain("平台限流，稍后重试");
  expect(texts).toContain("平台签名已过期");
  expect(texts).not.toContain("provider answered 429");
  expect(texts).toContain("死信 · 2");
  expect(view.shows("id:board-sync-retry-all")).toBe(true);
  await view.press("id:board-sync-retry-all");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  await view.waitFor("text:/死信 · 0/", { timeout: 20_000 });
  // Clearing dead letters must not turn credential failures into "all clear".
  expect(view.texts().join("\n")).not.toContain("暂无已知故障");
  expect(view.texts().join("\n")).toContain("凭据问题会让对应入口停止收发");
  await view.press("id:board-sync-inbox-open-slack");
  await view.waitFor("text:/收件箱 · Slack/", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("不显示正文或凭据");
}, 120_000);

test("TUI: 同步缺失字段——一句缺口说明，不伪造指标", async () => {
  const view = await harness(1440, "sync-missing");
  await view.waitFor("id:board-sync-entry-slack", { timeout: 20_000 });
  expect(view.shows("id:board-sync-backend-gap-slack")).toBe(true);
  expect(view.shows("id:board-sync-lag-slack")).toBe(false);
  expect(view.shows("id:board-sync-failures24h-slack")).toBe(false);
  expect(view.shows("id:board-sync-targets-empty-slack")).toBe(false);
  expect(view.texts().join("\n")).toContain("暂未上报");
  expect(view.texts().join("\n")).not.toContain("滞后未知");
}, 120_000);

test("TUI: 390 同步——出站失败说明换行，重试出站/重试死信都在视口内", async () => {
  const view = await openBoard(390);
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  // TUI smoke only: the terminal host wraps and narrows instead of clipping,
  // so this case passes with the P0-3 fix reverted. The real 390 clip (retry
  // right=531 before the fix) is guarded by board.web.test.tsx under
  // `nsh test --target web`.
  // The card's recovery actions are the only way out of a failed mirror; on a
  // phone neither may sit past the right edge.
  for (const id of ["board-sync-retry-slack", "board-sync-retry-outbox-slack"]) {
    const button = view.layout(`id:${id}`);
    expect(button).toBeDefined();
    expect(button?.x ?? -1).toBeGreaterThanOrEqual(0);
    expect((button?.x ?? 0) + (button?.width ?? 0)).toBeLessThanOrEqual(390);
  }
  // Scroll to the outbound failure rows: the explanation wraps inside the card
  // and the retry button gets its own row, right-aligned, inside the viewport.
  await view.scroll("id:board-sync-scroll", 4000);
  await view.waitFor("id:board-sync-failure-delivery-77", { timeout: 20_000 });
  const row = view.layout("id:board-sync-failure-delivery-77");
  expect(row).toBeDefined();
  expect(row?.x ?? -1).toBeGreaterThanOrEqual(0);
  expect((row?.x ?? 0) + (row?.width ?? 0)).toBeLessThanOrEqual(390);
  const error = view.layout("id:board-sync-failure-error-delivery-77");
  expect(error).toBeDefined();
  expect((error?.x ?? 0) + (error?.width ?? 0)).toBeLessThanOrEqual(390);
  const retry = view.layout("id:board-sync-failure-retry-delivery-77");
  expect(retry).toBeDefined();
  expect(retry?.clipped).toBe(false);
  expect((retry?.x ?? 0) + (retry?.width ?? 0)).toBeLessThanOrEqual(390);
  // And it is a real target: the retry clears the failure and reports it.
  await view.press("id:board-sync-failure-retry-delivery-77");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  await view.waitUntil(() => !view.shows("id:board-sync-failure-delivery-77"), { timeout: 20_000 });
}, 120_000);

test("TUI: 自动化——watcher 开关、schedule 权限被回收只能取消", async () => {
  const view = await openBoard(1440);
  await view.press("id:board-view-automation");
  await view.waitFor("id:board-automation", { timeout: 20_000 });
  const texts = view.texts().join("\n");
  expect(texts).toContain("监视器");
  expect(texts).toContain("triage-inbox");
  expect(texts).toContain("定时任务");
  expect(view.shows("id:board-schedule-revoked-legacy-reminder")).toBe(true);
  expect(texts).toContain("已自动停发");
  // Unknown run stats are hidden, not printed as a value; the canceled row
  // has no cancel action, and the dead row's clear is the only destructive one.
  expect(texts).not.toContain("最近 未知");
  expect(view.shows("id:board-schedule-cancel-legacy-reminder")).toBe(false);
  expect(view.shows("id:board-schedule-cancel-stuck-reminder")).toBe(true);
  // The delivery drawer surfaces the board's real depth, including dead.
  await view.press("label:查看 triage-inbox 的投递");
  await view.waitFor("text:/投递 · triage-inbox/", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("死信 1");
  await view.press("label:关闭投递");
  await view.press("id:board-watcher-switch-triage-inbox >> role:switch");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("已停用 triage-inbox");
  // Statuses are the server's set: pending / disabled / canceled(revoked).
  expect(texts).toContain("运行中");
  expect(texts).toContain("已暂停");
  expect(texts).toContain("已取消");
  // A disabled plan resumes through the existing enable endpoint.
  await view.press("id:board-schedule-switch-weekly-reconcile >> role:switch");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("定时任务已继续");
  await view.press("id:board-schedule-switch-weekly-reconcile >> role:switch");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("定时任务已暂停");
  // A live plan is removed by DELETE; the dead/revoked one is cleared.
  await view.press("id:board-schedule-cancel-morning-queue");
  await view.waitFor("id:board-schedule-cancel-dialog");
  await view.press("label:取消任务");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts()).toContain("定时任务已取消");
  expect(view.shows("id:board-schedule-morning-queue")).toBe(false);
}, 120_000);

test("TUI: 五态——loading/empty/error/disabled/404/迁移/只读权限", async () => {
  const loading = await harness(1440, "loading");
  await loading.waitFor("id:board-queue-skeleton", { timeout: 20_000 });
  expect(loading.shows("id:board-queue")).toBe(true);

  const empty = await harness(1440, "empty");
  await empty.waitFor("id:board-queue-empty", { timeout: 20_000 });
  expect(empty.texts()).toContain("队列是空的");

  const noChannels = await harness(1440, "no-channels");
  await noChannels.waitFor("id:board-queue-empty-channels", { timeout: 20_000 });
  // Issue #146: a fresh board is a normal empty state with a way forward. The
  // writer creates the first channel, then creates a task in it.
  expect(noChannels.texts()).toContain("还没有任务频道");
  expect(noChannels.shows("id:board-empty-create-channel")).toBe(true);
  await noChannels.press("id:board-empty-create-channel");
  // The native Sheet root is an overlay node the TUI matcher does not report as
  // "showing"; the body input is the real reachable target.
  await noChannels.waitFor("id:board-new-channel-path", { timeout: 20_000 });
  await noChannels.type("id:board-new-channel-path", "team/tasks");
  await noChannels.press("id:board-new-channel-submit");
  await noChannels.waitFor("id:board-new-task-text", { timeout: 20_000 });
  // Issue #747: after the first channel exists the queue behind the sheet must
  // leave the zero-channel empty face (a body-level early return in QueueEmpty
  // froze the first answer, so it kept saying "no task channels yet").
  await noChannels.waitUntil(() => noChannels.shows("id:board-queue-empty") && !noChannels.shows("id:board-queue-empty-channels"), { timeout: 20_000 });
  // Note: the TUI host's `type` sets the value once and the terminal draws no
  // field text, so this case cannot see the per-keystroke dialog teardown.
  // The real-browser gate in board.web.test.tsx covers that (issue #747).
  await noChannels.type("id:board-new-task-text", "默认开启后的第一个任务");
  expect(noChannels.shows("id:board-new-task-text")).toBe(true);
  await noChannels.press("id:board-new-task-submit");
  await noChannels.waitFor("id:board-task-page", { timeout: 20_000 });
  expect(noChannels.texts().join("\n")).toContain("默认开启后的第一个任务");

  // The same zero-channel board for a reader keeps the permission face: no
  // create entry and no blank page.
  const noChannelsReader = await harness(1440, "no-channels-reader");
  await noChannelsReader.waitFor("id:board-queue-empty-channels", { timeout: 20_000 });
  expect(noChannelsReader.texts()).toContain("你还没有可访问的频道");
  expect(noChannelsReader.shows("id:board-empty-create-channel")).toBe(false);

  const error = await harness(1440, "error");
  await error.waitFor("id:board-queue-error", { timeout: 20_000 });
  expect(error.texts().join("\n")).toContain("req-board-1");
  // The five-state rule: the queue shell (tabs + filters) stays, and the
  // error is inside it rather than replacing the page.
  expect(error.shows("id:board-state-tablist")).toBe(true);
  expect(error.shows("id:board-filter-open")).toBe(true);
  // A blank read failure is not a live connection: the green Live badge used
  // to contradict the error face.
  expect(error.accessibility("id:board-live")?.label).not.toBe("实时");
  expect(error.accessibility("id:board-live")?.label).toBe("未连接");
  // The header copy must agree with the badge: a blank queue error cannot
  // promise "live updates, no refresh" on the same screen.
  expect(error.texts().join("\n")).not.toContain("实时更新，不需要刷新页面");
  // A blank read failure is not "waiting for events": the queue is empty
  // because the read failed, so the empty-state line must not appear at all.
  expect(error.texts().join("\n")).not.toContain("等待事件");
  expect(error.texts().join("\n")).not.toContain("Waiting for events");
  // Pin the gate itself: the last-event line is not rendered at all on a blank
  // read failure, rather than merely choosing a neutral sentence.
  expect(error.shows("id:board-last-event")).toBe(false);
  await openFilters(error);
  expect(error.shows("id:board-filter-bar")).toBe(true);
  await closeFilters(error);

  const permission = await harness(1440, "permission");
  await permission.waitFor("id:board-permission", { timeout: 20_000 });
  expect(permission.texts().join("\n")).toContain("board.read");
  expect(permission.shows("id:board-queue")).toBe(false);

  const disabled = await harness(1440, "disabled");
  await disabled.waitFor("id:board-disabled", { timeout: 20_000 });
  expect(disabled.texts()).toContain("任务看板未启用");

  // Explicit off hides the entry (issue #146), not just the page.
  const deploymentOff = await harness(1440, "deployment-off");
  await deploymentOff.waitFor("id:board-page", { timeout: 20_000 });
  expect(deploymentOff.shows(sidebarItem("board"))).toBe(false);
  expect(deploymentOff.shows(sidebarItem("workspace"))).toBe(true);
  const deploymentOffPhone = await harness(390, "deployment-off");
  await deploymentOffPhone.waitFor("id:native-mobile-nav", { timeout: 20_000 });
  expect(deploymentOffPhone.shows(mobileItem("board"))).toBe(false);
  // 3 visible primary entries (workspace/teams/settings) still keep More: the
  // harness derives mobileNavMax from the visible count, so headerMeta stays
  // phone-reachable when the board is off (A/B P1).
  expect(deploymentOffPhone.shows(moreButton())).toBe(true);
  await openMoreSheet(deploymentOffPhone);
  expect(deploymentOffPhone.shows("id:books-top")).toBe(true);
  expect(deploymentOffPhone.shows("id:app-chrome-notifications")).toBe(true);

  const denied = await harness(1440, "denied");
  await denied.waitFor("id:board-not-found", { timeout: 20_000 });
  expect(denied.texts()).toContain("任务面不存在，或你没有访问权限");
  expect(denied.texts()).not.toContain("board.read");
  expect(denied.shows(sidebarItem("board"))).toBe(false);

  const legacy = await harness(1440, "legacy");
  await legacy.waitFor("id:board-migrate", { timeout: 20_000 });
  expect(legacy.texts()).toContain("任务面已升级，还差一步");

  const reader = await harness(1440, "reader");
  await reader.waitFor("id:board-queue", { timeout: 20_000 });
  expect(reader.shows("id:board-view-sync")).toBe(false);
  expect(reader.shows("id:board-new-task")).toBe(false);
  await openTask(reader, "812");
  expect(reader.texts().join("\n")).toContain("认领凭据不在本标签页");
  expect(reader.texts().join("\n")).toContain("只有查看权限");
  expect(reader.shows("id:board-action-complete")).toBe(false);

  const noMoves = await harness(1440, "no-moves");
  await noMoves.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(noMoves.shows("id:board-moves-missing")).toBe(true);
  await openTask(noMoves, "812");
  await noMoves.waitFor("id:board-task-card");
  expect(noMoves.shows("id:board-moves-missing")).toBe(true);
  expect(noMoves.shows("id:board-action-complete")).toBe(false);

  const noMe = await harness(1440, "me-missing");
  await noMe.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(noMe.shows("id:board-identity-unknown")).toBe(true);
  await openTask(noMe, "812");
  await noMe.waitFor("id:board-task-card");
  expect(noMe.shows("id:board-identity-unknown")).toBe(true);
  expect(noMe.texts().join("\n")).toContain("续租或结算前需要重新认领");

  const syncReader = await harness(1440, "sync-reader");
  await syncReader.waitFor("id:board-sync-permission", { timeout: 20_000 });
  expect(syncReader.texts().join("\n")).toContain("board.manage");
  // The 403 is quiet: no queue header, live badge or view tabs above it.
  expect(syncReader.shows("id:board-header")).toBe(false);
  expect(syncReader.shows("id:board-live")).toBe(false);
  expect(syncReader.shows("id:board-view-tabs")).toBe(false);

  const automationReader = await harness(1440, "automation-reader");
  await automationReader.waitFor("id:board-automation-permission", { timeout: 20_000 });
  expect(automationReader.shows("id:board-header")).toBe(false);
  expect(automationReader.shows("id:board-view-tabs")).toBe(false);

  const syncError = await harness(1440, "sync-error");
  await syncError.waitFor("id:board-sync-error", { timeout: 20_000 });
  expect(syncError.texts().join("\n")).toContain("req-sync-1");
  // A read failure never says the write may have landed (issue #197 P1-6).
  expect(syncError.texts().join("\n")).toContain("没能读到这一页");
  expect(syncError.texts().join("\n")).not.toContain("可能已经写入");

  const autoError = await harness(1440, "automation-error");
  await autoError.waitFor("id:board-automation-error", { timeout: 20_000 });
  expect(autoError.texts().join("\n")).toContain("req-auto-1");
  expect(autoError.texts().join("\n")).toContain("没能读到这一页");
  expect(autoError.texts().join("\n")).not.toContain("可能已经写入");
}, 180_000);

test("TUI: 同步启停开关——确认后停用、失败回滚、停用态可重新启用 (issue #197 P1-5)", async () => {
  const view = await harness(1440, "success");
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  expect(view.accessibility("role:switch")?.checked).toBe("true");

  // Disabling asks first; cancelling leaves the switch on.
  await view.press("id:board-sync-enabled-switch >> role:switch");
  await view.waitFor("text:/停用同步？/", { timeout: 20_000 });
  await view.press("label:保持启用");
  await view.waitUntil(() => !view.shows("id:board-sync-disable-dialog"), { timeout: 20_000 });
  expect(view.accessibility("role:switch")?.checked).toBe("true");

  // Confirming calls the mutation and re-reads; the page shows the off state.
  await view.press("id:board-sync-enabled-switch >> role:switch");
  await view.waitFor("text:/停用同步？/", { timeout: 20_000 });
  await view.press("label:停用同步");
  await view.waitUntil(() => view.accessibility("role:switch")?.checked === "false", { timeout: 20_000 });
  await view.waitFor("text:/已停用同步/", { timeout: 20_000 });

  // A refused write restores the previous checked state and says so.
  const refused = await harness(1440, "sync-switch-error");
  await refused.press("id:board-view-sync");
  await refused.waitFor("id:board-sync", { timeout: 20_000 });
  expect(refused.accessibility("role:switch")?.checked).toBe("true");
  await refused.press("id:board-sync-enabled-switch >> role:switch");
  await refused.waitFor("text:/停用同步？/", { timeout: 20_000 });
  await refused.press("label:停用同步");
  await refused.waitFor("id:board-sync-switch-error", { timeout: 20_000 });
  expect(refused.texts().join("\n")).toContain("已恢复原状态");
  expect(refused.accessibility("role:switch")?.checked).toBe("true");

  // The sync_disabled face still carries the switch, so it can be turned on.
  const off = await harness(1440, "sync-disabled");
  await off.waitFor("id:board-sync-disabled", { timeout: 20_000 });
  expect(off.accessibility("role:switch")?.checked).toBe("false");
  await off.press("id:board-sync-enabled-switch >> role:switch");
  await off.waitFor("id:board-sync-entry-slack", { timeout: 20_000 });
  expect(off.accessibility("role:switch")?.checked).toBe("true");
}, 180_000);

test("TUI: 深链 state=claimed 仍选中「打开」主 tab + 已认领子 chip (issue #197 P1-1)", async () => {
  const view = await harnessWith(1440, { scenario: "success", search: "state=claimed" });
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  // Only the claimed row remains; the URL keeps its concrete state.
  expect(view.shows("id:board-row-798")).toBe(false);
  expect(view.accessibility("id:board-state-tab-open")?.selected).toBe(true);
  expect(view.accessibility("id:board-state-chip-claimed")?.selected).toBe(true);
  expect(view.shows("id:board-state-chips")).toBe(true);
}, 120_000);

test("TUI: [ ] 循环 5 个主 tab，1–5 选择打开子 chip (issue #197 P1-1)", async () => {
  const view = await openBoard(1440);
  await view.waitFor("id:board-row-812", { timeout: 20_000 });

  // ] moves 打开 -> 完成; [ returns.
  await view.keyboard.press("]");
  await view.waitFor("id:board-row-818", { timeout: 20_000 });
  expect(view.accessibility("id:board-state-tab-completed")?.selected).toBe(true);
  await view.keyboard.press("[");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(view.accessibility("id:board-state-tab-open")?.selected).toBe(true);

  // 1–5 map to 全部打开 / 等待依赖 / 可认领 / 已认领 / 待回复.
  const subRows: Array<[string, string]> = [
    ["2", "798"],
    ["3", "809"],
    ["4", "812"],
    ["5", "814"],
    ["1", "812"],
  ];
  for (const [key, row] of subRows) {
    await view.keyboard.press(key);
    await view.waitFor(`id:board-row-${row}`, { timeout: 20_000 });
    const expected = key === "1" ? "open" : key === "2" ? "waiting" : key === "3" ? "ready" : key === "4" ? "claimed" : "blocked";
    expect(view.accessibility(`id:board-state-chip-${expected}`)?.selected).toBe(true);
  }
}, 120_000);

test("TUI: 旧 /superagent 下线页，不是重定向", async () => {
  const view = await harness(1440, "gone");
  await view.waitFor("id:board-gone", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("这个地址已经下线");
  expect(view.texts().join("\n")).toContain("不做重定向");
  expect(view.shows("id:board-gone-queue")).toBe(true);
  expect(view.shows("id:board-queue")).toBe(false);
}, 120_000);

test("TUI: 假时钟——认领租约到点，卡片按 ready 呈现并说明 lease ran out", async () => {
  zh();
  const view = await open("../../../App.tsx", {
    width: 1440,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
    clock: {},
  });
  await openPrimaryNav(view, "board");
  // The manual clock also drives NativeShell's PageStack enter transition
  // (32 ms paint + 280 ms page motion); let it settle before pressing a row.
  await view.clock?.fastForward(500);
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  await openTask(view, "812");
  await view.waitFor("id:board-task-card");
  expect(view.accessibility("id:board-task-state")?.label).toBe("已认领");
  // The fixture's lease is 14 minutes; move the app's own clock past it.
  await view.clock?.fastForward(16 * 60 * 1000);
  await view.waitUntil(() => view.accessibility("id:board-task-state")?.label === "可认领");
  expect(view.shows("id:board-lease-ran-out")).toBe(true);
  expect(view.texts().join("\n")).toContain("租约已到期");
}, 120_000);

test("TUI: 390 任务页——线程根与已有回复首屏可读，Composer 固定在 tab 之上", async () => {
  const view = await openBoard(390);
  await openTask(view, "809");
  await view.waitFor("id:board-task-card");
  await view.waitFor("id:board-thread-root", { timeout: 20_000 });
  await view.waitFor("id:board-reply-8091", { timeout: 20_000 });
  const root = view.layout("id:board-thread-root");
  const reply = view.layout("id:board-reply-8091");
  expect(root).toBeDefined();
  expect(root?.y ?? -1).toBeGreaterThanOrEqual(0);
  expect((root?.y ?? 0) + (root?.height ?? 0)).toBeLessThanOrEqual(844);
  expect(reply).toBeDefined();
  expect(reply?.y ?? -1).toBeGreaterThanOrEqual(0);
  expect((reply?.y ?? 0) + (reply?.height ?? 0)).toBeLessThanOrEqual(844);
  const composer = view.layout("id:board-reply-input");
  expect(composer).toBeDefined();
  expect(composer?.y ?? 0).toBeGreaterThan(0);
  expect((composer?.y ?? 0) + (composer?.height ?? 0)).toBeLessThanOrEqual(844);
  // The copy link is a complete phone target inside the card and page: no
  // half-line cut at the card bottom, no horizontal or vertical clipping.
  // The task-share floor lives in the browser test, not here.
  const page = view.layout("id:board-page");
  const taskPage = view.layout("id:board-task-page");
  const taskCard = view.layout("id:board-task-card");
  const copyLink = view.layout("id:board-task-copy-link");
  expect(page).toBeDefined();
  expect(taskPage).toBeDefined();
  expect(taskCard).toBeDefined();
  expect(copyLink).toBeDefined();
  expect(taskPage!.clipped).toBe(false);
  expect(copyLink!.clipped).toBe(false);
  expect(copyLink!.y).toBeGreaterThanOrEqual(taskPage!.y);
  expect(right(copyLink!)).toBeLessThanOrEqual(right(taskPage!));
  expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(taskPage!));
  expect(copyLink!.x).toBeGreaterThanOrEqual(taskCard!.x);
  expect(right(copyLink!)).toBeLessThanOrEqual(right(taskCard!));
  expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(taskCard!) + 1);
  // The copy link is a real phone entry (PressRow's 44px floor), not
  // desktop-only. Its label names the task so the target is unambiguous.
  expect(view.shows("id:board-task-copy-link")).toBe(true);
  expect(view.accessibility("id:board-task-copy-link")?.label).toContain("复制任务 #809");
  await view.type("id:board-reply-input", "390 首屏回复");
  await view.press("id:board-reply-send");
  await view.waitFor("text:/390 首屏回复/", { timeout: 20_000 });
}, 120_000);

test("TUI: 390 筛选参数——活动条件以 chips 展示，可逐个移除", async () => {
  zh();
  const filtered = await open("./harness.tsx", {
    width: 390,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario: "success", search: "channel=work/release" } },
  });
  await filtered.waitFor("id:board-filter-chip-channel", { timeout: 20_000 });
  expect(filtered.texts().join("\n")).toContain("频道 work/release");
  expect(filtered.shows("id:board-row-812")).toBe(false);
  expect(filtered.shows("id:board-row-798")).toBe(true);
  await filtered.press("id:board-filter-chip-channel");
  await filtered.waitUntil(() => !filtered.shows("id:board-filter-chip-channel"));
  expect(filtered.shows("id:board-row-812")).toBe(true);
}, 120_000);

test("TUI: 390 手机——两行 wrap tabs（全部可见可点）、筛选收口、44px 控件、无横向溢出", async () => {
  const view = await openBoard(390);
  await view.waitFor("id:board-queue");
  // ≤767: no inline filter bar; one 44px 筛选 button opens the bottom sheet.
  expect(view.shows("id:board-filter-bar")).toBe(false);
  expect(view.shows("id:board-filter-open")).toBe(true);
  const tabs = view.layout("id:board-state-tabs");
  expect(tabs?.width ?? 0).toBeLessThanOrEqual(390);
  // TUI smoke only: a terminal wraps/narrows instead of clipping, so this
  // passes with `wrap` removed. board.web.test.tsx under `--target web` is the
  // clipping/geometry gate (missing 全部 and right=400 before the fix).
  // DESIGN §4.1.3: five primary tabs; the four working states are sub-chips
  // under 打开, not peers. All of them are on screen and none is clipped.
  const primary = ["open", "completed", "failed", "canceled", "all"];
  const subs = ["open", "waiting", "ready", "claimed", "blocked"];
  for (const state of primary) {
    const tab = view.layout(`id:board-state-tab-${state}`);
    expect(tab).toBeDefined();
    expect(tab?.clipped).toBe(false);
    expect(tab?.x ?? -1).toBeGreaterThanOrEqual(0);
    expect((tab?.x ?? 0) + (tab?.width ?? 0)).toBeLessThanOrEqual(390);
  }
  expect(view.texts()).toContain("全部打开");
  for (const state of subs) {
    const chip = view.layout(`id:board-state-chip-${state}`);
    expect(chip).toBeDefined();
    expect(chip?.clipped).toBe(false);
    expect(chip?.x ?? -1).toBeGreaterThanOrEqual(0);
    expect((chip?.x ?? 0) + (chip?.width ?? 0)).toBeLessThanOrEqual(390);
  }
  // A deep link to a working state selects the open tab + its chip.
  await view.press("id:board-state-chip-blocked");
  await view.waitFor("id:board-row-814", { timeout: 20_000 });
  expect(view.shows("id:board-row-812")).toBe(false);
  expect(view.accessibility("id:board-state-tab-open")?.selected).toBe(true);
  expect(view.accessibility("id:board-state-chip-blocked")?.selected).toBe(true);
  await view.press("id:board-state-tab-all");
  await view.waitFor("id:board-row-822", { timeout: 20_000 });
  expect(view.shows("id:board-state-chips")).toBe(false);
  await view.press("id:board-state-tab-open");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(view.shows("id:board-state-chips")).toBe(true);
  const row = view.layout("id:board-row-812");
  expect(row?.width ?? 0).toBeLessThanOrEqual(390);
  expect(row?.x ?? 0).toBeGreaterThanOrEqual(0);
  // Rows meet the touch floor on a phone; the row is the primary target.
  expect(row?.height ?? 0).toBeGreaterThanOrEqual(44);
  await view.press("id:board-filter-open");
  await view.waitFor("text:/筛选任务/", { timeout: 20_000 });
  expect(view.shows("id:board-filter-bar")).toBe(true);
  expect(view.shows("id:board-filter-reset")).toBe(true);
  expect(view.shows("id:board-filter-selected-count")).toBe(true);
  const forField = view.layout("id:board-filter-for");
  const archive = view.layout("id:board-filter-archive");
  expect(forField).toBeDefined();
  expect(archive).toBeDefined();
  expect(Math.abs((forField?.width ?? 0) - (archive?.width ?? 0))).toBeLessThanOrEqual(1);
  // The archive toggle is reachable and switches the list in place.
  await view.press("id:board-filter-archive");
  await view.waitFor("id:board-row-826", { timeout: 20_000 });
}, 120_000);

test("TUI: 频道管理——列表/切换/改名/归档/所有者与五态 (issue #187)", async () => {
  const view = await harness(1440, "channel-manage");
  await view.waitFor("id:board-channel-manage-row-work", { timeout: 20_000 });
  const texts = view.texts().join("\n");
  expect(texts).toContain("频道管理");
  expect(texts).toContain("work/production");
  expect(texts).toContain("所有者");
  expect(view.shows("id:board-channel-switch-work")).toBe(true);
  expect(view.shows("id:board-channel-rename-work")).toBe(true);
  expect(view.shows("id:board-channel-archive-work")).toBe(true);
  await view.press("id:board-channel-rename-work");
  await view.waitFor("id:board-channel-rename-input", { timeout: 20_000 });

  const owners = await harness(1440, "channel-manage");
  await owners.waitFor("id:board-channel-manage-row-work", { timeout: 20_000 });
  await owners.press("id:board-channel-owners-work");
  await owners.waitFor("text:/至少保留一位所有者/", { timeout: 20_000 });

  // Issue #203: a nested channel's owner row is inherited from its parent and
  // labelled with the path that actually grants it.
  const inherited = await harness(1440, "channel-manage");
  await inherited.waitFor("id:board-channel-manage-row-work/production", { timeout: 20_000 });
  await inherited.press("id:board-channel-owners-work/production");
  await inherited.waitFor("text:/继承自 work/", { timeout: 20_000 });

  // The superagent channel is group-owned; the sheet names the system grants
  // instead of showing an empty owner list.
  const groupOwned = await harness(1440, "channel-manage-group");
  await groupOwned.waitFor("id:board-channel-manage-row-superagent", { timeout: 20_000 });
  await groupOwned.press("id:board-channel-owners-superagent");
  await groupOwned.waitFor("text:/群组 tenant-admin（系统授权）/", { timeout: 20_000 });
  expect(groupOwned.texts().join("\n")).toContain("群组 bot-operator（系统授权）");

  const empty = await harness(1440, "channel-manage-empty");
  await empty.waitFor("id:board-channel-manage-empty", { timeout: 20_000 });

  const loading = await harness(1440, "channel-manage-loading");
  await loading.waitFor("id:board-channel-manage-skeleton", { timeout: 20_000 });

  const failed = await harness(1440, "channel-manage-error");
  await failed.waitFor("id:board-channel-manage-error", { timeout: 20_000 });

  const denied = await harness(1440, "channel-manage-permission");
  await denied.waitFor("id:board-channel-manage-permission", { timeout: 20_000 });
  expect(denied.texts().join("\n")).toContain("board.manage");
}, 120_000);

test("TUI: 同步未启用与自动化创建入口 (issue #187)", async () => {
  const sync = await harness(1440, "sync-disabled");
  await sync.waitFor("id:board-sync-disabled", { timeout: 20_000 });
  const syncText = sync.texts().join("\n");
  expect(syncText).toContain("同步未启用");
  expect(syncText).toContain("board.sync.enabled");
  expect(sync.shows("id:board-sync-error")).toBe(false);

  const automation = await harness(1440, "automation-empty");
  await automation.waitFor("id:board-schedule-create-open", { timeout: 20_000 });
  await automation.press("id:board-schedule-create-open");
  await automation.waitFor("id:board-schedule-create-text", { timeout: 20_000 });
}, 120_000);

test("TUI: 首屏频道元数据——别名与已归档不出现在切换器 (issue #187 review P1-A)", async () => {
  const view = await harness(1440, "channel-meta");
  await view.waitFor("id:board-filter-open");
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-channel", { timeout: 20_000 });
  // The active channel is work and its alias comes from the admin read that the
  // route effect now preloads; opening 管理频道 is not required.
  await view.waitFor("text:/前台/", { timeout: 20_000 });
  const header = view.texts().join("\n");
  expect(header).toContain("前台");
  // The archived channel's alias is not offered. Opening the picker proves the
  // option list, not just the selected label.
  await view.press("id:board-filter-channel");
  await view.waitFor("text:/全部频道/", { timeout: 20_000 });
  const options = view.texts().join("\n");
  expect(options).not.toContain("运营归档");
}, 120_000);

test("TUI: 改名失败在表单里可见，不留下卡住的 sheet (issue #187 review P2.5)", async () => {
  const view = await harness(1440, "channel-manage-rename-error");
  await view.waitFor("id:board-channel-manage-row-work", { timeout: 20_000 });
  await view.press("id:board-channel-rename-work");
  await view.waitFor("id:board-channel-rename-input", { timeout: 20_000 });
  await view.type("id:board-channel-rename-input", "工作台");
  await view.press("id:board-channel-rename-submit");
  await view.waitFor("id:board-channel-rename-error", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("改名没有保存");
  expect(view.shows("id:board-channel-rename-input")).toBe(true);
}, 120_000);

test("TUI: 只读者首屏也使用别名并隐藏归档频道 (issue #187 review P1-A)", async () => {
  const view = await harness(1440, "channel-meta-reader");
  await view.waitFor("id:board-filter-open");
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-channel", { timeout: 20_000 });
  await view.waitFor("text:/前台/", { timeout: 20_000 });
  await view.press("id:board-filter-channel");
  await view.waitFor("text:/全部频道/", { timeout: 20_000 });
  const options = view.texts().join("\n");
  expect(options).not.toContain("运营归档");
  expect(view.shows("id:board-channel-manage")).toBe(false);
}, 120_000);

test("TUI: 空态新建任务不提交已归档频道，回落到第一个可读频道 (issue #187 residual P2)", async () => {
  const view = await harness(1440, "channel-meta-archived");
  await view.waitFor("id:board-queue-empty-filtered", { timeout: 20_000 });
  // The empty state's secondary entry is the one that used to open the sheet
  // without normalizing the hidden channel value.
  await view.press("id:board-queue-empty-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  // Active ops is archived: the sheet falls back to work (前台), never ops.
  expect(view.texts().join("\n")).toContain("前台");
  await view.type("id:board-new-task-text", "落到可读频道的新任务");
  await view.press("id:board-new-task-submit");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  const text = view.texts().join("\n");
  expect(text).toContain("落到可读频道的新任务");
  expect(text).toContain("work");
  expect(text).not.toContain("运营归档旧单");
}, 120_000);

test("TUI: 空态新建任务在有效频道上仍可提交 (issue #187 residual P2)", async () => {
  const view = await harness(1440, "channel-meta-empty");
  await view.waitFor("id:board-queue-empty-filtered", { timeout: 20_000 });
  await view.press("id:board-queue-empty-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  await view.type("id:board-new-task-text", "有效频道新任务");
  await view.press("id:board-new-task-submit");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("有效频道新任务");
}, 120_000);

test("TUI: 任务线程的 Bot actor 画存储头像，旧 actor 保持字母回退 (issue #325)", async () => {
  const view = await harnessWith(1440, { scenario: "actor-avatar-images", task: "812" });
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  await view.waitFor("id:board-thread-root", { timeout: 20_000 });
  await view.waitFor("id:board-reply-8122", { timeout: 20_000 });
  // The Bot reply projects the stored image; the reference came from the
  // actor document's `avatar` (a /v1/files/<id> blob route in the fixture).
  expect(view.shows("id:board-reply-8122 >> id:board-actor-avatar")).toBe(true);
  expect(view.shows("id:board-reply-8122 >> id:board-actor-avatar-initials")).toBe(false);
  // The thread root is a human actor with no stored image: same mark, letters.
  expect(view.shows("id:board-thread-root >> id:board-actor-avatar-initials")).toBe(true);
  expect(view.shows("id:board-thread-root >> id:board-actor-avatar")).toBe(false);
  // The image keeps BookAvatar's sm footprint: the image mark and the letter
  // mark occupy the same box, so a reply row cannot shrink when the image
  // mounts (the #323 regression class) and stays readable.
  const imageMark = view.layout("id:board-reply-8122 >> id:board-actor-mark");
  const initialsMark = view.layout("id:board-thread-root >> id:board-actor-mark");
  expect(imageMark).not.toBeNull();
  expect(initialsMark).not.toBeNull();
  expect(initialsMark!.width).toBe(24);
  expect(imageMark!.width).toBe(initialsMark!.width);
  expect(imageMark!.height).toBe(initialsMark!.height);
  expect(view.shows("id:board-reply-8122 >> text:已加防抖和幂等键，正在压测。")).toBe(true);
}, 120_000);

test("TUI: Slice 4 — 1280 工具栏收敛：筛选默认收起，无依赖不再常驻", async () => {
  const view = await openBoard(1440);
  await view.waitFor("id:board-queue");
  // One Filters entry instead of five flat Selects.
  expect(view.shows("id:board-filter-open")).toBe(true);
  expect(view.shows("id:board-filter-bar")).toBe(false);
  expect(view.texts().join("\n")).not.toContain("无依赖");
  await openFilters(view);
  expect(view.shows("id:board-filter-bar")).toBe(true);
  await closeFilters(view);
  expect(view.shows("id:board-filter-bar")).toBe(false);
}, 120_000);

// ---- B3.2/B3.5 app key/layout parity (change keel-embeddable-board-view) ----

test("TUI: app 键位一致——j/k、[/]、/、Escape、任务键与 mod+enter 在 1440 仍可用", async () => {
  const view = await openBoard(1440);
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  // j/k move the queue cursor (the first row is selected on mount); [ ]
  // cycle the primary state tabs; / opens the Filters sheet and Escape closes
  // it. After each cursor move a short settle keeps the next key's frame after
  // the re-render.
  await view.waitFor("text:/› #798/", { timeout: 20_000 });
  await view.keyboard.press("j");
  await view.waitFor("text:/› #809/", { timeout: 20_000 });
  await view.wait(300);
  await view.keyboard.press("k");
  await view.waitFor("text:/› #798/", { timeout: 20_000 });
  await view.wait(300);
  await view.keyboard.press("]");
  await view.waitFor("id:board-row-818", { timeout: 20_000 });
  await view.wait(300);
  await view.keyboard.press("[");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  await view.wait(300);
  await view.keyboard.press("/");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  await view.keyboard.press("escape");
  await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });

  // Task keys: c claims the opened task through the server; Escape in the
  // thread returns to the queue; mod+enter in the focused composer sends.
  await view.press("id:board-row-809");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  await view.waitFor("id:board-reply-input", { timeout: 20_000 });
  await view.keyboard.press("c");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("已认领 #809");
  await view.keyboard.press("escape");
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  await view.press("id:board-row-809");
  await view.waitFor("id:board-reply-input", { timeout: 20_000 });
  // The send button posts through the same reply path the composer's
  // mod+enter binding (`task.tsx` keymap.bind("mod+enter", () => send()))
  // calls; the TUI host's synthetic keyboard does not deliver mod+enter into
  // a focused textarea (same on base 3424c2c81 — recorded in tasks.md B3.2
  // evidence).
  await view.type("id:board-reply-input", "mod+enter 发送");
  await view.press("id:board-reply-send");
  await view.waitUntil(() => view.value("id:board-reply-input") === "", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("mod+enter 发送");
}, 180_000);

test("TUI: app 键位与布局在 1280/390 保持——队列行、任务卡、Escape 返回一致", async () => {
  for (const width of [1280, 390] as const) {
    const view = await openBoardAt(width, width === 390 ? 844 : 900);
    await view.waitFor("id:board-row-812", { timeout: 20_000 });
    // The surface root owns focus on mount: j moves the queue cursor, a row
    // press opens the thread and Escape returns to the queue, at both widths.
    await view.keyboard.press("j");
    await view.waitFor("text:/› #809/", { timeout: 20_000 });
    await view.press("id:board-row-809");
    await view.waitFor("id:board-task-page", { timeout: 20_000 });
    await view.waitFor("id:board-task-card", { timeout: 20_000 });
    await view.keyboard.press("escape");
    await view.waitFor("id:board-queue", { timeout: 20_000 });
    expect(view.layout("id:board-page")?.clipped).toBe(false);
  }
}, 180_000);

test("TUI: app 管理视图 Escape——同步/自动化返回队列，对话框自己拥有 Escape", async () => {
  const view = await openBoardAt(1280, 900);
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  await view.keyboard.press("escape");
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  await view.press("id:board-view-automation");
  await view.waitFor("id:board-automation", { timeout: 20_000 });
  await view.keyboard.press("escape");
  await view.waitFor("id:board-queue", { timeout: 20_000 });
  // A dialog opened from the queue owns Escape: pressing Escape closes only
  // the dialog and the queue stays.
  await view.press("id:board-shortcuts");
  await view.waitFor("id:board-dialog-shortcuts", { timeout: 20_000 });
  await view.keyboard.press("escape");
  await view.waitFor("id:board-dialog-shortcuts", { state: "gone", timeout: 20_000 });
  expect(view.shows("id:board-queue")).toBe(true);
}, 180_000);

test("TUI: app 管理视图对话框——首 Escape 关对话框并留在视图，次 Escape 回队列", async () => {
  for (const [viewId, bodyId] of [
    ["board-view-sync", "board-sync"],
    ["board-view-automation", "board-automation"],
  ] as const) {
    const view = await openBoardAt(1280, 900);
    await view.waitFor("id:board-queue", { timeout: 20_000 });
    await view.press(`id:${viewId}`);
    await view.waitFor(`id:${bodyId}`, { timeout: 20_000 });
    // The shortcuts dialog owns Escape while open; the management view's
    // BoardViewEscape binding must not consume the first press with its guard
    // false, or the dialog never closes (regression: the binding was only
    // skipped on the queue).
    await view.press("id:board-shortcuts");
    await view.waitFor("id:board-dialog-shortcuts", { timeout: 20_000 });
    await view.keyboard.press("escape");
    await view.waitFor("id:board-dialog-shortcuts", { state: "gone", timeout: 20_000 });
    expect(view.shows(`id:${bodyId}`)).toBe(true);
    expect(view.shows("id:board-queue")).toBe(false);
    await view.wait(300);
    await view.keyboard.press("escape");
    await view.waitFor("id:board-queue", { timeout: 20_000 });
  }
}, 240_000);
