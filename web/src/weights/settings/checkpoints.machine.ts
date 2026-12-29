// SettingsCheckpointsMachine — the 检查点 section's states (issue #717,
// issue #145). Pure: `import type` only.
import type { WeightMachine } from "../types";

export type CheckpointsState =
  | "permission-read"
  | "permission-write"
  | "loading"
  | "empty"
  | "error"
  | "saving"
  | "ready";

export interface CheckpointsFacts {
  readonly canRead: boolean;
  readonly canWrite: boolean;
  readonly sessionCount: number;
  readonly loading: boolean;
  readonly error: boolean;
  readonly viewLoaded: boolean;
  readonly saving: boolean;
}

export type CheckpointsEvent = { readonly type: "facts"; readonly facts: CheckpointsFacts } | { readonly type: "retry" };

export function resolveCheckpointsState(facts: CheckpointsFacts): CheckpointsState {
  if (!facts.canRead) return "permission-read";
  if (facts.saving) return "saving";
  if (facts.loading && !facts.viewLoaded) return "loading";
  if (facts.error && !facts.viewLoaded) return "error";
  if (facts.sessionCount === 0 && !facts.loading) return "empty";
  if (!facts.canWrite) return "permission-write";
  if (!facts.viewLoaded) return "loading";
  return "ready";
}

export const machine: WeightMachine<CheckpointsState, CheckpointsEvent> = {
  id: "settings.checkpoints",
  initial: "loading",
  states: ["permission-read", "permission-write", "loading", "empty", "error", "saving", "ready"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolveCheckpointsState(event.facts) };
    if (event.type === "retry") return { state: "loading", effects: [{ type: "reload-checkpoints" }] };
    return { state, error: "unknown-event" };
  },
};
