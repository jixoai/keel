// #293 review fixes:
//   P2-1 — `session.export` is a capability, not a permission key. The session
//           row must ask the capability gate (client + deployment), and DESIGN
//           6.3 hides an unavailable action instead of leaving a dead row.
//   P2-2 — the search text, message hits, New Project sheet, source session and
//           member picks are account-scoped: an account switch must drop them,
//           and a submit must use the live source session (never a stale id).
// The harness owns the app's store; this file only drives the real UI and reads
// the harness's diagnostic lines, so a second module instance cannot make the
// assertions pass on the wrong copy of the state.
import { expect, open, test } from "nsh/test";

type Scenario = "export-off" | "export-on" | "account-switch" | "source-gone" | "refresh-failure" | "project-board-permission" | "project-board-empty" | "project-board-error" | "roster-stable" | "roster-no-team-read" | "roster-team-error" | "roster-teams-pending" | "roster-teams-paging";

const openHarness = (scenario: Scenario) =>
  open("./work-navigation.harness.tsx", {
    width: 1100,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { scenario } },
  });

const stateOf = (app: { texts(): string[] }): Record<string, unknown> => {
  const line = app.texts().find((text) => text.startsWith("state="));
  if (!line) throw new Error("harness work state is not on screen");
  return JSON.parse(line.slice("state=".length)) as Record<string, unknown>;
};

const capturedOf = (app: { texts(): string[] }): Record<string, unknown> => {
  const line = app.texts().find((text) => text.startsWith("captured="));
  if (!line) throw new Error("harness create payload is not on screen");
  return JSON.parse(line.slice("captured=".length)) as Record<string, unknown>;
};

async function waitUntil(predicate: () => boolean, what: string, timeoutMs = 5000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
  throw new Error(`timed out waiting for ${what}`);
}

test("work navigation: without the export capability the row menu has no export item", async () => {
  const app = await openHarness("export-off");
  await app.waitFor("id:session-row-s-work");
  await app.press("id:session-row-menu-s-work");
  // The menu is open: a control that is always there proves the assertion
  // below is not a closed-menu false negative.
  await app.waitFor("label:删除会话");
  expect(app.shows("label:导出会话")).toBe(false);
  expect(app.texts().join("\n")).not.toContain("导出会话");
});

test("work navigation: with the export capability the row menu offers export", async () => {
  const app = await openHarness("export-on");
  await app.waitFor("id:session-row-s-work");
  await app.press("id:session-row-menu-s-work");
  await app.waitFor("label:导出会话");
  expect(app.shows("label:导出会话")).toBe(true);
  expect(app.texts().join("\n")).toContain("导出会话");
});

test("work navigation: an account switch drops the search, hits, sheet, source and members", async () => {
  const app = await openHarness("account-switch");
  await app.waitFor("id:session-row-s-work");
  await app.type("id:session-search", "发布");
  await app.waitFor("id:session-message-hit-s-other-1", { timeout: 10_000 });

  await app.press("id:session-row-menu-s-work");
  await app.waitFor("label:关联到项目 · 新建");
  await app.press("label:关联到项目 · 新建");
  await app.waitFor("id:project-name");
  await app.waitFor("text:/来源会话：发布准备/");

  const before = stateOf(app);
  expect(before.account).toBe("owner");
  expect(before.search).toBe("发布");
  expect(before.hits).toBe(1);
  expect(before.open).toBe(true);
  expect(before.source).toBe("s-work");
  expect(before.members).toEqual(["bot-a"]);

  // A signs out; B signs in. This is the store's real session teardown.
  await app.host.send("work-harness:switch-account");
  await waitUntil(() => {
    const state = stateOf(app);
    return state.account === "owner-b" && state.search === "" && state.hits === 0 && state.open === false
      && state.source === null && Array.isArray(state.members) && state.members.length === 0;
  }, "the account-scoped work state to reset");
  expect(app.value("id:session-search")).toBe("");
  expect(app.shows("id:session-message-hit-s-other-1")).toBe(false);
  expect(app.shows("id:project-name")).toBe(false);

  // Even a sheet opened after the switch submits no old source session.
  await app.waitFor("id:work-mode-tabs", { timeout: 10_000 });
  await app.press("id:work-mode-projects");
  await app.waitFor("id:work-new-project", { timeout: 10_000 });
  await app.press("id:work-new-project");
  await app.waitFor("id:project-name");
  await app.type("id:project-name", "B 项目");
  await app.press("id:project-create-submit");
  await app.waitFor("text:/captured=.*B 项目/", { timeout: 10_000 });
  const captured = capturedOf(app);
  expect(captured.name).toBe("B 项目");
  expect("sessionId" in captured).toBe(false);
  // The stored logo is the rendered image reference, not a text recipe.
  expect(captured.logo).toEqual({ fileId: "harness-logo-image" });
  const mimeLine = app.texts().find((text) => text.startsWith("logo-mime="));
  expect(mimeLine).toBe("logo-mime=image/png");
});

test("work navigation: a source session that left the listing is not sent on create", async () => {
  const app = await openHarness("source-gone");
  await app.waitFor("id:session-row-s-work");
  await app.press("id:session-row-menu-s-work");
  await app.waitFor("label:关联到项目 · 新建");
  await app.press("label:关联到项目 · 新建");
  await app.waitFor("id:project-name");
  await app.waitFor("text:/来源会话：发布准备/");
  await app.type("id:project-name", "新项目");

  // The source leaves the live listing while the sheet stays open (deleted or
  // filtered out). The draft still names it, so the submit must not trust it.
  await app.host.send("work-harness:drop-source");
  await app.waitFor("text:/来源会话：发布准备/", { state: "gone" });
  await waitUntil(() => stateOf(app).source === "s-work", "the draft's source id to stay");
  await app.press("id:project-create-submit");
  await app.waitFor("text:/captured=.*新项目/", { timeout: 10_000 });
  const captured = capturedOf(app);
  expect(captured.name).toBe("新项目");
  expect("sessionId" in captured).toBe(false);
});

test("work navigation: a shared row offers no delete; an owned row keeps it", async () => {
  const app = await openHarness("export-off");
  await app.waitFor("id:session-row-s-shared");
  await app.press("id:session-row-menu-s-shared");
  // The menu is open: a control that is always there proves the assertion
  // below is not a closed-menu false negative.
  await app.waitFor("label:关联到项目 · 新建");
  expect(app.shows("label:删除会话")).toBe(false);
  expect(app.texts().join("\n")).not.toContain("删除会话");

  // An owned row keeps the entry (the gate is ownership, not row presence).
  // Close the shared row's menu first: its overlay covers another trigger.
  await app.keyboard.press("escape");
  await app.press("id:session-row-menu-s-work");
  await app.waitFor("label:删除会话");
});

test("work navigation: a pre-A4 ownerless row keeps a delete path", async () => {
  const app = await openHarness("export-off");
  await app.waitFor("id:session-row-s-legacy");
  await app.press("id:session-row-menu-s-legacy");
  await app.waitFor("label:关联到项目 · 新建");
  // No owner recorded is not the same as someone else's row: hiding it would
  // strand a session the reader may own. The server's owner decision answers.
  expect(app.shows("label:删除会话")).toBe(true);
});

test("work navigation: a failed refresh drops the stale Projects rows and surfaces the Pin read error", async () => {
  const app = await openHarness("refresh-failure");
  await app.waitFor("id:work-project-project-refresh", { timeout: 30_000 });
  await app.waitFor("id:work-pinned", { timeout: 30_000 });
  expect(app.shows("id:work-pins-error")).toBe(false);

  // The next refresh answers 500 for both projections; the previous rows are
  // stale and must not stay beside the error face.
  await app.host.send("work-harness:fail-refresh");
  await app.waitFor("id:projects-error", { timeout: 30_000 });
  await app.waitFor("id:work-pins-error", { timeout: 30_000 });
  expect(app.shows("id:work-project-project-refresh")).toBe(false);
  const texts = app.texts().join("\n");
  expect(texts).toContain("项目读取失败");
  expect(texts).toContain("置顶读取失败");
}, 120_000);

test("work navigation: the Pin retry's own failure stays in the error note (no unhandled rejection)", async () => {
  const app = await openHarness("refresh-failure");
  await app.waitFor("id:work-project-project-refresh", { timeout: 30_000 });
  await app.host.send("work-harness:fail-refresh");
  await app.waitFor("id:work-pins-error", { timeout: 30_000 });
  expect(app.texts().join("\n")).toContain("置顶读取失败");

  // A retry that fails again must keep the note current (a `void` press on a
  // rejecting read would leave the strip stale and raise an unhandled rejection).
  await app.press("id:work-pins-retry");
  await app.waitFor("text:/重试仍失败/", { timeout: 10_000 });
  expect(app.shows("id:work-pins-retry")).toBe(true);

  // And recovery clears it when a later retry answers.
  await app.host.send("work-harness:pin-retry-succeeds");
  await app.press("id:work-pins-retry");
  await app.waitFor("id:work-pins-error", { state: "gone", timeout: 10_000 });
}, 120_000);

test("work navigation: a Project shows its member Bots' Board work and links to the filtered Board", async () => {
  const project = "685a2d53-1111-4111-8111-685a2d53685a";
  const app = await open("../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await app.waitFor("id:work-mode-tabs", { timeout: 30_000 });
  await app.press("id:work-mode-projects");
  await app.press(`id:work-project-toggle-${project}`);
  await app.waitFor(`id:project-board-work-${project}`, { timeout: 30_000 });
  // The sample Project's member Bot has two assigned tasks; a task of another
  // actor is not part of this Project's work.
  await app.waitFor(`id:project-board-task-${project}-824`, { timeout: 30_000 });
  expect(app.shows(`id:project-board-task-${project}-798`)).toBe(true);
  expect(app.shows(`id:project-board-task-${project}-812`)).toBe(false);
  expect(app.texts().join("\n")).toContain("work/production");
  // The link opens the Board with the Project filter in force.
  await app.press(`id:project-board-open-${project}`);
  await app.waitFor("id:board-page", { timeout: 30_000 });
  await app.waitFor("id:board-row-824", { timeout: 30_000 });
  expect(app.shows("id:board-row-812")).toBe(false);
  // Back to the same Project (not the unfiltered queue).
  await app.press("id:board-project-back");
  await app.waitFor(`id:work-project-expanded-${project}`, { timeout: 30_000 });
}, 120_000);

test("work navigation: Project Board section shows the missing board.read permission", async () => {
  const app = await openHarness("project-board-permission");
  await app.waitFor("id:work-project-toggle-project-board-harness", { timeout: 30_000 });
  await app.press("id:work-project-toggle-project-board-harness");
  await app.waitFor("id:project-board-permission-project-board-harness", { timeout: 30_000 });
  const texts = app.texts().join("\n");
  expect(texts).toContain("board.read");
  expect(app.shows("id:project-board-empty-project-board-harness")).toBe(false);
}, 120_000);

test("work navigation: Project Board section has an honest empty state", async () => {
  const app = await openHarness("project-board-empty");
  await app.waitFor("id:work-project-toggle-project-board-harness", { timeout: 30_000 });
  await app.press("id:work-project-toggle-project-board-harness");
  await app.waitFor("id:project-board-empty-project-board-harness", { timeout: 30_000 });
  expect(app.texts().join("\n")).toContain("已读取的任务里还没有 Board 工作");
}, 120_000);

test("work navigation: Project Board section shows a read error with retry", async () => {
  const app = await openHarness("project-board-error");
  await app.waitFor("id:work-project-toggle-project-board-harness", { timeout: 30_000 });
  await app.press("id:work-project-toggle-project-board-harness");
  await app.waitFor("id:project-board-error-project-board-harness", { timeout: 30_000 });
  expect(app.shows("id:project-board-retry-project-board-harness")).toBe(true);
}, 120_000);

test("work navigation: roster is unteamed → team → Bots and keeps its order when a Bot is opened or a Session updates", async () => {
  const app = await openHarness("roster-stable");
  await app.waitFor("id:work-roster-unassigned", { timeout: 30_000 });
  await app.waitFor("id:work-team-team-alpha", { timeout: 30_000 });
  const y = (id: string) => app.layout(`id:${id}`)?.y ?? -1;
  // The unteamed OwnerBot comes first, then the team; inside the team Bots are
  // by name (Alice before Bob).
  expect(y("work-roster-unassigned")).toBeLessThan(y("work-team-team-alpha"));
  expect(y("work-bot-bot-owner")).toBeLessThan(y("work-bot-bot-alice"));
  expect(y("work-bot-bot-alice")).toBeLessThan(y("work-bot-bot-bob"));

  // Opening Bob used to pin it first (selection was an ordering input).
  await app.press("id:work-roster-row-bot-bob");
  await app.waitFor("id:work-bot-group-bot-bob");
  expect(y("work-bot-bot-alice")).toBeLessThan(y("work-bot-bot-bob"));

  // A Bot reply moves the Session's updated_at; the first level must not move.
  await app.host.send("work-harness:bump-roster-session");
  await app.waitFor("id:roster-session-s-roster-bob", { timeout: 10_000 });
  expect(y("work-bot-bot-alice")).toBeLessThan(y("work-bot-bot-bob"));
  expect(app.shows("id:work-bot-group-bot-bob")).toBe(true);
}, 120_000);
test("work navigation: without team_bot.read the roster is one flat list that says why and invents no team", async () => {
  const app = await openHarness("roster-no-team-read");
  await app.waitFor("id:work-roster-flat", { timeout: 30_000 });
  await app.waitFor("id:work-roster-teams-permission", { timeout: 30_000 });
  expect(app.texts().join("\n")).toContain("缺少 team_bot.read");
  // No team section and no unteamed section: the flat list replaces the team level.
  expect(app.shows("id:work-team-team-alpha")).toBe(false);
  expect(app.shows("id:work-roster-unassigned")).toBe(false);
  expect(app.texts().join("\n")).not.toContain("Alpha");
  const y = (id: string) => app.layout(`id:${id}`)?.y ?? -1;
  // Flat list: Bots by name, OwnerBot/Alice before Bob; opening a row still does not move it.
  expect(app.shows("id:work-bot-bot-owner")).toBe(true);
  expect(app.shows("id:work-bot-bot-alice")).toBe(true);
  expect(app.shows("id:work-bot-bot-bob")).toBe(true);
  await app.press("id:work-roster-row-bot-bob");
  await app.waitFor("id:work-bot-group-bot-bob");
  expect(y("work-bot-bot-alice")).toBeLessThan(y("work-bot-bot-bob"));
}, 120_000);

test("work navigation: a team index read failure falls back to the flat list and says why", async () => {
  const app = await openHarness("roster-team-error");
  await app.waitFor("id:work-roster-flat", { timeout: 30_000 });
  await app.waitFor("id:work-roster-teams-error", { timeout: 30_000 });
  const text = app.texts().join("\n");
  expect(text).toContain("团队索引读取失败：按平铺名单显示");
  expect(app.shows("id:work-team-team-alpha")).toBe(false);
  expect(app.shows("id:work-roster-unassigned")).toBe(false);
  // The team name is never invented and the employee rows stay usable.
  expect(text).not.toContain("Alpha");
  await app.press("id:work-roster-row-bot-bob");
  await app.waitFor("id:work-bot-group-bot-bob");
}, 120_000);

test("work navigation: a pending team read waits briefly, then degrades to the flat list with the reason", async () => {
  const app = await openHarness("roster-teams-pending");
  // The grace window holds the roster in its loading face while the team read is in flight.
  await app.waitFor("id:work-navigation-loading", { timeout: 30_000 });
  expect(app.shows("id:work-roster-flat")).toBe(false);
  await app.waitFor("id:work-roster-flat", { timeout: 15_000 });
  expect(app.shows("id:work-roster-teams-slow")).toBe(true);
  expect(app.texts().join("\n")).toContain("团队索引读取超时");
  expect(app.shows("id:work-team-team-alpha")).toBe(false);
  expect(app.shows("id:work-bot-bot-owner")).toBe(true);
}, 120_000);

test("work navigation: a truncated team index says so and loads the next page", async () => {
  const app = await openHarness("roster-teams-paging");
  await app.waitFor("id:work-team-team-alpha", { timeout: 30_000 });
  await app.waitFor("id:work-roster-teams-more", { timeout: 30_000 });
  expect(app.texts().join("\n")).toContain("还有更多团队未加载");
  // Bob is not in a loaded team yet: he is listed unteamed for now.
  await app.press("id:work-roster-load-more-teams");
  await app.waitFor("id:work-team-team-beta", { timeout: 30_000 });
  await app.waitFor("id:work-roster-teams-more", { state: "gone" });
  // The next page moved Bob out of the unteamed section into Beta.
  const y = (id: string) => app.layout(`id:${id}`)?.y ?? -1;
  expect(y("work-bot-bot-bob")).toBeGreaterThan(y("work-team-team-beta"));
}, 120_000);

test("work navigation: fixture roster renders teams by code-unit name and puts the multi-team Bot under the first", async () => {
  // The fixture's active teams: 内容运营 (U+5185) < 客服一队 (U+5BA2) in code
  // units; 知识库 belongs to both and must appear once, under 内容运营. The
  // TUI host previously fell back to code-point order for `localeCompare`;
  // this asserts the host-independent comparator renders the same as web.
  const view = await open("../../App.tsx", {
    width: 1280,
    height: 900,
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { fixture: true } },
  });
  await view.waitFor("id:work-mode-bots", { timeout: 30_000 });
  await view.waitFor("id:work-roster-unassigned", { timeout: 30_000 });
  await view.waitFor("id:work-team-66fcad09-1111-4111-8111-66fcad0966fc", { timeout: 30_000 });
  await view.waitFor("id:work-team-bfb7f85f-1111-4111-8111-bfb7f85fbfb7", { timeout: 30_000 });
  const y = (id: string) => view.layout(`id:${id}`)?.y ?? -1;
  expect(y("work-roster-unassigned")).toBeLessThan(y("work-team-66fcad09-1111-4111-8111-66fcad0966fc"));
  expect(y("work-team-66fcad09-1111-4111-8111-66fcad0966fc")).toBeLessThan(y("work-team-bfb7f85f-1111-4111-8111-bfb7f85fbfb7"));
  const knowledgeId = "work-bot-691a7bf8-1111-4111-8111-691a7bf8691a";
  expect(view.count(`id:work-team-66fcad09-1111-4111-8111-66fcad0966fc >> id:${knowledgeId}`)).toBe(1);
  expect(view.count(`id:work-team-bfb7f85f-1111-4111-8111-bfb7f85fbfb7 >> id:${knowledgeId}`)).toBe(0);
}, 120_000);
