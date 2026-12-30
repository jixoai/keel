// Table-driven tests for the workspace-navigation domain machines (#717,
// Keel-Weight). Every machine is pure (`import type` only): states are
// enumerable, transitions deterministic, rejected paths carry a machine code,
// and every declared state is reachable.
import { expect, test } from "nsh/test";
import { machine as workNavigationMachine, WORK_NAVIGATION_STATES, workNavigationStateOf } from "./work-navigation.machine";
import { machine as workModeMachine, WORK_MODE_STATES } from "./work-mode.machine";
import { machine as rosterMachine, ROSTER_STATES, rosterStateOf } from "./roster.machine";
import { machine as rosterEntryMachine, ROSTER_ENTRY_STATES, rosterEntryStateOf } from "./roster-entry.machine";
import { machine as projectCreateMachine, PROJECT_CREATE_STATES, projectCreateStateOf } from "./project-create.machine";
import { machine as draftMachine, WORK_DRAFT_PANEL_STATES, workDraftPanelStateOf } from "./work-draft-panel.machine";
import { machine as sessionListMachine, SESSION_LIST_STATES, sessionListStateOf } from "./session-list.machine";
import { machine as sessionSourceMachine, SESSION_SOURCE_STATES, sessionSourceStateOf } from "./session-source.machine";
import { machine as statusPaneMachine, STATUS_PANE_STATES, statusPaneStateOf, type StatusPaneFacts } from "./session-status-pane.machine";
import { machine as columnsMachine, WORKSPACE_COLUMNS_STATES, workspaceColumnsStateOf } from "./workspace-columns.machine";
import { machine as rowMachine, ROW_INTERACTION_STATES, rowInteractionStateOf, rowInteractionFactsAfter } from "./row-interaction.machine";
import { machine as groupMachine, PROJECT_BOT_GROUP_STATES, projectBotGroupStateOf } from "./project-bot-group.machine";
import { machine as appShellMachine, APP_SHELL_STATES, appShellStateOf } from "./app-shell.machine";
import { machine as singleScreenMachine, SINGLE_SCREEN_STATES } from "./single-screen.machine";
import { machine as sidePaneMachine, SIDE_PANE_STATES } from "./side-pane.machine";
import { machine as toastsMachine, TOASTS_STATES, toastsStateOf } from "./toasts.machine";
import { machine as widthsMachine, WORKSPACE_WIDTHS_STATES, workspaceWidthsStateOf } from "./workspace-widths.machine";
import { domainWeights } from "./manifest";
import { foldWeight, weightMetaPreviewStates } from "../runtime";

type AnyMachine = { readonly id: string; readonly initial: string; readonly states: readonly string[]; readonly transition: (state: never, event: never) => { readonly state: string } };
const MACHINES: readonly AnyMachine[] = [
  workNavigationMachine,
  workModeMachine,
  rosterMachine,
  rosterEntryMachine,
  projectCreateMachine,
  draftMachine,
  sessionListMachine,
  sessionSourceMachine,
  statusPaneMachine,
  columnsMachine,
  rowMachine,
  groupMachine,
  appShellMachine,
  singleScreenMachine,
  sidePaneMachine,
  toastsMachine,
  widthsMachine,
] as unknown as AnyMachine[];

test("machines: every machine declares unique states, an initial in states, and a unique id", () => {
  const ids = MACHINES.map((machine) => machine.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const machine of MACHINES) {
    expect(`${machine.id}:nonempty=${machine.states.length > 0}`).toBe(`${machine.id}:nonempty=true`);
    expect(`${machine.id}:unique=${new Set(machine.states).size === machine.states.length}`).toBe(`${machine.id}:unique=true`);
    expect(`${machine.id}:initial-in-states=${machine.states.includes(machine.initial)}`).toBe(`${machine.id}:initial-in-states=true`);
  }
});

test("manifest: every Weight maps every machine state to a PreviewStateId (bidirectional)", () => {
  expect(domainWeights.length).toBe(MACHINES.length);
  for (const meta of domainWeights) {
    const machine = MACHINES.find((candidate) => candidate.id === meta.id);
    expect(`${meta.id}:machine=${Boolean(machine)}`).toBe(`${meta.id}:machine=true`);
    if (!machine) continue;
    expect(Object.keys(meta.states).sort()).toEqual([...machine.states].sort());
    for (const preview of Object.values(meta.states)) {
      expect(["default", "hover", "focus", "disabled", "loading", "empty", "error"].includes(preview)).toBe(true);
    }
    expect(weightMetaPreviewStates(meta).length).toBeGreaterThan(0);
  }
});

// ---------------------------------------------------------------------------
// work-navigation.machine — state matrix over facts
// ---------------------------------------------------------------------------

test("work-navigation: facts derive every declared state, in priority order", () => {
  const base = { allowed: true, unavailable: false, error: false, loading: false, count: 3 };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ allowed: false }, "denied"],
    [{ unavailable: true }, "unavailable"],
    [{ error: true }, "error"],
    [{ loading: true }, "loading"],
    [{ count: 0 }, "empty"],
    [{}, "ready"],
  ];
  for (const [facts, expected] of table) {
    const step = workNavigationMachine.transition(workNavigationMachine.initial, { type: "facts", facts: { ...base, ...facts } });
    expect(`${expected}:${step.state}`).toBe(`${expected}:${expected}`);
    expect(workNavigationStateOf({ ...base, ...facts })).toBe(expected);
  }
  // Permission wins over transport, transport over failure, failure over loading.
  expect(workNavigationStateOf({ allowed: false, unavailable: true, error: true, loading: true, count: 0 })).toBe("denied");
  expect(workNavigationStateOf({ allowed: true, unavailable: true, error: true, loading: true, count: 0 })).toBe("unavailable");
  expect(workNavigationStateOf({ allowed: true, unavailable: false, error: true, loading: true, count: 0 })).toBe("error");
  expect(workNavigationStateOf({ allowed: true, unavailable: false, error: false, loading: true, count: 0 })).toBe("loading");
});

test("work-navigation: query/sandbox events emit their effects through the port", () => {
  // Query: one char clears search; >=2 chars search.
  const one = workNavigationMachine.transition("ready", { type: "query-change", query: "发" });
  expect(one.effects).toEqual([{ type: "set-query", detail: "发" }, { type: "clear-search" }]);
  const two = workNavigationMachine.transition("ready", { type: "query-change", query: "发布" });
  expect(two.effects).toEqual([{ type: "set-query", detail: "发布" }, { type: "search", detail: "发布" }]);
  expect(workNavigationMachine.transition("ready", { type: "query-clear" }).effects).toEqual([
    { type: "set-query", detail: "" },
    { type: "clear-search" },
  ]);
  expect(workNavigationMachine.transition("ready", { type: "sandbox-open", projectId: "p1" }).effects).toEqual([
    { type: "open-sandbox", detail: "p1" },
  ]);
  expect(workNavigationMachine.transition("ready", { type: "sandbox-open", projectId: "" }).error).toBe("missing-project");
  expect(workNavigationMachine.transition("ready", { type: "sandbox-close" }).effects).toEqual([{ type: "close-sandbox" }]);
});

test("work-navigation: every declared state is reachable from initial", () => {
  const reachable = new Set<string>([workNavigationMachine.initial]);
  const base = { allowed: true, unavailable: false, error: false, loading: false, count: 0 };
  const factsList = [
    { ...base, allowed: false },
    { ...base, unavailable: true },
    { ...base, error: true },
    { ...base, loading: true },
    base,
    { ...base, count: 2 },
  ];
  for (const facts of factsList) reachable.add(workNavigationMachine.transition("loading", { type: "facts", facts }).state);
  expect([...reachable].sort()).toEqual([...WORK_NAVIGATION_STATES].sort());
});

// ---------------------------------------------------------------------------
// work-mode.machine
// ---------------------------------------------------------------------------

test("work-mode: select/facts transitions, rejections and effects", () => {
  expect(workModeMachine.initial).toBe("bots");
  const toSessions = workModeMachine.transition("bots", { type: "select", mode: "sessions" });
  expect(toSessions.state).toBe("sessions");
  expect(toSessions.effects?.map((effect) => effect.type)).toEqual(["persist-mode", "clear-selection", "ensure-data"]);
  // Selecting the current mode is a no-op without effects.
  expect(workModeMachine.transition("bots", { type: "select", mode: "bots" })).toEqual({ state: "bots" });
  expect(workModeMachine.transition("bots", { type: "select", mode: "other" as never }).error).toBe("unknown-mode");
  expect(workModeMachine.transition("sessions", { type: "facts", facts: { mode: "projects" } })).toEqual({ state: "projects" });
  expect(workModeMachine.transition("sessions", { type: "facts", facts: { mode: "bogus" } })).toEqual({ state: "bots" });
  expect([...WORK_MODE_STATES].sort()).toEqual(["bots", "projects", "sessions"]);
});

// ---------------------------------------------------------------------------
// roster.machine
// ---------------------------------------------------------------------------

test("roster: facts derive every declared state, including team-index degradation", () => {
  const base = { canRead: true, error: false, loading: false, count: 3, teamsReadable: true, teamsFailed: false, teamsSlow: false };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ canRead: false }, "denied"],
    [{ error: true }, "error"],
    [{ loading: true }, "loading"],
    [{ count: 0 }, "empty"],
    [{ teamsReadable: false }, "teams-unreadable"],
    [{ teamsFailed: true }, "teams-failed"],
    [{ teamsSlow: true }, "teams-slow"],
    [{}, "ready"],
  ];
  for (const [facts, expected] of table) {
    const step = rosterMachine.transition("loading", { type: "facts", facts: { ...base, ...facts } });
    expect(`${expected}:${step.state}`).toBe(`${expected}:${expected}`);
    expect(`${expected}:stateOf=${rosterStateOf({ ...base, ...facts })}`).toBe(`${expected}:stateOf=${expected}`);
  }
  // Regression: a bot.read-only viewer (no team_bot.read) with zero bots, or a
  // failed/slow team read with zero bots, sees the empty face — never a team
  // degradation face without rows to degrade.
  for (const degraded of [
    { teamsReadable: false },
    { teamsFailed: true },
    { teamsSlow: true },
  ]) {
    expect(rosterStateOf({ ...base, ...degraded, count: 0 })).toBe("empty");
  }
});

test("roster: slow/reset/toggle/expand/collapse/load-more transitions and effects", () => {
  const slow = rosterMachine.transition("ready", { type: "teams-slow" });
  expect(slow.state).toBe("teams-slow");
  expect(rosterMachine.transition("teams-slow", { type: "teams-slow" }).error).toBe("already-slow");
  expect(rosterMachine.transition("teams-slow", { type: "teams-reset-slow" }).effects).toEqual([{ type: "clear-teams-slow" }]);
  expect(rosterMachine.transition("ready", { type: "teams-reset-slow" }).effects).toEqual([{ type: "clear-teams-slow" }]);
  expect(rosterMachine.transition("ready", { type: "toggle", botId: "b1" }).effects).toEqual([{ type: "toggle-expanded", detail: "b1" }]);
  expect(rosterMachine.transition("ready", { type: "expand", botId: "b1" }).effects).toEqual([{ type: "expand-roster", detail: "b1" }]);
  expect(rosterMachine.transition("ready", { type: "load-more", botId: "b1" }).effects).toEqual([{ type: "load-more-roster", detail: "b1" }]);
  expect(rosterMachine.transition("ready", { type: "toggle", botId: "" }).error).toBe("missing-bot");
  expect([...ROSTER_STATES].sort()).toEqual(["denied", "empty", "error", "loading", "ready", "teams-failed", "teams-slow", "teams-unreadable"]);
});

// ---------------------------------------------------------------------------
// roster-entry.machine
// ---------------------------------------------------------------------------

test("roster-entry: expanded group faces and collapse", () => {
  const base = { expanded: true, canRead: true, loading: false, error: false, count: 2 };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ expanded: false }, "collapsed"],
    [{ canRead: false }, "permission"],
    [{ error: true }, "error"],
    [{ loading: true, count: 0 }, "loading"],
    [{ count: 0 }, "empty"],
    [{}, "ready"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${rosterEntryStateOf({ ...base, ...facts })}`).toBe(`${expected}:${expected}`);
    expect(rosterEntryMachine.transition("collapsed", { type: "facts", facts: { ...base, ...facts } }).state).toBe(expected);
  }
  expect(rosterEntryMachine.transition("collapsed", { type: "toggle" }).state).toBe("ready");
  expect(rosterEntryMachine.transition("ready", { type: "toggle" }).state).toBe("collapsed");
  expect([...ROSTER_ENTRY_STATES].sort()).toEqual(["collapsed", "empty", "error", "loading", "permission", "ready"]);
});

// ---------------------------------------------------------------------------
// project-create.machine
// ---------------------------------------------------------------------------

test("project-create: closed/open/submitting/error/icon-unavailable transitions", () => {
  const base = { open: true, submitting: false, error: false, iconAvailable: true };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ open: false }, "closed"],
    [{ submitting: true }, "submitting"],
    [{ error: true }, "error"],
    [{ iconAvailable: false }, "icon-unavailable"],
    [{}, "open"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${projectCreateStateOf({ ...base, ...facts })}`).toBe(`${expected}:${expected}`);
    expect(projectCreateMachine.transition("closed", { type: "facts", facts: { ...base, ...facts } }).state).toBe(expected);
  }
  const opened = projectCreateMachine.transition("closed", { type: "open", sourceSessionId: "s1", sourceBotId: "b1" });
  expect(opened.state).toBe("open");
  expect(opened.effects).toEqual([{ type: "reset-draft", detail: "b1" }, { type: "open-sheet", detail: "s1" }]);
  const submitting = projectCreateMachine.transition("open", { type: "submit" });
  expect(submitting.state).toBe("submitting");
  expect(submitting.effects).toEqual([{ type: "begin-submit" }]);
  expect(projectCreateMachine.transition("submitting", { type: "submit" }).error).toBe("busy");
  const invalid = projectCreateMachine.transition("open", { type: "submit-invalid", error: "请填写项目名称。" });
  expect(invalid.state).toBe("error");
  expect(invalid.effects).toEqual([{ type: "end-submit" }, { type: "set-error", detail: "请填写项目名称。" }]);
  const failed = projectCreateMachine.transition("submitting", { type: "submit-failed", error: "失败" });
  expect(failed.state).toBe("error");
  expect(failed.effects).toEqual([{ type: "end-submit" }, { type: "set-error", detail: "失败" }]);
  expect(projectCreateMachine.transition("open", { type: "submit-failed", error: "失败" }).error).toBe("not-submitting");
  const ok = projectCreateMachine.transition("submitting", { type: "submit-success" });
  expect(ok.state).toBe("closed");
  expect(ok.effects?.map((effect) => effect.type)).toEqual(["close-sheet", "reset-draft", "end-submit"]);
  expect(projectCreateMachine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(projectCreateMachine.transition("submitting", { type: "close" }).error).toBe("busy");
  expect(projectCreateMachine.transition("open", { type: "close" }).effects).toEqual([{ type: "close-sheet" }, { type: "reset-draft", detail: "" }]);
});

// ---------------------------------------------------------------------------
// work-draft-panel.machine
// ---------------------------------------------------------------------------

test("work-draft-panel: draft facts cover all seven states and the abandon flow", () => {
  const base = { botId: "b1" as string | null, submitting: false, error: false, createdSessionId: null as string | null, denyReason: null as "archived" | "decision" | "permission" | null, abandonOpen: false };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ botId: null }, "closed"],
    [{ abandonOpen: true }, "abandon-confirm"],
    [{ submitting: true }, "submitting"],
    [{ error: true }, "error"],
    [{ error: true, createdSessionId: "s1" }, "created-retry"],
    [{ denyReason: "archived" }, "denied"],
    [{}, "open"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${workDraftPanelStateOf({ ...base, ...facts })}`).toBe(`${expected}:${expected}`);
    expect(draftMachine.transition("closed", { type: "facts", facts: { ...base, ...facts } }).state).toBe(expected);
  }
  expect(draftMachine.transition("open", { type: "abandon-open" }).state).toBe("abandon-confirm");
  expect(draftMachine.transition("closed", { type: "abandon-open" }).error).toBe("closed");
  expect(draftMachine.transition("abandon-confirm", { type: "abandon-open" }).error).toBe("already-confirming");
  // Cancel returns the pre-dialog state passed by the caller (never
  // `created-retry`): a draft whose retry failed resumes `created-retry`, an
  // ordinary open draft resumes `open`.
  expect(draftMachine.transition("abandon-confirm", { type: "abandon-cancel", resume: "created-retry" }).state).toBe("created-retry");
  expect(draftMachine.transition("abandon-confirm", { type: "abandon-cancel", resume: "open" }).state).toBe("open");
  expect(draftMachine.transition("abandon-confirm", { type: "abandon-cancel" }).state).toBe("open");
  expect(draftMachine.transition("open", { type: "abandon-cancel" }).error).toBe("not-confirming");
  expect(draftMachine.transition("open", { type: "abandon-open" }).effects).toEqual([{ type: "open-abandon" }]);
  expect(draftMachine.transition("abandon-confirm", { type: "abandon-cancel", resume: "created-retry" }).effects).toEqual([{ type: "close-abandon" }]);
  const confirm = draftMachine.transition("abandon-confirm", { type: "abandon-confirm" });
  expect(confirm.state).toBe("submitting");
  expect(confirm.effects).toEqual([{ type: "abandon" }]);
  expect(draftMachine.transition("open", { type: "abandon-confirm" }).error).toBe("not-confirming");
  expect([...WORK_DRAFT_PANEL_STATES].sort()).toEqual(["abandon-confirm", "closed", "created-retry", "denied", "error", "open", "submitting"]);
});

// ---------------------------------------------------------------------------
// session-list.machine + session-source.machine
// ---------------------------------------------------------------------------

test("session-list: facts cover every state including search-empty and denied", () => {
  const base = { loading: false, error: false, denied: false, count: 2, query: "", refreshing: false };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ loading: true }, "loading"],
    [{ error: true }, "error"],
    [{ error: true, denied: true }, "denied"],
    [{ count: 0 }, "empty"],
    [{ count: 0, query: "发布" }, "search-empty"],
    [{ refreshing: true }, "refreshing"],
    [{}, "ready"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${sessionListStateOf({ ...base, ...facts })}`).toBe(`${expected}:${expected}`);
    expect(sessionListMachine.transition("loading", { type: "facts", facts: { ...base, ...facts } }).state).toBe(expected);
  }
  expect(sessionListMachine.transition("ready", { type: "refresh-start" }).effects).toEqual([{ type: "refresh" }]);
  expect(sessionListMachine.transition("loading", { type: "refresh-start" }).error).toBe("already-loading");
  expect(sessionListMachine.transition("ready", { type: "query-change", query: "a" }).effects).toEqual([
    { type: "set-query", detail: "a" },
    { type: "clear-search" },
  ]);
  expect(sessionListMachine.transition("ready", { type: "query-change", query: "发布" }).effects).toEqual([
    { type: "set-query", detail: "发布" },
    { type: "search", detail: "发布" },
  ]);
  expect(sessionListMachine.transition("ready", { type: "query-clear" }).effects).toEqual([
    { type: "set-query", detail: "" },
    { type: "clear-search" },
  ]);
  expect([...SESSION_LIST_STATES].sort()).toEqual(["denied", "empty", "error", "loading", "ready", "refreshing", "search-empty"]);
});

test("session-source: all/mine/shared transitions and rejection", () => {
  expect(sessionSourceMachine.initial).toBe("all");
  expect(sessionSourceMachine.transition("all", { type: "select", source: "shared" })).toEqual({
    state: "shared",
    effects: [{ type: "set-source", detail: "shared" }],
  });
  expect(sessionSourceMachine.transition("shared", { type: "select", source: "mine" })).toEqual({
    state: "mine",
    effects: [{ type: "set-source", detail: "mine" }],
  });
  expect(sessionSourceStateOf({ source: "mine" })).toBe("mine");
  expect(sessionSourceStateOf({ source: "bogus" })).toBe("all");
  expect(sessionSourceMachine.transition("all", { type: "select", source: "bad" as never }).error).toBe("unknown-source");
  expect([...SESSION_SOURCE_STATES].sort()).toEqual(["all", "mine", "shared"]);
});

// ---------------------------------------------------------------------------
// session-status-pane.machine
// ---------------------------------------------------------------------------

test("session-status-pane: facts cover all ten states", () => {
  const base: StatusPaneFacts = { activeSessionId: "s1", pluginsPhase: "idle", deliverablesPhase: "unavailable", previewOpen: false };
  const table: Array<[Partial<StatusPaneFacts>, string]> = [
    [{ activeSessionId: null }, "empty"],
    [{ previewOpen: true }, "preview-open"],
    [{ deliverablesPhase: "loading" }, "deliverables-loading"],
    [{ deliverablesPhase: "denied" }, "deliverables-denied"],
    [{ deliverablesPhase: "error" }, "deliverables-error"],
    [{ deliverablesPhase: "empty" }, "deliverables-empty"],
    [{ pluginsPhase: "loading" }, "plugins-loading"],
    [{ pluginsPhase: "denied" }, "plugins-denied"],
    [{ pluginsPhase: "error" }, "plugins-error"],
    [{}, "ready"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${statusPaneStateOf({ ...base, ...facts })}`).toBe(`${expected}:${expected}`);
    expect(statusPaneMachine.transition("empty", { type: "facts", facts: { ...base, ...facts } }).state).toBe(expected);
  }
  // Facts sync never emits reads (no refetch loop once facts drive state).
  const ready = statusPaneMachine.transition("ready", { type: "facts", facts: base });
  expect(ready.effects).toBeUndefined();
  // Only the active-session change asks for the plugin/deliverables reads.
  expect(statusPaneMachine.transition("empty", { type: "session-activated", sessionId: "s1" }).effects).toEqual([
    { type: "load-plugins", detail: "session" },
    { type: "ensure-deliverables", detail: "s1" },
  ]);
  expect(statusPaneMachine.transition("ready", { type: "session-activated", sessionId: "" }).error).toBe("missing-session");
  expect(statusPaneMachine.transition("ready", { type: "plugins-retry" }).effects).toEqual([{ type: "load-plugins", detail: "retry" }]);
  expect(statusPaneMachine.transition("ready", { type: "refresh-deliverables" }).effects).toEqual([{ type: "refresh-deliverables" }]);
  // The empty pane issues no reads.
  expect(statusPaneMachine.transition("empty", { type: "facts", facts: { ...base, activeSessionId: null } }).effects).toBeUndefined();
  expect(statusPaneMachine.transition("empty", { type: "plugins-retry" }).error).toBe("empty");
  expect(statusPaneMachine.transition("ready", { type: "preview-open", path: "a/b.md" }).state).toBe("preview-open");
  expect(statusPaneMachine.transition("ready", { type: "preview-open", path: "a/b.md" }).effects).toEqual([{ type: "open-preview", detail: "a/b.md" }]);
  expect(statusPaneMachine.transition("ready", { type: "preview-open", path: "" }).error).toBe("missing-path");
  expect(statusPaneMachine.transition("empty", { type: "preview-open", path: "a" }).error).toBe("empty");
  expect(statusPaneMachine.transition("preview-open", { type: "preview-close" }).state).toBe("ready");
  expect(statusPaneMachine.transition("preview-open", { type: "preview-close" }).effects).toEqual([{ type: "close-preview" }]);
  expect(statusPaneMachine.transition("ready", { type: "preview-close" }).error).toBe("not-preview-open");
  expect([...STATUS_PANE_STATES].sort()).toEqual([
    "deliverables-denied", "deliverables-empty", "deliverables-error", "deliverables-loading",
    "empty", "plugins-denied", "plugins-error", "plugins-loading", "preview-open", "ready",
  ]);
});

// ---------------------------------------------------------------------------
// workspace-columns.machine
// ---------------------------------------------------------------------------

test("workspace-columns: three layouts, toggle/close rejections and width persistence effects", () => {
  const table: Array<[Parameters<typeof workspaceColumnsStateOf>[0], string]> = [
    [{ singleColumn: true, sidePaneOpen: true, cardFits: true }, "single-column"],
    [{ singleColumn: false, sidePaneOpen: true, cardFits: true }, "split-with-side-pane"],
    [{ singleColumn: false, sidePaneOpen: true, cardFits: false }, "split"],
    [{ singleColumn: false, sidePaneOpen: false, cardFits: false }, "split"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${workspaceColumnsStateOf(facts)}`).toBe(`${expected}:${expected}`);
    expect(columnsMachine.transition("split", { type: "facts", facts }).state).toBe(expected);
  }
  expect(columnsMachine.transition("split", { type: "width-sidebar", width: 264 }).effects).toEqual([
    { type: "persist-width", detail: "secondaryNav:264" },
  ]);
  expect(columnsMachine.transition("split", { type: "width-side-pane", width: 286 }).effects).toEqual([
    { type: "persist-width", detail: "extensionRail:286" },
  ]);
  expect(columnsMachine.transition("split", { type: "width-sidebar", width: 0 }).error).toBe("invalid-width");
  expect([...WORKSPACE_COLUMNS_STATES].sort()).toEqual(["single-column", "split", "split-with-side-pane"]);
});

// ---------------------------------------------------------------------------
// row-interaction.machine
// ---------------------------------------------------------------------------

test("row-interaction: precedence menu-open > focus > hover and fact fold", () => {
  expect(rowInteractionStateOf({ hovered: false, focused: false, menuOpen: false })).toBe("rest");
  expect(rowInteractionStateOf({ hovered: true, focused: false, menuOpen: false })).toBe("hover");
  expect(rowInteractionStateOf({ hovered: true, focused: true, menuOpen: false })).toBe("focus");
  expect(rowInteractionStateOf({ hovered: true, focused: true, menuOpen: true })).toBe("menu-open");

  const hovered = rowInteractionFactsAfter({ hovered: false, focused: false, menuOpen: false }, { type: "hover-enter" });
  expect(hovered).toEqual({ hovered: true, focused: false, menuOpen: false });
  const focused = rowInteractionFactsAfter(hovered, { type: "focus-in" });
  expect(rowInteractionStateOf(focused)).toBe("focus");
  const menu = rowInteractionFactsAfter(focused, { type: "menu-open" });
  expect(rowInteractionStateOf(menu)).toBe("menu-open");
  const closed = rowInteractionFactsAfter(menu, { type: "menu-close" });
  expect(rowInteractionStateOf(closed)).toBe("focus");

  // Phase transitions for the single-fact path.
  expect(rowMachine.transition("rest", { type: "hover-enter" }).state).toBe("hover");
  expect(rowMachine.transition("hover", { type: "hover-leave" }).state).toBe("rest");
  expect(rowMachine.transition("hover", { type: "focus-in" }).state).toBe("focus");
  expect(rowMachine.transition("focus", { type: "focus-out" }).state).toBe("rest");
  expect(rowMachine.transition("focus", { type: "menu-open" }).state).toBe("menu-open");
  expect(rowMachine.transition("menu-open", { type: "hover-leave" }).state).toBe("menu-open");
  expect(rowMachine.transition("menu-open", { type: "menu-close" }).state).toBe("rest");
  expect(rowMachine.transition("rest", { type: "facts", facts: focused }).state).toBe("focus");
  expect([...ROW_INTERACTION_STATES].sort()).toEqual(["focus", "hover", "menu-open", "rest"]);
});

// ---------------------------------------------------------------------------
// project-bot-group.machine
// ---------------------------------------------------------------------------

test("project-bot-group: collapsed/expanded/auto-expanded and located quantization", () => {
  const table: Array<[Parameters<typeof projectBotGroupStateOf>[0], string]> = [
    [{ expanded: false, manuallyCollapsed: false, located: false }, "collapsed"],
    [{ expanded: false, manuallyCollapsed: true, located: true }, "collapsed"],
    [{ expanded: false, manuallyCollapsed: false, located: true }, "auto-expanded"],
    [{ expanded: true, manuallyCollapsed: true, located: false }, "expanded"],
    [{ expanded: true, manuallyCollapsed: false, located: true }, "expanded"],
  ];
  for (const [facts, expected] of table) {
    expect(`${expected}:${projectBotGroupStateOf(facts)}`).toBe(`${expected}:${expected}`);
    expect(groupMachine.transition("collapsed", { type: "facts", facts }).state).toBe(expected);
  }
  expect(groupMachine.transition("collapsed", { type: "toggle" }).state).toBe("expanded");
  expect(groupMachine.transition("expanded", { type: "toggle" }).state).toBe("collapsed");
  expect(groupMachine.transition("collapsed", { type: "located", located: true }).state).toBe("auto-expanded");
  expect(groupMachine.transition("auto-expanded", { type: "located", located: false }).state).toBe("collapsed");
  expect(groupMachine.transition("expanded", { type: "located", located: false }).state).toBe("expanded");
  expect([...PROJECT_BOT_GROUP_STATES].sort()).toEqual(["auto-expanded", "collapsed", "expanded"]);
});

// ---------------------------------------------------------------------------
// runtime helpers over the domain machines
// ---------------------------------------------------------------------------

test("runtime: foldWeight records rejected steps and keeps the state on rejection", () => {
  const folded = foldWeight(
    projectCreateMachine,
    [
      { type: "submit" },
      { type: "open", sourceSessionId: null, sourceBotId: null },
      { type: "submit" },
      { type: "submit-success" },
      { type: "close" },
    ],
    "closed",
  );
  expect(folded.state).toBe("closed");
  expect(folded.rejected.map((entry) => entry.error)).toEqual(["not-open", "already-closed"]);
});

// ---------------------------------------------------------------------------
// misc lane machines: app-shell / single-screen / side-pane / toasts / widths
// ---------------------------------------------------------------------------

test("app-shell: facts derive wide/single-list/single-chat/wide-side-pane", () => {
  const base: { singleColumn: boolean; screen: "list" | "chat"; sidePaneOpen: boolean; sidePaneFits: boolean } = { singleColumn: false, screen: "list", sidePaneOpen: false, sidePaneFits: false };
  const table: Array<[Partial<typeof base>, string]> = [
    [{}, "wide"],
    [{ sidePaneOpen: true, sidePaneFits: false }, "wide"],
    [{ sidePaneOpen: true, sidePaneFits: true }, "wide-side-pane"],
    [{ singleColumn: true }, "single-list"],
    [{ singleColumn: true, screen: "chat" }, "single-chat"],
  ];
  for (const [patch, expected] of table) {
    expect(`${expected}:${appShellStateOf({ ...base, ...patch })}`).toBe(`${expected}:${expected}`);
    expect(appShellMachine.transition("wide", { type: "facts", facts: { ...base, ...patch } }).state).toBe(expected);
  }
  expect(appShellMachine.transition("single-list", { type: "screen", screen: "chat" }).state).toBe("single-chat");
  expect(appShellMachine.transition("single-chat", { type: "screen", screen: "list" }).state).toBe("single-list");
  expect(appShellMachine.transition("wide", { type: "screen", screen: "chat" }).state).toBe("wide");
  expect(appShellMachine.transition("wide", { type: "screen", screen: "bad" as never }).error).toBe("unknown-screen");
  expect(appShellMachine.transition("wide", { type: "side-pane", open: true }).effects).toEqual([
    { type: "persist-side-pane", detail: "1" },
  ]);
  expect(appShellMachine.transition("wide", { type: "side-pane", open: false }).effects).toEqual([
    { type: "persist-side-pane", detail: "0" },
  ]);
  expect([...APP_SHELL_STATES].sort()).toEqual(["single-chat", "single-list", "wide", "wide-side-pane"]);
});

test("single-screen: list/chat select and unknown rejection", () => {
  expect(singleScreenMachine.initial).toBe("list");
  expect(singleScreenMachine.transition("list", { type: "select", screen: "chat" }).state).toBe("chat");
  expect(singleScreenMachine.transition("chat", { type: "select", screen: "list" }).state).toBe("list");
  expect(singleScreenMachine.transition("list", { type: "select", screen: "bad" as never }).error).toBe("unknown-screen");
  expect(singleScreenMachine.transition("list", { type: "nope" } as never).error).toBe("unknown-event");
  expect([...SINGLE_SCREEN_STATES].sort()).toEqual(["chat", "list"]);
});

test("side-pane: toggle persists, restore/facts do not", () => {
  expect(sidePaneMachine.initial).toBe("closed");
  expect(sidePaneMachine.transition("closed", { type: "toggle", open: true })).toEqual({
    state: "open",
    effects: [{ type: "persist-side-pane", detail: "1" }],
  });
  expect(sidePaneMachine.transition("open", { type: "toggle", open: false })).toEqual({
    state: "closed",
    effects: [{ type: "persist-side-pane", detail: "0" }],
  });
  expect(sidePaneMachine.transition("closed", { type: "restore", open: true })).toEqual({ state: "open" });
  expect(sidePaneMachine.transition("open", { type: "facts", open: false })).toEqual({ state: "closed" });
  expect(sidePaneMachine.transition("closed", { type: "nope" } as never).error).toBe("unknown-event");
  expect([...SIDE_PANE_STATES].sort()).toEqual(["closed", "open"]);
});

test("toasts: empty/items facts and unknown rejection", () => {
  expect(toastsMachine.initial).toBe("empty");
  expect(toastsStateOf({ count: 0 })).toBe("empty");
  expect(toastsStateOf({ count: 2 })).toBe("items");
  expect(toastsMachine.transition("empty", { type: "facts", facts: { count: 1 } }).state).toBe("items");
  expect(toastsMachine.transition("items", { type: "facts", facts: { count: 0 } }).state).toBe("empty");
  expect(toastsMachine.transition("empty", { type: "nope" } as never).error).toBe("unknown-event");
  expect([...TOASTS_STATES].sort()).toEqual(["empty", "items"]);
});

test("workspace-widths: unmeasured/measuring/restored facts and width validity", () => {
  expect(workspaceWidthsStateOf({ shellMeasured: false, widthsRestored: false })).toBe("unmeasured");
  expect(workspaceWidthsStateOf({ shellMeasured: true, widthsRestored: false })).toBe("measuring");
  expect(workspaceWidthsStateOf({ shellMeasured: true, widthsRestored: true })).toBe("restored");
  expect(widthsMachine.transition("unmeasured", { type: "measured", width: 900 }).state).toBe("measuring");
  expect(widthsMachine.transition("measuring", { type: "restored", key: "secondaryNav" }).state).toBe("restored");
  expect(widthsMachine.transition("measuring", { type: "measured", width: 0 }).error).toBe("invalid-width");
  expect(widthsMachine.transition("measuring", { type: "restored", key: "bad" as never }).error).toBe("unknown-key");
  expect(widthsMachine.transition("unmeasured", { type: "nope" } as never).error).toBe("unknown-event");
  expect([...WORKSPACE_WIDTHS_STATES].sort()).toEqual(["measuring", "restored", "unmeasured"]);
});
