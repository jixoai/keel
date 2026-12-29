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
import { Button, Card, CardContent, CardHeader, Empty, Spinner, color, overlay, rowHeight, space, typeScale } from "../ui/kit";
import { store } from "../data/store";
import { LoginScreen } from "./login";
import { NativeAdminGateWeight } from "../weights/books/native-admin-gate";

/** The native shell's boot/retry face: no credential fields, no logout. */
export function NativeAdminGate() {
  return <NativeAdminGateWeight />;
}

/** The one gate switch: native never sees the Web login form. */
export function AuthGate() {
  return (
    <If when={store.nativeShell()} else={<LoginScreen />}>
      <NativeAdminGate />
    </If>
  );
}
