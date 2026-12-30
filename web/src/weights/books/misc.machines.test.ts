// Table-driven tests for the misc-lane Books/chrome Weight machines (#717):
// login gate, action outcome, overlay panel, notice feed, confirm question,
// plugin view, plugin builtin, sandbox tree/detail/grants. Pure module tests.
import { expect, test } from "nsh/test";
import { domainWeights } from "./manifest";
import { machine as loginMachine, loginStateFormOf, loginStateOf, LOGIN_STATES, type LoginFacts } from "./login.machine";
import { machine as outcomeMachine, actionOutcomeStateOf, ACTION_OUTCOME_STATES } from "./action-outcome.machine";
import { machine as panelMachine, PANEL_STATES } from "./panel.machine";
import { machine as feedMachine, noticeFeedStateOf, NOTICE_FEED_STATES } from "./notice-feed.machine";
import { machine as questionMachine, confirmQuestionStateOf, CONFIRM_QUESTION_STATES } from "./confirm-question.machine";
import { machine as viewMachine, pluginPageFaceOf, pluginViewStateOf, PLUGIN_VIEW_STATES } from "./plugin-view.machine";
import { machine as builtinMachine, pluginBuiltinStateOf, PLUGIN_BUILTIN_STATES } from "./plugin-builtin.machine";
import { machine as treeMachine, sandboxTreeStateOf, SANDBOX_TREE_STATES } from "./sandbox-tree.machine";
import { machine as detailMachine, sandboxDetailStateOf, SANDBOX_DETAIL_STATES } from "./sandbox-detail.machine";
import { machine as grantsMachine, sandboxGrantsStateOf, SANDBOX_GRANTS_STATES } from "./sandbox-grants.machine";
import { weightMetaMissingStates } from "../runtime";
import type { WeightMachine } from "../types";

const MACHINES: WeightMachine<string, never>[] = [
  loginMachine,
  outcomeMachine,
  panelMachine,
  feedMachine,
  questionMachine,
  viewMachine,
  builtinMachine,
  treeMachine,
  detailMachine,
  grantsMachine,
] as unknown as WeightMachine<string, never>[];

test("misc books machines: unique ids, declared states, initial, unknown-event rejection", () => {
  const ids = MACHINES.map((machine) => machine.id);
  expect(new Set(ids).size).toBe(ids.length);
  for (const machine of MACHINES) {
    expect(`${machine.id}:nonempty=${machine.states.length > 0}`).toBe(`${machine.id}:nonempty=true`);
    expect(`${machine.id}:initial=${machine.states.includes(machine.initial)}`).toBe(`${machine.id}:initial=true`);
    for (const state of machine.states) {
      const step = machine.transition(state, { type: "no-such-event" } as never);
      expect(`${machine.id}:${state}:error=${step.error}`).toBe(`${machine.id}:${state}:error=unknown-event`);
      expect(machine.states.includes(step.state)).toBe(true);
    }
  }
});

test("misc books manifest: every machine state maps to a PreviewStateId (bidirectional)", () => {
  for (const machine of MACHINES) {
    const meta = domainWeights.find((entry) => entry.id === machine.id);
    expect(`${machine.id}:meta=${Boolean(meta)}`).toBe(`${machine.id}:meta=true`);
    if (!meta) continue;
    expect(weightMetaMissingStates(meta, machine)).toEqual([]);
    expect(Object.keys(meta.states).sort()).toEqual([...machine.states].sort());
    for (const preview of Object.values(meta.states)) {
      expect(["default", "hover", "focus", "disabled", "loading", "empty", "error"].includes(preview)).toBe(true);
    }
  }
});

test("login: facts derive every face in priority order incl. per-form submitting/error", () => {
  const base: LoginFacts = { mode: "http", stage: "required", localEntry: false, submitting: false, error: false };
  const table: Array<[Partial<LoginFacts>, string]> = [
    [{ mode: "checking" }, "checking"],
    [{ stage: "unknown", mode: "http" }, "checking"],
    [{ mode: "offline" }, "offline"],
    [{ submitting: true }, "required-submitting"],
    [{ error: true }, "required-error"],
    [{ stage: "bootstrap" }, "bootstrap"],
    [{ stage: "bootstrap", submitting: true }, "bootstrap-submitting"],
    [{ stage: "bootstrap", error: true }, "bootstrap-error"],
    [{ stage: "must-change" }, "must-change"],
    [{ stage: "must-change", submitting: true }, "must-change-submitting"],
    [{ stage: "must-change", error: true }, "must-change-error"],
    [{ localEntry: true }, "local-entry"],
    [{ localEntry: true, submitting: true }, "local-submitting"],
    [{ localEntry: true, error: true }, "local-error"],
    [{ stage: "ok" }, "idle"],
    [{}, "required"],
  ];
  for (const [patch, expected] of table) {
    expect(`${expected}:${loginStateOf({ ...base, ...patch })}`).toBe(`${expected}:${expected}`);
  }
  // Every declared state maps to a form face (or none for checking/offline/idle).
  for (const state of LOGIN_STATES) {
    const form = loginStateFormOf(state);
    if (state === "checking" || state === "offline" || state === "idle") expect(form).toBeNull();
    else expect(form !== null).toBe(true);
  }
  expect(loginStateFormOf("local-error")).toBe("local");
  expect(loginStateFormOf("required-submitting")).toBe("required");
  expect(loginStateFormOf("bootstrap-error")).toBe("bootstrap");
  expect(loginStateFormOf("must-change-submitting")).toBe("must-change");
  expect(loginMachine.initial).toBe("checking");
  const submit = loginMachine.transition("required", { type: "submit", form: "required" });
  expect(submit.state).toBe("required-submitting");
  expect(submit.effects?.[0]).toEqual({ type: "run-submit", detail: "required" });
  expect(loginMachine.transition("required-submitting", { type: "submit", form: "required" }).error).toBe("already-submitting");
  expect(loginMachine.transition("checking", { type: "submit", form: "required" }).error).toBe("not-ready");
  expect(loginMachine.transition("offline", { type: "submit", form: "required" }).error).toBe("not-ready");
  expect(loginMachine.transition("idle", { type: "submit", form: "required" }).error).toBe("not-ready");
  expect(loginMachine.transition("bootstrap", { type: "submit", form: "required" }).error).toBe("wrong-form");
  expect(loginMachine.transition("local-entry", { type: "submit", form: "local" }).effects?.[0]?.detail).toBe("local");
  expect(loginMachine.transition("local-entry", { type: "submit", form: "local" }).state).toBe("local-submitting");
  // Local mode offers both the passwordless entry and the credential form:
  // the credential form's submit is accepted from every local face, including
  // its own error face (retry after a wrong password), never `wrong-form`.
  expect(loginMachine.transition("local-entry", { type: "submit", form: "required" }).state).toBe("required-submitting");
  expect(loginMachine.transition("local-entry", { type: "submit", form: "required" }).effects?.[0]).toEqual({
    type: "run-submit",
    detail: "required",
  });
  expect(loginMachine.transition("local-error", { type: "submit", form: "required" }).state).toBe("required-submitting");
  expect(loginMachine.transition("local-error", { type: "submit", form: "required" }).error).toBeUndefined();
  expect(loginMachine.transition("local-error", { type: "submit", form: "local" }).state).toBe("local-submitting");
  expect(loginMachine.transition("local-entry", { type: "submit", form: "bootstrap" }).error).toBe("wrong-form");
  expect(loginMachine.transition("bootstrap-error", { type: "submit", form: "bootstrap" }).state).toBe("bootstrap-submitting");
  expect(loginMachine.transition("must-change-error", { type: "submit", form: "must-change" }).state).toBe("must-change-submitting");
  expect([...LOGIN_STATES].sort()).toEqual([
    "bootstrap", "bootstrap-error", "bootstrap-submitting", "checking", "idle",
    "local-entry", "local-error", "local-submitting", "must-change", "must-change-error",
    "must-change-submitting", "offline", "required", "required-error", "required-submitting",
  ]);
});

test("plugin-view page face: probing/missing/webview/webview-error are distinct exclusive faces", () => {
  expect(pluginPageFaceOf("probing")).toBe("loading");
  expect(pluginPageFaceOf("page-missing")).toBe("missing");
  expect(pluginPageFaceOf("page-ready")).toBe("webview");
  expect(pluginPageFaceOf("webview-error")).toBe("webview-error");
  expect(pluginPageFaceOf("inventory")).toBe("none");
  // webview-error is reachable from page-ready through the webview-error event
  // and its facts derivation.
  expect(viewMachine.transition("page-ready", { type: "webview-error" }).state).toBe("webview-error");
  expect(pluginViewStateOf({ openId: "p", hasRoute: false, pageServed: true, probe: "ready", webviewError: true })).toBe("webview-error");
});

test("action-outcome: hidden/ok/failed transitions and clear rejection", () => {
  expect(actionOutcomeStateOf(null)).toBe("hidden");
  expect(actionOutcomeStateOf(true)).toBe("ok");
  expect(actionOutcomeStateOf(false)).toBe("failed");
  expect(outcomeMachine.transition("hidden", { type: "show", ok: true }).state).toBe("ok");
  expect(outcomeMachine.transition("ok", { type: "show", ok: false }).state).toBe("failed");
  expect(outcomeMachine.transition("failed", { type: "clear" }).state).toBe("hidden");
  expect(outcomeMachine.transition("hidden", { type: "clear" }).error).toBe("already-hidden");
  expect([...ACTION_OUTCOME_STATES].sort()).toEqual(["failed", "hidden", "ok"]);
});

test("panel: open/close/facts transitions and rejections", () => {
  expect(panelMachine.transition("closed", { type: "open" }).state).toBe("open");
  expect(panelMachine.transition("open", { type: "open" }).error).toBe("already-open");
  expect(panelMachine.transition("open", { type: "close" }).state).toBe("closed");
  expect(panelMachine.transition("closed", { type: "close" }).error).toBe("already-closed");
  expect(panelMachine.transition("closed", { type: "facts", open: true }).state).toBe("open");
  expect([...PANEL_STATES].sort()).toEqual(["closed", "open"]);
});

test("notice-feed: empty/items facts", () => {
  expect(noticeFeedStateOf({ count: 0 })).toBe("empty");
  expect(noticeFeedStateOf({ count: 1 })).toBe("items");
  expect(feedMachine.transition("empty", { type: "facts", facts: { count: 2 } }).state).toBe("items");
  expect([...NOTICE_FEED_STATES].sort()).toEqual(["empty", "items"]);
});

test("confirm-question: session/generic/closed facts and cancel", () => {
  expect(confirmQuestionStateOf({ hasSession: false, hasGeneric: false })).toBe("closed");
  expect(confirmQuestionStateOf({ hasSession: true, hasGeneric: true })).toBe("session");
  expect(confirmQuestionStateOf({ hasSession: false, hasGeneric: true })).toBe("generic");
  expect(questionMachine.transition("closed", { type: "open-session" }).state).toBe("session");
  expect(questionMachine.transition("closed", { type: "open-generic" }).state).toBe("generic");
  expect(questionMachine.transition("generic", { type: "cancel" }).state).toBe("closed");
  expect(questionMachine.transition("closed", { type: "cancel" }).error).toBe("not-open");
  expect([...CONFIRM_QUESTION_STATES].sort()).toEqual(["closed", "generic", "session"]);
});

test("plugin-view: inventory/route/native/probe/webview faces and transitions", () => {
  const base: { openId: string | null; hasRoute: boolean; pageServed: boolean; probe: "checking" | "ready" | "missing"; webviewError: boolean } = { openId: "p", hasRoute: false, pageServed: true, probe: "checking", webviewError: false };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ openId: null }, "inventory"],
    [{ hasRoute: true }, "route"],
    [{ pageServed: false }, "native"],
    [{ probe: "missing" }, "page-missing"],
    [{ probe: "ready", webviewError: true }, "webview-error"],
    [{ probe: "ready" }, "page-ready"],
    [{}, "probing"],
  ];
  for (const [patch, expected] of table) {
    expect(`${expected}:${pluginViewStateOf({ ...base, ...patch })}`).toBe(`${expected}:${expected}`);
  }
  expect(viewMachine.transition("inventory", { type: "open", id: "p" })).toEqual({
    state: "probing",
    effects: [{ type: "focus-plugin", detail: "p" }],
  });
  expect(viewMachine.transition("inventory", { type: "open", id: "" }).error).toBe("missing-id");
  expect(viewMachine.transition("probing", { type: "open", id: "p" }).error).toBe("already-open");
  expect(viewMachine.transition("probing", { type: "probe-ready" }).state).toBe("page-ready");
  expect(viewMachine.transition("probing", { type: "probe-missing" }).state).toBe("page-missing");
  expect(viewMachine.transition("page-ready", { type: "webview-error" }).state).toBe("webview-error");
  expect(viewMachine.transition("probing", { type: "webview-error" }).error).toBe("not-ready");
  expect(viewMachine.transition("page-ready", { type: "close" })).toEqual({
    state: "inventory",
    effects: [{ type: "reset-probe" }],
  });
  expect(viewMachine.transition("inventory", { type: "close" }).error).toBe("not-open");
  expect([...PLUGIN_VIEW_STATES].sort()).toEqual([
    "inventory", "native", "page-missing", "page-ready", "probing", "route", "webview-error",
  ]);
});

test("plugin-builtin: facts and retry/register effects", () => {
  expect(pluginBuiltinStateOf({ state: "ready" })).toBe("ready");
  expect(builtinMachine.initial).toBe("missing");
  for (const state of PLUGIN_BUILTIN_STATES) {
    expect(builtinMachine.transition(state, { type: "facts", facts: { state } }).state).toBe(state);
  }
  expect(builtinMachine.transition("route-failed", { type: "retry" }).effects).toEqual([{ type: "reload-chunk" }]);
  expect(builtinMachine.transition("registration-failed", { type: "retry" }).effects).toEqual([{ type: "register-builtin" }]);
  expect(builtinMachine.transition("ready", { type: "retry" }).error).toBe("already-ready");
  expect(builtinMachine.transition("missing", { type: "register" }).effects).toEqual([{ type: "register-builtin" }]);
  expect([...PLUGIN_BUILTIN_STATES].sort()).toEqual([
    "missing", "ready", "registration-failed", "route-failed", "unavailable",
  ]);
});

test("sandbox-tree: five states and retry effect", () => {
  const base = { loading: false, notice: null as "permission" | "error" | null, sandboxCount: 1 };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ loading: true }, "loading"],
    [{ notice: "permission" }, "permission"],
    [{ notice: "error" }, "error"],
    [{ sandboxCount: 0 }, "empty"],
    [{}, "ready"],
  ];
  for (const [patch, expected] of table) {
    expect(`${expected}:${sandboxTreeStateOf({ ...base, ...patch })}`).toBe(`${expected}:${expected}`);
  }
  expect(treeMachine.transition("error", { type: "retry" })).toEqual({
    state: "loading",
    effects: [{ type: "reload-sandbox-tree" }],
  });
  expect(treeMachine.transition("ready", { type: "retry" }).error).toBe("not-error");
  expect([...SANDBOX_TREE_STATES].sort()).toEqual(["empty", "error", "loading", "permission", "ready"]);
});

test("sandbox-detail: six states and retry effect", () => {
  const base = { open: true, loading: false, notice: null as "permission" | "error" | "notfound" | null, hasDetail: true };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ open: false }, "closed"],
    [{ loading: true }, "loading"],
    [{ notice: "permission" }, "permission"],
    [{ notice: "error" }, "error"],
    [{ notice: "notfound" }, "notfound"],
    [{ hasDetail: false }, "loading"],
    [{}, "ready"],
  ];
  for (const [patch, expected] of table) {
    expect(`${expected}:${sandboxDetailStateOf({ ...base, ...patch })}`).toBe(`${expected}:${expected}`);
  }
  expect(detailMachine.transition("error", { type: "retry" })).toEqual({
    state: "loading",
    effects: [{ type: "reload-sandbox-detail" }],
  });
  expect(detailMachine.transition("ready", { type: "retry" }).error).toBe("not-error");
  expect([...SANDBOX_DETAIL_STATES].sort()).toEqual(["closed", "error", "loading", "notfound", "permission", "ready"]);
});

test("sandbox-grants: idle/loading/permission/error/empty/ready and retry effect", () => {
  const base = { loaded: true, loading: false, notice: null as "permission" | "error" | null, rowCount: 1 };
  const table: Array<[Partial<typeof base>, string]> = [
    [{ loaded: false }, "idle"],
    [{ loading: true }, "loading"],
    [{ notice: "permission" }, "permission"],
    [{ notice: "error" }, "error"],
    [{ rowCount: 0 }, "empty"],
    [{}, "ready"],
  ];
  for (const [patch, expected] of table) {
    expect(`${expected}:${sandboxGrantsStateOf({ ...base, ...patch })}`).toBe(`${expected}:${expected}`);
  }
  expect(grantsMachine.transition("error", { type: "retry" })).toEqual({
    state: "loading",
    effects: [{ type: "reload-sandbox-grants" }],
  });
  expect(grantsMachine.transition("ready", { type: "retry" }).error).toBe("not-error");
  expect([...SANDBOX_GRANTS_STATES].sort()).toEqual(["empty", "error", "idle", "loading", "permission", "ready"]);
});
