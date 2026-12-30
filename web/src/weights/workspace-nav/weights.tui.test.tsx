// TUI gate for the workspace-nav Weight state rendering (issue #717).
//
// Each case mounts the production Weight face with the state's input facts
// from `./fixtures.ts`; the face derives its state through its pure machine
// (`weights.harness.tsx` passes facts, never a state value). The assertions
// read the machine-derived state marker (`*-face-<machineState>`) and a real
// face marker, so a regression in a resolver fails the case. The negative
// control proves a forged state marker is absent and waitFor fails on it.
import { expect, open, test } from "nsh/test";
import { domainWeights } from "./manifest";

const openWeight = (weight: string, state: string) =>
  open("./weights.harness.tsx", {
    locale: "zh-CN",
    localeSettings: { languages: ["zh-CN"] },
    host: { params: { weight, state } },
  });

const screenOf = (app: { texts: () => string[] }) => app.texts().join("\n");

test("TUI: negative control — a forged state marker fails waitFor", async () => {
  const app = await openWeight("work-navigation", "loading");
  await app.waitFor("id:work-navigation-face-loading");
  expect(app.shows("id:work-navigation-face-ready")).toBe(false);
  let threw = false;
  try {
    await app.waitFor("id:work-navigation-face-ready", { timeout: 200 });
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
}, 60_000);

test("TUI: WorkNavigationFace — loading / denied / ready faces derive from facts", async () => {
  const loading = await openWeight("work-navigation", "loading");
  await loading.waitFor("id:work-navigation-face-loading");
  await loading.waitFor("id:work-navigation-loading");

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

  // A zero-row roster shows the empty face and no team-degradation line (the
  // empty-first ordering itself is pinned in machines.test.ts for all three
  // degradation facts on zero rows).
  const forced = await openWeight("roster", "empty");
  await forced.waitFor("id:work-roster-empty");
  expect(forced.shows("id:work-roster-teams-permission")).toBe(false);
  expect(forced.shows("id:work-roster-teams-error")).toBe(false);
  expect(forced.shows("id:work-roster-teams-slow")).toBe(false);

  const error = await openWeight("roster", "error");
  await error.waitFor("id:work-roster-error");
  expect(screenOf(error)).toContain("没能读到员工名单");

  const failed = await openWeight("roster", "teams-failed");
  await failed.waitFor("id:work-roster-teams-error");
  expect(screenOf(failed)).toContain("团队索引读取失败");

  const slow = await openWeight("roster", "teams-slow");
  await slow.waitFor("id:work-roster-teams-slow");
  expect(screenOf(slow)).toContain("团队索引读取超时");
}, 120_000);

test("TUI: RosterEntryFace — permission / loading / empty faces", async () => {
  const permission = await openWeight("roster-entry", "permission");
  await permission.waitFor("id:roster-entry-face-permission");
  await permission.waitFor("id:work-bot-group-permission");
  expect(screenOf(permission)).toContain("缺少 session.read");

  const loading = await openWeight("roster-entry", "loading");
  await loading.waitFor("id:roster-entry-face-loading");
  await loading.waitFor("id:work-bot-group-loading");

  const empty = await openWeight("roster-entry", "empty");
  await empty.waitFor("id:roster-entry-face-empty");
  await empty.waitFor("id:work-bot-group-empty");
  expect(screenOf(empty)).toContain("还没有会话");
}, 120_000);

test("TUI: SessionListFace — loading / empty / search-empty", async () => {
  const loading = await openWeight("session-list", "loading");
  await loading.waitFor("id:session-list-face-loading");

  const empty = await openWeight("session-list", "empty");
  await empty.waitFor("id:session-list-face-empty");
  await empty.waitFor("id:session-list-empty");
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

test("TUI: ProjectCreateFace / WorkModeFace / RowInteractionFace / ProjectBotGroupFace / WorkDraftPanelFace", async () => {
  const iconUnavailable = await openWeight("project-create", "icon-unavailable");
  await iconUnavailable.waitFor("id:project-create-face-icon-unavailable");
  await iconUnavailable.waitFor("id:project-logo-unavailable");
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

  const draft = await openWeight("work-draft-panel", "submitting");
  await draft.waitFor("id:work-draft-panel-face-submitting");
}, 120_000);

const FACE_PREFIX: Record<string, string> = {
  "work-navigation": "work-navigation-face",
  "roster": "roster-face",
  "roster-entry": "roster-entry-face",
  "work-mode": "work-mode-face",
  "project-create": "project-create-face",
  "work-draft-panel": "work-draft-panel-face",
  "session-list": "session-list-face",
  "session-source": "session-source-face",
  "session-status-pane": "session-status-pane-face",
  "workspace-columns": "workspace-columns-face",
  "row-interaction": "row-interaction-face",
  "project-bot-group": "project-bot-group-face",
  "app-shell": "app-shell-face",
  "single-screen": "single-screen-face",
  "side-pane": "side-pane-face",
  "toasts": "toasts-face",
  "workspace-widths": "workspace-widths-face",
};

test("TUI: every declared Weight state derives its state marker from the fixture facts", async () => {
  for (const meta of domainWeights) {
    const weight = meta.id.replace(/^workspace-nav\./, "");
    const prefix = FACE_PREFIX[weight];
    expect(`${weight}:prefix=${Boolean(prefix)}`).toBe(`${weight}:prefix=true`);
    for (const state of Object.keys(meta.states)) {
      const app = await openWeight(weight, state);
      await app.waitFor("id:weights-harness", { timeout: 15_000 });
      await app.waitFor(`id:${prefix}-${state}`, { timeout: 10_000 });
      // A forged sibling state must not be present: the marker is derived,
      // not a string passed through.
      const other = Object.keys(meta.states).find((candidate) => candidate !== state);
      if (other) expect(app.shows(`id:${prefix}-${other}`)).toBe(false);
    }
  }
}, 300_000);
