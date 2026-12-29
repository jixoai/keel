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

test("chrome: route facts map to the nine chapter branches", () => {
  const cases: Array<[Parameters<typeof chromeStateOf>[0], string]> = [
    [{ route: "identity", section: "accounts", runId: null, teamsAllowed: true }, "identity"],
    [{ route: "records", section: "accounts", runId: null, teamsAllowed: true }, "records"],
    [{ route: "teams", section: "accounts", runId: null, teamsAllowed: true }, "teams"],
    [{ route: "teams", section: "accounts", runId: null, teamsAllowed: false }, "teams-denied"],
    [{ route: "teams", section: "accounts", runId: "r1", teamsAllowed: true }, "team-run"],
    [{ route: "board", section: "accounts", runId: null, teamsAllowed: true }, "board"],
    [{ route: "gone", section: "accounts", runId: null, teamsAllowed: true }, "gone"],
    [{ route: "kit", section: "accounts", runId: null, teamsAllowed: true }, "fallback"],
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
  const base = { loading: false, hasRun: true, error: "none", empty: false, gaps: 0 } as const;
  const cases: Array<[Parameters<typeof runStateOf>[0], string]> = [
    [{ ...base, error: "forbidden" }, "permission"],
    [{ ...base, error: "other" }, "error"],
    [{ ...base, loading: true, hasRun: false }, "loading"],
    [{ ...base, hasRun: false }, "loading"],
    [{ ...base, empty: true }, "empty"],
    [{ ...base, gaps: 2 }, "partial"],
    [base, "success"],
  ];
  for (const [facts, expected] of cases) expect(runStateOf(facts) as string).toBe(expected);
});

test("plugins: permission, 403 forbidden, error, loading, empty, success", () => {
  const base = { canRead: true, readForbidden: false, loading: false, hasError: false, hasInventory: true, count: 2 };
  const cases: Array<[Parameters<typeof pluginsStateOf>[0], string]> = [
    [{ ...base, canRead: false }, "permission"],
    [{ ...base, readForbidden: true }, "forbidden"],
    [{ ...base, hasError: true }, "error"],
    [{ ...base, hasInventory: false, loading: true }, "loading"],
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

  expect(dialogMachine.transition("closed", { type: "request" }).state).toBe("open");
  expect(dialogMachine.transition("open", { type: "begin" }).state).toBe("busy");
  expect(dialogMachine.transition("busy", { type: "dismiss" }).error).toBe("busy");
  expect(dialogMachine.transition("open", { type: "dismiss" }).state).toBe("closed");
  expect(dialogMachine.transition("busy", { type: "succeed" }).state).toBe("closed");
  expect(dialogMachine.transition("busy", { type: "fail" }).state).toBe("failed");
  expect(dialogMachine.transition("closed", { type: "dismiss" }).error).toBe("not-open");
  expect(dialogMachine.transition("open", { type: "begin" }).state).toBe("busy");
  expect(dialogMachine.transition("open", { type: "begin" }).error).toBeUndefined();
  expect(dialogMachine.transition("open", { type: "succeed" }).error).toBe("not-busy");
  expect(dialogMachine.transition("failed", { type: "dismiss" }).state).toBe("closed");
});

test("auth gate: web login vs native checking/offline/unavailable, retry effect", () => {
  const cases: Array<[Parameters<typeof authGateStateOf>[0], string]> = [
    [{ nativeShell: false, mode: "http", auth: "required" }, "web-login"],
    [{ nativeShell: true, mode: "checking", auth: "unknown" }, "native-checking"],
    [{ nativeShell: true, mode: "http", auth: "unknown" }, "native-checking"],
    [{ nativeShell: true, mode: "offline", auth: "unknown" }, "native-offline"],
    [{ nativeShell: true, mode: "http", auth: "required" }, "native-unavailable"],
  ];
  for (const [facts, expected] of cases) expect(authGateStateOf(facts) as string).toBe(expected);

  const retry = authGateMachine.transition("native-unavailable", { type: "retry" });
  expect(retry.state).toBe("native-unavailable");
  expect(retry.effects?.[0]?.type).toBe("reconnect");
  expect(authGateMachine.transition("native-checking", { type: "retry" }).error).toBe("not-retryable");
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
