// SettingsFrameMachine — the settings frame's responsive/navigation layout
// state (issue #717, change keel-ui-composition). Pure: `import type` only.
//
// States:
//   docked      wide (>=1280) settings home: the nav tree column beside the
//               reading column.
//   home        narrow settings home: the inline single-column tree.
//   section     a section page open (docked at wide, inline at narrow).
//   sheet-open  a narrow section page with the navigation drawer open.
//
// Facts are the single sync event (`facts`): viewport width, whether a section
// is open, and whether the drawer asked to be open. UI actions (`section/select`,
// `home/select`, `sheet/open`, `sheet/close`) move the state and emit effects
// through the injected port.
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type FrameState = "docked" | "home" | "section" | "sheet-open";

export interface FrameFacts {
  readonly viewportWidth: number;
  readonly hasSection: boolean;
  readonly sheetOpen: boolean;
}

export type FrameEvent =
  | ({ readonly type: "facts" } & FrameFacts)
  | { readonly type: "section/select" }
  | { readonly type: "home/select" }
  | { readonly type: "sheet/open" }
  | { readonly type: "sheet/close" };

export type FrameEffect = "open-sheet" | "close-sheet";

/** The kit's wide breakpoint (`PANE_BREAKPOINT_WIDE_PX`): the tree docks at or
 * above it (settings-frame `settingsNavDocked`). Kept as a pure constant so
 * the machine module has no value import. */
const WIDE_VIEWPORT_PX = 1280;

const accepted = (state: FrameState, effects?: readonly WeightEffect<FrameEffect>[]): WeightStep<FrameState> =>
  effects ? { state, effects } : { state };
const rejected = (state: FrameState, error: string): WeightStep<FrameState> => ({ state, error });

/** Resolve the frame state from layout facts. Pure so the component and the
 * preview host derive the same state without duplicating the rule. */
export function resolveFrameState(facts: FrameFacts): FrameState {
  if (facts.viewportWidth >= WIDE_VIEWPORT_PX) return facts.hasSection ? "section" : "docked";
  if (!facts.hasSection) return "home";
  return facts.sheetOpen ? "sheet-open" : "section";
}

export const machine: WeightMachine<FrameState, FrameEvent> = {
  id: "settings.frame",
  initial: "home",
  states: ["docked", "home", "section", "sheet-open"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(resolveFrameState(event));
      case "section/select":
        return state === "sheet-open"
          ? accepted("section", [{ type: "close-sheet" }])
          : accepted("section");
      case "home/select":
        return accepted("home");
      case "sheet/open":
        if (state === "section") return accepted("sheet-open", [{ type: "open-sheet" }]);
        if (state === "sheet-open") return rejected(state, "already-open");
        return rejected(state, "not-section");
      case "sheet/close":
        if (state === "sheet-open") return accepted("section", [{ type: "close-sheet" }]);
        return rejected(state, "not-open");
      default:
        return rejected(state, "unknown-event");
    }
  },
};
