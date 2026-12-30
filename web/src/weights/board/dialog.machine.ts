// Board task dialog state machine (issue #717, Keel-Weight).
// Pure module (`import type` only).
//
// One open task dialog at a time (complete/fail/block/unblock/reopen/assign/
// needs/cancel/release/access/shortcuts). Each dialog's own faces: open /
// submitting / submit-error, plus the moves-unavailable rejection (the server
// does not offer that move: the dialog flashes and closes).
import type { WeightEffect, WeightMachine } from "../types";

export const BOARD_DIALOG_STATES = [
  "closed",
  "complete",
  "fail",
  "block",
  "unblock",
  "reopen",
  "assign",
  "needs",
  "cancel",
  "release",
  "access",
  "shortcuts",
  "submitting",
  "submit-error",
  "unavailable",
] as const;
export type BoardDialogState = (typeof BOARD_DIALOG_STATES)[number];

export type BoardDialogKind =
  | "complete"
  | "fail"
  | "block"
  | "unblock"
  | "reopen"
  | "assign"
  | "needs"
  | "cancel"
  | "release"
  | "access"
  | "shortcuts";

const DIALOG_KINDS: readonly BoardDialogKind[] = [
  "complete",
  "fail",
  "block",
  "unblock",
  "reopen",
  "assign",
  "needs",
  "cancel",
  "release",
  "access",
  "shortcuts",
];

export interface BoardDialogFacts {
  readonly kind: BoardDialogKind | null;
  readonly inFlight: boolean;
  readonly failed: boolean;
  /** The dialog's submit requires a move the server no longer offers. */
  readonly unavailable: boolean;
}

export function boardDialogStateOf(facts: BoardDialogFacts): BoardDialogState {
  if (!facts.kind) return "closed";
  if (facts.inFlight) return "submitting";
  if (facts.unavailable) return "unavailable";
  if (facts.failed) return "submit-error";
  return facts.kind;
}

export type BoardDialogEvent =
  | { readonly type: "facts"; readonly facts: BoardDialogFacts }
  | { readonly type: "open"; readonly kind: BoardDialogKind; readonly taskId?: string }
  | { readonly type: "close" }
  | { readonly type: "submit" }
  | { readonly type: "submitted" }
  | { readonly type: "failed" }
  | { readonly type: "unavailable" }
  | { readonly type: "reset" };

export type BoardDialogEffectType = "open" | "close" | "submit" | "flash-unavailable";

const accepted = (state: BoardDialogState, effects?: readonly WeightEffect<BoardDialogEffectType>[]): WeightStepEffect =>
  effects && effects.length > 0 ? { state, effects } : { state };

type WeightStepEffect = ReturnType<WeightMachine<BoardDialogState, BoardDialogEvent>["transition"]>;

const rejected = (state: BoardDialogState, error: string): WeightStepEffect => ({ state, error });

const isKind = (value: string): value is BoardDialogKind => (DIALOG_KINDS as readonly string[]).includes(value);

export const machine: WeightMachine<BoardDialogState, BoardDialogEvent> = {
  id: "board.dialog",
  initial: "closed",
  states: BOARD_DIALOG_STATES,
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(boardDialogStateOf(event.facts));
      case "open":
        if (!isKind(event.kind)) return rejected(state, "unknown-kind");
        if (state === "submitting") return rejected(state, "busy");
        return accepted(event.kind, [{ type: "open", detail: `${event.kind}:${event.taskId ?? ""}` }]);
      case "close":
        if (state === "closed") return rejected(state, "already-closed");
        if (state === "submitting") return rejected(state, "busy");
        return accepted("closed", [{ type: "close" }]);
      case "submit":
        if (state === "closed") return rejected(state, "closed");
        if (state === "submitting") return rejected(state, "already-submitting");
        if (state === "shortcuts" || state === "access") return rejected(state, "read-only-dialog");
        return accepted("submitting", [{ type: "submit", detail: state }]);
      case "submitted":
        if (state !== "submitting") return rejected(state, "not-submitting");
        return accepted("closed", [{ type: "close" }]);
      case "failed":
        if (state !== "submitting") return rejected(state, "not-submitting");
        return accepted("submit-error");
      case "unavailable":
        if (state === "closed") return rejected(state, "closed");
        return accepted("unavailable", [{ type: "flash-unavailable" }]);
      case "reset":
        return accepted("closed", state === "closed" ? undefined : [{ type: "close" }]);
      default:
        return rejected(state, "unknown-event");
    }
  },
};
