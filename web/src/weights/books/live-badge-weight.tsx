// LiveBadgeWeight — the live channel badge, assembled from the kit's Badge and
// driven by `live-badge.machine.ts` through the derived controller. Labels
// remain the caller's copy (the books screen holds the bilingual catalog).
import { Badge, type BadgeVariant } from "../../ui/kit";
import { store } from "../../data/store";
import { createDerivedWeightController } from "./runtime";
import { liveBadgeStateOf, machine, type LiveBadgeEvent, type LiveBadgeState } from "./live-badge.machine";
import type { IconName } from "../../ui/icons";

export type LiveBadgeLabels = Readonly<Record<LiveBadgeState, string>>;

const faceOf = (state: LiveBadgeState): { variant: BadgeVariant; icon: IconName } => {
  switch (state) {
    case "offline":
      return { variant: "destructive", icon: "wifi-off" };
    case "degraded":
      return { variant: "warning", icon: "refresh" };
    case "live":
      return { variant: "success", icon: "wifi" };
  }
};

export function LiveBadgeWeight(props: { testID?: string; labels: LiveBadgeLabels }) {
  const controller = createDerivedWeightController<LiveBadgeState, LiveBadgeEvent>(
    machine,
    () => liveBadgeStateOf({ offline: store.mode() === "offline", status: store.connection().status }),
  );
  const state = () => controller.state();
  const face = () => faceOf(state());
  return (
    <Badge
      testID={props.testID ?? "books-live"}
      variant={face().variant}
      label={props.labels[state()]}
      icon={face().icon}
    />
  );
}
