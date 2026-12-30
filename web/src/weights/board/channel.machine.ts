// Board channel management sheets state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// The channel sheets: the list sheet (loading / ready / empty / error /
// permission / stale), the create-channel sheet, the rename sheet and the
// owners sheet, each with its own open/busy/error face.
import type { WeightEffect, WeightMachine } from "../types";

export const BOARD_CHANNEL_STATES = [
  "closed",
  "manage-loading",
  "manage-ready",
  "manage-empty",
  "manage-error",
  "manage-permission",
  "manage-stale",
  "create-open",
  "create-submitting",
  "create-error",
  "rename-open",
  "rename-submitting",
  "rename-error",
  "owners-open",
] as const;
export type BoardChannelState = (typeof BOARD_CHANNEL_STATES)[number];

export type BoardSectionPhase = "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";

export interface BoardChannelFacts {
  readonly manageOpen: boolean;
  readonly managePhase: BoardSectionPhase;
  readonly rowCount: number;
  readonly manageError: boolean;
  readonly createOpen: boolean;
  readonly createBusy: boolean;
  readonly createError: boolean;
  readonly renamePath: string | null;
  readonly renameBusy: boolean;
  readonly renameError: boolean;
  readonly ownersPath: string | null;
}

/** Derive the channel sheets' state. At most one sheet is open at a time. */
export function boardChannelStateOf(facts: BoardChannelFacts): BoardChannelState {
  if (facts.renamePath !== null) {
    if (facts.renameBusy) return "rename-submitting";
    if (facts.renameError) return "rename-error";
    return "rename-open";
  }
  if (facts.ownersPath !== null) return "owners-open";
  if (facts.createOpen) {
    if (facts.createBusy) return "create-submitting";
    if (facts.createError) return "create-error";
    return "create-open";
  }
  if (!facts.manageOpen) return "closed";
  if (facts.managePhase === "permission") return "manage-permission";
  if (facts.managePhase === "loading" && facts.rowCount === 0) return "manage-loading";
  if (facts.managePhase === "error" && facts.rowCount === 0) return "manage-error";
  if (facts.managePhase === "empty" && facts.rowCount === 0) return "manage-empty";
  if (facts.manageError) return "manage-stale";
  return "manage-ready";
}

export type BoardChannelEvent =
  | { readonly type: "facts"; readonly facts: BoardChannelFacts }
  | { readonly type: "open-manage" }
  | { readonly type: "close" }
  | { readonly type: "open-create" }
  | { readonly type: "open-rename"; readonly path: string }
  | { readonly type: "open-owners"; readonly path: string }
  | { readonly type: "submit-create" }
  | { readonly type: "submit-rename" }
  | { readonly type: "done" }
  | { readonly type: "failed" };

export type BoardChannelEffectType = "close" | "create" | "rename" | "switch-channel";

const accepted = (state: BoardChannelState, effects?: readonly WeightEffect<BoardChannelEffectType>[]): BoardChannelStep =>
  effects && effects.length > 0 ? { state, effects } : { state };
type BoardChannelStep = { readonly state: BoardChannelState; readonly effects?: readonly WeightEffect<BoardChannelEffectType>[]; readonly error?: string };
const rejected = (state: BoardChannelState, error: string): BoardChannelStep => ({ state, error });

export const machine: WeightMachine<BoardChannelState, BoardChannelEvent> = {
  id: "board.channel",
  initial: "closed",
  states: BOARD_CHANNEL_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardChannelStateOf(event.facts));
      case "open-manage":
        if (state !== "closed") return rejected(state, "sheet-open");
        return accepted("manage-loading");
      case "open-create":
        if (state !== "closed" && !state.startsWith("manage")) return rejected(state, "sheet-open");
        return accepted("create-open", [{ type: "close" }]);
      case "open-rename":
        if (state !== "manage-ready" && state !== "manage-stale" && state !== "manage-empty") return rejected(state, "manage-not-ready");
        if (!event.path.trim()) return rejected(state, "empty-path");
        return accepted("rename-open");
      case "open-owners":
        if (state !== "manage-ready" && state !== "manage-stale" && state !== "manage-empty") return rejected(state, "manage-not-ready");
        if (!event.path.trim()) return rejected(state, "empty-path");
        return accepted("owners-open");
      case "submit-create":
        if (state !== "create-open" && state !== "create-error") return rejected(state, "not-creating");
        return accepted("create-submitting", [{ type: "create" }]);
      case "submit-rename":
        if (state !== "rename-open" && state !== "rename-error") return rejected(state, "not-renaming");
        return accepted("rename-submitting", [{ type: "rename" }]);
      case "done":
        if (state === "create-submitting") return accepted("manage-ready", [{ type: "close" }]);
        if (state === "rename-submitting") return accepted("manage-ready", [{ type: "close" }]);
        return accepted(state);
      case "failed":
        if (state === "create-submitting") return accepted("create-error");
        if (state === "rename-submitting") return accepted("rename-error");
        return rejected(state, "not-submitting");
      case "close":
        if (state === "closed") return rejected(state, "already-closed");
        if (state === "create-submitting" || state === "rename-submitting") return rejected(state, "busy");
        return accepted("closed", [{ type: "close" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
