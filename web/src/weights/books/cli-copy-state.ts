// CLI capability copy outcome state seam (#717 misc lane). The last clipboard
// write is a controller input; the visible success/failure tone face comes from
// `action-outcome.machine`. No signal is declared here (the runtime owns the
// input cell); the screen imports this module instead of holding module state.
import { createDerivedWeightController, createWeightInput } from "../runtime";
import { machine, actionOutcomeStateOf, type ActionOutcomeEvent, type ActionOutcomeState } from "./action-outcome.machine";

export interface CopyOutcome {
  readonly key: string;
  readonly ok: boolean;
  readonly text: string;
}

const payload = createWeightInput<CopyOutcome | null>(null);
const controller = createDerivedWeightController<ActionOutcomeState, ActionOutcomeEvent>(machine, () => {
  const current = payload();
  return actionOutcomeStateOf(current === null ? null : current.ok);
});

/** The visible tone face of the last copy attempt. */
export const copyOutcomeState = () => controller.state();

/** The last outcome for one capability command key, if it is the latest one;
 * the visible tone is the machine state (`ok`/`failed`), never the raw cell. */
export const copyOutcomeOf = (key: string): CopyOutcome | null => {
  const current = payload();
  if (current === null || current.key !== key) return null;
  const face = controller.state();
  if (face === "ok" && current.ok) return current;
  if (face === "failed" && !current.ok) return current;
  return null;
};

/** The tone of the last outcome for one capability command: `muted` success or
 * `danger` failure, read from the machine state. */
export const copyToneOf = (key: string): "muted" | "danger" | null => {
  const current = copyOutcomeOf(key);
  if (current === null) return null;
  const face = controller.state();
  return face === "failed" ? "danger" : face === "ok" ? "muted" : null;
};

export const recordCopyOutcome = (outcome: CopyOutcome): void => {
  payload.set(outcome);
  controller.dispatch({ type: "facts", ok: outcome.ok });
};
