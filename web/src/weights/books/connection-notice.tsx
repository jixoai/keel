// ConnectionNotice Weight — the toolbar's connection badge (#717), driven by
// `system-bar.machine.ts`. Facts are synced in an effect; the badge renders
// only from `controller.state()`, so the machine is the single state source.
import { effect, View } from "nsh";
import { Badge, type BadgeVariant } from "../../ui/kit";
import { store } from "../../data/store";
import type { Route } from "../../data/route";
import { createWeightController } from "../runtime";
import { machine, systemBarStateOf, type SystemBarEvent, type SystemBarState } from "./system-bar.machine";
import type { IconName } from "../../ui/icons";

export interface SystemBarConnectionNotice {
  label: string;
  variant: BadgeVariant;
  icon: IconName;
}

/** Pure projection over the one state machine: tests and screens read this. */
export function connectionNoticeOf(
  route: Route,
  hasActiveSession: boolean,
  status: "open" | "connecting" | "reconnecting" | "closed",
): SystemBarConnectionNotice | null {
  return faceOf(systemBarStateOf({ workspace: route === "workspace", hasActiveSession, status }));
}

/** The badge face for one machine state (the Weight's only render source). */
const faceOf = (state: SystemBarState): SystemBarConnectionNotice | null => {
  switch (state) {
    case "hidden":
      return null;
    case "closed":
      return { label: "连接已断开", variant: "destructive", icon: "wifi-off" };
    case "reconnecting":
      return { label: "正在重连", variant: "warning", icon: "refresh" };
    case "connecting":
      return { label: "连接中", variant: "warning", icon: "refresh" };
  }
};

const factsOf = () => ({
  workspace: store.route() === "workspace",
  hasActiveSession: !!store.activeId(),
  status: store.connection().status,
});

export function ConnectionNoticeWeight() {
  const controller = createWeightController<SystemBarState, SystemBarEvent>(machine);
  // Reading the store signals inside the effect subscribes to them; each
  // change dispatches the facts into the machine, and the render below reads
  // `controller.state()` only.
  effect(() => {
    controller.dispatch({ type: "facts", facts: factsOf() });
  });
  const notice = () => faceOf(controller.state());
  return (
    <If when={notice()}>
      {(current) => (
        <View>
          <Badge
            testID="app-chrome-connection"
            variant={current().variant}
            label={current().label}
            icon={current().icon}
          />
        </View>
      )}
    </If>
  );
}
