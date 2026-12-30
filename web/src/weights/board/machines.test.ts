// Table-driven tests for the board domain Weight machines (issue #717,
// Keel-Weight). Every machine is pure (`import type` only): states are
// enumerable, transitions deterministic, rejected paths carry a machine code,
// every declared state is reachable from initial, and every machine state is
// mapped by the manifest to a solid-glass PreviewStateId.
import { expect, test } from "nsh/test";
import { domainWeights } from "./manifest";
import {
  boardQueueStateOf,
  machine as queueMachine,
  type BoardQueueFacts,
  type BoardQueueEvent,
} from "./queue.machine";
import {
  boardPageStateOf,
  machine as pageMachine,
  type BoardPageFacts,
} from "./page.machine";
import { boardLiveStateOf, machine as liveMachine } from "./live.machine";
import {
  boardTaskStateOf,
  machine as taskMachine,
  type BoardTaskFacts,
} from "./task.machine";
import { composerStateOf, machine as composerMachine } from "./composer.machine";
import {
  boardTaskCardStateOf,
  machine as taskCardMachine,
  type BoardTaskCardFacts,
} from "./task-card.machine";
import {
  boardSyncStateOf,
  machine as syncMachine,
  type BoardSyncFacts,
} from "./sync.machine";
import {
  boardAutomationStateOf,
  machine as automationMachine,
  type BoardAutomationFacts,
} from "./automation.machine";
import { boardNewTaskStateOf, machine as newTaskMachine, type BoardNewTaskFacts } from "./new-task.machine";
import { boardDialogStateOf, machine as dialogMachine, type BoardDialogFacts } from "./dialog.machine";
import { boardChannelStateOf, machine as channelMachine, type BoardChannelFacts } from "./channel.machine";
import { boardEmbedStateOf, machine as embedMachine, type BoardEmbedFacts } from "./embed.machine";
import { machine as foldMachine } from "./fold.machine";
import { machine as sheetMachine, type BoardSheetEvent } from "./sheet.machine";
import { foldWeight, weightMetaMissingStates } from "../runtime";
import type { WeightMachine, WeightMeta } from "../types";

const MACHINES: Array<{ meta: string; machine: WeightMachine<string, unknown> }> = [
  { meta: "./page.machine", machine: pageMachine as WeightMachine<string, unknown> },
  { meta: "./live.machine", machine: liveMachine as WeightMachine<string, unknown> },
  { meta: "./queue.machine", machine: queueMachine as WeightMachine<string, unknown> },
  { meta: "./task.machine", machine: taskMachine as WeightMachine<string, unknown> },
  { meta: "./composer.machine", machine: composerMachine as WeightMachine<string, unknown> },
  { meta: "./task-card.machine", machine: taskCardMachine as WeightMachine<string, unknown> },
  { meta: "./sync.machine", machine: syncMachine as WeightMachine<string, unknown> },
  { meta: "./automation.machine", machine: automationMachine as WeightMachine<string, unknown> },
  { meta: "./new-task.machine", machine: newTaskMachine as WeightMachine<string, unknown> },
  { meta: "./dialog.machine", machine: dialogMachine as WeightMachine<string, unknown> },
  { meta: "./channel.machine", machine: channelMachine as WeightMachine<string, unknown> },
  { meta: "./embed.machine", machine: embedMachine as WeightMachine<string, unknown> },
  { meta: "./fold.machine", machine: foldMachine as WeightMachine<string, unknown> },
  { meta: "./sheet.machine", machine: sheetMachine as WeightMachine<string, unknown> },
];

test("machines: unique ids, enumerable states, initial in states, transition is total", () => {
  expect(new Set(MACHINES.map((row) => row.machine.id)).size).toBe(MACHINES.length);
  for (const { machine } of MACHINES) {
    expect(`${machine.id}:nonempty=${machine.states.length > 0}`).toBe(`${machine.id}:nonempty=true`);
    expect(`${machine.id}:initial=${machine.states.includes(machine.initial)}`).toBe(`${machine.id}:initial=true`);
    for (const state of machine.states) {
      const step = machine.transition(state, { type: "__unknown__" });
      expect(`${machine.id}:${state}:unknown-state=${step.state}`).toBe(`${machine.id}:${state}:unknown-state=${state}`);
      expect(`${machine.id}:${state}:unknown-error=${step.error}`).toBe(`${machine.id}:${state}:unknown-error=unknown-event`);
    }
  }
});

test("machines: every manifest entry maps every machine state to a solid-glass PreviewStateId", () => {
  const metadata = new Map(domainWeights.map((meta) => [meta.machine, meta]));
  for (const { meta, machine } of MACHINES) {
    const weightMeta = metadata.get(meta);
    expect(weightMeta === undefined).toBe(false);
    if (!weightMeta) continue;
    expect(weightMeta.domain).toBe("board");
    expect(weightMeta.id.startsWith("board.")).toBe(true);
    expect(weightMetaMissingStates(weightMeta as WeightMeta, machine as WeightMachine<string, never>)).toEqual([]);
    expect(Object.keys(weightMeta.states).sort()).toEqual([...machine.states].sort());
  }
});

/** A table-driven test covers every declared machine state exactly once. */
function expectCoversStates(meta: string, cases: ReadonlyArray<readonly [unknown, string]>) {
  const machine = MACHINES.find((row) => row.meta === meta)?.machine;
  expect(machine === undefined).toBe(false);
  if (!machine) return;
  const listed = [...new Set(cases.map((row) => row[1]))].sort();
  expect(listed).toEqual([...machine.states].sort());
}

// ---- page ----------------------------------------------------------------

const pageFacts = (overrides: Partial<BoardPageFacts> = {}): BoardPageFacts => ({
  canRead: true,
  canTaskRead: true,
  canManage: true,
  phase: "ready",
  view: "queue",
  taskId: null,
  syncPhase: "idle",
  automationPhase: "idle",
  blankQueueError: false,
  ...overrides,
});

test("page: permission chain, deployment phase and quiet 403 faces", () => {
  const cases: Array<[Partial<BoardPageFacts>, string]> = [
    [{ canRead: false, canTaskRead: false }, "not-found"],
    [{ canRead: false, canTaskRead: true }, "migrate"],
    [{ phase: "permission" }, "permission"],
    [{ phase: "disabled" }, "disabled"],
    [{ phase: "not_found" }, "not-found"],
    [{ phase: "idle" }, "loading"],
    [{ phase: "loading" }, "loading"],
    [{ phase: "error" }, "ready"],
    [{ blankQueueError: true }, "queue-offline"],
    [{ view: "sync", canManage: false }, "sync-denied"],
    [{ view: "sync", syncPhase: "permission" }, "sync-denied"],
    [{ view: "sync", syncPhase: "loading" }, "sync-loading"],
    [{ view: "sync", syncPhase: "error" }, "sync-error"],
    [{ view: "sync", syncPhase: "disabled" }, "sync-disabled"],
    [{ view: "sync", syncPhase: "empty" }, "sync-empty"],
    [{ view: "automation", canManage: false }, "automation-denied"],
    [{ view: "automation", automationPhase: "loading" }, "automation-loading"],
    [{ view: "automation", automationPhase: "error" }, "automation-error"],
    [{ view: "automation", automationPhase: "empty" }, "automation-empty"],
    [{}, "ready"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardPageStateOf(pageFacts(overrides))).toBe(expected);
    const state = pageMachine.transition(pageMachine.initial, { type: "facts", facts: pageFacts(overrides) }).state;
    expect(state).toBe(expected);
  }
  expectCoversStates("./page.machine", cases);
});

test("page: refresh/navigate/open-task reject unreadable faces; clean faces emit effects", () => {
  const denied = pageMachine.transition("permission", { type: "refresh" });
  expect(denied.error).toBe("not-readable");
  expect(denied.effects).toBeUndefined();
  const deniedTask = pageMachine.transition("not-found", { type: "open-task", taskId: "809" });
  expect(deniedTask.error).toBe("not-readable");
  const emptyTask = pageMachine.transition("ready", { type: "open-task", taskId: " " });
  expect(emptyTask.error).toBe("empty-task-id");
  const syncDenied = pageMachine.transition("sync-denied", { type: "refresh" });
  expect(syncDenied.error).toBe("permission-denied");
  const syncReady = pageMachine.transition("ready", { type: "refresh" });
  expect(syncReady.effects?.[0]).toEqual({ type: "refresh-section", detail: "queue" });
  const ready = pageMachine.transition("ready", { type: "navigate", view: "sync" });
  expect(ready.effects?.[0]).toEqual({ type: "navigate", detail: "sync" });
  const open = pageMachine.transition("ready", { type: "open-task", taskId: "812" });
  expect(open.effects?.[0]).toEqual({ type: "open-task", detail: "812" });
  const back = pageMachine.transition("ready", { type: "back" });
  expect(back.effects?.[0]?.type).toBe("back");
  const workspace = pageMachine.transition("ready", { type: "workspace" });
  expect(workspace.effects?.[0]?.type).toBe("workspace");
});

// ---- live ----------------------------------------------------------------

test("live: blank queue error is disconnected; reconnect refuses while connected", () => {
  expect(boardLiveStateOf({ status: "live", blankQueueError: false })).toBe("live");
  expect(boardLiveStateOf({ status: "live", blankQueueError: true })).toBe("disconnected");
  expect(liveMachine.transition("offline", { type: "reconnect" }).effects?.[0]?.type).toBe("reconnect");
  expect(liveMachine.transition("reconnecting", { type: "reconnect" }).state).toBe("connecting");
  expect(liveMachine.transition("live", { type: "reconnect" }).error).toBe("already-connected");
  expect(liveMachine.transition("connecting", { type: "reconnect" }).error).toBe("already-connected");
  expectCoversStates("./live.machine", [
    [null, "connecting"],
    [null, "live"],
    [null, "reconnecting"],
    [null, "offline"],
    [null, "disconnected"],
    [null, "closed"],
  ]);
});

// ---- queue ---------------------------------------------------------------

const queueFacts = (overrides: Partial<BoardQueueFacts> = {}): BoardQueueFacts => ({
  phase: "ready",
  rowCount: 3,
  loading: false,
  error: false,
  stale: false,
  more: false,
  hasMore: false,
  channelsLoaded: true,
  channelCount: 1,
  canCreateChannel: true,
  canWrite: true,
  canManage: true,
  readOnly: false,
  newTaskVisible: true,
  channelAdminVisible: true,
  filtered: false,
  archived: false,
  archivedUnsupported: false,
  project: "",
  projectPhase: "idle",
  ...overrides,
});

test("queue: loading/error/rows/refreshing/empty faces", () => {
  const cases: Array<[Partial<BoardQueueFacts>, string]> = [
    [{ loading: true }, "loading"],
    [{ rowCount: 0, error: true }, "error"],
    [{ stale: true }, "refresh"],
    [{ more: true }, "loading-more"],
    [{ rowCount: 3 }, "success"],
    [{ rowCount: 0, channelsLoaded: true, channelCount: 0 }, "empty-no-channels"],
    [
      { rowCount: 0, channelsLoaded: true, channelCount: 0, canWrite: false, canManage: false },
      "empty-no-access",
    ],
    [{ rowCount: 0, channelsLoaded: false, channelCount: 0 }, "empty"],
    [{ rowCount: 0, archived: true }, "empty-archived"],
    [{ rowCount: 0, filtered: true }, "filtered"],
    [{ rowCount: 0 }, "empty"],
    [{ rowCount: 0, project: "p1", projectPhase: "loading" }, "project-loading"],
    [{ rowCount: 0, project: "p1", projectPhase: "permission" }, "project-permission"],
    [{ rowCount: 0, project: "p1", projectPhase: "error" }, "project-error"],
    [{ rowCount: 0, project: "p1", projectPhase: "ready" }, "empty-project"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardQueueStateOf(queueFacts(overrides))).toBe(expected);
    const step = queueMachine.transition(queueMachine.initial, { type: "facts", facts: queueFacts(overrides) });
    expect(step.state).toBe(expected);
  }
  expectCoversStates("./queue.machine", cases);
});

test("queue: row actions accepted only with rows; zero-row faces reject", () => {
  expect(queueMachine.transition("success", { type: "open-task", taskId: "809" }).effects?.[0]).toEqual({
    type: "open-task",
    detail: "809",
  });
  expect(queueMachine.transition("success", { type: "open-task", taskId: "" }).error).toBe("empty-task-id");
  expect(queueMachine.transition("empty", { type: "open-task", taskId: "809" }).error).toBe("no-rows");
  expect(queueMachine.transition("loading", { type: "load-more" }).error).toBe("no-rows");
  expect(queueMachine.transition("loading-more", { type: "load-more" }).error).toBe("already-loading");
  expect(queueMachine.transition("success", { type: "load-more" }).effects?.[0]?.type).toBe("load-more");
  expect(queueMachine.transition("error", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(queueMachine.transition("refresh", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(queueMachine.transition("project-error", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(queueMachine.transition("success", { type: "retry" }).error).toBe("not-failed");
  expect(queueMachine.transition("success", { type: "new-task" }).effects?.[0]?.type).toBe("new-task");
  expect(queueMachine.transition("project-permission", { type: "new-task" }).error).toBe("project-blocked");
  expect(queueMachine.transition("empty-no-channels", { type: "create-channel" }).effects?.[0]?.type).toBe("create-channel");
  expect(queueMachine.transition("empty", { type: "create-channel" }).error).toBe("not-offered");
  expect(queueMachine.transition("filtered", { type: "clear-filters" }).effects?.[0]?.type).toBe("clear-filters");
  expect(queueMachine.transition("filtered", { type: "clear-filters-close" }).effects?.[0]?.type).toBe("clear-filters-close");
  expect(queueMachine.transition("success", { type: "clear-filters-close" }).error).toBe("no-filters");
  expect(queueMachine.transition("empty", { type: "show-all" }).effects?.[0]?.type).toBe("show-all");
  expect(queueMachine.transition("success", { type: "show-all" }).error).toBe("not-offered");
  expect(queueMachine.transition("empty-project", { type: "back-project" }).effects?.[0]?.type).toBe("back-project");
  expect(queueMachine.transition("loading", { type: "filter-state", state: "all" }).effects?.[0]).toEqual({
    type: "filter-state",
    detail: "all",
  });
  expect(queueMachine.transition("success", { type: "filter-state", state: "all" }).effects?.[0]).toEqual({
    type: "filter-state",
    detail: "all",
  });
  expect(queueMachine.transition("success", { type: "filter-state", state: "" }).error).toBe("empty-state");
  expect(queueMachine.transition("error", { type: "open-filters" }).error).toBe("not-ready");
  expect(queueMachine.transition("success", { type: "open-filters" }).effects?.[0]?.type).toBe("open-filters");
});

// ---- task page / composer / task card ------------------------------------

const taskFacts = (overrides: Partial<BoardTaskFacts> = {}): BoardTaskFacts => ({
  phase: "ready",
  hasRoot: true,
  stale: false,
  mobile: false,
  twoPane: false,
  ...overrides,
});

test("task: loading/error before first root, stale/ready layout faces after", () => {
  const cases: Array<[Partial<BoardTaskFacts>, string]> = [
    [{ phase: "loading", hasRoot: false }, "loading"],
    [{ phase: "idle", hasRoot: false }, "loading"],
    [{ phase: "error", hasRoot: false }, "error"],
    [{ hasRoot: true, stale: true }, "stale"],
    [{ hasRoot: true, mobile: true }, "ready-compact"],
    [{ hasRoot: true, twoPane: true }, "ready-two-pane"],
    [{ hasRoot: true }, "ready"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardTaskStateOf(taskFacts(overrides))).toBe(expected);
    expect(taskMachine.transition("loading", { type: "facts", facts: taskFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./task.machine", cases);
  expect(taskMachine.transition("ready", { type: "retry" }).error).toBe("not-failed");
  expect(taskMachine.transition("error", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(taskMachine.transition("stale", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(taskMachine.transition("ready", { type: "open-task", taskId: "812" }).effects?.[0]).toEqual({
    type: "open-task",
    detail: "812",
  });
  expect(taskMachine.transition("ready", { type: "open-task", taskId: "" }).error).toBe("empty-task-id");
  expect(taskMachine.transition("ready", { type: "back" }).effects?.[0]?.type).toBe("back");
});

test("composer: disabled/stale/idle/typing/sending/error transitions", () => {
  expect(composerStateOf({ allowed: true, readOnly: false, stale: false, sending: false, error: false, draft: "" })).toBe("idle");
  expect(composerStateOf({ allowed: true, readOnly: false, stale: false, sending: false, error: false, draft: "x" })).toBe("typing");
  expect(composerStateOf({ allowed: true, readOnly: true, stale: false, sending: false, error: false, draft: "x" })).toBe("disabled");
  expect(composerStateOf({ allowed: false, readOnly: false, stale: false, sending: false, error: false, draft: "" })).toBe("disabled");
  expect(composerStateOf({ allowed: true, readOnly: false, stale: true, sending: false, error: false, draft: "" })).toBe("stale");
  expect(composerStateOf({ allowed: true, readOnly: false, stale: false, sending: true, error: false, draft: "" })).toBe("sending");
  expect(composerStateOf({ allowed: true, readOnly: false, stale: false, sending: false, error: true, draft: "x" })).toBe("error");

  const ready = composerMachine.transition("disabled", { type: "ready", allowed: true, stale: false });
  expect(ready.state).toBe("idle");
  const typed = composerMachine.transition("idle", { type: "type", text: "hello" });
  expect(typed.state).toBe("typing");
  expect(composerMachine.transition("typing", { type: "type", text: "  " }).state).toBe("idle");
  const send = composerMachine.transition("typing", { type: "send" });
  expect(send.state).toBe("sending");
  expect(send.effects?.[0]?.type).toBe("reply-send");
  expect(composerMachine.transition("idle", { type: "send" }).error).toBe("empty-draft");
  expect(composerMachine.transition("sending", { type: "send" }).error).toBe("already-sending");
  expect(composerMachine.transition("disabled", { type: "type", text: "x" }).error).toBe("composer-unavailable");
  expect(composerMachine.transition("stale", { type: "type", text: "x" }).error).toBe("composer-unavailable");
  expect(composerMachine.transition("sending", { type: "sent" }).state).toBe("idle");
  expect(composerMachine.transition("idle", { type: "sent" }).error).toBe("not-sending");
  expect(composerMachine.transition("sending", { type: "failed" }).state).toBe("error");
  expect(composerMachine.transition("sending", { type: "ready", allowed: false, stale: false }).state).toBe("disabled");
  expect(composerMachine.transition("typing", { type: "ready", allowed: true, stale: true }).state).toBe("stale");
  expectCoversStates("./composer.machine", [
    [null, "disabled"],
    [null, "idle"],
    [null, "typing"],
    [null, "sending"],
    [null, "error"],
    [null, "stale"],
  ]);
});

const cardFacts = (overrides: Partial<BoardTaskCardFacts> = {}): BoardTaskCardFacts => ({
  taskState: "ready",
  claimLost: false,
  leaseLapsed: false,
  archived: false,
  movesMissing: false,
  stale: false,
  canWrite: true,
  actionCount: 2,
  ...overrides,
});

test("task-card: structural facts win over the task state; moves gated", () => {
  const cases: Array<[Partial<BoardTaskCardFacts>, string]> = [
    [{ taskState: "waiting" }, "waiting"],
    [{ taskState: "ready" }, "ready"],
    [{ taskState: "claimed" }, "claimed"],
    [{ taskState: "blocked" }, "blocked"],
    [{ taskState: "completed", actionCount: 0 }, "completed"],
    [{ taskState: "failed" }, "failed"],
    [{ taskState: "canceled", actionCount: 0 }, "canceled"],
    [{ claimLost: true }, "claim-lost"],
    [{ leaseLapsed: true }, "lease-lapsed"],
    [{ archived: true }, "archived"],
    [{ movesMissing: true }, "moves-missing"],
    [{ stale: true }, "stale"],
    [{ actionCount: 0 }, "no-actions"],
    [{ taskState: "something-new" }, "waiting"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardTaskCardStateOf(cardFacts(overrides))).toBe(expected);
    expect(taskCardMachine.transition("waiting", { type: "facts", facts: cardFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./task-card.machine", cases);
  expect(taskCardMachine.transition("ready", { type: "move", move: "claim" }).effects?.[0]).toEqual({
    type: "move",
    detail: "claim",
  });
  expect(taskCardMachine.transition("ready", { type: "move", move: "unknown" }).error).toBe("unknown-move");
  expect(taskCardMachine.transition("archived", { type: "move", move: "claim" }).error).toBe("archived");
  expect(taskCardMachine.transition("stale", { type: "move", move: "claim" }).error).toBe("stale-lock");
  expect(taskCardMachine.transition("claim-lost", { type: "move", move: "claim" }).error).toBe("claim-lost");
  expect(taskCardMachine.transition("no-actions", { type: "move", move: "claim" }).error).toBe("no-actions");
  expect(taskCardMachine.transition("completed", { type: "move", move: "claim" }).error).toBe("terminal");
  expect(taskCardMachine.transition("canceled", { type: "move", move: "claim" }).error).toBe("terminal");
  expect(taskCardMachine.transition("ready", { type: "copy-link" }).effects?.[0]?.type).toBe("copy-link");
});

// ---- sync / automation ---------------------------------------------------

const syncFacts = (overrides: Partial<BoardSyncFacts> = {}): BoardSyncFacts => ({
  canManage: true,
  phase: "ready",
  hasData: true,
  entryCount: 2,
  statusKeyCount: 2,
  stale: false,
  switchBusy: false,
  switchError: false,
  ...overrides,
});

test("sync: permission/loading/error/disabled/empty/ready/stale/switch faces", () => {
  const cases: Array<[Partial<BoardSyncFacts>, string]> = [
    [{ canManage: false, hasData: false }, "permission"],
    [{ phase: "permission", hasData: false }, "permission"],
    [{ phase: "loading", hasData: false }, "loading"],
    [{ phase: "error", hasData: false }, "error"],
    [{ phase: "disabled", hasData: false }, "disabled"],
    [{ phase: "idle", hasData: false }, "loading"],
    [{ phase: "empty" }, "empty"],
    [{ entryCount: 0, statusKeyCount: 0 }, "empty"],
    [{ switchBusy: true }, "switch-busy"],
    [{ switchError: true }, "switch-error"],
    [{ stale: true }, "stale"],
    [{}, "ready"],
    // A stale cached read survives a phase=loading refresh: data wins.
    [{ phase: "loading", hasData: true, entryCount: 2, statusKeyCount: 2 }, "ready"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardSyncStateOf(syncFacts(overrides))).toBe(expected);
    expect(syncMachine.transition("loading", { type: "facts", facts: syncFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./sync.machine", cases);
  expect(syncMachine.transition("error", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(syncMachine.transition("stale", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(syncMachine.transition("ready", { type: "retry" }).error).toBe("not-failed");
  expect(syncMachine.transition("permission", { type: "toggle-switch", enabled: true }).error).toBe("permission");
  expect(syncMachine.transition("switch-busy", { type: "toggle-switch", enabled: true }).error).toBe("busy");
  expect(syncMachine.transition("ready", { type: "toggle-switch", enabled: false }).effects?.[0]).toEqual({
    type: "toggle-switch",
    detail: "disable",
  });
  expect(syncMachine.transition("loading", { type: "open-inbox" }).error).toBe("no-data");
  expect(syncMachine.transition("ready", { type: "open-inbox" }).effects?.[0]?.type).toBe("open-inbox");
  expect(syncMachine.transition("ready", { type: "retry-dead" }).effects?.[0]?.type).toBe("retry-dead");
  expect(syncMachine.transition("ready", { type: "retry-outbox" }).effects?.[0]?.type).toBe("retry-outbox");
  expect(syncMachine.transition("ready", { type: "retry-inbox" }).effects?.[0]?.type).toBe("retry-inbox");
});

const autoFacts = (overrides: Partial<BoardAutomationFacts> = {}): BoardAutomationFacts => ({
  canManage: true,
  phase: "ready",
  hasData: true,
  watcherCount: 2,
  scheduleCount: 1,
  stale: false,
  busyCount: 0,
  revoked: false,
  creatingWatcher: false,
  creatingSchedule: false,
  canceling: false,
  ...overrides,
});

test("automation: panel faces, row actions, creation sheets and cancel dialog", () => {
  const cases: Array<[Partial<BoardAutomationFacts>, string]> = [
    [{ canManage: false, hasData: false }, "permission"],
    [{ phase: "loading", hasData: false }, "loading"],
    [{ phase: "error", hasData: false }, "error"],
    [{ phase: "idle", hasData: false }, "loading"],
    [{ phase: "empty" }, "empty"],
    [{ watcherCount: 0, scheduleCount: 0 }, "empty"],
    [{ stale: true }, "stale"],
    [{ busyCount: 1 }, "row-busy"],
    [{ revoked: true }, "schedule-revoked"],
    [{ revoked: true, busyCount: 0 }, "schedule-revoked"],
    [{}, "ready"],
    [{ creatingWatcher: true }, "create-watcher"],
    [{ creatingSchedule: true }, "create-schedule"],
    [{ canceling: true }, "cancel-confirm"],
    [{}, "ready"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardAutomationStateOf(autoFacts(overrides))).toBe(expected);
    expect(automationMachine.transition("loading", { type: "facts", facts: autoFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./automation.machine", cases);
  expect(automationMachine.transition("error", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(automationMachine.transition("ready", { type: "retry" }).error).toBe("not-failed");
  expect(automationMachine.transition("loading", { type: "open-watcher-deliveries", id: "w" }).error).toBe("no-rows");
  expect(automationMachine.transition("ready", { type: "open-watcher-deliveries", id: "" }).error).toBe("empty-id");
  expect(automationMachine.transition("ready", { type: "open-watcher-deliveries", id: "w" }).effects?.[0]).toEqual({
    type: "open-watcher-deliveries",
    detail: "w",
  });
  expect(automationMachine.transition("row-busy", { type: "toggle-watcher", id: "w", enabled: true }).error).toBe("busy");
  expect(automationMachine.transition("ready", { type: "toggle-watcher", id: "w", enabled: true }).effects?.[0]).toEqual({
    type: "toggle-watcher",
    detail: "w:on",
  });
  expect(automationMachine.transition("ready", { type: "retry-watcher-dead", id: "w" }).effects?.[0]?.type).toBe("retry-watcher-dead");
  // One revoked schedule is the panel face; another schedule row can still
  // be toggled (the revoked row itself has no switch in the UI).
  expect(automationMachine.transition("schedule-revoked", { type: "toggle-schedule", id: "s", enabled: true }).effects?.[0]).toEqual({
    type: "toggle-schedule",
    detail: "s:on",
  });
  expect(automationMachine.transition("ready", { type: "toggle-schedule", id: "s", enabled: false }).effects?.[0]).toEqual({
    type: "toggle-schedule",
    detail: "s:off",
  });
  expect(automationMachine.transition("ready", { type: "cancel-schedule", id: "s" }).effects?.[0]).toEqual({
    type: "cancel-schedule",
    detail: "s",
  });
  expect(automationMachine.transition("permission", { type: "open-create-watcher" }).error).toBe("not-ready");
  expect(automationMachine.transition("ready", { type: "open-create-watcher" }).effects?.[0]?.type).toBe("open-create-watcher");
  expect(automationMachine.transition("ready", { type: "open-create-schedule" }).effects?.[0]?.type).toBe("open-create-schedule");
  expect(automationMachine.transition("create-watcher", { type: "submit-create-watcher" }).effects?.[0]?.type).toBe("submit-create-watcher");
  expect(automationMachine.transition("ready", { type: "submit-create-watcher" }).error).toBe("sheet-closed");
  expect(automationMachine.transition("create-schedule", { type: "submit-create-schedule" }).effects?.[0]?.type).toBe("submit-create-schedule");
  expect(automationMachine.transition("ready", { type: "submit-create-schedule" }).error).toBe("sheet-closed");
  expect(automationMachine.transition("cancel-confirm", { type: "confirm-cancel" }).effects?.[0]?.type).toBe("confirm-cancel");
  expect(automationMachine.transition("ready", { type: "confirm-cancel" }).error).toBe("dialog-closed");
  expect(automationMachine.transition("create-watcher", { type: "close-sheet" }).effects?.[0]?.type).toBe("close-sheet");
  expect(automationMachine.transition("ready", { type: "close-sheet" }).error).toBe("no-sheet");
});

// ---- new-task / dialog / channel / embed ---------------------------------

const newTaskFacts = (overrides: Partial<BoardNewTaskFacts> = {}): BoardNewTaskFacts => ({
  open: true,
  channel: "work",
  text: "任务",
  labelKey: "",
  selectableChannels: 1,
  channelSelectable: true,
  inFlight: false,
  error: false,
  claim: false,
  ...overrides,
});

test("new-task: closed/open/invalid/submitting/error faces", () => {
  const cases: Array<[Partial<BoardNewTaskFacts>, string]> = [
    [{ open: false }, "closed"],
    [{ inFlight: true }, "submitting"],
    [{ error: true }, "error"],
    [{ selectableChannels: 0 }, "no-channel"],
    [{ labelKey: "board.read" }, "label-invalid"],
    [{ channelSelectable: false }, "channel-missing"],
    [{ channel: "" }, "channel-missing"],
    [{ text: "  " }, "invalid"],
    [{}, "open"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardNewTaskStateOf(newTaskFacts(overrides))).toBe(expected);
    expect(newTaskMachine.transition("closed", { type: "facts", facts: newTaskFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./new-task.machine", cases);
  expect(newTaskMachine.transition("closed", { type: "open" }).state).toBe("open");
  expect(newTaskMachine.transition("open", { type: "open" }).error).toBe("already-open");
  expect(newTaskMachine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(newTaskMachine.transition("submitting", { type: "close" }).error).toBe("busy");
  expect(newTaskMachine.transition("open", { type: "close" }).state).toBe("closed");
  expect(newTaskMachine.transition("open", { type: "submit" }).state).toBe("submitting");
  expect(newTaskMachine.transition("open", { type: "submit" }).effects?.[0]?.type).toBe("submit");
  expect(newTaskMachine.transition("error", { type: "submit" }).state).toBe("submitting");
  expect(newTaskMachine.transition("submitting", { type: "submit" }).error).toBe("already-submitting");
  expect(newTaskMachine.transition("closed", { type: "submit" }).error).toBe("closed");
  expect(newTaskMachine.transition("invalid", { type: "submit" }).error).toBe("invalid-form");
  expect(newTaskMachine.transition("submitting", { type: "created" }).state).toBe("closed");
  expect(newTaskMachine.transition("submitting", { type: "created" }).effects?.[0]?.type).toBe("created");
  expect(newTaskMachine.transition("open", { type: "created" }).error).toBe("not-submitting");
});

const dialogFacts = (overrides: Partial<BoardDialogFacts> = {}): BoardDialogFacts => ({
  kind: "complete",
  inFlight: false,
  failed: false,
  unavailable: false,
  ...overrides,
});

test("dialog: closed/kind/submitting/failed/unavailable faces and gates", () => {
  const kinds = ["complete", "fail", "block", "unblock", "reopen", "assign", "needs", "cancel", "release", "access", "shortcuts"] as const;
  expect(boardDialogStateOf(dialogFacts({ kind: null }))).toBe("closed");
  for (const kind of kinds) {
    expect(boardDialogStateOf(dialogFacts({ kind }))).toBe(kind);
    expect(dialogMachine.transition("closed", { type: "open", kind }).state).toBe(kind);
  }
  expectCoversStates("./dialog.machine", [
    ...kinds.map((kind) => [null, kind] as const),
    [null, "closed"],
    [null, "submitting"],
    [null, "submit-error"],
    [null, "unavailable"],
  ]);
  expect(boardDialogStateOf(dialogFacts({ inFlight: true }))).toBe("submitting");
  expect(boardDialogStateOf(dialogFacts({ failed: true }))).toBe("submit-error");
  expect(boardDialogStateOf(dialogFacts({ unavailable: true }))).toBe("unavailable");
  expect(dialogMachine.transition("closed", { type: "open", kind: "bogus" as never }).error).toBe("unknown-kind");
  expect(dialogMachine.transition("submitting", { type: "open", kind: "fail" }).error).toBe("busy");
  expect(dialogMachine.transition("complete", { type: "submit" }).state).toBe("submitting");
  expect(dialogMachine.transition("complete", { type: "submit" }).effects?.[0]).toEqual({ type: "submit", detail: "complete" });
  expect(dialogMachine.transition("closed", { type: "submit" }).error).toBe("closed");
  expect(dialogMachine.transition("submitting", { type: "submit" }).error).toBe("already-submitting");
  expect(dialogMachine.transition("shortcuts", { type: "submit" }).error).toBe("read-only-dialog");
  expect(dialogMachine.transition("access", { type: "submit" }).error).toBe("read-only-dialog");
  expect(dialogMachine.transition("submitting", { type: "submitted" }).state).toBe("closed");
  expect(dialogMachine.transition("complete", { type: "submitted" }).error).toBe("not-submitting");
  expect(dialogMachine.transition("submitting", { type: "failed" }).state).toBe("submit-error");
  expect(dialogMachine.transition("complete", { type: "failed" }).error).toBe("not-submitting");
  expect(dialogMachine.transition("complete", { type: "unavailable" }).state).toBe("unavailable");
  expect(dialogMachine.transition("complete", { type: "unavailable" }).effects?.[0]?.type).toBe("flash-unavailable");
  expect(dialogMachine.transition("closed", { type: "unavailable" }).error).toBe("closed");
  expect(dialogMachine.transition("complete", { type: "close" }).state).toBe("closed");
  expect(dialogMachine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(dialogMachine.transition("submitting", { type: "close" }).error).toBe("busy");
});

const channelFacts = (overrides: Partial<BoardChannelFacts> = {}): BoardChannelFacts => ({
  manageOpen: true,
  managePhase: "ready",
  rowCount: 2,
  manageError: false,
  createOpen: false,
  createBusy: false,
  createError: false,
  renamePath: null,
  renameBusy: false,
  renameError: false,
  ownersPath: null,
  ...overrides,
});

test("channel: sheet faces and open/submit/close gates", () => {
  const cases: Array<[Partial<BoardChannelFacts>, string]> = [
    [{ manageOpen: false }, "closed"],
    [{ renamePath: "work" }, "rename-open"],
    [{ renamePath: "work", renameBusy: true }, "rename-submitting"],
    [{ renamePath: "work", renameError: true }, "rename-error"],
    [{ ownersPath: "work" }, "owners-open"],
    [{ createOpen: true }, "create-open"],
    [{ createOpen: true, createBusy: true }, "create-submitting"],
    [{ createOpen: true, createError: true }, "create-error"],
    [{ managePhase: "permission" }, "manage-permission"],
    [{ managePhase: "loading", rowCount: 0 }, "manage-loading"],
    [{ managePhase: "error", rowCount: 0 }, "manage-error"],
    [{ managePhase: "empty", rowCount: 0 }, "manage-empty"],
    [{ manageError: true }, "manage-stale"],
    [{}, "manage-ready"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardChannelStateOf(channelFacts(overrides))).toBe(expected);
    expect(channelMachine.transition("closed", { type: "facts", facts: channelFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./channel.machine", cases);
  expect(channelMachine.transition("closed", { type: "open-manage" }).state).toBe("manage-loading");
  expect(channelMachine.transition("manage-loading", { type: "open-manage" }).error).toBe("sheet-open");
  expect(channelMachine.transition("manage-ready", { type: "open-create" }).state).toBe("create-open");
  expect(channelMachine.transition("closed", { type: "open-create" }).state).toBe("create-open");
  expect(channelMachine.transition("manage-ready", { type: "open-rename", path: "work" }).state).toBe("rename-open");
  expect(channelMachine.transition("manage-ready", { type: "open-rename", path: "" }).error).toBe("empty-path");
  expect(channelMachine.transition("manage-loading", { type: "open-rename", path: "work" }).error).toBe("manage-not-ready");
  expect(channelMachine.transition("manage-ready", { type: "open-owners", path: "work" }).state).toBe("owners-open");
  expect(channelMachine.transition("create-open", { type: "submit-create" }).state).toBe("create-submitting");
  expect(channelMachine.transition("manage-ready", { type: "submit-create" }).error).toBe("not-creating");
  expect(channelMachine.transition("rename-open", { type: "submit-rename" }).state).toBe("rename-submitting");
  expect(channelMachine.transition("manage-ready", { type: "submit-rename" }).error).toBe("not-renaming");
  expect(channelMachine.transition("create-submitting", { type: "done" }).state).toBe("manage-ready");
  expect(channelMachine.transition("rename-submitting", { type: "done" }).state).toBe("manage-ready");
  expect(channelMachine.transition("create-submitting", { type: "failed" }).state).toBe("create-error");
  expect(channelMachine.transition("rename-submitting", { type: "failed" }).state).toBe("rename-error");
  expect(channelMachine.transition("manage-ready", { type: "failed" }).error).toBe("not-submitting");
  expect(channelMachine.transition("manage-ready", { type: "close" }).state).toBe("closed");
  expect(channelMachine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(channelMachine.transition("create-submitting", { type: "close" }).error).toBe("busy");
});

const embedFacts = (overrides: Partial<BoardEmbedFacts> = {}): BoardEmbedFacts => ({
  phase: "ready",
  face: "queue",
  taskId: "",
  hasTransport: true,
  ...overrides,
});

test("embed: no-transport/loading/error/ready/task-missing and navigation gates", () => {
  const cases: Array<[Partial<BoardEmbedFacts>, string]> = [
    [{ hasTransport: false }, "no-transport"],
    [{ hasTransport: false, phase: "ready" }, "no-transport"],
    [{ phase: "loading" }, "loading"],
    [{ phase: "error" }, "error"],
    [{ phase: "idle" }, "no-transport"],
    [{ face: "task", taskId: "809" }, "ready-task"],
    [{ face: "task", taskId: "" }, "task-missing"],
    [{}, "ready-queue"],
  ];
  for (const [overrides, expected] of cases) {
    expect(boardEmbedStateOf(embedFacts(overrides))).toBe(expected);
    expect(embedMachine.transition("no-transport", { type: "facts", facts: embedFacts(overrides) }).state).toBe(expected);
  }
  expectCoversStates("./embed.machine", cases);
  expect(embedMachine.transition("error", { type: "retry" }).state).toBe("loading");
  expect(embedMachine.transition("error", { type: "retry" }).effects?.[0]?.type).toBe("retry");
  expect(embedMachine.transition("ready-queue", { type: "retry" }).error).toBe("not-failed");
  expect(embedMachine.transition("ready-queue", { type: "open-task", taskId: "809" })).toEqual({
    state: "ready-task",
    effects: [{ type: "open-task", detail: "809" }],
  });
  expect(embedMachine.transition("ready-queue", { type: "open-task", taskId: "" }).error).toBe("empty-task-id");
  expect(embedMachine.transition("ready-task", { type: "back" }).state).toBe("ready-queue");
  expect(embedMachine.transition("ready-task", { type: "back" }).effects?.[0]?.type).toBe("back");
  expect(embedMachine.transition("ready-queue", { type: "back" }).error).toBe("not-in-task");
  expect(embedMachine.transition("no-transport", { type: "open-task", taskId: "809" }).error).toBe("not-ready");
});

test("fold: toggle and set drive the collapsed/expanded fold", () => {
  expect(foldMachine.transition("collapsed", { type: "toggle" }).state).toBe("expanded");
  expect(foldMachine.transition("expanded", { type: "toggle" }).state).toBe("collapsed");
  expect(foldMachine.transition("collapsed", { type: "set", open: true }).state).toBe("expanded");
  expect(foldMachine.transition("expanded", { type: "set", open: false }).state).toBe("collapsed");
  expect(foldMachine.transition("collapsed", { type: "bogus" as never }).error).toBe("unknown-event");
  expectCoversStates("./fold.machine", [
    [null, "collapsed"],
    [null, "expanded"],
  ]);
});

test("sheet: overlay open/close/reopen drive the board.sheet visibility machine", () => {
  const machine = sheetMachine as WeightMachine<string, BoardSheetEvent>;
  expect(machine.transition("closed", { type: "open" }).state).toBe("open");
  expect(machine.transition("open", { type: "open" }).error).toBe("already-open");
  expect(machine.transition("open", { type: "close" }).state).toBe("closed");
  expect(machine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(machine.transition("open", { type: "unknown" as never }).error).toBe("unknown-event");
  expectCoversStates("./sheet.machine", [
    [null, "closed"],
    [null, "open"],
  ]);
});

test("dialog: reset closes any open face without a rejection; the standalone singleton rejects a stale record", () => {
  expect(dialogMachine.transition("complete", { type: "reset" }).state).toBe("closed");
  expect(dialogMachine.transition("submit-error", { type: "reset" }).state).toBe("closed");
  expect(dialogMachine.transition("closed", { type: "reset" }).error).toBeUndefined();
  // A reset from a submitting dialog is accepted too: a route leave/writable
  // transition must never leave a stuck dialog.
  expect(dialogMachine.transition("submitting", { type: "reset" }).state).toBe("closed");
});

test("foldWeight: a board queue sequence reaches success with zero rejections; a rejected step is recorded", () => {
  const folded = foldWeight(queueMachine, [
    { type: "facts", facts: queueFacts({ loading: true, rowCount: 0 }) },
    { type: "facts", facts: queueFacts() },
    { type: "open-task", taskId: "809" },
  ]);
  expect(folded.state).toBe("success");
  expect(folded.rejected.length).toBe(0);
  const denied = foldWeight(queueMachine, [
    { type: "facts", facts: queueFacts({ rowCount: 0 }) },
    { type: "open-task", taskId: "809" },
  ]);
  expect(denied.state).toBe("empty");
  expect(denied.rejected[0]?.error).toBe("no-rows");
});
