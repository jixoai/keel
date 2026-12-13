// The outer gate alone (issue #189): a native launch and a Web page rendered
// through the real store state machine and the real `AuthGate` switch.
//
// The scenario comes from the launch parameters (`host.params.scenario`):
//
//   native              a local-only deployment with the local-admin entry
//   native-unavailable  a deployment with no local entry (auth=required)
//   native-claim-fails  a native launch whose first local-session POST answers
//                       500; the retry then succeeds (issue #198)
//   web                 an ordinary Web deployment (the login gate stays)
//
// The transport is the real `KeelHttp`; only `fetch` is stubbed, so the same
// session parser, local-session claim and stage machine run as in the product.
import { host, mount, Text, View } from "nsh";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import { AuthGate } from "./auth-gate";

const scenario = (): string => String(host.params.scenario ?? "native");

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const localAdminAccount = {
  id: "00000000-0000-0000-0000-00000000a002",
  username: "local-admin",
  displayName: "Local Admin",
  isSuperAdmin: true,
};

const sessionDoc = (): unknown => {
  switch (scenario()) {
    case "web":
      return { authenticated: false, mode: "required", bootstrapRequired: false };
    case "native-unavailable":
      return { authenticated: false, mode: "required", bootstrapRequired: false };
    case "native":
    default:
      return { authenticated: false, mode: "local-only", localEntryAvailable: true };
  }
};

const claimed = (): unknown => ({
  authenticated: true,
  mode: "local-only",
  localAdmin: true,
  localEntryAvailable: true,
  token: "keel_sess_native_test",
  sessionId: "s-native",
  tenantId: "t-local",
  account: localAdminAccount,
});

// The failure scenario fails the first claim only: the test presses the
// native retry button, and the second POST proves recovery.
let claimAttempts = 0;

const stub: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  const method = (init?.method ?? "GET").toUpperCase();
  switch (`${method} ${path}`) {
    case "GET /v1/auth/session":
      return json(200, sessionDoc());
    case "POST /v1/auth/local-session":
      claimAttempts += 1;
      if (scenario() === "native-claim-fails" && claimAttempts === 1) {
        return json(500, { error: "internal_error" });
      }
      return json(200, claimed());
    case "GET /v1/auth/whoami":
      return json(200, {
        tenantId: "t-local",
        account: { ...localAdminAccount, kind: "local" },
        permissions: { "app.read": "all", "session.read": "all" },
      });
    case "GET /v1/capabilities":
      return json(200, { features: {} });
    case "GET /v1/sessions":
      return json(200, { sessions: [] });
    default:
      return json(404, { error: "not found" });
  }
};

// Each `open()` is a fresh launch: the failure scenario must fail its first
// claim, not inherit a previous app instance's counter.
claimAttempts = 0;

// A native launch is played with the test seam; the web scenario keeps the
// launch fact false (the test host is not native).
store.setNativeShellForTest(scenario() !== "web");
store.useHTTPForTest(new KeelHttp("", stub));
void store.reconnect();

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column" }}>
      {/* Stand in for the product after the gate, as App.tsx does. */}
      <If when={store.auth() === "ok"}>
        <Text testID="harness-signed-in">已进入应用</Text>
      </If>
      <If when={store.auth() !== "ok"}>
        <AuthGate />
      </If>
    </View>
  );
}

mount(Harness);
