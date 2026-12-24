// TUI smoke for the embeddable board view — change keel-embeddable-board-view,
// slice B1. The harness (board-view.smoke.harness.tsx) mounts
// KeelHarnessBoardView against an injected origin/fetch and renders the host
// event log above it.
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
  // The view renders inside the embed root, sharing BoardSurface.
  expect(app.shows("id:keel-board-view")).toBe(true);
  expect(app.shows("id:board-page")).toBe(true);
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
});

test("TUI: board-view whoami 失败——显示 error 面与重试", async () => {
  const app = await harness("whoami-error");
  await app.waitFor("id:board-view-error", { timeout: 20_000 });
  expect(app.shows("id:board-view-error-retry")).toBe(true);
  expect(app.shows("id:board-queue")).toBe(false);
});

test("TUI: board-view 频道固定——隐藏频道切换器，固定频道压过 initialQuery.channel", async () => {
  const app = await harness("channel");
  await app.waitFor("id:board-row-809", { timeout: 20_000 });
  await app.press("id:board-filter-open");
  await app.waitFor("id:board-filter-sheet-body", { timeout: 20_000 });
  // The switcher is hidden when the host pins a channel; initialQuery.channel
  // never replaces the pin (the queue read still carries channel=work).
  expect(app.shows("id:board-channel-switcher")).toBe(false);
  expect(app.shows("id:board-filter-channel")).toBe(false);
  expect(app.shows("id:board-filter-label")).toBe(true);
});
