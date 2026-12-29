// ConnectionNotice Weight — the toolbar's connection badge (#717), driven by
// `system-bar.machine.ts`. The machine decides hidden / connecting /
// reconnecting / closed; the screen keeps the pure projection helper that
// existing tests pin, implemented over the same state function.
import { View } from "nsh";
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
  switch (systemBarStateOf({ workspace: route === "workspace", hasActiveSession, status })) {
    case "hidden":
      return null;
    case "closed":
      return { label: "连接已断开", variant: "destructive", icon: "wifi-off" };
    case "reconnecting":
      return { label: "正在重连", variant: "warning", icon: "refresh" };
    default:
      return { label: "连接中", variant: "warning", icon: "refresh" };
  }
}

export function ConnectionNoticeWeight() {
  const controller = createWeightController<SystemBarState, SystemBarEvent>(machine);
  const sync = () => {
    controller.dispatch({
      type: "facts",
      facts: {
        workspace: store.route() === "workspace",
        hasActiveSession: !!store.activeId(),
        status: store.connection().status,
      },
    });
  };
  // Read the store inside JSX so the badge updates with the connection; each
  // render's facts drive the same state function the pure helper uses.
  const notice = () => {
    sync();
    return connectionNoticeOf(store.route(), !!store.activeId(), store.connection().status);
  };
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
