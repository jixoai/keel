// Table-driven tests for the example Weight: every state/event pair is pinned,
// accepted transitions emit their effects, rejected transitions stay in state
// with an explicit code, the metadata maps every declared state to a preview
// state, and the runtime forwards effects to the injected port.
import { expect, test } from "nsh/test";
import { machine, type StatusCardEvent, type StatusCardState } from "./status-card.machine";
import { domainWeights } from "./manifest";
import { createWeightController, foldWeight, runWeightEffects, weightMetaMissingStates } from "../runtime";
import { PREVIEW_STATES } from "../../ui/solid-glass";
import type { WeightEffect } from "../types";

type Row = [StatusCardState, StatusCardEvent["type"], StatusCardState, string | undefined, string | undefined];

const TABLE: Row[] = [
  ["ready", "submit", "submitting", "submit-request", undefined],
  ["ready", "succeed", "ready", undefined, "not-submitting"],
  ["ready", "fail", "ready", undefined, "not-submitting"],
  ["ready", "reset", "ready", undefined, undefined],
  ["ready", "disable", "disabled", "disable-card", undefined],
  ["ready", "enable", "ready", undefined, "not-disabled"],
  ["disabled", "submit", "disabled", undefined, "disabled"],
  ["disabled", "reset", "disabled", undefined, "disabled"],
  ["disabled", "disable", "disabled", undefined, "already-disabled"],
  ["disabled", "enable", "ready", "enable-card", undefined],
  ["submitting", "submit", "submitting", undefined, "already-submitting"],
  ["submitting", "succeed", "confirmed", "announce-confirmed", undefined],
  ["submitting", "fail", "failed", "report-failure", undefined],
  ["submitting", "reset", "submitting", undefined, "busy"],
  ["submitting", "disable", "submitting", undefined, "busy"],
  ["submitting", "enable", "submitting", undefined, "not-disabled"],
  ["confirmed", "submit", "confirmed", undefined, "already-confirmed"],
  ["confirmed", "succeed", "confirmed", undefined, "not-submitting"],
  ["confirmed", "fail", "confirmed", undefined, "not-submitting"],
  ["confirmed", "reset", "ready", "clear-result", undefined],
  ["confirmed", "disable", "disabled", "disable-card", undefined],
  ["confirmed", "enable", "confirmed", undefined, "not-disabled"],
  ["failed", "submit", "submitting", "submit-request", undefined],
  ["failed", "succeed", "failed", undefined, "not-submitting"],
  ["failed", "fail", "failed", undefined, "not-submitting"],
  ["failed", "reset", "ready", "clear-result", undefined],
  ["failed", "disable", "disabled", "disable-card", undefined],
  ["failed", "enable", "failed", undefined, "not-disabled"],
];

test("status-card machine: every state/event pair matches the transition table", () => {
  expect(machine.states.length).toBe(5);
  expect(machine.initial).toBe("ready");
  for (const [state, event, next, effect, error] of TABLE) {
    const step = machine.transition(state, { type: event } as StatusCardEvent);
    expect(step.state).toBe(next);
    expect(step.effects?.[0]?.type).toBe(effect);
    if (error === undefined) expect(step.error).toBeUndefined();
    else expect(step.error).toBe(error);
  }
});

test("status-card machine: every state is reachable from initial and foldWeight records rejections", () => {
  const reachable = new Set<StatusCardState>([machine.initial]);
  const walk = (state: StatusCardState) => {
    for (const event of ["submit", "succeed", "fail", "reset", "disable", "enable"] as const) {
      const next = machine.transition(state, { type: event }).state;
      if (!reachable.has(next)) {
        reachable.add(next);
        walk(next);
      }
    }
  };
  walk(machine.initial);
  expect([...reachable].sort()).toEqual([...machine.states].sort());

  const folded = foldWeight(machine, [
    { type: "submit" },
    { type: "fail" },
    { type: "submit" },
    { type: "succeed" },
    { type: "reset" },
  ]);
  expect(folded.state).toBe("ready");
  expect(folded.rejected.length).toBe(0);
  const denied = foldWeight(machine, [{ type: "submit" }, { type: "submit" }]);
  expect(denied.state).toBe("submitting");
  expect(denied.rejected.length).toBe(1);
  expect(denied.rejected[0].error).toBe("already-submitting");
});

test("status-card meta: states non-empty, every machine state mapped to a PreviewStateId", () => {
  const meta = domainWeights.find((entry) => entry.id === "example.status-card");
  expect(meta).toBeDefined();
  if (!meta) return;
  expect(Object.keys(meta.states).length > 0).toBe(true);
  expect(weightMetaMissingStates(meta, machine)).toEqual([]);
  for (const preview of Object.values(meta.states)) {
    expect((PREVIEW_STATES as readonly string[]).includes(preview)).toBe(true);
  }
  expect(meta.domain).toBe("example");
  expect(meta.machine).toBe("./status-card.machine");
});

test("runtime: controller starts at initial, dispatches, exposes the last error, and forwards effects to the port", () => {
  const seen: WeightEffect[] = [];
  const controller = createWeightController(machine, {
    "submit-request": (effect) => seen.push(effect),
    "report-failure": (effect) => seen.push(effect),
    "disable-card": (effect) => seen.push(effect),
    "enable-card": (effect) => seen.push(effect),
  });
  expect(controller.state()).toBe("ready");
  controller.dispatch({ type: "disable" });
  expect(controller.state()).toBe("disabled");
  expect(controller.error()).toBeUndefined();
  controller.dispatch({ type: "disable" });
  expect(controller.error()).toBe("already-disabled");
  controller.dispatch({ type: "enable" });
  expect(controller.state()).toBe("ready");
  const step = controller.dispatch({ type: "submit" });
  expect(step.state).toBe("submitting");
  expect(controller.state()).toBe("submitting");
  expect(controller.error()).toBeUndefined();
  controller.dispatch({ type: "fail" });
  expect(controller.state()).toBe("failed");
  expect(seen.map((effect) => effect.type)).toEqual([
    "disable-card",
    "enable-card",
    "submit-request",
    "report-failure",
  ]);
});

test("runtime: an effect with no handler is reported as unhandled instead of swallowed", () => {
  const unhandled = runWeightEffects([{ type: "submit-request" }, { type: "missing-seam" }], {});
  expect(unhandled).toEqual(["submit-request", "missing-seam"]);
  const handled = runWeightEffects([{ type: "submit-request" }], { "submit-request": () => {} });
  expect(handled).toEqual([]);
});
