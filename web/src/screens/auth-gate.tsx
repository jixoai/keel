// The app's outer wall (issue #189).
//
// Web (a browser page) keeps the login gate: guest/remote access needs an
// account, and logout/switch-account are real actions there. The packaged NSH
// native app is the operating-system user's own client: it enters as the
// built-in local administrator (the store auto-claims the local session) and
// MUST NOT render a credential form or a logout affordance.
//
// The native branch is deliberately not a form. `NativeAdminGate` is the boot
// face while the local session is claimed, and an honest retry face when the
// local entry is unavailable (the server is down, or this launch points at a
// deployment with no local administrator). It never offers username/password,
// so a native launch cannot be pinned at a Web login.
import { Text, View } from "nsh";
import { TitleBar } from "nsh/base";
import { Button, Card, CardContent, CardHeader, Empty, EmptyContent, EmptyDescription, EmptyTitle, Spinner, color, overlay, rowHeight, space, typeScale } from "../ui/kit";
import { store } from "../data/store";
import { LoginScreen } from "./login";

/** The native shell's boot/retry face: no credential fields, no logout. */
export function NativeAdminGate() {
  const checking = () => store.mode() === "checking" || (store.auth() === "unknown" && store.mode() !== "offline");
  const offline = () => store.mode() === "offline";
  const unavailable = () => !checking() && !offline();
  return (
    <View style={{ flex: 1 }}>
      {/* The window's own title bar is hidden (`nsh.json`), so the window moves
          only from a `windowDrag` view. NativeShell provides one per route, but
          this gate renders outside it; the native boot/retry face therefore
          carries its own stock `nsh/base` TitleBar strip with an explicit
          `rowHeight.base` (44) drag area, independent of `titleBar().top`.
          The strip is not rendered on the web login face (this component only
          renders for the native shell). Window buttons stay the platform's:
          with an opaque hidden title bar, nsh 0.10.1 draws the Windows caption
          buttons and keeps the macOS traffic lights; Keel draws no window
          controls (a `transparent` window would be frameless on Windows and
          lose both the caption buttons and `titleBar()` area). */}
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
      <Card
        testID="native-admin-gate"
        accessibilityLabel="本机管理员"
        style={{ width: "100%", maxWidth: overlay.list }}
      >
        <CardHeader
          title="本机管理员"
          description="Keel 以本机管理员身份运行：不需要登录，也没有退出登录。"
        />
        <CardContent>
          <If when={checking()}>
            <View
              testID="native-admin-loading"
              accessibilityLabel="正在以本机管理员进入"
              style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.lg }}
            >
              <Spinner accessibilityLabel="正在以本机管理员进入" />
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>正在以本机管理员进入…</Text>
            </View>
          </If>
          <If when={offline()}>
            <Empty testID="native-admin-offline" accessibilityLabel="无法连接本机 Keel 服务">
              <EmptyTitle label="无法连接本机 Keel 服务" />
              <EmptyDescription label={store.sessionsError() ?? "确认本机服务已启动，然后重试。"} />
              <EmptyContent>
                <Button
                  testID="native-admin-retry"
                  variant="outline"
                  label="重试"
                  accessibilityLabel="重新连接本机 Keel 服务"
                  onPress={() => void store.reconnect()}
                />
              </EmptyContent>
            </Empty>
          </If>
          <If when={unavailable()}>
            <Empty testID="native-admin-unavailable" accessibilityLabel="本机管理员入口不可用">
              <EmptyTitle label={store.authError() ?? "本机管理员入口不可用"} />
              <EmptyDescription label="这个应用以本机管理员身份运行。确认本机 Keel 服务正常后重试。" />
              <EmptyContent>
                <Button
                  testID="native-admin-retry"
                  variant="outline"
                  label="重试"
                  accessibilityLabel="重试以本机管理员进入"
                  onPress={() => void store.reconnect()}
                />
              </EmptyContent>
            </Empty>
          </If>
        </CardContent>
      </Card>
      </View>
    </View>
  );
}

/** The one gate switch: native never sees the Web login form. */
export function AuthGate() {
  return (
    <If when={store.nativeShell()} else={<LoginScreen />}>
      <NativeAdminGate />
    </If>
  );
}
