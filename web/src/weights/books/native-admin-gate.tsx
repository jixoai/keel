// NativeAdminGate Weight — the native shell's boot/retry face (#717).
//
// One machine (`auth-gate.machine.ts`) drives the four faces; the component
// reads `controller.state()`, syncs facts from the store and dispatches
// `retry` (the reconnect effect runs through the injected port). No local
// state flags, no credential form, no logout.
import { effect, Text, View } from "nsh";
import { TitleBar } from "nsh/base";
import { Button, Card, CardContent, CardHeader, Empty, Spinner, color, overlay, rowHeight, space, typeScale } from "../../ui/kit";
import { store } from "../../data/store";
import { createWeightController } from "../runtime";
import type { WeightPort } from "../types";
import { machine, type AuthGateEvent, type AuthGateState } from "./auth-gate.machine";

const port: WeightPort = {
  reconnect: () => {
    void store.reconnect();
  },
};

export function NativeAdminGateWeight() {
  const controller = createWeightController<AuthGateState, AuthGateEvent>(machine, port);
  effect(() => {
    controller.dispatch({
      type: "facts",
      facts: { nativeShell: true, mode: store.mode(), auth: store.auth() },
    });
  });
  const state = () => controller.state();
  return (
    <View style={{ flex: 1 }}>
      {/* The window's own title bar is hidden (`nsh.json`), so the window moves
          only from a `windowDrag` view. This gate renders outside NativeShell,
          so it carries its own stock `nsh/base` TitleBar strip. */}
      <View
        testID="auth-gate-titlebar"
        desktop={{ windowDrag: true }}
        style={{ position: "absolute", top: 0, left: 0, right: 0, height: rowHeight.base, zIndex: 1 }}
      >
        <TitleBar style={{ flex: 1 }} />
      </View>
      <View
        style={{
          flex: 1,
          alignItems: "center",
          justifyContent: "center",
          backgroundColor: color.background,
          padding: space["2xl"],
        }}
      >
        <Card testID="native-admin-gate" accessibilityLabel="本机管理员" style={{ width: "100%", maxWidth: overlay.list }}>
          <CardHeader
            title="本机管理员"
            description="Keel 以本机管理员身份运行：不需要登录，也没有退出登录。"
          />
          <CardContent>
            <If when={state() === "native-checking"}>
              <View
                testID="native-admin-loading"
                accessibilityLabel="正在以本机管理员进入"
                style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.lg }}
              >
                <Spinner accessibilityLabel="正在以本机管理员进入" />
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>正在以本机管理员进入…</Text>
              </View>
            </If>
            <If when={state() === "native-offline"}>
              <Empty
                testID="native-admin-offline"
                icon="wifi-off"
                accessibilityLabel="无法连接本机 Keel 服务"
                title="无法连接本机 Keel 服务"
                description={store.sessionsError() ?? "确认本机服务已启动，然后重试。"}
                action={
                  <Button
                    testID="native-admin-retry"
                    variant="outline"
                    label="重试"
                    accessibilityLabel="重新连接本机 Keel 服务"
                    onPress={() => controller.dispatch({ type: "retry" })}
                  />
                }
              />
            </If>
            <If when={state() === "native-unavailable"}>
              <Empty
                testID="native-admin-unavailable"
                icon="lock"
                accessibilityLabel="本机管理员入口不可用"
                title={store.authError() ?? "本机管理员入口不可用"}
                description="这个应用以本机管理员身份运行。确认本机 Keel 服务正常后重试。"
                action={
                  <Button
                    testID="native-admin-retry"
                    variant="outline"
                    label="重试"
                    accessibilityLabel="重试以本机管理员进入"
                    onPress={() => controller.dispatch({ type: "retry" })}
                  />
                }
              />
            </If>
          </CardContent>
        </Card>
      </View>
    </View>
  );
}
