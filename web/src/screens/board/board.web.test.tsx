// Browser-target geometry for the phone board (issue #94 P0-3 / P1-2).
//
// The TUI host is an in-memory terminal: it wraps and narrows instead of
// clipping, so a board row that runs past a 390 viewport is still "visible"
// there and the TUI cases cannot tell the broken layout from the fix. These
// cases run the same app in a real browser viewport, where `overflow-x:
// hidden` cuts what is past 390 and `layout()` reports the real right edge:
//
//   cd web && nsh test --target web src/screens/board/board.web.test.tsx
//
// Other targets return at once: a terminal or a headless phone engine has no
// browser viewport to measure and `forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED. Their 4/4 green is therefore VACUOUS (zero
// assertions in each case); only the web run above proves the clipping.
// NON-CI COVERAGE: CI runs `nsh test --target tui` only, so this file is not
// the merge gate's geometry proof — board.tui.test.tsx carries that gate.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const zh = () => setLocale("zh-CN");
afterEach(() => setLocale(null));
const app = (width = 1440, height = 844) => {
  zh();
  return open("../../../App.tsx", {
    width,
    height,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
};

/** Whether these tests run on the browser target: only `--target web` has a
 * forward history (`ERR_NSH_TEST_UNSUPPORTED` elsewhere), and only it has the
 * viewport clipping these cases measure. Any other rejection is a real error
 * and must fail the test instead of being read as "not web". */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

async function openBoard(width: number, height = 844) {
  const view = await app(width, height);
  await view.press(width <= 767 ? "id:books-tab-board" : "id:books-chapter-board");
  await view.waitFor("id:board-page", { timeout: 20_000 });
  return view;
}

async function openSync(width: number) {
  const view = await openBoard(width);
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  return view;
}

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;
const centerY = (box: { y: number; height: number }) => box.y + box.height / 2;

const STATES = ["open", "waiting", "ready", "claimed", "blocked", "completed", "failed", "canceled", "all"];

test("WEB: 390 同步——出站失败说明换行，重试在视口与裁切面内", async () => {
  const view = await openSync(390);
  if (!(await browserTarget(view))) return;
  await view.scroll("id:board-sync-scroll", 4000);
  await view.waitFor("label:重试出站失败 814", { timeout: 20_000 });
  const scroll = view.layout("id:board-sync-scroll");
  const retry = view.layout("label:重试出站失败 814");
  expect(scroll).toBeDefined();
  expect(retry).toBeDefined();
  // The only recovery action is a real 390 target: it ends inside both the
  // viewport and the card, and no clipping ancestor cuts it. (Before the fix
  // the nowrap row put it at x=485..531 behind `overflow-x: hidden`.)
  expect(retry!.x).toBeGreaterThanOrEqual(scroll!.x);
  expect(right(retry!)).toBeLessThanOrEqual(right(scroll!));
  expect(bottom(retry!)).toBeLessThanOrEqual(bottom(scroll!));
  expect(retry!.clipped).toBe(false);
  // The explanation is inside the same width and wraps above the action.
  const error = view.layout("id:board-sync-failures >> text:平台限流，稍后重试 · 系统会按退避自动重试；无需手动操作。");
  expect(error).toBeDefined();
  expect(error!.clipped).toBe(false);
  expect(right(error!)).toBeLessThanOrEqual(right(scroll!));
  expect(retry!.y).toBeGreaterThanOrEqual(bottom(error!));
  // And it is a real target: the retry clears the failure row and says so.
  await view.press("label:重试出站失败 814");
  await view.waitFor("id:board-notice", { timeout: 20_000 });
  await view.waitUntil(() => !view.shows("label:重试出站失败 814"), { timeout: 20_000 });
  expect(view.texts()).toContain("已重新排队");
}, 120_000);

test("WEB（非 CI 覆盖）: board 主区占据首屏，频道说明默认收纳，展开后让位", async () => {
  // CI runs `nsh test --target tui`, where `browserTarget()` returns early:
  // these assertions are browser-rendering coverage only, never the merge
  // gate's geometry proof. The TUI case in board.tui.test.tsx is the gate.
  // The ratio is measured against the page, with a per-width floor and an
  // explicit drop when the channel panel is expanded, so moving the panel out
  // of the disclosure (or leaving it always visible) cannot pass silently.
  // Desktop pins the drop in points (font metrics vary by host); the phone
  // keeps a share drop.
  for (const [width, height, queueShareFloor, expandedShareFloor, minShareDrop, minHeightDrop] of [
    [1280, 900, 0.65, 0.58, 0, 4],
    [390, 844, 0.58, 0.5, 0.05, 0],
  ] as const) {
    const view = await openBoard(width, height);
    if (!(await browserTarget(view))) return;
    const page = view.layout("id:board-page");
    const queue = view.layout("id:board-queue");
    expect(page).toBeDefined();
    expect(queue).toBeDefined();
    expect(view.shows("id:board-context-content")).toBe(false);
    expect(view.shows("id:board-channel-select")).toBe(false);
    expect(view.accessibility("id:board-context-disclosure")?.expanded).toBe(false);
    expect(page!.clipped).toBe(false);
    expect(queue!.clipped).toBe(false);
    expect(page!.x).toBeGreaterThanOrEqual(0);
    expect(right(page!)).toBeLessThanOrEqual(width + 1);
    expect(right(queue!)).toBeLessThanOrEqual(width + 1);
    const collapsedShare = queue!.height / page!.height;
    expect(collapsedShare).toBeGreaterThanOrEqual(queueShareFloor);
    await view.press("id:board-context-toggle");
    await view.waitFor("id:board-context-content", { timeout: 20_000 });
    expect(view.shows("id:board-channel-select")).toBe(true);
    expect(view.accessibility("id:board-context-disclosure")?.expanded).toBe(true);
    const expandedPage = view.layout("id:board-page");
    const expandedQueue = view.layout("id:board-queue");
    expect(expandedPage).toBeDefined();
    expect(expandedQueue).toBeDefined();
    const expandedShare = expandedQueue!.height / expandedPage!.height;
    // The panel is mounted and visible above; it must also consume space.
    expect(expandedShare).toBeLessThan(collapsedShare);
    if (minShareDrop > 0) expect(expandedShare).toBeLessThanOrEqual(collapsedShare - minShareDrop);
    if (minHeightDrop > 0) expect(expandedQueue!.height).toBeLessThanOrEqual(queue!.height - minHeightDrop);
    expect(expandedShare).toBeGreaterThanOrEqual(expandedShareFloor);
    await view.press("id:board-context-toggle");
    await view.waitFor("id:board-context-content", { state: "gone", timeout: 20_000 });
    expect(view.shows("id:board-channel-select")).toBe(false);
    expect(view.accessibility("id:board-context-disclosure")?.expanded).toBe(false);
  }
}, 120_000);

test("WEB: 390 队列——九态页签换成两行、未被压扁，选中页签有自己的下划线", async () => {
  const view = await openBoard(390);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-queue");
  const strip = view.layout("id:board-state-tabs");
  const tablist = view.layout("id:board-state-tablist");
  expect(strip).toBeDefined();
  expect(tablist).toBeDefined();
  expect(right(strip!)).toBeLessThanOrEqual(390);
  const rows = new Set<number>();
  for (const state of STATES) {
    const tab = view.layout(`id:board-state-tab-${state}`);
    expect(tab).toBeDefined();
    // No state is squeezed into a narrow, tall box (the unwrapped list
    // compressed 等待依赖 to 40×64), and none is cut by the strip.
    expect(tab!.clipped).toBe(false);
    expect(tab!.x).toBeGreaterThanOrEqual(tablist!.x);
    expect(right(tab!)).toBeLessThanOrEqual(right(tablist!));
    expect(tab!.height).toBeLessThanOrEqual(45);
    expect(tab!.width).toBeGreaterThanOrEqual(44);
    rows.add(tab!.y);
  }
  // Two rows of 44px tabs (plus the row gap) instead of one clipped line.
  expect(strip!.height).toBeGreaterThanOrEqual(80);
  expect(rows.size).toBeGreaterThanOrEqual(2);
  expect(Math.max(...rows) - Math.min(...rows)).toBeGreaterThanOrEqual(44);
  // 全部 is visible and pressable without a sideways drag; open stays one press away.
  await view.press("id:board-state-tab-all");
  await view.waitFor("id:board-row-822", { timeout: 20_000 });
  await view.press("id:board-state-tab-open");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  // P2: the selected tab carries its own 2px underline (the desktop
  // indicator's foreground) because a wrapped list has no shared bottom edge.
  const selected = view.layout("id:board-state-tab-open");
  const underline = view.layout("id:board-state-tab-open-underline");
  expect(selected).toBeDefined();
  expect(underline).toBeDefined();
  expect(underline!.height).toBe(2);
  expect(underline!.width).toBeGreaterThan(0);
  expect(underline!.clipped).toBe(false);
  expect(underline!.x).toBeGreaterThanOrEqual(selected!.x);
  expect(right(underline!)).toBeLessThanOrEqual(right(selected!));
  expect(bottom(underline!)).toBeLessThanOrEqual(bottom(selected!) + 1);
  expect(view.viewStyle("id:board-state-tab-open-underline")?.backgroundColor).toBe("#d4d4d4ff");
  // Only the selected tab has one.
  expect(view.shows("id:board-state-tab-all-underline")).toBe(false);
}, 120_000);

test("WEB: 320 同步——滞后指标在卡片内换行，不越过视口", async () => {
  const view = await openSync(320);
  if (!(await browserTarget(view))) return;
  const card = view.layout("id:board-sync-entry-slack");
  const lag = view.layout("id:board-sync-lag-slack");
  expect(card).toBeDefined();
  expect(lag).toBeDefined();
  expect(lag!.clipped).toBe(false);
  expect(lag!.x).toBeGreaterThanOrEqual(card!.x);
  expect(right(lag!)).toBeLessThanOrEqual(right(card!));
  // It wraps instead of staying one 356px line (right=381 before the fix).
  expect(lag!.height).toBeGreaterThan(20);
}, 120_000);

test("WEB: 1280——队列页签单行、同步失败行单行，无桌面回归", async () => {
  const view = await openBoard(1280);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-queue");
  const strip = view.layout("id:board-state-tabs");
  const tablist = view.layout("id:board-state-tablist");
  expect(strip).toBeDefined();
  expect(tablist).toBeDefined();
  // A single 37px-ish row; the mobile wrap/wrapper height does not reach ≥768.
  expect(strip!.height).toBeLessThanOrEqual(44);
  expect(tablist!.height).toBeLessThanOrEqual(44);
  const rows = new Set<number>();
  for (const state of STATES) {
    const tab = view.layout(`id:board-state-tab-${state}`);
    expect(tab).toBeDefined();
    expect(tab!.clipped).toBe(false);
    expect(tab!.x).toBeGreaterThanOrEqual(tablist!.x);
    expect(right(tab!)).toBeLessThanOrEqual(right(tablist!));
    rows.add(tab!.y);
  }
  expect(rows.size).toBe(1);
  // Desktop keeps the native indicator: no per-tab underline or tray.
  expect(view.shows("id:board-state-tab-open-underline")).toBe(false);
  expect(view.viewStyle("id:board-state-tab-open")?.backgroundColor).toBeUndefined();
  await view.press("id:board-state-tab-all");
  await view.waitFor("id:board-row-822", { timeout: 20_000 });
  // Sync keeps the baseline one-line failure row: the explanation and the
  // retry share a row (no 390 stacking), with the action to its right.
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  await view.scroll("id:board-sync-scroll", 6000);
  await view.waitFor("label:重试出站失败 814", { timeout: 20_000 });
  const scroll = view.layout("id:board-sync-scroll");
  const row = view.layout("id:board-sync-failure-delivery-77");
  const retry = view.layout("label:重试出站失败 814");
  const error = view.layout("id:board-sync-failures >> text:平台限流，稍后重试 · 系统会按退避自动重试；无需手动操作。");
  expect(scroll).toBeDefined();
  expect(row).toBeDefined();
  expect(retry).toBeDefined();
  expect(error).toBeDefined();
  expect(row!.height).toBeLessThanOrEqual(48);
  expect(Math.abs(centerY(retry!) - centerY(error!))).toBeLessThanOrEqual(2);
  expect(right(error!)).toBeLessThanOrEqual(retry!.x);
  expect(right(retry!)).toBeLessThanOrEqual(right(scroll!));
  expect(retry!.clipped).toBe(false);
}, 120_000);

// ---- issue #191: role → kit size tokens ------------------------------------

const heightOf = (view: Awaited<ReturnType<typeof openBoard>>, selector: string): number => {
  const box = view.layout(selector);
  expect(box).toBeDefined();
  return box!.height;
};

test("WEB: 1440 控件按角色落到 kit 尺寸令牌（按钮 34 / tabs 38 / dense 28）", async () => {
  const view = await openBoard(1440);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  // Standard actions and form fields share the 34px field shell.
  expect(heightOf(view, "id:board-new-task")).toBe(34);
  expect(heightOf(view, "id:board-filter-channel")).toBe(34);
  expect(heightOf(view, "id:board-filter-archive")).toBe(34);
  // View tabs are the 38px tab line; dense chrome (shortcut icon) stays 28.
  expect(heightOf(view, "id:board-view-queue")).toBe(38);
  expect(heightOf(view, "id:board-state-tab-open")).toBe(38);
  expect(heightOf(view, "id:board-shortcuts")).toBe(28);
  // The sheet's fields and footer use the same field height, not 28.
  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  expect(heightOf(view, "id:board-new-task-channel")).toBe(34);
  expect(heightOf(view, "id:board-new-task-label-key")).toBe(34);
  expect(heightOf(view, "id:board-new-task-submit")).toBe(34);
}, 120_000);

test("WEB: 390 触控——同一组控件都清过 44px 下限", async () => {
  const view = await openBoard(390);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(heightOf(view, "id:board-new-task")).toBeGreaterThanOrEqual(44);
  expect(heightOf(view, "id:board-view-queue")).toBeGreaterThanOrEqual(44);
  expect(heightOf(view, "id:board-state-tab-open")).toBeGreaterThanOrEqual(44);
  expect(heightOf(view, "id:board-filter-open")).toBeGreaterThanOrEqual(44);
  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  expect(heightOf(view, "id:board-new-task-channel")).toBeGreaterThanOrEqual(44);
  expect(heightOf(view, "id:board-new-task-label-key")).toBeGreaterThanOrEqual(44);
  expect(heightOf(view, "id:board-new-task-submit")).toBeGreaterThanOrEqual(44);
}, 120_000);
