// Settings › 当前账号 alone (issue #189). The real `AccountSessionCard` renders
// from the real store; the transport is `KeelHttp` with only `fetch` stubbed.
//
//   native       the packaged shell: local administrator, no logout control
//   web-local    a browser on a local-only deployment: local admin + logout
//   web-remote   a browser account on auth=required: logout
import { host, mount, View } from "nsh";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import { AccountSessionCard } from "./settings";

const scenario = (): string => String(host.params.scenario ?? "native");

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const localAdmin = {
  id: "00000000-0000-0000-0000-00000000a002",
  username: "local-admin",
  displayName: "Local Admin",
  isSuperAdmin: true,
};

const operator = {
  id: "acc-operator",
  username: "operator",
  displayName: "Operator",
  isSuperAdmin: false,
};

const sessionDoc = (): unknown => {
  switch (scenario()) {
    case "web-remote":
      return {
        authenticated: true,
        mode: "required",
        token: "keel_sess_operator",
        sessionId: "s-operator",
        tenantId: "t-local",
        account: operator,
      };
    case "web-local":
      return {
        authenticated: true,
        mode: "local-only",
        localAdmin: true,
        localEntryAvailable: true,
        token: "keel_sess_local",
        sessionId: "s-local",
        tenantId: "t-local",
        account: localAdmin,
      };
    case "native":
    default:
      return {
        authenticated: true,
        mode: "local-only",
        localAdmin: true,
        localEntryAvailable: true,
        token: "keel_sess_native",
        sessionId: "s-native",
        tenantId: "t-local",
        account: localAdmin,
      };
  }
};

const whoamiDoc = (): unknown =>
  scenario() === "web-remote"
    ? { tenantId: "t-local", account: { ...operator, kind: "human" }, permissions: { "session.read": "own" } }
    : {
        tenantId: "t-local",
        account: { ...localAdmin, kind: "local" },
        permissions: { "app.read": "all", "session.read": "all" },
      };

const stub: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  const method = (init?.method ?? "GET").toUpperCase();
  switch (`${method} ${path}`) {
    case "GET /v1/auth/session":
      return json(200, sessionDoc());
    case "POST /v1/auth/local-session":
      return json(200, { ...(sessionDoc() as Record<string, unknown>), localAdmin: true });
    case "GET /v1/auth/whoami":
      return json(200, whoamiDoc());
    case "GET /v1/capabilities":
      return json(200, { features: {} });
    case "GET /v1/sessions":
      return json(200, { sessions: [] });
    default:
      return json(404, { error: "not found" });
  }
};

store.setNativeShellForTest(scenario() === "native");
store.useHTTPForTest(new KeelHttp("", stub));
void store.reconnect();

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8 }}>
      <AccountSessionCard />
    </View>
  );
}

mount(Harness);
