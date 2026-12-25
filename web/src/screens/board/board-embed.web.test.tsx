// Browser-target geometry for the embeddable board view (slice B3).
//
// The TUI host is an in-memory terminal: it wraps and narrows instead of
// clipping, so a board rendered inside a narrow embed pane is still "visible"
// there. This file runs the embed harness in a real browser viewport, where
// `overflow` cuts what is past the pane edge and `layout()` reports the real
// rectangles and the `clipped` flag:
//
//   cd web && nsh test --target web src/screens/board/board-embed.web.test.tsx
//
// Other targets return at once: a terminal or a headless phone engine has no
// browser viewport to measure and `forward()` rejects with
// ERR_NSH_TEST_UNSUPPORTED. Their green run is therefore VACUOUS (zero
// assertions in each case); only the web run above proves the clipping.
import { afterEach, expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const zh = () => setLocale("zh-CN");
afterEach(() => setLocale(null));

/** Only `--target web` has a forward history and a real pixel viewport. */
async function browserTarget(view: Awaited<ReturnType<typeof open>>) {
  try {
    await view.forward();
    return true;
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return false;
    throw error;
  }
}

const harness = (scenario: string, width = 1440, height = 900) => {
  zh();
  return open("../../embed/board-view.smoke.harness.tsx", {
    width,
    height,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });
};

const right = (box: { x: number; width: number }) => box.x + box.width;
const bottom = (box: { y: number; height: number }) => box.y + box.height;

test("WEB: 600px 嵌入窗格在 1440 窗口——任务页单栏且无裁切", async () => {
  const view = await harness("layout-narrow", 1440, 900);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-task-page", { timeout: 30_000 });
  await view.waitFor("id:board-task-card", { timeout: 30_000 });
  const pane = view.layout("id:board-pane");
  const page = view.layout("id:board-task-page");
  const card = view.layout("id:board-task-card");
  expect(pane).toBeDefined();
  expect(page).toBeDefined();
  expect(card).toBeDefined();
  expect(pane!.width).toBeLessThanOrEqual(600);
  expect(page!.clipped).toBe(false);
  expect(card!.clipped).toBe(false);
  expect(page!.x).toBeGreaterThanOrEqual(pane!.x);
  expect(right(page!)).toBeLessThanOrEqual(right(pane!) + 1);
  expect(right(card!)).toBeLessThanOrEqual(right(pane!) + 1);
  // The compact single-pane task layout renders: no inspector pane beside the
  // thread, and the card sits inside the task page.
  expect(view.shows("id:board-task-card-scroll")).toBe(false);
  expect(card!.y).toBeGreaterThanOrEqual(page!.y);
  expect(bottom(card!)).toBeLessThanOrEqual(bottom(page!) + 1);
}, 120_000);

test("WEB: 600px 嵌入窗格在 1440 窗口——队列行不溢出窗格", async () => {
  const view = await harness("queue", 1440, 900);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-row-809", { timeout: 30_000 });
  const pane = view.layout("id:board-pane");
  const page = view.layout("id:board-page");
  const row = view.layout("id:board-row-809");
  expect(pane).toBeDefined();
  expect(page).toBeDefined();
  expect(row).toBeDefined();
  expect(page!.clipped).toBe(false);
  expect(row!.clipped).toBe(false);
  expect(row!.x).toBeGreaterThanOrEqual(pane!.x);
  expect(right(row!)).toBeLessThanOrEqual(right(pane!) + 1);
  expect(right(page!)).toBeLessThanOrEqual(right(pane!) + 1);
}, 120_000);

test("WEB: 390 窄视口嵌入队列——无横向裁切", async () => {
  const view = await harness("queue", 390, 844);
  if (!(await browserTarget(view))) return;
  await view.waitFor("id:board-row-809", { timeout: 30_000 });
  const page = view.layout("id:board-page");
  const queue = view.layout("id:board-queue");
  expect(page).toBeDefined();
  expect(queue).toBeDefined();
  expect(page!.clipped).toBe(false);
  expect(queue!.clipped).toBe(false);
  expect(right(page!)).toBeLessThanOrEqual(390 + 1);
  expect(right(queue!)).toBeLessThanOrEqual(390 + 1);
}, 120_000);
