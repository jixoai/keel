// SettingsAboutMachine — the 关于 card's build/online/host-info states
// (issue #717). Pure: `import type` only.
//
// States:
//   loading       the `keel.info` host call has not answered yet
//   online        host info landed and reports the process online
//   offline       host info landed and reports the process offline
//   unknown-online host info landed without an online fact
//   no-host       the host does not answer `keel.info` (TUI / dev) — the
//                 version/build still come from the bundle facts
//   build-missing the page carries no injected toolchain fact (the honest
//                 "not injected" banner, never a hidden placeholder)
//   error         the host call failed; version/build facts stay readable
import type { WeightEffect, WeightMachine, WeightStep } from "../types";

export type AboutState =
  | "loading"
  | "online"
  | "offline"
  | "unknown-online"
  | "no-host"
  | "build-missing"
  | "error";

export interface AboutFacts {
  readonly loaded: boolean;
  readonly hostAvailable: boolean;
  readonly hostError: boolean;
  readonly online: boolean | undefined;
  /** Whether the bundle carries the injected nsh toolchain fact. */
  readonly nshVersionPresent: boolean;
}

export type AboutEvent = { readonly type: "facts"; readonly facts: AboutFacts } | { readonly type: "load" } | { readonly type: "retry" };

export type AboutEffect = "reload-about";

const accepted = (state: AboutState): WeightStep<AboutState> => ({ state });
const rejected = (state: AboutState, error: string): WeightStep<AboutState> => ({ state, error });

/** Derive the About state from the card's facts (one pure rule). */
export function resolveAboutState(facts: AboutFacts): AboutState {
  if (facts.hostError) return "error";
  if (!facts.loaded) {
    if (facts.hostAvailable) return "loading";
    return facts.nshVersionPresent ? "no-host" : "build-missing";
  }
  if (!facts.nshVersionPresent) return "build-missing";
  if (!facts.hostAvailable) return "no-host";
  if (facts.online === undefined) return "unknown-online";
  return facts.online ? "online" : "offline";
}

export const machine: WeightMachine<AboutState, AboutEvent> = {
  id: "settings.about",
  initial: "loading",
  states: ["loading", "online", "offline", "unknown-online", "no-host", "build-missing", "error"],
  transition(state, event) {
    switch (event.type) {
      case "facts":
        return accepted(resolveAboutState(event.facts));
      case "load":
        return { state, effects: [{ type: "reload-about" }] as readonly WeightEffect<AboutEffect>[] };
      case "retry":
        if (state !== "error") return rejected(state, "not-error");
        return { state: "loading", effects: [{ type: "reload-about" }] as readonly WeightEffect<AboutEffect>[] };
      default:
        return rejected(state, "unknown-event");
    }
  },
};
