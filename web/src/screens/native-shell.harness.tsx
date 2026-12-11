// Native-shell smoke (issue #189). This harness deliberately does NOT set the
// native flag: it lets `native-origin.ts` decide from the real launch, so
// `nsh test --target macos` with the launcher's `KEEL_AGENT_URL` exercises the
// same detection the packaged app uses. The transport is `KeelHttp` with only
// `fetch` stubbed.
//
// Native: the store auto-claims the local-admin session and the settings card
// renders with no logout control. Web/TUI: the harness falls back to the login
// gate (the Web behavior the same code must keep).
import { mount, View } from "nsh";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import { AuthGate } from "./auth-gate";
import { AccountSessionCard } from "./settings";

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const localAdmin = {
  id: "00000000-0000-0000-0000-00000000a002",
  username: "local-admin",
  displayName: "Local Admin",
  isSuperAdmin: true,
};

const stub: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  const method = (init?.method ?? "GET").toUpperCase();
  switch (`${method} ${path}`) {
    case "GET /v1/auth/session":
      return json(200, { authenticated: false, mode: "local-only", localEntryAvailable: true });
    case "POST /v1/auth/local-session":
      return json(200, {
        authenticated: true,
        mode: "local-only",
        localAdmin: true,
        localEntryAvailable: true,
        token: "keel_sess_native_smoke",
        sessionId: "s-native-smoke",
        tenantId: "t-local",
        account: localAdmin,
      });
    case "GET /v1/auth/whoami":
      return json(200, {
        tenantId: "t-local",
        account: { ...localAdmin, kind: "local" },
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

store.useHTTPForTest(new KeelHttp("", stub));
void store.reconnect();

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8, gap: 8 }}>
      <If when={store.auth() !== "ok"} else={<AccountSessionCard />}>
        <AuthGate />
      </If>
    </View>
  );
}

mount(Harness);
