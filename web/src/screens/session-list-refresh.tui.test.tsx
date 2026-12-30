// Session-list refresh TUI test (issue #744, change keel-session-list-refresh):
// clicking a session in WorkNavigation must not reload the list, must keep row
// object identity, must not show a list skeleton, and a background refresh
// with an identical server listing must be a no-op.
import { expect, open, test } from "nsh/test";

const openHarness = () =>
  open("./session-list-refresh.harness.tsx", {
    width: 1200,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: {} },
  });

type State = {
  ready: boolean;
  listReads: number;
  tailReads: number;
  sessionsWrites: number;
  activeId: string | null;
  rows: string[];
  kept: string[];
  loading: boolean;
};

const stateOf = (app: { texts(): string[] }): State => {
  const line = app.texts().find((text) => text.startsWith("state="));
  if (!line) throw new Error("harness state is not on screen");
  return JSON.parse(line.slice("state=".length)) as State;
};

const waitUntil = async (predicate: () => boolean, what: string, timeoutMs = 5000): Promise<void> => {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  throw new Error(`timed out waiting for ${what}`);
};

const openReady = async () => {
  const app = await openHarness();
  await app.waitFor("id:session-row-s-refresh-work");
  await app.waitFor("id:session-row-s-refresh-other");
  await waitUntil(() => stateOf(app).ready, "the initial list and its enrichment to settle");
  await app.host.send("session-refresh:capture");
  return app;
};

test("session refresh: opening a session whose snapshot carries a control event keeps rows and issues no list read", async () => {
  const app = await openReady();
  const before = stateOf(app);
  expect(before.rows).toEqual(["s-refresh-work", "s-refresh-other"]);
  expect(before.kept).toEqual(["s-refresh-work", "s-refresh-other"]);
  expect(app.texts().join("\n")).toContain("等待确认");

  // `s-refresh-work`'s snapshot carries an open `decision` control event.
  // Opening it must apply that fact locally without scheduling the 600ms list
  // refresh, without rewriting the row (its badge was already derived from
  // the listing tail), and without showing a skeleton.
  await app.press("id:session-row-s-refresh-work");
  await waitUntil(() => stateOf(app).activeId === "s-refresh-work", "the decision session to open");
  await new Promise((resolve) => setTimeout(resolve, 800));
  await app.host.send("session-refresh:tick");
  const after = stateOf(app);
  expect(after.activeId).toBe("s-refresh-work");
  expect(after.listReads).toBe(before.listReads);
  expect(after.sessionsWrites).toBe(before.sessionsWrites);
  expect(after.kept).toEqual(["s-refresh-work", "s-refresh-other"]);
  expect(app.shows("id:work-navigation-loading")).toBe(false);
  expect(app.texts().join("\n")).toContain("等待确认");
}, 60_000);

test("session refresh: clicking a session keeps list identity, issues no list read, no skeleton", async () => {
  const app = await openReady();
  const before = stateOf(app);
  expect(before.rows).toEqual(["s-refresh-work", "s-refresh-other"]);
  expect(before.kept).toEqual(["s-refresh-work", "s-refresh-other"]);
  expect(before.loading).toBe(false);

  // Click the second session (the first is not open yet: activeId starts null).
  await app.press("id:session-row-s-refresh-other");
  await waitUntil(() => stateOf(app).activeId === "s-refresh-other", "the row's session to open");
  // Let the 600ms live-event refresh window pass: no list read, no skeleton,
  // both rows keep their object identity (the debug rows' badge/columns did
  // not re-create).
  await new Promise((resolve) => setTimeout(resolve, 800));
  await app.host.send("session-refresh:tick");
  const after = stateOf(app);
  expect(after.activeId).toBe("s-refresh-other");
  expect(after.listReads).toBe(before.listReads);
  expect(after.kept).toEqual(["s-refresh-work", "s-refresh-other"]);
  // Snapshot control events (the work row's open decision) do not rewrite the
  // list.
  expect(after.sessionsWrites).toBe(before.sessionsWrites);
  expect(app.shows("id:work-navigation-loading")).toBe(false);

  // A second click on the already-open row is a no-op on the list too.
  await app.press("id:session-row-s-refresh-other");
  await new Promise((resolve) => setTimeout(resolve, 200));
  await app.host.send("session-refresh:tick");
  expect(stateOf(app).sessionsWrites).toBe(before.sessionsWrites);
  expect(stateOf(app).listReads).toBe(before.listReads);
}, 60_000);

test("session refresh: a live message on the open session patches the row without rebuilding the list", async () => {
  const app = await openReady();
  await app.press("id:session-row-s-refresh-other");
  await waitUntil(() => stateOf(app).activeId === "s-refresh-other", "the row's session to open");
  await app.host.send("session-refresh:capture");
  const before = stateOf(app);
  expect(before.kept).toEqual(["s-refresh-work", "s-refresh-other"]);

  // A live committed message arrives: the row's lastSeq/runStatus move, so
  // only that row object is replaced; the other keeps its reference, and the
  // scheduled list refresh merges the identical listing without a write.
  await app.host.send("session-refresh:live-message");
  await waitUntil(() => (stateOf(app).listReads ?? 0) === before.listReads + 1, "the scheduled list refresh");
  await new Promise((resolve) => setTimeout(resolve, 100));
  await app.host.send("session-refresh:tick");
  const after = stateOf(app);
  expect(after.listReads).toBe(before.listReads + 1);
  expect(after.kept).toContain("s-refresh-work");
  expect(after.kept).not.toContain("s-refresh-other");
  expect(after.loading).toBe(false);
  expect(app.shows("id:work-navigation-loading")).toBe(false);
}, 60_000);

test("session refresh: a background refresh with an identical listing is a no-op", async () => {
  const app = await openReady();
  const before = stateOf(app);

  await app.host.send("session-refresh:refresh");
  await waitUntil(() => stateOf(app).listReads === before.listReads + 1, "the listing read");
  await new Promise((resolve) => setTimeout(resolve, 100));
  const after = stateOf(app);
  // The listing was re-read once, yet the store kept every row object and
  // issued no new tail read for the unchanged row.
  expect(after.sessionsWrites).toBe(before.sessionsWrites);
  expect(after.tailReads).toBe(before.tailReads);
  expect(after.kept).toEqual(["s-refresh-work", "s-refresh-other"]);
  // No skeleton face and no loading flag.
  expect(after.loading).toBe(false);
  expect(app.shows("id:work-navigation-loading")).toBe(false);
}, 60_000);
