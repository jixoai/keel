// Example domain's Weight preview adapter (#717, keel-ui-composition).
//
// `web/kit/gen-weight-renderers.mjs` imports this file when it exists and keys
// `weightRenderers` by the global Weight id. The adapter renders the REAL
// production StatusCard Weight for the machine state the panel selected
// (the variant id is a machine state, e.g. `ready` / `submitting`), rather
// than the generic metadata face — so the panel proves the adapter path end
// to end for a Weight with a production component.
import { effect, type JSX } from "nsh";
import type { PreviewStateId } from "../../ui/solid-glass";
import { createWeightController } from "../runtime";
import { machine, type StatusCardEvent, type StatusCardState } from "./status-card.machine";
import { StatusCard } from "./status-card";

/** Drive the real StatusCard Weight to one machine state through its own
 * events (never a signal write into the component): the controller is the
 * same public runtime seam production uses, and the rendered badge/copy is
 * the component's own state reading. */
function StatusCardStatePreview(props: { state: StatusCardState }): JSX.Element {
  // Empty port: transitions emit effects but the preview never auto-advances
  // (so `submitting` stays visible); reaching a state uses accepted events.
  const controller = createWeightController<StatusCardState, StatusCardEvent>(machine, {});
  // `applied` is a plain local, so the effect only tracks props.state: the
  // dispatch calls read the controller's signal, and the early return keeps a
  // settled state from re-triggering an effect that reads what it writes.
  let applied: StatusCardState | null = null;
  effect(() => {
    const target = props.state;
    if (applied === target) return;
    applied = target;
    controller.dispatch({ type: "reset" });
    if (target === "disabled") controller.dispatch({ type: "disable" });
    else if (target === "submitting") controller.dispatch({ type: "submit" });
    else if (target === "confirmed") {
      controller.dispatch({ type: "submit" });
      controller.dispatch({ type: "succeed" });
    } else if (target === "failed") {
      controller.dispatch({ type: "submit" });
      controller.dispatch({ type: "fail" });
    }
  });
  return <StatusCard title="StatusCard" detail={`example.status-card · ${props.state}`} controller={controller} />;
}

export const weightRenderers: Record<string, (props: { variantId: string; state: PreviewStateId }) => JSX.Element> = {
  "example.status-card": (props) => {
    const machineState = (machine.states as readonly string[]).includes(props.variantId) ? (props.variantId as StatusCardState) : "ready";
    return <StatusCardStatePreview state={machineState} />;
  },
};
