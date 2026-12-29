// TUI gate for the workspace-nav Weight state rendering (issue #717).
//
// Each case mounts the production Weight face in a state declared by its
// machine (see weights.harness.tsx) and asserts the visible face of that
// state. The negative control proves the assertions can actually fail.
import { expect, open, test } from "nsh/test";

const openWeight = (weight: string, state: string) =>
  open("./weights.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { weight, state } },
  });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

test("TUI: negative control — a missing selector makes the case fail", async () => {
  const app = await openWeight("work-navigation", "loading");
  await app.waitFor("id:weights-harness");
  expect(app.shows("id:does-not-exist")).toBe(false);
  let threw = false;
  try {
    await app.waitFor("id:does-not-exist", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
}, 60_000);

test("TUI: WorkNavigationFace — loading / denied / ready faces", async () => {
  const loading = await openWeight("work-navigation", "loading");
  await loading.waitFor("id:work-navigation-face-loading");
  expect(loading.shows("id:weights-work-navigation")).toBe(true);

  const denied = await openWeight("work-navigation", "denied");
  await denied.waitFor("id:work-navigation-face-denied");
  await denied.waitFor("id:work-permission");
  expect(screenOf(denied)).toContain("暂无访问权限");
  expect(screenOf(denied)).toContain("查看会话");

  const ready = await openWeight("work-navigation", "ready");
  await ready.waitFor("id:work-navigation-face-ready");
  expect(ready.shows("id:work-navigation-loading")).toBe(false);
}, 120_000);

test("TUI: RosterFace — denied / empty / error / teams-permission / teams-error / teams-slow", async () => {
  const denied = await openWeight("roster", "denied");
  await denied.waitFor("id:work-roster-permission");
  expect(screenOf(denied)).toContain("暂无员工名单权限");

  const empty = await openWeight("roster", "empty");
  await empty.waitFor("id:work-roster-empty");
  expect(screenOf(empty)).toContain("还没有员工");

  const error = await openWeight("roster", "error");
  await error.waitFor("id:work-roster-error");
  expect(screenOf(error)).toContain("没能读到员工名单");

  const unreadable = await openWeight("roster", "teams-unreadable");
  await unreadable.waitFor("id:work-roster-teams-permission");
  expect(screenOf(unreadable)).toContain("缺少 team_bot.read");

  const failed = await openWeight("roster", "teams-failed");
  await failed.waitFor("id:work-roster-teams-error");
  expect(screenOf(failed)).toContain("团队索引读取失败");

  const slow = await openWeight("roster", "teams-slow");
  await slow.waitFor("id:work-roster-teams-slow");
  expect(screenOf(slow)).toContain("团队索引读取超时");
}, 120_000);

test("TUI: RosterEntryFace — permission / loading / empty faces", async () => {
  const permission = await openWeight("roster-entry", "permission");
  await permission.waitFor("id:weights-roster-entry-permission");
  expect(screenOf(permission)).toContain("缺少 session.read");

  const loading = await openWeight("roster-entry", "loading");
  await loading.waitFor("id:weights-roster-entry-loading");

  const empty = await openWeight("roster-entry", "empty");
  await empty.waitFor("id:weights-roster-entry-empty");
  expect(screenOf(empty)).toContain("还没有会话");
}, 120_000);

test("TUI: SessionListFace — loading / empty / search-empty", async () => {
  const loading = await openWeight("session-list", "loading");
  await loading.waitFor("id:session-list-face-loading");

  const empty = await openWeight("session-list", "empty");
  await empty.waitFor("id:session-list-face-empty");
  expect(screenOf(empty)).toContain("还没有会话");

  const searchEmpty = await openWeight("session-list", "search-empty");
  await searchEmpty.waitFor("id:session-list-face-search-empty");
  expect(screenOf(searchEmpty)).toContain("没有匹配的会话");
}, 120_000);

test("TUI: SessionStatusPaneFace — empty / plugins-loading / deliverables-loading", async () => {
  const empty = await openWeight("session-status-pane", "empty");
  await empty.waitFor("id:session-status-pane-face-empty");
  expect(screenOf(empty)).toContain("还没有打开会话");

  const plugins = await openWeight("session-status-pane", "plugins-loading");
  await plugins.waitFor("id:session-status-pane-face-plugins-loading");
  const deliverables = await openWeight("session-status-pane", "deliverables-loading");
  await deliverables.waitFor("id:session-status-pane-face-deliverables-loading");
}, 120_000);

test("TUI: ProjectCreateFace / WorkModeFace / RowInteractionFace / ProjectBotGroupFace", async () => {
  const iconUnavailable = await openWeight("project-create", "icon-unavailable");
  await iconUnavailable.waitFor("id:project-create-face-icon-unavailable");
  const submitting = await openWeight("project-create", "submitting");
  await submitting.waitFor("id:project-create-face-submitting");

  const mode = await openWeight("work-mode", "projects");
  await mode.waitFor("id:work-mode-face-projects");
  expect(screenOf(mode)).toContain("项目");

  const hover = await openWeight("row-interaction", "hover");
  await hover.waitFor("id:row-interaction-face-hover");
  const menu = await openWeight("row-interaction", "menu-open");
  await menu.waitFor("id:row-interaction-face-menu-open");

  const autoExpanded = await openWeight("project-bot-group", "auto-expanded");
  await autoExpanded.waitFor("id:project-bot-group-face-auto-expanded");
  const collapsed = await openWeight("project-bot-group", "collapsed");
  await collapsed.waitFor("id:project-bot-group-face-collapsed");
}, 120_000);
