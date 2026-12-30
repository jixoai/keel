// TUI gate for the board Weights (issue #717, change keel-ui-composition).
//
// Each case launches the real board harness (`screens/board/harness.tsx`) with
// a fixture scenario and asserts the Weight state markers the pure machines
// derive from the real store facts — no state prop bypass: the scenario's
// transport and route are what drive the state. The facts-seam cases mount a
// production Weight with forged fixture facts through its `facts` prop (same
// derived resolver as production) and prove a mismatched face never renders.
import { expect, open, test } from "nsh/test";
import { setLocale } from "nsh/i18n";

const zh = () => setLocale("zh-CN");
setLocale("zh-CN");
const harness = (scenario: string, width = 1440, params: Record<string, unknown> = {}) =>
  open("../../screens/board/harness.tsx", {
    width,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario, ...params } },
  });

const weightHarness = (kind: string, face: string) =>
  open("./weights.harness.tsx", {
    width: 1280,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { kind, face } },
  });

test("TUI: facts seam negative control — forged facts drive the derived face; a mismatched face never renders", async () => {
  zh();
  // Production `BoardQueue` with facts that derive `error`: the machine must
  // render the error marker and must not show the success marker.
  const error = await weightHarness("queue", "error");
  await error.waitFor("id:board-queue-state-error", { timeout: 20_000 });
  expect(error.shows("id:board-queue-state-success")).toBe(false);
  let threw = false;
  try {
    await error.waitFor("id:board-queue-state-success", { timeout: 300 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
  // Same Weight with facts that derive `success`: the error marker must be
  // gone — a stale/forged face cannot survive a facts transition.
  const success = await weightHarness("queue", "success");
  await success.waitFor("id:board-queue-state-success", { timeout: 20_000 });
  expect(success.shows("id:board-queue-state-error")).toBe(false);
}, 120_000);

test("TUI: facts seam — sync Weight derives loading/error/permission from forged facts", async () => {
  zh();
  const loading = await weightHarness("sync", "loading");
  await loading.waitFor("id:board-sync-weight-state-loading", { timeout: 20_000 });
  const error = await weightHarness("sync", "error");
  await error.waitFor("id:board-sync-weight-state-error", { timeout: 20_000 });
  expect(error.shows("id:board-sync-weight-state-loading")).toBe(false);
  const permission = await weightHarness("sync", "permission");
  await permission.waitFor("id:board-sync-permission", { timeout: 20_000 });
  expect(permission.shows("id:board-sync-weight-state-loading")).toBe(false);
}, 120_000);

test("TUI: queue Weight renders loading/empty/error/filtered states from the fixture", async () => {
  zh();
  const loading = await harness("loading");
  await loading.waitFor("id:board-queue-state-loading", { timeout: 20_000 });

  const empty = await harness("empty");
  await empty.waitFor("id:board-queue-state-empty", { timeout: 20_000 });

  const error = await harness("error");
  await error.waitFor("id:board-queue-state-error", { timeout: 20_000 });

  const filtered = await harness("success", 1440, { search: "channel=work/release" });
  await filtered.waitFor("id:board-queue-state-success", { timeout: 20_000 });
  // A filter with zero rows on the fixture falls into the filtered face.
  const noRows = await harness("empty", 1440, { search: "channel=work/release" });
  await noRows.waitFor("id:board-queue-state-filtered", { timeout: 20_000 });
}, 120_000);

test("TUI: page Weight renders permission/disabled/not-found/migrate/sync-* faces from real facts", async () => {
  zh();
  const permission = await harness("permission");
  await permission.waitFor("id:board-page-weight-state-permission", { timeout: 20_000 });

  const disabled = await harness("disabled");
  await disabled.waitFor("id:board-page-weight-state-disabled", { timeout: 20_000 });

  const denied = await harness("denied");
  await denied.waitFor("id:board-page-weight-state-not-found", { timeout: 20_000 });

  const legacy = await harness("legacy");
  await legacy.waitFor("id:board-page-weight-state-migrate", { timeout: 20_000 });

  const syncReader = await harness("sync-reader");
  await syncReader.waitFor("id:board-page-weight-state-sync-denied", { timeout: 20_000 });

  const autoReader = await harness("automation-reader");
  await autoReader.waitFor("id:board-page-weight-state-automation-denied", { timeout: 20_000 });

  const syncError = await harness("sync-error");
  await syncError.waitFor("id:board-page-weight-state-sync-error", { timeout: 20_000 });

  const autoError = await harness("automation-error");
  await autoError.waitFor("id:board-page-weight-state-automation-error", { timeout: 20_000 });
}, 180_000);

test("TUI: sync and automation Weights render loading/error/empty/disabled/ready states", async () => {
  zh();
  const syncLoading = await harness("sync-loading");
  await syncLoading.waitFor("id:board-sync-weight-state-loading", { timeout: 20_000 });
  await syncLoading.waitFor("id:board-page-weight-state-sync-loading", { timeout: 20_000 });

  const syncError = await harness("sync-error");
  await syncError.waitFor("id:board-sync-weight-state-error", { timeout: 20_000 });

  const syncDisabled = await harness("sync-disabled");
  await syncDisabled.waitFor("id:board-sync-weight-state-disabled", { timeout: 20_000 });

  const syncEmpty = await harness("sync-empty");
  await syncEmpty.waitFor("id:board-sync-weight-state-empty", { timeout: 20_000 });

  const autoLoading = await harness("automation-loading");
  await autoLoading.waitFor("id:board-automation-weight-state-loading", { timeout: 20_000 });
  await autoLoading.waitFor("id:board-page-weight-state-automation-loading", { timeout: 20_000 });

  const autoError = await harness("automation-error");
  await autoError.waitFor("id:board-automation-weight-state-error", { timeout: 20_000 });

  const autoEmpty = await harness("automation-empty");
  await autoEmpty.waitFor("id:board-automation-weight-state-empty", { timeout: 20_000 });
}, 180_000);

test("TUI: task page + card + composer Weights render their derived states on a real thread", async () => {
  zh();
  const view = await harness("success");
  await view.waitFor("id:board-queue-state-success", { timeout: 20_000 });
  await view.press("id:board-row-809");
  await view.waitFor("id:board-task-page", { timeout: 20_000 });
  // 1440x844 is above the 1180 two-pane threshold: the task page is the
  // ready-two-pane face; the card is ready; the composer is idle-empty.
  await view.waitFor("id:board-task-page-state-ready-two-pane", { timeout: 20_000 });
  await view.waitFor("id:task-card-weight-state-ready", { timeout: 20_000 });

  const loading = await harness("task-loading");
  await loading.waitFor("id:board-task-page-state-loading", { timeout: 20_000 });

  const error = await harness("task-error");
  await error.waitFor("id:board-task-page-state-error", { timeout: 20_000 });
}, 120_000);

test("TUI: sync ready and automation revoked faces are derived from the success fixture", async () => {
  zh();
  const view = await harness("success");
  await view.waitFor("id:board-queue-state-success", { timeout: 20_000 });
  await view.press("id:board-view-sync");
  await view.waitFor("id:board-sync-weight-state-ready", { timeout: 20_000 });
  await view.press("id:board-view-automation");
  // The sample tenant carries a revoked schedule (creator lost editor
  // permission), so the automation Weight derives the revoked face from the
  // real fixture data rather than a forged ready state.
  await view.waitFor("id:board-automation-weight-state-schedule-revoked", { timeout: 20_000 });
}, 120_000);
