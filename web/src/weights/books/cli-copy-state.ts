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

/** The last outcome for one capability command key, if it is the latest one. */
export const copyOutcomeOf = (key: string): CopyOutcome | null => {
  const current = payload();
  return current !== null && current.key === key ? current : null;
};

export const recordCopyOutcome = (outcome: CopyOutcome): void => {
  payload.set(outcome);
  controller.dispatch({ type: "facts", ok: outcome.ok });
};
