// Board design-conformance evidence capture (issue #197).
//
// NOT a discovered test (its name ends .template.tsx). The evidence script
// copies it to `web/board-conformance-capture.test.tsx`, replaces
// __SHOT_DIR__, and runs `nsh test --target web board-conformance-capture.test.tsx`.
// Every shot follows a real transition on the app's fixture transport or the
// board harness; a state that cannot be reached on the current code is skipped
// and reported by the script as a coverage gap.
import { open, test } from "nsh/test";

const OUT = "__SHOT_DIR__";

type Locale = "en" | "zh-CN";
type Width = 1280 | 390;

const harness = (scenario: string, width: Width, locale: Locale = "zh-CN", search = "") =>
  open("./src/screens/board/harness.tsx", {
    width,
    height: 900,
    locale,
    localeSettings: { languages: [locale] },
    host: { params: { scenario, ...(search ? { search } : {}) } },
  });

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** The first of these testIDs that is on screen; polling avoids rejecting when
 * an older code shape reaches the same state through a different gate. */
async function firstVisible(view: Awaited<ReturnType<typeof open>>, ids: string[], timeout = 20_000): Promise<string | null> {
  const started = Date.now();
  while (Date.now() - started < timeout) {
    for (const id of ids) if (view.shows(`id:${id}`)) return id;
    await sleep(100);
  }
  return null;
}

async function shot(view: Awaited<ReturnType<typeof open>>, name: string, width: Width, locale: Locale) {
  await view.screenshot(`${OUT}/${locale}-${width}-${name}.png`);
}

function geometry(view: Awaited<ReturnType<typeof open>>, name: string, width: Width, locale: Locale, ids: string[]) {
  const boxes: Record<string, { x: number; y: number; width: number; height: number }> = {};
  for (const id of ids) {
    const box = view.layout(`id:${id}`);
    if (box) boxes[id] = { x: box.x, y: box.y, width: box.width, height: box.height };
  }
  console.log(`GEOMETRY ${JSON.stringify({ locale, width, screen: name, boxes })}`);
}

const queueIds = ["board-state-tab-open", "board-state-tab-completed", "board-state-tab-all", "board-state-chip-ready", "board-new-task"];
const syncIds = ["board-sync-entry-slack", "board-sync-entry-switch-slack", "board-refresh", "board-view-queue"];
const automationIds = ["board-watcher-triage-inbox", "board-refresh", "board-view-queue"];

async function queueState(name: string, scenario: string, width: Width, locale: Locale, search = "") {
  const view = await harness(scenario, width, locale, search);
  await firstVisible(view, ["board-page", "board-not-found", "board-migrate", "board-disabled"]);
  await sleep(200);
  await shot(view, name, width, locale);
  geometry(view, name, width, locale, queueIds);
}

async function syncState(name: string, scenario: string, width: Width, locale: Locale) {
  const view = await harness(scenario, width, locale);
  await firstVisible(view, ["board-sync", "board-sync-permission"]);
  await sleep(200);
  await shot(view, name, width, locale);
  geometry(view, name, width, locale, syncIds);
}

async function automationState(name: string, scenario: string, width: Width, locale: Locale) {
  const view = await harness(scenario, width, locale);
  await firstVisible(view, ["board-automation", "board-automation-permission"]);
  await sleep(200);
  await shot(view, name, width, locale);
  geometry(view, name, width, locale, automationIds);
}

/** Open the sync face from either the harness's deep link or the queue. */
async function openSyncFace(scenario: string, width: Width, locale: Locale) {
  const view = await harness(scenario, width, locale);
  await firstVisible(view, ["board-page", "board-queue"]);
  if (!view.shows("id:board-sync-entry-slack") && view.shows("id:board-view-sync")) {
    await view.press("id:board-view-sync");
  }
  await firstVisible(view, ["board-sync-entry-slack", "board-sync", "board-sync-permission"]);
  return view;
}

test("board conformance evidence: queue states", async () => {
  for (const width of [1280, 390] as const) {
    await queueState("queue-success", "success", width, "zh-CN");
    await queueState("queue-all", "success", width, "zh-CN", "state=all");
    await queueState("queue-ready", "success", width, "zh-CN", "state=ready");
    await queueState("queue-loading", "loading", width, "zh-CN");
    await queueState("queue-empty", "empty", width, "zh-CN");
    await queueState("queue-error", "error", width, "zh-CN");
    await queueState("queue-denied", "denied", width, "zh-CN");
    await queueState("queue-legacy", "legacy", width, "zh-CN");
  }
}, 600_000);

test("board conformance evidence: task and new-task sheet", async () => {
  for (const width of [1280, 390] as const) {
    const task = await harness("success", width);
    await firstVisible(task, ["board-row-812"]);
    await task.press("id:board-row-812");
    await firstVisible(task, ["board-task-page"]);
    await sleep(200);
    await shot(task, "task", width, "zh-CN");
    geometry(task, "task", width, "zh-CN", ["board-task-card", "board-task-back"]);

    const sheet = await harness("success", width);
    await firstVisible(sheet, ["board-new-task"]);
    await sheet.press("id:board-new-task");
    await firstVisible(sheet, ["board-new-task-text"]);
    await sleep(200);
    await shot(sheet, "new-task", width, "zh-CN");
    geometry(sheet, "new-task", width, "zh-CN", ["board-new-task-sheet-panel", "board-new-task-text", "board-new-task-submit"]);
  }
}, 600_000);

test("board conformance evidence: sync states and switch", async () => {
  for (const width of [1280, 390] as const) {
    const success = await openSyncFace("success", width, "zh-CN");
    await sleep(200);
    await shot(success, "sync-success", width, "zh-CN");
    geometry(success, "sync-success", width, "zh-CN", syncIds);
    if (success.shows("id:board-sync-entry-switch-slack")) {
      await success.press("id:board-sync-entry-switch-slack");
      await firstVisible(success, ["board-sync-entry-disable-dialog"], 10_000);
      await shot(success, "sync-toggle-confirm", width, "zh-CN");
      if (success.shows("id:board-sync-entry-disable-dialog-cancel")) {
        await success.press("id:board-sync-entry-disable-dialog-cancel");
      }
    }

    await syncState("sync-loading", "sync-loading", width, "zh-CN");
    await syncState("sync-empty", "sync-empty", width, "zh-CN");
    await syncState("sync-error", "sync-error", width, "zh-CN");
    await syncState("sync-permission", "sync-reader", width, "zh-CN");
    await syncState("sync-disabled", "sync-disabled", width, "zh-CN");

    const failed = await openSyncFace("sync-toggle-error", width, "zh-CN");
    if (failed.shows("id:board-sync-entry-switch-slack")) {
      await failed.press("id:board-sync-entry-switch-slack");
      await firstVisible(failed, ["board-sync-entry-disable-dialog"], 10_000);
      if (failed.shows("id:board-sync-entry-disable-dialog-confirm")) {
        await failed.press("id:board-sync-entry-disable-dialog-confirm");
      }
      await firstVisible(failed, ["board-sync-entry-error-slack"], 10_000);
      await sleep(200);
      await shot(failed, "sync-toggle-error", width, "zh-CN");
      geometry(failed, "sync-toggle-error", width, "zh-CN", syncIds);
    }
  }
}, 600_000);

test("board conformance evidence: automation states", async () => {
  for (const width of [1280, 390] as const) {
    const success = await harness("success", width);
    await firstVisible(success, ["board-page", "board-queue"]);
    if (success.shows("id:board-view-automation")) await success.press("id:board-view-automation");
    await firstVisible(success, ["board-watcher-triage-inbox", "board-automation"]);
    await sleep(200);
    await shot(success, "automation-success", width, "zh-CN");
    geometry(success, "automation-success", width, "zh-CN", automationIds);

    await automationState("automation-loading", "automation-loading", width, "zh-CN");
    await automationState("automation-empty", "automation-empty", width, "zh-CN");
    await automationState("automation-error", "automation-error", width, "zh-CN");
    await automationState("automation-permission", "automation-reader", width, "zh-CN");
  }
}, 600_000);

test("board conformance evidence: English spot checks", async () => {
  for (const width of [1280, 390] as const) {
    const queue = await harness("success", width, "en");
    await firstVisible(queue, ["board-queue"]);
    await shot(queue, "queue-success", width, "en");

    const sheet = await harness("success", width, "en");
    await firstVisible(sheet, ["board-new-task"]);
    await sheet.press("id:board-new-task");
    await firstVisible(sheet, ["board-new-task-text"]);
    await shot(sheet, "new-task", width, "en");

    await syncState("sync-error", "sync-error", width, "en");
    await automationState("automation-error", "automation-error", width, "en");
  }
}, 600_000);
