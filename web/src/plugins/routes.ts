// The one route-selection rule shared by the Plugins entry and the route slot.
//
// A plugin's route contribution is a page only when it is a `chunk` or
// `iframe` the current target can run. A `data` route is a navigation payload,
// and a failed/unavailable contribution belongs to the host's fallback, never
// to an in-app surface that cannot draw it.
//
// Loading policy: a `declared`/`loading` chunk is considered in-app and the
// route host draws an explicit loading face. Opening the browser while the
// bundled chunk is still importing would be a worse regression than a spinner.
import type { MountedContribution, SlotView } from "./types";

const IN_APP_FORMS = new Set(["chunk", "iframe"]);

export function isInAppRoute(entry: MountedContribution): boolean {
  return (
    IN_APP_FORMS.has(entry.declaration.form) &&
    entry.status !== "failed" &&
    entry.status !== "unavailable"
  );
}

/** The first contribution that can be the plugin's in-app page on this target.
 * `view.contributions` is the registry's runnable list; the form/status check
 * is repeated so a synthetic view and a data-first declaration cannot select a
 * data or failed entry. */
export function selectInAppRoute(
  view: SlotView | null | undefined,
  pluginId: string,
): MountedContribution | undefined {
  return (view?.contributions ?? []).find(
    (entry) => entry.declaration.pluginId === pluginId && isInAppRoute(entry),
  );
}

/** Whether the plugin's page opens inside the host tree on this target. */
export function routeCanOpenInApp(
  view: SlotView | null | undefined,
  pluginId: string,
): boolean {
  return selectInAppRoute(view, pluginId) !== undefined;
}
