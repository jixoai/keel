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

type RowInteractionController = ReturnType<typeof createDerivedWeightController<RowInteractionState, Parameters<typeof rowInteractionMachine.transition>[1]>>;
const rowControllers = new Map<string, RowInteractionController>();
/** Per-row interaction controller (one per row key): state derives from the
 * view seam's row facts, and each row event updates those facts through the
 * port. */
export function rowInteractionController(key: string): RowInteractionController {
  let controller = rowControllers.get(key);
  if (!controller) {
    controller = createDerivedWeightController(rowInteractionMachine, () => rowInteractionStateOf(rowInteractionFactOf(key)), {
      "set-row-fact": (effect) => applyRowInteractionEffect(key, String(effect.detail ?? "")),
    });
    rowControllers.set(key, controller);
  }
  return controller;
}

type ProjectBotGroupController = ReturnType<typeof createDerivedWeightController<ProjectBotGroupState, Parameters<typeof projectBotGroupMachine.transition>[1]>>;
const groupControllers = new Map<string, ProjectBotGroupController>();
/** Per Project × Bot group controller: state derives from the view seam's
 * group facts; toggle/located events update those facts through the port. */
export function projectBotGroupController(key: string): ProjectBotGroupController {
  let controller = groupControllers.get(key);
  if (!controller) {
    controller = createDerivedWeightController(projectBotGroupMachine, () => projectBotGroupStateOf(projectGroupFactOf(key)), {
      "toggle-group": () => toggleProjectGroupFact(key),
      "set-located": (effect) => syncProjectGroupLocated(key, String(effect.detail ?? "") === "1"),
    });
    groupControllers.set(key, controller);
  }
  return controller;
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

/** The draft page's abandon-confirm dialog flag (WorkDraftPanelMachine's
 * `abandon-confirm` state is derived from it). */
export const draftAbandonOpen = signal(false);

/** The New Project sheet's in-flight flag (the store keeps open/error/source). */
export const projectCreateSubmitting = signal(false);

/** Per-row hover / focus / menu facts keyed by row key (SessionWorkRow,
 * RosterEntry, project header rows). The RowInteractionMachine derives the
 * row's phase from these facts. */
export type RowInteractionFact = RowInteractionFacts;
export const rowInteractionFacts = signal<Record<string, RowInteractionFact>>({});
export const rowInteractionFactOf = (key: string): RowInteractionFact => rowInteractionFacts()[key] ?? { hovered: false, focused: false, menuOpen: false };
const setRowInteractionFact = (key: string, patch: Partial<RowInteractionFact>): void => {
  const current = rowInteractionFactOf(key);
  rowInteractionFacts.update((map) => ({ ...map, [key]: { ...current, ...patch } }));
};
export const rowHoverEnter = (key: string): void => setRowInteractionFact(key, { hovered: true });
export const rowHoverLeave = (key: string): void => setRowInteractionFact(key, { hovered: false });
export const rowFocusIn = (key: string): void => setRowInteractionFact(key, { focused: true });
export const rowFocusOut = (key: string): void => setRowInteractionFact(key, { focused: false });
export const rowMenuOpen = (key: string): void => setRowInteractionFact(key, { menuOpen: true });
export const rowMenuClose = (key: string): void => setRowInteractionFact(key, { menuOpen: false });
/** Apply the RowInteractionMachine's pure `set-row-fact` effect detail
 * (`hovered:1`, `focused:0`, `menuOpen:1`, `reset`). */
export const applyRowInteractionEffect = (key: string, detail: string): void => {
  const [field, raw] = detail.split(":");
  const value = raw === "1";
  if (field === "hovered" || field === "focused" || field === "menuOpen") setRowInteractionFact(key, { [field]: value });
};

/** Per Project × Bot group facts (expanded / manuallyCollapsed / located). */
export type ProjectGroupFact = ProjectBotGroupFacts;
export const projectGroupFacts = signal<Record<string, ProjectGroupFact>>({});
export const projectGroupFactOf = (key: string): ProjectGroupFact => projectGroupFacts()[key] ?? { expanded: false, manuallyCollapsed: false, located: false };
export const toggleProjectGroupFact = (key: string): void => {
  const current = projectGroupFactOf(key);
  const showing = current.expanded || (!current.manuallyCollapsed && current.located);
  projectGroupFacts.update((map) => ({
    ...map,
    [key]: showing
      ? { ...current, expanded: false, manuallyCollapsed: true }
      : { ...current, expanded: true, manuallyCollapsed: false },
  }));
};
export const syncProjectGroupLocated = (key: string, located: boolean): void => {
  const current = projectGroupFactOf(key);
  if (current.located === located) return;
  projectGroupFacts.update((map) => ({
    ...map,
    [key]: { ...current, located, manuallyCollapsed: located ? false : current.manuallyCollapsed },
  }));
};
