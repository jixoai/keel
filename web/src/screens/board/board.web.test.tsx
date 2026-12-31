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
// ERR_NSH_TEST_UNSUPPORTED. Their green run is therefore VACUOUS (zero
// assertions in each case); only the web run above proves the clipping.
// CI COVERAGE: the `web-extras` job (issue #434) runs the web-target command
// above; the three `web-tests` shards run the TUI suite in parallel, and
// board.tui.test.tsx remains the TUI layout smoke and same-share geometry gate.
// nsh 0.10.0 ships the nsh-testing wasm32 fix (upstream longbridge/nsh#5348,
// fixed by #5115), so both the CI and local gate run without the removed 0.9.0
// patch.
import { afterEach, expect, open, test } from "nsh/test";
import { openPrimaryNav, openSettings } from "../shell-test-helpers";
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
  await openPrimaryNav(view, "board");
  await view.waitFor("id:board-page", { timeout: 20_000 });
  return view;
}

async function openSync(width: number) {
  const view = await openBoard(width);
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync", { timeout: 20_000 });
  return view;
}

/** The board's own harness (permission/error scenarios the product fixture
 * cannot produce). */
const harness = (width: number, scenario: string, height = 844) => {
  zh();
  return open("./harness.tsx", {
    width,
    height,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;
const centerY = (box: { y: number; height: number }) => box.y + box.height / 2;

/** DESIGN §4.1.3: five primary tabs, and five sub-chips while 打开 is active. */
const PRIMARY_STATES = ["open", "completed", "failed", "canceled", "all"];
const SUB_STATES = ["open", "waiting", "ready", "claimed", "blocked"];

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

test("WEB: board 主区占据首屏，频道入口只在 Filters 内且无溢出", async () => {
  // These assertions run in the CI web-target step (`--target web`), where
  // `browserTarget()` probes the real browser history. The TUI case in
  // board.tui.test.tsx stays the layout smoke and same-share geometry gate.
  // The channel control is not a second header band at either width: it lives
  // in the one Filters sheet.
  for (const [width, height, queueShareFloor] of [
    [1280, 900, 0.65],
    [390, 844, 0.58],
  ] as const) {
    const view = await openBoard(width, height);
    if (!(await browserTarget(view))) return;
    const page = view.layout("id:board-page");
    const queue = view.layout("id:board-queue");
    expect(page).toBeDefined();
    expect(queue).toBeDefined();
    expect(page!.clipped).toBe(false);
    expect(queue!.clipped).toBe(false);
    expect(page!.x).toBeGreaterThanOrEqual(0);
    expect(right(page!)).toBeLessThanOrEqual(width + 1);
    expect(right(queue!)).toBeLessThanOrEqual(width + 1);
    expect(queue!.height / page!.height).toBeGreaterThanOrEqual(queueShareFloor);
    expect(view.shows("id:board-context-disclosure")).toBe(false);
    expect(view.shows("id:board-channel-switcher")).toBe(false);
    await view.press("id:board-filter-open");
    await view.waitFor("id:board-filter-channel", { timeout: 20_000 });
    expect(view.shows("id:board-channel-switcher")).toBe(true);
    await view.press("text:完成");
    await view.waitFor("id:board-filter-channel", { state: "gone", timeout: 20_000 });
  }
}, 120_000);

test("WEB: 1280/390 任务页——工作区占比达标，复制链接完整落在卡片内且未裁切", async () => {
  // Same geometry gate as the queue: the task page owns the work share at
  // both accepted widths, and the phone card's copy-link is a complete 44px
  // target inside the card and page rather than a half row cut at the card
  // bottom. `clipped` is the real browser clipping rectangle.
  // Floors are strictly above the archived before task shares (0.6627 at
  // 1280×900 and 0.603 at 390×844), so reverting #304 fails the share gate;
  // the before copy-link was already inside the card, so the share floor is
  // the discriminator.
  for (const [width, height, taskShareFloor] of [
    [1280, 900, 0.67],
    [390, 844, 0.61],
  ] as const) {
    const view = await openBoard(width, height);
    if (!(await browserTarget(view))) return;
    await view.press("id:board-row-809");
    await view.waitFor("id:board-task-page", { timeout: 20_000 });
    await view.waitFor("id:board-task-card", { timeout: 20_000 });
    await view.waitFor("id:board-thread-root", { timeout: 20_000 });
    const page = view.layout("id:board-page");
    const taskPage = view.layout("id:board-task-page");
    const card = view.layout("id:board-task-card");
    const copyLink = view.layout("id:board-task-copy-link");
    expect(page).toBeDefined();
    expect(taskPage).toBeDefined();
    expect(card).toBeDefined();
    expect(copyLink).toBeDefined();
    expect(page!.clipped).toBe(false);
    expect(taskPage!.clipped).toBe(false);
    expect(taskPage!.x).toBeGreaterThanOrEqual(page!.x);
    expect(right(taskPage!)).toBeLessThanOrEqual(width + 1);
    expect(taskPage!.height / page!.height).toBeGreaterThanOrEqual(taskShareFloor);
    expect(copyLink!.clipped).toBe(false);
    expect(copyLink!.x).toBeGreaterThanOrEqual(card!.x);
    expect(right(copyLink!)).toBeLessThanOrEqual(right(card!));
    expect(copyLink!.y).toBeGreaterThanOrEqual(card!.y);
    expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(card!) + 1);
    expect(copyLink!.x).toBeGreaterThanOrEqual(taskPage!.x);
    expect(right(copyLink!)).toBeLessThanOrEqual(right(taskPage!));
    expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(taskPage!));
    expect(view.shows("id:board-task-copy-link")).toBe(true);
    expect(view.accessibility("id:board-task-copy-link")?.label).toContain("复制任务 #809");
  }
}, 180_000);

test("WEB: 390 claimed 任务——折叠以下的复制链接滚动后完整可见", async () => {
  // The claimed task's card is taller than the 390 task scroll viewport: its
  // final copy-link row sits below the fold, which is ordinary scroll content,
  // not a clipped-away action. Scroll it into view and assert the browser's
  // clip rectangle reports it fully visible inside the scroll and the card; a
  // half row at the fold must not remain the only state.
  //
  // The floating card at 390 is 374 px wide with an 8 pt inset, so the content
  // is 350 px (vs 366 classic) and the task card wraps taller (376 vs 361 px):
  // a single fixed 40 pt step leaves the copy-link row 7 pt under the viewport
  // at the head's font metrics. Scroll in bounded steps until the row reports
  // unclipped so the check holds across font metrics, then keep the bounds
  // assertions; a row that never becomes visible (horizontally cut off, or a
  // scroll that does not move) still fails `clipped === false` below.
  const view = await openBoard(390);
  if (!(await browserTarget(view))) return;
  await view.press("id:board-row-812");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  await view.waitFor("id:board-task-card", { timeout: 20_000 });
  await view.waitFor("id:board-task-copy-link", { timeout: 20_000 });
  for (let step = 0; step < 6; step++) {
    const current = view.layout("id:board-task-copy-link");
    const viewport = view.layout("id:board-task-scroll");
    if (current && viewport && !current.clipped && current.y >= viewport.y && bottom(current) <= bottom(viewport)) break;
    await view.scroll("id:board-task-scroll", 40);
  }
  const scroll = view.layout("id:board-task-scroll");
  const card = view.layout("id:board-task-card");
  const copyLink = view.layout("id:board-task-copy-link");
  expect(scroll).toBeDefined();
  expect(card).toBeDefined();
  expect(copyLink).toBeDefined();
  expect(copyLink!.clipped).toBe(false);
  expect(copyLink!.y).toBeGreaterThanOrEqual(scroll!.y);
  expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(scroll!));
  expect(copyLink!.x).toBeGreaterThanOrEqual(card!.x);
  expect(right(copyLink!)).toBeLessThanOrEqual(right(card!));
  expect(copyLink!.y).toBeGreaterThanOrEqual(card!.y);
  expect(bottom(copyLink!)).toBeLessThanOrEqual(bottom(card!) + 1);
  expect(view.accessibility("id:board-task-copy-link")?.label).toContain("复制任务 #812");
}, 120_000);

test("WEB: 390 队列——5 主 tab + 5 子 chips，未见挤压或裁切，子筛选原地收窄", async () => {
  const view = await openBoard(390);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-queue");
  const strip = view.layout("id:board-state-tabs");
  const tablist = view.layout("id:board-state-tablist");
  expect(strip).toBeDefined();
  expect(tablist).toBeDefined();
  expect(right(strip!)).toBeLessThanOrEqual(390);
  const rows = new Set<number>();
  for (const state of PRIMARY_STATES) {
    const tab = view.layout(`id:board-state-tab-${state}`);
    expect(tab).toBeDefined();
    // No primary tab is squeezed into a narrow, tall box, and none is cut.
    expect(tab!.clipped).toBe(false);
    expect(tab!.x).toBeGreaterThanOrEqual(tablist!.x);
    expect(right(tab!)).toBeLessThanOrEqual(right(tablist!));
    // sg Tab is 30pt high with no minWidth (36pt wide for a 2-char label at
    // 390; observed 36 in Linux CI geometry); accepted 44 -> 36 width /
    // 44 -> 30 height delta. The width lower bound (32pt) is the floor that
    // catches a collapsed/missing tab: the box is bounded above by the
    // tablist right edge and the height by 32, and all five tabs share one row
    // and clear a real clickable width; a zero/near-zero box fails here rather
    // than only via the rows.size === 1 and clip assertions below.
    expect(tab!.height).toBeLessThanOrEqual(32);
    expect(tab!.width).toBeGreaterThanOrEqual(32);
    rows.add(tab!.y);
  }
  // sg Tabs is one horizontal (scrollable on phones) row, not a wrapped list.
  expect(rows.size).toBe(1);
  // Single scrollable row: bounded height, no clip/overflow at 390.
  expect(tablist!.height).toBeLessThanOrEqual(48);
  expect(tablist!.clipped).toBe(false);
  // The open tab carries its five sub-chips; each is a real 44px target.
  const chips = view.layout("id:board-state-chips");
  expect(chips).toBeDefined();
  expect(chips!.clipped).toBe(false);
  expect(right(chips!)).toBeLessThanOrEqual(390);
  expect(view.texts()).toContain("全部打开");
  const chipRows = new Set<number>();
  for (const state of SUB_STATES) {
    const chip = view.layout(`id:board-state-chip-${state}`);
    expect(chip).toBeDefined();
    expect(chip!.clipped).toBe(false);
    expect(chip!.x).toBeGreaterThanOrEqual(chips!.x);
    expect(right(chip!)).toBeLessThanOrEqual(right(chips!));
    expect(chip!.height).toBeLessThanOrEqual(45);
    expect(chip!.height).toBeGreaterThanOrEqual(44);
    expect(chip!.width).toBeGreaterThanOrEqual(44);
    chipRows.add(chip!.y);
  }
  expect(chipRows.size).toBeGreaterThanOrEqual(1);
  // The blocked chip narrows the open list in place; 全部 leaves the open
  // family and hides the chips; 打开 brings them back.
  await view.press("id:board-state-chip-blocked");
  await view.waitFor("id:board-row-814", { timeout: 20_000 });
  expect(view.shows("id:board-row-812")).toBe(false);
  await view.press("id:board-state-tab-all");
  await view.waitFor("id:board-row-822", { timeout: 20_000 });
  expect(view.shows("id:board-state-chips")).toBe(false);
  // Terminal tabs keep the one Filters entry (the pre-capture regression hid
  // it with the open-only chips).
  expect(view.shows("id:board-filter-open")).toBe(true);
  await view.press("id:board-state-tab-open");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(view.shows("id:board-state-chips")).toBe(true);
  // S3 B3: sg places the selected indicator natively; the old per-tab
  // `-underline` testID and 2px overlay are gone (accepted delta).
  expect(view.shows("id:board-state-tab-open-underline")).toBe(false);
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

test("WEB: 1280——5 主 tab 单行 + 子 chips、同步失败行单行，无桌面回归", async () => {
  const view = await openBoard(1280);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-queue");
  const strip = view.layout("id:board-state-tabs");
  const tablist = view.layout("id:board-state-tablist");
  expect(strip).toBeDefined();
  expect(tablist).toBeDefined();
  // One toolbar row at 1280: the tabs and the open sub-chips share the row,
  // and the five Select controls are not laid out until Filters opens.
  expect(strip!.height).toBeLessThanOrEqual(48);
  expect(tablist!.height).toBeLessThanOrEqual(44);
  const rows = new Set<number>();
  for (const state of PRIMARY_STATES) {
    const tab = view.layout(`id:board-state-tab-${state}`);
    expect(tab).toBeDefined();
    expect(tab!.clipped).toBe(false);
    expect(tab!.x).toBeGreaterThanOrEqual(tablist!.x);
    expect(right(tab!)).toBeLessThanOrEqual(right(tablist!));
    rows.add(tab!.y);
  }
  expect(rows.size).toBe(1);
  const chips = view.layout("id:board-state-chips");
  expect(chips).toBeDefined();
  expect(chips!.clipped).toBe(false);
  expect(Math.abs(centerY(chips!) - centerY(tablist!))).toBeLessThanOrEqual(6);
  expect(chips!.x).toBeGreaterThanOrEqual(right(tablist!) - 1);
  for (const state of SUB_STATES) {
    expect(view.layout(`id:board-state-chip-${state}`)).toBeDefined();
  }
  expect(view.shows("id:board-filter-bar")).toBe(false);
  expect(view.shows("id:board-filter-open")).toBe(true);
  // Desktop keeps the native indicator: no per-tab underline or tray.
  expect(view.shows("id:board-state-tab-open-underline")).toBe(false);
  expect(view.viewStyle("id:board-state-tab-open")?.backgroundColor).toBeUndefined();
  await view.press("id:board-state-tab-all");
  await view.waitFor("id:board-row-822", { timeout: 20_000 });
  expect(view.shows("id:board-state-chips")).toBe(false);
  // Terminal tabs keep the one Filters entry (the pre-capture regression hid
  // it with the open-only chips).
  expect(view.shows("id:board-filter-open")).toBe(true);
  await view.press("id:board-state-tab-open");
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(view.shows("id:board-state-chips")).toBe(true);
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

/** A/B/C P1: base kept the desktop filter controls on every primary tab.
 * Collapsing them behind one entry must not gate that entry on 打开 — after
 * the first pass, 已完成/已失败/已取消/全部 had no visible filter affordance
 * (only `/`). Each tab must both show the entry and open the sheet. */
async function expectFiltersOnEveryTab(width: number) {
  const view = await openBoard(width);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-queue");
  for (const state of PRIMARY_STATES) {
    await view.press(`id:board-state-tab-${state}`);
    await view.waitUntil(() => view.accessibility(`id:board-state-tab-${state}`)?.selected === true, { timeout: 20_000 });
    expect(view.shows("id:board-filter-open")).toBe(true);
    await view.press("id:board-filter-open");
    await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
    expect(view.shows("id:board-filter-channel")).toBe(true);
    await view.press("id:board-filter-done");
    await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
  }
}

test("WEB: 1280——每个主 tab 都保留 Filters 入口并能打开 Sheet", async () => {
  await expectFiltersOnEveryTab(1280);
}, 120_000);

test("WEB: 390——每个主 tab 都保留 Filters 入口并能打开 Sheet", async () => {
  await expectFiltersOnEveryTab(390);
}, 120_000);

test("WEB: 在 Sheet 里选的筛选，关闭后仍保留（1280 + 390）", async () => {
  for (const width of [1280, 390]) {
    const view = await openBoard(width);
    if (!(await browserTarget(view))) return;
    await view.waitFor("id:board-queue");
    await view.press("id:board-filter-open");
    await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
    await view.press("id:board-filter-archive");
    await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
    expect(view.texts().join("\n")).toContain("筛选 · 1");
    await view.press("id:board-filter-done");
    await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
    // The overlay's history pop must not take the address written inside it.
    await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
    expect(view.texts().join("\n")).toContain("筛选 · 1");
  }
}, 120_000);

test("WEB: Filters 的 Escape 关闭并保留筛选（1280）", async () => {
  const view = await openBoard(1280);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-queue");
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  await view.press("id:board-filter-archive");
  await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
  await view.keyboard.press("Escape");
  await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
  await view.waitFor("id:board-filter-chip-archived", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("筛选 · 1");
  expect(view.shows("id:board-filter-chip-archived")).toBe(true);
}, 120_000);

// ---- issue #191: role → kit size tokens ------------------------------------

const heightOf = (view: Awaited<ReturnType<typeof openBoard>>, selector: string): number => {
  const box = view.layout(selector);
  expect(box).toBeDefined();
  return box!.height;
};

test("WEB: 1440 控件按角色落到 sg 尺寸（按钮 34 / tabs 30 / dense 34）", async () => {
  const view = await openBoard(1440);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  // Standard actions and form fields share the 34px field shell. The five
  // Selects are mounted by the Filters sheet, so measure them there.
  expect(heightOf(view, "id:board-new-task")).toBe(34);
  expect(heightOf(view, "id:board-filter-open")).toBe(34);
  await view.press("id:board-filter-open");
  await view.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  // sg Select has one md shell (36pt); the old Keel 34 ladder is gone (accepted delta).
  // The archive toggle stays an sg field Button (34pt).
  expect(heightOf(view, "id:board-filter-channel")).toBe(36);
  expect(heightOf(view, "id:board-filter-archive")).toBe(34);
  await view.press("id:board-filter-done");
  await view.waitFor("id:board-filter-sheet-body", { state: "gone", timeout: 20_000 });
  // View tabs are the 38px tab line; the shortcut action keeps a desktop label,
  // so it is an sg md Button (34), not the old 28px dense chrome.
  expect(heightOf(view, "id:board-view-queue")).toBe(38);
  // sg Tab is 30pt (native indicator); the old Keel tab line was 38.
  expect(heightOf(view, "id:board-state-tab-open")).toBe(30);
  expect(heightOf(view, "id:board-shortcuts")).toBe(34);
  // The sheet's fields and footer share the same 34px sg md control.
  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  expect(heightOf(view, "id:board-new-task-channel")).toBe(36);
  // sg Input's inner field is 34pt inside its 36pt shell (the testID lands on the inner input).
  expect(heightOf(view, "id:board-new-task-label-key")).toBe(34);
  expect(heightOf(view, "id:board-new-task-submit")).toBe(34);
}, 120_000);

test("WEB: 390 触控——同一组控件都清过 44px 下限（sg tab 30 高 / 36 宽 delta）", async () => {
  const view = await openBoard(390);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-row-812", { timeout: 20_000 });
  expect(heightOf(view, "id:board-new-task")).toBeGreaterThanOrEqual(44);
  expect(heightOf(view, "id:board-view-queue")).toBeGreaterThanOrEqual(44);
  // sg Tab has one 30pt face (no touch-height override); accepted 44 -> 30 delta.
  expect(heightOf(view, "id:board-state-tab-open")).toBe(30);
  expect(heightOf(view, "id:board-filter-open")).toBeGreaterThanOrEqual(44);
  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  // Accepted phone delta (S3 B2): sg Select/Input have no height override; the
  // one md shell is 36pt on every host (recorded in the B2 PR/evidence).
  expect(heightOf(view, "id:board-new-task-channel")).toBe(36);
  // sg Input's inner field is 34pt inside its 36pt shell (the testID lands on the inner input).
  expect(heightOf(view, "id:board-new-task-label-key")).toBe(34);
  expect(heightOf(view, "id:board-new-task-submit")).toBeGreaterThanOrEqual(44);
}, 120_000);

// ---- issue #747: fresh-install create path on a real browser ----------------

test("WEB: 新建任务 Sheet 键入首字符不重挂（open 来自 sheet store，不是草稿派生状态）(issue #747)", async () => {
  // The native NSH Dialog re-runs its memo whenever a tracked dependency of
  // `open` changes and rebuilds the modal (dropping the textarea). The sheet
  // used `state() !== "closed"`, and the derived state reads the draft text,
  // so the first keystroke tore the dialog down. Driving a real browser here
  // is the only target that can see the DOM teardown.
  const view = await harness(1440, "no-channels");
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-empty-create-channel", { timeout: 20_000 });
  await view.press("id:board-empty-create-channel");
  await view.waitFor("id:board-new-channel-path", { timeout: 20_000 });
  await view.type("id:board-new-channel-path", "inbox");
  await view.press("id:board-new-channel-submit");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  // The queue behind must leave the zero-channel face once the channel exists.
  await view.waitUntil(() => view.shows("id:board-queue-empty") && !view.shows("id:board-queue-empty-channels"), { timeout: 20_000 });
  // Type into the field: on the unfixed code the first keystroke tears the
  // native dialog down (its `open` read the draft-reading derived state), so
  // the field is replaced and the value stays empty.
  await view.type("id:board-new-task-text", "Rep");
  expect(view.value("id:board-new-task-text")).toBe("Rep");
  // Once filled the reason note is gone and the submit is enabled.
  expect(view.shows("id:board-new-task-reason")).toBe(false);
  await view.press("id:board-new-task-submit");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
}, 120_000);

test("WEB: 新建任务禁用时说明原因（未填说明/无频道）(issue #747)", async () => {
  const view = await openBoard(1440);
  if (!(await browserTarget(view))) return;
  await view.press("id:board-new-task");
  await view.waitFor("id:board-new-task-text", { timeout: 20_000 });
  // Empty text: the machine's `invalid` face names the missing sentence.
  await view.waitFor("id:board-new-task-reason", { timeout: 20_000 });
  expect(view.texts().join("\n")).toContain("请先用一句话描述任务");
}, 120_000);

// ---- issue #197: P1 visual conformance -------------------------------------

test("WEB: 新建任务 Sheet——桌面 480px，390 全屏 100vh (issue #197)", async () => {
  const desktop = await openBoard(1440);
  if (!(await browserTarget(desktop))) return;
  await desktop.press("id:board-new-task");
  await desktop.waitFor("id:board-new-task-text", { timeout: 20_000 });
  // sg's Sheet draws the face itself: `body` is the panel's content box, as wide
  // as the 480px panel and flush with the window's right edge. Its height is the
  // panel minus sg's titled header and footer band (67).
  const SHEET_CHROME = 67;
  const wide = desktop.layout("id:board-new-task-sheet-body");
  expect(wide).toBeDefined();
  expect(Math.round(wide!.width)).toBe(480);
  expect(Math.round(wide!.x)).toBe(1440 - 480);
  expect(Math.round(wide!.height)).toBe(844 - SHEET_CHROME);

  const phone = await openBoard(390);
  await phone.press("id:board-new-task");
  await phone.waitFor("id:board-new-task-text", { timeout: 20_000 });
  const narrow = phone.layout("id:board-new-task-sheet-body");
  expect(narrow).toBeDefined();
  expect(Math.round(narrow!.width)).toBe(390);
  // Fullscreen adds the sheet's safe-area padding to the same header/footer
  // band, so its content box is 10 shorter than the desktop one.
  expect(Math.round(narrow!.height)).toBe(844 - 77);
  expect(Math.round(narrow!.x)).toBe(0);
  expect(Math.round(narrow!.y)).toBe(0);
  // The fixed footer stays visible at the bottom of the full-screen sheet.
  const submit = phone.layout("id:board-new-task-submit");
  expect(submit).toBeDefined();
  expect(bottom(submit!)).toBeLessThanOrEqual(844);
}, 120_000);

test("WEB: sync/automation 403 只留安静的权限卡（无页头/实时/视图 tab）(issue #197)", async () => {
  const sync = await harness(1440, "sync-reader");
  if (!(await browserTarget(sync))) return;
  await sync.waitFor("id:board-sync-permission", { timeout: 20_000 });
  expect(sync.shows("id:board-sync")).toBe(false);
  expect(sync.shows("id:board-header")).toBe(false);
  expect(sync.shows("id:board-live")).toBe(false);
  expect(sync.shows("id:board-refresh")).toBe(false);
  expect(sync.shows("id:board-view-tabs")).toBe(false);

  const automation = await harness(390, "automation-reader");
  await automation.waitFor("id:board-automation-permission", { timeout: 20_000 });
  expect(automation.shows("id:board-automation")).toBe(false);
  expect(automation.shows("id:board-header")).toBe(false);
  expect(automation.shows("id:board-live")).toBe(false);
  expect(automation.shows("id:board-view-tabs")).toBe(false);
}, 120_000);
