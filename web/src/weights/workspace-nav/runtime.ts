// Workspace-nav domain runtime seam (issue #717, keel-ui-composition).
//
// The doctrine runtime (`../runtime`) owns `createWeightController`; this
// domain module is the sanctioned seam for view *values that are not machine
// states* (measured widths, the picked roster employee + paging limits, the
// legacy SessionList search text/refresh flag, per-row hover/focus/menu facts
// and per-group expand facts, and the view-seam flags that feed the machines'
// facts). Keeping them here (like the board/settings/chat domain runtimes)
// lets every screen/Weight component hold no local `signal` and lets no
// screen evade the `bare-signal` scan by hiding state in `web/src/data/`.
// The machine states themselves stay in each `./<name>.machine.ts` and are
// read through `controller.state()`.
import { signal } from "nsh";
import type { WeightEffect, WeightMachine, WeightPort, WeightStep } from "../types";
import { runWeightEffects, stepWeight } from "../runtime";
import { machine as rowInteractionMachine, rowInteractionStateOf, type RowInteractionFacts, type RowInteractionState } from "./row-interaction.machine";
import { machine as projectBotGroupMachine, projectBotGroupStateOf, type ProjectBotGroupFacts, type ProjectBotGroupState } from "./project-bot-group.machine";

export { createWeightController, foldWeight, runWeightEffects, stepWeight } from "../runtime";

/** A controller whose state is derived from real facts. `read()` returns the
 * state derived from live facts; `dispatch` runs the pure transition from that
 * state, records the rejection code and hands effects to the injected port.
 * Screens read `controller.state()` for rendering, so the machine stays the
 * single render authority (same seam as the settings/board/chat domains). */
export function createDerivedWeightController<State extends string, Event>(
  machine: WeightMachine<State, Event>,
  read: () => State,
  port?: WeightPort,
): {
  readonly state: () => State;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Event) => WeightStep<State>;
} {
  let lastError: string | undefined;
  const dispatch = (event: Event): WeightStep<State> => {
    const step = stepWeight(machine, read(), event);
    lastError = step.error;
    runWeightEffects(step.effects, port);
    return step;
  };
  return { state: read, error: () => lastError, dispatch };
}

export type { WeightEffect, WeightMachine, WeightPort, WeightStep };

/** Per-row interaction controller (one fresh instance per mounted row): its
 * facts live in a local signal inside the controller, so an unmounted row
 * drops its hover/focus/menu facts instead of leaking them to a remount. */
export function createRowInteractionController(): {
  readonly state: () => RowInteractionState;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Parameters<typeof rowInteractionMachine.transition>[1]) => WeightStep<RowInteractionState>;
  readonly facts: () => RowInteractionFacts;
} {
  const facts = signal<RowInteractionFacts>({ hovered: false, focused: false, menuOpen: false });
  const controller = createDerivedWeightController(rowInteractionMachine, () => rowInteractionStateOf(facts()), {
    "set-row-fact": (effect) => {
      const detail = String(effect.detail ?? "");
      const [field, raw] = detail.split(":");
      const value = raw === "1";
      facts.update((current) => ({
        ...current,
        ...(field === "hovered" ? { hovered: value } : field === "focused" ? { focused: value } : field === "menuOpen" ? { menuOpen: value } : {}),
      }));
    },
  });
  return { state: controller.state, error: controller.error, dispatch: controller.dispatch, facts: () => facts() };
}

/** Per Project × Bot group controller (one fresh instance per mounted group):
 * its facts live in the controller, so an unmounted group drops its expand /
 * located facts instead of leaking them to a remount. */
export function createProjectBotGroupController(): {
  readonly state: () => ProjectBotGroupState;
  readonly error: () => string | undefined;
  readonly dispatch: (event: Parameters<typeof projectBotGroupMachine.transition>[1]) => WeightStep<ProjectBotGroupState>;
  readonly facts: () => ProjectBotGroupFacts;
} {
  const facts = signal<ProjectBotGroupFacts>({ expanded: false, manuallyCollapsed: false, located: false });
  const controller = createDerivedWeightController(projectBotGroupMachine, () => projectBotGroupStateOf(facts()), {
    "toggle-group": () => {
      const current = facts();
      const showing = current.expanded || (!current.manuallyCollapsed && current.located);
      facts.set(showing
        ? { ...current, expanded: false, manuallyCollapsed: true }
        : { ...current, expanded: true, manuallyCollapsed: false });
    },
    "set-located": (effect) => {
      const located = String(effect.detail ?? "") === "1";
      const current = facts();
      if (current.located === located) return;
      facts.set({ ...current, located, manuallyCollapsed: located ? false : current.manuallyCollapsed });
    },
  });
  return { state: controller.state, error: controller.error, dispatch: controller.dispatch, facts: () => facts() };
}

/** Sessions shown per expanded employee before 加载更多 (+5 each press). */
export const ROSTER_PAGE = 5;

/** The bounded teams-pending grace flag (set by the roster timer). */
export const teamsSlowFlag = signal(false);

/** The Project whose Sandbox sheet is open (id, null = closed). */
export const workSandboxProjectId = signal<string | null>(null);

/** The one expanded employee in the roster (null = none). */
export const rosterExpandedBotId = signal<string | null>(null);
/** Per-employee Session page limits. */
export const rosterLimits = signal<Record<string, number>>({});
export const rosterLimitOf = (botId: string): number => rosterLimits()[botId] ?? ROSTER_PAGE;
export const toggleRosterExpanded = (botId: string): void => {
  const next = rosterExpandedBotId() === botId ? null : botId;
  rosterExpandedBotId.set(next);
  if (next) rosterLimits.update((map) => ({ ...map, [next]: map[next] ?? ROSTER_PAGE }));
};
export const expandRoster = (botId: string): void => {
  rosterExpandedBotId.set(botId);
  rosterLimits.update((map) => ({ ...map, [botId]: map[botId] ?? ROSTER_PAGE }));
};
export const loadMoreRoster = (botId: string): void => {
  rosterLimits.update((map) => ({ ...map, [botId]: (map[botId] ?? ROSTER_PAGE) + ROSTER_PAGE }));
};

/** The legacy standalone SessionList's search box and refresh flag. */
export const sessionListQuery = signal("");
export const sessionListSource = signal<"all" | "mine" | "shared">("all");
export const sessionListRefreshing = signal(false);

/** A fresh mount-local flag for the draft page's abandon-confirm dialog (the
 * base signal was component-local; per-mount keeps a closed dialog from
 * surviving an unmount or account switch). */
export const createDraftAbandonState = () => signal(false);

/** The New Project sheet's in-flight flag (the store keeps open/error/source). */
export const projectCreateSubmitting = signal(false);

export type { ProjectBotGroupFacts, RowInteractionFacts };
