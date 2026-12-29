// SettingsStorageMachine — the 存储 section's states (issue #717).
// Pure: `import type` only.
import type { WeightMachine } from "../types";

export type StorageState =
  | "loading"
  | "error"
  | "not-wired"
  | "permission"
  | "readonly"
  | "ready";

export interface StorageFacts {
  readonly started: boolean;
  readonly loading: boolean;
  readonly mountsLoaded: boolean;
  readonly failureKind: string | null;
  readonly writable: boolean;
}

export type StorageEvent = { readonly type: "facts"; readonly facts: StorageFacts } | { readonly type: "retry" };

export function resolveStorageState(facts: StorageFacts): StorageState {
  if (!facts.started || (facts.loading && !facts.mountsLoaded)) return "loading";
  if (facts.failureKind === "permission") return "permission";
  if (facts.failureKind) return facts.failureKind === "not-wired" ? "not-wired" : "error";
  if (!facts.mountsLoaded) return "not-wired";
  return facts.writable ? "ready" : "readonly";
}

export const machine: WeightMachine<StorageState, StorageEvent> = {
  id: "settings.storage",
  initial: "loading",
  states: ["loading", "error", "not-wired", "permission", "readonly", "ready"],
  transition(state, event) {
    if (event.type === "facts") return { state: resolveStorageState(event.facts) };
    if (event.type === "retry") return { state: "loading", effects: [{ type: "reload-storage" }] };
    return { state, error: "unknown-event" };
  },
};
