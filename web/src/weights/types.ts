// Keel Weight — the composition contract for every composite UI component
// (change keel-ui-composition, issue #717; Owner 2026-12-29).
//
// Grammar (Owner 原文):
//   Keel-Weight       = NSH-Solid-Glass-Component + NSH-Solid-Glass-Component|Keel-Weight
//   Keel-Page-Content = Keel-Weight + Keel-Weight|NSH-Solid-Glass-Component
//
// A Keel-Weight is a composite component with ONE pure state machine: an
// enumerable state set, events, deterministic transitions and pure effects
// that run through an injectable port. The component consumes only the state
// and dispatches events; it holds no parallel ad-hoc flags. The machine module
// imports nothing from the UI (no `nsh`, no kit, no store) — `runtime.ts` owns
// the signal-backed controller and the effect handoff.
//
// `docs/UI-COMPOSITION.md` is the prose contract; `scripts/ui-composition-lint.mjs`
// is the executable gate.
import type { PreviewStateId } from "../ui/solid-glass";

/** A state name a Weight machine declares. Each machine narrows this union. */
export type WeightStateId = string;

/** One effect emitted by a transition: pure data. The machine never performs
 * I/O; the runtime hands the effect to the injected port. `detail` is a stable
 * machine code (never user-visible copy, never a localized sentence). */
export type WeightEffect<Type extends string = string> = {
  readonly type: Type;
  readonly detail?: string;
};

/** The injectable port that executes effects outside the pure machine. A
 * domain supplies the port at its seam (store call, transport request, log);
 * tests supply a recording port. */
export type WeightPort = Readonly<Record<string, (effect: WeightEffect) => void>>;

/** One deterministic transition result: the next state, optional emitted
 * effects and an optional rejection/error code. Denied and error paths stay
 * explicit in the result rather than hiding as a silent self-loop. `error` is
 * a machine code (e.g. `invalid-event`, `load-failed`), not UI copy. */
export type WeightStep<State extends WeightStateId> = {
  readonly state: State;
  readonly effects?: readonly WeightEffect[];
  readonly error?: string;
};

/** A pure state machine: `states` is the complete enumerable state set, `initial`
 * is one of them, and `transition(state, event)` is total and deterministic. */
export type WeightMachine<State extends WeightStateId, Event> = {
  readonly id: string;
  readonly initial: State;
  readonly states: readonly State[];
  readonly transition: (state: State, event: Event) => WeightStep<State>;
};

/** The metadata every Weight publishes to the registry and the ComponentsPreview
 * host.
 *
 * - `id`: globally unique Weight id (`<domain>.<weight-id>`).
 * - `domain`: the owning domain directory under `web/src/weights/<domain>/`.
 * - `title`: the preview/catalog label (metadata; preview hosts may localize).
 * - `states`: MUST be non-empty and MUST map every machine state to the sg
 *   `PreviewStateId` that renders its preview (`default` / `hover` / `focus` /
 *   `disabled` / `loading` / `empty` / `error`). Several machine states may map
 *   to the same preview look; the mapping is explicit, never implicit.
 * - `machine`: the machine module relative to the manifest (e.g.
 *   `"./status-card.machine"`). By convention the module exports `machine`.
 */
export type WeightMeta = {
  readonly id: string;
  readonly domain: string;
  readonly title: string;
  readonly states: Readonly<Record<string, PreviewStateId>>;
  readonly machine: string;
};

/** What a domain manifest `web/src/weights/<domain>/manifest.ts` must export:
 * the `domainWeights: WeightMeta[]` array. The registry generator scans for
 * those manifests; `scripts/ui-composition-lint.mjs` validates each entry. */
export type WeightDomain = {
  readonly domain: string;
  readonly weights: readonly WeightMeta[];
};
