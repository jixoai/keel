// Table-driven tests for the Books/chrome domain Weight state machines (#717).
// Every declared state is mapped by the manifest to a sg PreviewStateId; every
// machine transition is total and the refused paths return a machine code while
// keeping state. A negative control proves a wrong expectation fails.
import { expect, test } from "nsh/test";
import { weightMetaMissingStates } from "../runtime";
import { domainWeights } from "./manifest";
import { machine as chromeMachine, chromeStateOf } from "./chrome.machine";
import { machine as identityMachine, identityStateOf } from "./identity.machine";
import { machine as botsMachine, botsStateOf } from "./bots.machine";
import { machine as teamsMachine, teamsStateOf } from "./teams.machine";
import { machine as recordsMachine, recordsStateOf } from "./records.machine";
import { machine as runMachine, runStateOf } from "./run.machine";
import { machine as pluginsMachine, pluginsStateOf } from "./plugins.machine";
import { machine as paletteMachine, commandPaletteStateOf } from "./command-palette.machine";
import { machine as systemBarMachine, systemBarStateOf } from "./system-bar.machine";
import { machine as dialogMachine, dialogStateOf } from "./dialog.machine";
import { machine as authGateMachine, authGateStateOf } from "./auth-gate.machine";
import { PREVIEW_STATES } from "../../ui/solid-glass";
import { machine as sheetMachine } from "./sheet.machine";
import { machine as toggleMachine } from "./toggle.machine";
import { machine as actionMachine, actionStateOf } from "./action.machine";
import { machine as noticeMachine, noticeStateOf } from "./notice.machine";
import { machine as accountsSectionMachine } from "./accounts-section.machine";
import { machine as botsSectionMachine } from "./bots-section.machine";
import { machine as teamsSectionMachine } from "./teams-section.machine";
import { machine as inspectorTabMachine } from "./inspector-tab.machine";
import { machine as recordsFilterMachine } from "./records-filter.machine";
import { machine as navPrefMachine } from "./nav-pref.machine";
import { machine as liveBadgeMachine, liveBadgeStateOf } from "./live-badge.machine";
import { machine as pluginTopBandMachine, pluginTopBandStateOf } from "./plugin-top-band.machine";
import { machine as formDialogMachine, formDialogStateOf } from "./form-dialog.machine";
import { machine as checksMachine, checksStateOf } from "./checks.machine";
import { machine as foldMachine } from "./fold.machine";

const MACHINES: Array<{ id: string; initial: string; states: readonly string[]; transition: (state: any, event: any) => { state: string; error?: string } }> = [
  chromeMachine,
  identityMachine,
  botsMachine,
  teamsMachine,
  recordsMachine,
  runMachine,
  pluginsMachine,
  paletteMachine,
  systemBarMachine,
  dialogMachine,
  authGateMachine,
  sheetMachine,
  toggleMachine,
  actionMachine,
  noticeMachine,
  accountsSectionMachine,
  botsSectionMachine,
  teamsSectionMachine,
  inspectorTabMachine,
  recordsFilterMachine,
  navPrefMachine,
  liveBadgeMachine,
  pluginTopBandMachine,
  formDialogMachine,
  checksMachine,
  foldMachine,
];

test("every machine: states non-empty, include initial, and manifest maps each state to a PreviewStateId", () => {
  for (const machine of MACHINES) {
    expect(machine.states.length > 0).toBe(true);
    expect(machine.states.includes(machine.initial)).toBe(true);
    const meta = domainWeights.find((entry) => entry.id === machine.id);
    expect(meta).toBeDefined();
    if (!meta) continue;
    expect(weightMetaMissingStates(meta, machine)).toEqual([]);
    expect(Object.keys(meta.states).sort()).toEqual([...machine.states].sort());
    for (const preview of Object.values(meta.states)) {
      expect((PREVIEW_STATES as readonly string[]).includes(preview)).toBe(true);
    }
  }
});

test("every machine: unknown event is rejected with a code and keeps state", () => {
  for (const machine of MACHINES) {
    const step = machine.transition(machine.initial, { type: "no-such-event" } as never);
    expect(step.state).toBe(machine.initial);
    expect(step.error).toBe("unknown-event");
  }
});

test("every machine: total transition — every state × event type yields a declared state", () => {
  // Each machine's event types are exercised from every declared state: the
  // transition is total (no throw, next state in `states`); `facts`/`route`
  // events need their fact payload, supplied as a default.
  const factful: Record<string, unknown> = {
    "books.chrome": { type: "route", facts: { route: "identity", runId: null, teamsAllowed: true } },
    "books.identity": { type: "facts", facts: { allowed: true, loading: false, hasError: false, count: 1 } },
    "books.bots": { type: "facts", facts: { canRead: true, loading: false, error: "none", hasBot: true } },
    "books.teams": { type: "facts", facts: { allowed: true, loading: false, error: "none", total: 1, visible: 1 } },
    "books.records": { type: "facts", facts: { allowed: true, forbidden: false, unavailable: false, loading: false, hasError: false, count: 1 } },
    "books.run": { type: "facts", facts: { hasRun: true, error: "none", empty: false, gaps: 0 } },
    "books.plugins": { type: "facts", facts: { canRead: true, readForbidden: false, hasError: false, hasInventory: true, count: 1 } },
    "books.command-palette": { type: "facts", facts: { open: true, loading: false, hasError: false, hasMatches: true } },
    "books.system-bar": { type: "facts", facts: { workspace: true, hasActiveSession: true, status: "closed" } },
    "books.dialog": { type: "facts", open: true, busy: false, failed: false },
    "books.auth-gate": { type: "facts", facts: { nativeShell: true, mode: "checking", auth: "unknown" } },
    "books.sheet": { type: "facts", open: true },
    "books.toggle": { type: "facts", value: true },
    "books.action": { type: "facts", busy: true, error: false },
    "books.notice": { type: "facts", tone: "success" },
    "books.accounts-section": { type: "select", value: "groups" },
    "books.bots-section": { type: "select", value: "work" },
    "books.teams-section": { type: "select", value: "mission" },
    "books.inspector-tab": { type: "select", value: "tools" },
    "books.records-filter": { type: "set", value: "kind" },
    "books.nav-pref": { type: "restored", value: true },
    "books.live-badge": { type: "facts", facts: { offline: false, status: "open" } },
    "books.plugin-top-band": { type: "facts", facts: { panelCount: 1, contributionCount: 0, unavailableCount: 0 } },
    "books.form-dialog": { type: "facts", facts: { open: true, busy: true, error: false, done: false } },
    "books.checks": { type: "facts", facts: { required: 2, checked: 1 } },
    "books.fold": { type: "facts", open: true },
  };
  for (const machine of MACHINES) {
    const events: Array<Record<string, unknown>> = [
      { type: "request" },
      { type: "dismiss" },
      { type: "begin" },
      { type: "succeed" },
      { type: "fail" },
      { type: "open" },
      { type: "close" },
      { type: "query-change" },
      { type: "retry" },
      { type: "toggle" },
      { type: "set", value: true },
      { type: "select", value: "overview" },
      { type: "reset" },
      { type: "copy" },
      { type: "copy-done", ok: true },
      { type: "restored", value: true },
      { type: "invalid", detail: "x" },
      { type: "finish" },
      { type: "reject", detail: "x" },
      factful[machine.id] as Record<string, unknown>,
    ];
    for (const state of machine.states) {
      for (const event of events) {
        const step = machine.transition(state, event as never);
        expect((machine.states as readonly string[]).includes(step.state)).toBe(true);
      }
    }
  }
});

test("chrome: route facts map to the nine chapter branches", () => {
  const cases: Array<[Parameters<typeof chromeStateOf>[0], string]> = [
    [{ route: "identity", runId: null, teamsAllowed: true }, "identity"],
    [{ route: "records", runId: null, teamsAllowed: true }, "records"],
    [{ route: "teams", runId: null, teamsAllowed: true }, "teams"],
    [{ route: "teams", runId: null, teamsAllowed: false }, "teams-denied"],
    [{ route: "teams", runId: "r1", teamsAllowed: true }, "team-run"],
    // Permission wins over the run route: an unreadable account opening
    // /teams/:id/runs/:id gets TeamsDenied, never TeamRunPage (base chapters.tsx).
    [{ route: "teams", runId: "r1", teamsAllowed: false }, "teams-denied"],
    [{ route: "board", runId: null, teamsAllowed: true }, "board"],
    [{ route: "gone", runId: null, teamsAllowed: true }, "gone"],
    [{ route: "kit", runId: null, teamsAllowed: true }, "fallback"],
  ];
  for (const [facts, expected] of cases) expect(chromeStateOf(facts) as string).toBe(expected);
});

test("identity: allowed gate then error > loading/empty > ready", () => {
  const cases: Array<[Parameters<typeof identityStateOf>[0], string]> = [
    [{ allowed: false, loading: false, hasError: false, count: 3 }, "permission"],
    [{ allowed: true, loading: false, hasError: true, count: 3 }, "error"],
    [{ allowed: true, loading: true, hasError: false, count: 0 }, "loading"],
    [{ allowed: true, loading: false, hasError: false, count: 0 }, "empty"],
    [{ allowed: true, loading: false, hasError: false, count: 4 }, "ready"],
  ];
  for (const [facts, expected] of cases) expect(identityStateOf(facts) as string).toBe(expected);
});

test("bots: permission, notfound, error, loading/empty, success", () => {
  const cases: Array<[Parameters<typeof botsStateOf>[0], string]> = [
    [{ canRead: false, loading: false, error: "none", hasBot: true }, "permission"],
    [{ canRead: true, loading: false, error: "forbidden", hasBot: false }, "permission"],
    [{ canRead: true, loading: false, error: "notfound", hasBot: false }, "notfound"],
    [{ canRead: true, loading: false, error: "other", hasBot: false }, "error"],
    [{ canRead: true, loading: true, error: "none", hasBot: false }, "loading"],
    [{ canRead: true, loading: false, error: "none", hasBot: true }, "success"],
    [{ canRead: true, loading: false, error: "none", hasBot: false }, "empty"],
  ];
  for (const [facts, expected] of cases) expect(botsStateOf(facts) as string).toBe(expected);
});

test("teams: permission, loading/empty, nomatch, error, success", () => {
  const cases: Array<[Parameters<typeof teamsStateOf>[0], string]> = [
    [{ allowed: false, loading: false, error: "none", total: 2, visible: 2 }, "permission"],
    [{ allowed: true, loading: false, error: "forbidden", total: 2, visible: 2 }, "permission"],
    [{ allowed: true, loading: false, error: "other", total: 0, visible: 0 }, "error"],
    [{ allowed: true, loading: true, error: "none", total: 0, visible: 0 }, "loading"],
    [{ allowed: true, loading: false, error: "none", total: 0, visible: 0 }, "empty"],
    [{ allowed: true, loading: false, error: "none", total: 3, visible: 0 }, "nomatch"],
    [{ allowed: true, loading: false, error: "none", total: 3, visible: 2 }, "success"],
  ];
  for (const [facts, expected] of cases) expect(teamsStateOf(facts) as string).toBe(expected);
});

test("records: permission (gate or 403), unavailable, loading, error, empty, success", () => {
  const base = { allowed: true, forbidden: false, unavailable: false, loading: false, hasError: false, count: 2 };
  const cases: Array<[Parameters<typeof recordsStateOf>[0], string]> = [
    [{ ...base, allowed: false }, "permission"],
    [{ ...base, forbidden: true }, "permission"],
    [{ ...base, unavailable: true }, "unavailable"],
    [{ ...base, loading: true, count: 0 }, "loading"],
    [{ ...base, hasError: true, count: 0 }, "error"],
    [{ ...base, count: 0 }, "empty"],
    [base, "success"],
  ];
  for (const [facts, expected] of cases) expect(recordsStateOf(facts) as string).toBe(expected);
});

test("run: permission, error, loading, empty, partial (gaps), success", () => {
  const base = { hasRun: true, error: "none", empty: false, gaps: 0 } as const;
  const cases: Array<[Parameters<typeof runStateOf>[0], string]> = [
    [{ ...base, error: "forbidden" }, "permission"],
    [{ ...base, error: "other" }, "error"],
    [{ ...base, hasRun: false }, "loading"],
    [{ ...base, empty: true }, "empty"],
    [{ ...base, gaps: 2 }, "partial"],
    [base, "success"],
  ];
  for (const [facts, expected] of cases) expect(runStateOf(facts) as string).toBe(expected);
});

test("plugins: permission, 403 forbidden, error, loading, empty, success", () => {
  const base = { canRead: true, readForbidden: false, hasError: false, hasInventory: true, count: 2 };
  const cases: Array<[Parameters<typeof pluginsStateOf>[0], string]> = [
    [{ ...base, canRead: false }, "permission"],
    [{ ...base, readForbidden: true }, "forbidden"],
    [{ ...base, hasError: true }, "error"],
    [{ ...base, hasInventory: false }, "loading"],
    [{ ...base, count: 0 }, "empty"],
    [base, "success"],
  ];
  for (const [facts, expected] of cases) expect(pluginsStateOf(facts) as string).toBe(expected);
});

test("command palette: open/close transitions, query and rejected paths", () => {
  expect(commandPaletteStateOf({ open: false, loading: false, hasError: false, hasMatches: true })).toBe("closed");
  expect(commandPaletteStateOf({ open: true, loading: true, hasError: false, hasMatches: false })).toBe("open-loading");
  expect(commandPaletteStateOf({ open: true, loading: false, hasError: true, hasMatches: true })).toBe("open-error");
  expect(commandPaletteStateOf({ open: true, loading: false, hasError: false, hasMatches: false })).toBe("open-empty");
  expect(commandPaletteStateOf({ open: true, loading: false, hasError: false, hasMatches: true })).toBe("open-results");

  for (const state of paletteMachine.states) {
    for (const type of ["open", "close", "query-change", "nope"]) {
      const step = paletteMachine.transition(state, { type } as never);
      expect((paletteMachine.states as readonly string[]).includes(step.state)).toBe(true);
      if (type === "nope") expect(step.error).toBe("unknown-event");
    }
    const step = paletteMachine.transition(state, { type: "facts", facts: { open: true, loading: false, hasError: false, hasMatches: true } });
    expect(step.state).toBe("open-results");
  }
  expect(paletteMachine.transition("closed", { type: "facts", facts: { open: true, loading: true, hasError: false, hasMatches: false } }).state).toBe("open-loading");
  expect(paletteMachine.transition("open-loading", { type: "facts", facts: { open: true, loading: false, hasError: true, hasMatches: false } }).state).toBe("open-error");
  expect(paletteMachine.transition("open-error", { type: "facts", facts: { open: true, loading: false, hasError: false, hasMatches: false } }).state).toBe("open-empty");
  expect(paletteMachine.transition("open-empty", { type: "facts", facts: { open: true, loading: false, hasError: false, hasMatches: true } }).state).toBe("open-results");
  const opened = paletteMachine.transition("closed", { type: "open" });
  expect(opened.state).toBe("open-results");
  expect(opened.effects?.[0]?.type).toBe("focus-search");
  expect(paletteMachine.transition("open-results", { type: "open" }).error).toBe("already-open");
  const closed = paletteMachine.transition("open-results", { type: "close" });
  expect(closed.state).toBe("closed");
  expect(closed.effects?.[0]?.type).toBe("clear-query");
  expect(paletteMachine.transition("closed", { type: "close" }).error).toBe("not-open");
  expect(paletteMachine.transition("closed", { type: "query-change" }).error).toBe("not-open");
  expect(paletteMachine.transition("open-results", { type: "query-change" }).state).toBe("open-results");
});

test("system bar: notice only for a live workspace session that is not open", () => {
  const base = { workspace: true, hasActiveSession: true, status: "closed" } as const;
  const cases: Array<[Parameters<typeof systemBarStateOf>[0], string]> = [
    [{ ...base, status: "open" }, "hidden"],
    [{ ...base, hasActiveSession: false }, "hidden"],
    [{ ...base, workspace: false }, "hidden"],
    [{ ...base, status: "connecting" }, "connecting"],
    [{ ...base, status: "reconnecting" }, "reconnecting"],
    [base, "closed"],
  ];
  for (const [facts, expected] of cases) expect(systemBarStateOf(facts) as string).toBe(expected);
});

test("dialog: open → busy → closed/failed and refused dismiss while busy", () => {
  expect(dialogStateOf(false, false, false)).toBe("closed");
  expect(dialogStateOf(true, false, false)).toBe("open");
  expect(dialogStateOf(true, true, false)).toBe("busy");
  expect(dialogStateOf(true, false, true)).toBe("failed");

  const states = ["closed", "open", "busy", "failed"] as const;
  const events = ["facts", "request", "dismiss", "begin", "succeed", "fail", "nope"] as const;
  for (const state of states) {
    for (const type of events) {
      const step = dialogMachine.transition(state, { type } as never);
      expect((dialogMachine.states as readonly string[]).includes(step.state)).toBe(true);
      if (type === "nope") expect(step.error).toBe("unknown-event");
    }
  }
  expect(dialogMachine.transition("closed", { type: "request" })).toEqual({ state: "open", effects: [{ type: "focus-dialog" }] });
  expect(dialogMachine.transition("open", { type: "request" }).error).toBe("already-open");
  const begin = dialogMachine.transition("open", { type: "begin" });
  expect(begin.state).toBe("busy");
  expect(begin.effects?.[0]?.type).toBe("run-action");
  expect(dialogMachine.transition("busy", { type: "begin" }).error).toBe("already-busy");
  expect(dialogMachine.transition("closed", { type: "begin" }).error).toBe("not-open");
  expect(dialogMachine.transition("failed", { type: "begin" }).error).toBe("not-open");
  expect(dialogMachine.transition("busy", { type: "dismiss" }).error).toBe("busy");
  expect(dialogMachine.transition("open", { type: "dismiss" })).toEqual({ state: "closed", effects: [{ type: "clear-dialog" }] });
  expect(dialogMachine.transition("failed", { type: "dismiss" })).toEqual({ state: "closed", effects: [{ type: "clear-dialog" }] });
  expect(dialogMachine.transition("closed", { type: "dismiss" }).error).toBe("not-open");
  expect(dialogMachine.transition("busy", { type: "succeed" }).state).toBe("closed");
  expect(dialogMachine.transition("busy", { type: "fail" })).toEqual({ state: "failed", effects: [{ type: "show-failure" }] });
  expect(dialogMachine.transition("open", { type: "succeed" }).error).toBe("not-busy");
  expect(dialogMachine.transition("open", { type: "fail" }).error).toBe("not-busy");
  expect(dialogMachine.transition("closed", { type: "succeed" }).error).toBe("not-busy");
  // `facts` re-derives from the store-shaped facts.
  expect(dialogMachine.transition("closed", { type: "facts", open: true, busy: false, failed: false }).state).toBe("open");
  expect(dialogMachine.transition("open", { type: "facts", open: true, busy: true, failed: false }).state).toBe("busy");
  expect(dialogMachine.transition("busy", { type: "facts", open: true, busy: false, failed: true }).state).toBe("failed");
  expect(dialogMachine.transition("failed", { type: "facts", open: false, busy: false, failed: false }).state).toBe("closed");
});

test("auth gate: web login vs native checking/offline/unavailable, retry effect", () => {
  // The machine mounts in the native checking face: the Weight is rendered only
  // inside the native shell, so the first paint is the boot face (no web form).
  expect(authGateMachine.initial).toBe("native-checking");
  const cases: Array<[Parameters<typeof authGateStateOf>[0], string]> = [
    [{ nativeShell: false, mode: "http", auth: "required" }, "web-login"],
    [{ nativeShell: true, mode: "checking", auth: "unknown" }, "native-checking"],
    [{ nativeShell: true, mode: "http", auth: "unknown" }, "native-checking"],
    [{ nativeShell: true, mode: "offline", auth: "unknown" }, "native-offline"],
    [{ nativeShell: true, mode: "http", auth: "required" }, "native-unavailable"],
  ];
  for (const [facts, expected] of cases) expect(authGateStateOf(facts) as string).toBe(expected);

  // Every state's retry: refused on the non-retryable faces, effect on the two
  // retry faces.
  for (const state of ["web-login", "native-checking"] as const) {
    expect(authGateMachine.transition(state, { type: "retry" }).error).toBe("not-retryable");
  }
  for (const state of ["native-unavailable", "native-offline"] as const) {
    const retry = authGateMachine.transition(state, { type: "retry" });
    expect(retry.state).toBe(state);
    expect(retry.effects?.[0]?.type).toBe("reconnect");
  }
  // facts transitions reach each face from the checking initial.
  expect(authGateMachine.transition("native-checking", { type: "facts", facts: { nativeShell: true, mode: "offline", auth: "unknown" } }).state).toBe("native-offline");
  expect(authGateMachine.transition("native-checking", { type: "facts", facts: { nativeShell: true, mode: "http", auth: "required" } }).state).toBe("native-unavailable");
  expect(authGateMachine.transition("native-checking", { type: "facts", facts: { nativeShell: false, mode: "http", auth: "required" } }).state).toBe("web-login");
  expect(authGateMachine.transition("native-checking", { type: "facts", facts: { nativeShell: true, mode: "checking", auth: "unknown" } }).state).toBe("native-checking");
});

test("sheet, toggle, action, notice: machine states and rejected paths", () => {
  expect(sheetMachine.transition("closed", { type: "open" }).state).toBe("open");
  expect(sheetMachine.transition("open", { type: "open" }).error).toBe("already-open");
  expect(sheetMachine.transition("open", { type: "close" }).state).toBe("closed");
  expect(sheetMachine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(sheetMachine.transition("closed", { type: "toggle" }).state).toBe("open");
  expect(sheetMachine.transition("open", { type: "facts", open: false }).state).toBe("closed");
  expect(sheetMachine.transition("open", { type: "nope" } as never).error).toBe("unknown-event");

  expect(toggleMachine.transition("off", { type: "toggle" }).state).toBe("on");
  expect(toggleMachine.transition("on", { type: "toggle" }).state).toBe("off");
  expect(toggleMachine.transition("off", { type: "set", value: true }).state).toBe("on");
  expect(toggleMachine.transition("on", { type: "facts", value: false }).state).toBe("off");

  expect(actionStateOf(false, false)).toBe("idle");
  expect(actionStateOf(true, false)).toBe("busy");
  expect(actionStateOf(false, true)).toBe("error");
  expect(actionMachine.transition("idle", { type: "begin" })).toEqual({ state: "busy", effects: [{ type: "run-action" }] });
  expect(actionMachine.transition("busy", { type: "begin" }).error).toBe("busy");
  expect(actionMachine.transition("busy", { type: "succeed" }).state).toBe("idle");
  expect(actionMachine.transition("busy", { type: "fail" }).state).toBe("error");
  expect(actionMachine.transition("idle", { type: "fail" }).error).toBe("not-busy");
  // `reject` is the pre-flight refusal (avatar save without an icon/empty text,
  // group create without a readable preset): idle/error -> error, busy refuses.
  expect(actionMachine.transition("idle", { type: "reject" })).toEqual({ state: "error" });
  expect(actionMachine.transition("error", { type: "reject" })).toEqual({ state: "error" });
  expect(actionMachine.transition("busy", { type: "reject" })).toEqual({ state: "busy", error: "busy" });

  expect(noticeStateOf(null)).toBe("hidden");
  expect(noticeStateOf("success")).toBe("success");
  expect(noticeStateOf("danger")).toBe("danger");
  expect(noticeMachine.transition("hidden", { type: "show-success" }).state).toBe("success");
  expect(noticeMachine.transition("success", { type: "show-danger" }).state).toBe("danger");
  expect(noticeMachine.transition("danger", { type: "hide" }).state).toBe("hidden");
  expect(noticeMachine.transition("hidden", { type: "export" }).effects?.[0]?.type).toBe("copy-export");
});

test("section/tab/filter/nav-pref machines: every declared state reachable + rejections", () => {
  const tables: Array<{ machine: any; states: readonly string[]; filter?: boolean }> = [
    { machine: accountsSectionMachine, states: ["overview", "capabilities", "groups", "bots", "security"] },
    { machine: botsSectionMachine, states: ["identity", "work", "capabilities", "keys", "sessions"] },
    { machine: teamsSectionMachine, states: ["mission", "roster", "runs", "records"] },
    { machine: inspectorTabMachine, states: ["summary", "tools", "permissions"] },
    { machine: recordsFilterMachine, states: ["closed", "kind", "result"], filter: true },
  ];
  for (const { machine, states, filter } of tables) {
    for (const state of states) {
      const event = filter
        ? state === "closed" ? { type: "set", value: null } : { type: "set", value: state }
        : { type: "select", value: state };
      const step = machine.transition(machine.initial, event as never);
      expect(step.state).toBe(state);
    }
    const reset = machine.transition(machine.initial, { type: "reset" });
    expect(reset.state).toBe(filter ? "closed" : machine.initial);
    expect(machine.transition(machine.initial, { type: "nope" } as never).error).toBe("unknown-event");
    // An out-of-union selection keeps state and reports a machine code.
    const bad = filter
      ? machine.transition(machine.initial, { type: "set", value: "edward" } as never)
      : machine.transition(machine.initial, { type: "select", value: "edward" } as never);
    expect(bad.state).toBe(filter ? "closed" : machine.initial);
    expect(bad.error).toBe(filter ? "unknown-filter" : "invalid-selection");
  }
  // nav-pref: pending -> restored, stored collapsed choice survives restore.
  expect(navPrefMachine.initial).toBe("pending-expanded");
  expect(navPrefMachine.transition("pending-expanded", { type: "set", stored: true }).state).toBe("pending-collapsed");
  expect(navPrefMachine.transition("pending-collapsed", { type: "restored", value: true }).state).toBe("restored-collapsed");
  expect(navPrefMachine.transition("restored-collapsed", { type: "set", stored: null }).state).toBe("restored-expanded");
});

test("form dialog, checks, fold: facts derive every state; transitions emit effects and reject", () => {
  expect(formDialogStateOf({ open: false, busy: true, error: true, done: true })).toBe("closed");
  expect(formDialogStateOf({ open: true, busy: true, error: true, done: true })).toBe("busy");
  expect(formDialogStateOf({ open: true, busy: false, error: true, done: true })).toBe("error");
  expect(formDialogStateOf({ open: true, busy: false, error: false, done: true })).toBe("done");
  expect(formDialogStateOf({ open: true, busy: false, error: false, done: false })).toBe("open");
  expect(formDialogMachine.transition("closed", { type: "open", fixed: false } as never)).toEqual({ state: "open", effects: [{ type: "clear-inputs" }, { type: "open-dialog" }] });
  expect(formDialogMachine.transition("open", { type: "open" }).error).toBe("already-open");
  expect(formDialogMachine.transition("open", { type: "begin" })).toEqual({ state: "busy", effects: [{ type: "run-action" }] });
  expect(formDialogMachine.transition("busy", { type: "begin" }).error).toBe("busy");
  expect(formDialogMachine.transition("busy", { type: "close" }).error).toBe("busy");
  expect(formDialogMachine.transition("busy", { type: "succeed" }).state).toBe("done");
  expect(formDialogMachine.transition("busy", { type: "fail" }).state).toBe("error");
  expect(formDialogMachine.transition("error", { type: "begin" }).state).toBe("busy");
  expect(formDialogMachine.transition("done", { type: "begin" }).error).toBe("not-editable");
  expect(formDialogMachine.transition("open", { type: "invalid" }).state).toBe("error");
  expect(formDialogMachine.transition("closed", { type: "invalid" }).error).toBe("closed");
  expect(formDialogMachine.transition("open", { type: "succeed" }).error).toBe("not-busy");
  expect(formDialogMachine.transition("done", { type: "close" }).state).toBe("closed");

  expect(checksStateOf({ required: 0, checked: 0 })).toBe("empty");
  expect(checksStateOf({ required: 2, checked: 0 })).toBe("none");
  expect(checksStateOf({ required: 2, checked: 1 })).toBe("partial");
  expect(checksStateOf({ required: 2, checked: 2 })).toBe("all");
  expect(checksMachine.transition("partial", { type: "reset" })).toEqual({ state: "empty", effects: [{ type: "clear-checks" }] });

  expect(foldMachine.transition("collapsed", { type: "toggle" }).state).toBe("expanded");
  expect(foldMachine.transition("expanded", { type: "toggle" }).state).toBe("collapsed");
  expect(foldMachine.transition("collapsed", { type: "set", open: true }).state).toBe("expanded");
});

test("live badge and plugin top band: fact tables", () => {
  expect(liveBadgeStateOf({ offline: true, status: "open" })).toBe("offline");
  expect(liveBadgeStateOf({ offline: false, status: "connecting" })).toBe("degraded");
  expect(liveBadgeStateOf({ offline: false, status: "reconnecting" })).toBe("degraded");
  expect(liveBadgeStateOf({ offline: false, status: "open" })).toBe("live");
  expect(liveBadgeMachine.transition("live", { type: "facts", facts: { offline: false, status: "closed" } }).state).toBe("live");

  expect(pluginTopBandStateOf({ panelCount: 0, contributionCount: 0, unavailableCount: 0 })).toBe("empty");
  expect(pluginTopBandStateOf({ panelCount: 1, contributionCount: 0, unavailableCount: 0 })).toBe("panels");
  expect(pluginTopBandStateOf({ panelCount: 0, contributionCount: 1, unavailableCount: 0 })).toBe("slot");
  expect(pluginTopBandStateOf({ panelCount: 0, contributionCount: 0, unavailableCount: 1 })).toBe("slot");
  expect(pluginTopBandMachine.transition("empty", { type: "facts", facts: { panelCount: 2, contributionCount: 0, unavailableCount: 0 } }).state).toBe("panels");
});

test("negative control: a flipped expectation fails", () => {
  const actual = botsStateOf({ canRead: true, loading: false, error: "none", hasBot: true });
  let threw = false;
  try {
    expect(actual as string).toBe("empty");
  } catch {
    threw = true;
  }
  expect(threw).toBe(true);
});
