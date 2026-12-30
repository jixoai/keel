// System bar / root overlay state seam (#717 misc lane). The notification panel
// and sound settings dialog are open/closed faces of `panel.machine` (one
// controller each); the recent-notice history is a controller input whose
// empty/items face comes from `notice-feed.machine`.
import { untracked } from "nsh";
import { attachSet, createDerivedWeightController, createWeightController, createWeightInput } from "../runtime";
import { machine as panelMachine, type PanelEvent, type PanelState } from "./panel.machine";
import { machine as feedMachine, noticeFeedStateOf, type NoticeFeedEvent, type NoticeFeedState } from "./notice-feed.machine";

function createPanelStore(): (() => boolean) & { readonly set: (value: boolean) => void } {
  const controller = createWeightController<PanelState, PanelEvent>(panelMachine);
  const isOpen = () => controller.state() === "open";
  return attachSet(
    isOpen,
    (value: boolean) => {
      // Read untracked: a preview/test effect that sets the panel must not
      // subscribe to the face it writes.
      const current = untracked(isOpen);
      if (value && !current) controller.dispatch({ type: "open" });
      else if (!value && current) controller.dispatch({ type: "close" });
    },
  );
}

/** The notification panel and the sound dialog are module-level, like the
 * app's other overlays, so the toolbar action and the root host share one flag. */
export const notificationPanelOpen = createPanelStore();
export const soundSettingsOpen = createPanelStore();

export interface RecentNotice {
  readonly id: string;
  readonly tone: "success" | "info" | "warn" | "danger";
  readonly text: string;
  readonly at: number;
}

const recentPayload = createWeightInput<RecentNotice[]>([]);
const recentController = createDerivedWeightController<NoticeFeedState, NoticeFeedEvent>(
  feedMachine,
  () => noticeFeedStateOf({ count: recentPayload().length }),
);

/** Keep the last few in-app notices for the panel (newest first, capped at 8).
 * `update`/`dispatch` read untracked (runtime), so the notice-recording effect
 * that calls this does not subscribe to the cell it writes. */
export const pushRecentNotice = (notice: RecentNotice): void => {
  recentPayload.update((list) => [notice, ...list].slice(0, 8));
  recentController.dispatch({ type: "facts", facts: { count: recentPayload().length } });
};

/** The stored recent notices payload. */
export const recentNotices = () => recentPayload();

/** The recent-history face: empty explanation vs rows. */
export const recentNoticesFace = () => recentController.state();
