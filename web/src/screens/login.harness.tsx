import { restoreAppearance } from "../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// TUI harness · the auth gate alone, with the real `KeelHttp` and only `fetch`
// stubbed. The scenario comes from the launch parameters
// (`host.params.scenario`):
//
//   login        an ordinary deployment; `admin` / `correct-password-123`
//   rate-limit   the login endpoint answers 429 with Retry-After: 30
//   bootstrap    no super admin: the setup form, then straight into the app
//   must-change  an authenticated session whose password must be replaced
//   denied       the login endpoint answers 403 (not CSRF): the permission face
//   pending      the session document never answers (the loading state)
//
// Every route the store touches after a successful sign-in is answered:
// capabilities, whoami and the session list. A route the gate does not need is
// left out on purpose, so a test catches a request it did not expect.
import { host, mount, Text, View } from "nsh";
import { Button } from "../ui/kit";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import { LoginScreen } from "./login";

const scenario = (): string => String(host.params.scenario ?? "login");

const json = (status: number, body: unknown, headers: Record<string, string> = {}): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });

const nothing = (): Promise<Response> => new Promise<Response>(() => {});

const password = "correct-password-123";
const setupPassword = "new-password-123";
const changedPassword = "changed-password-456";
/** Set by the harness's expiry button: the next session-list read is a 401. */
let expired = false;

const sessionBody = () => {
  switch (scenario()) {
    case "must-change":
      return {
        authenticated: true,
        mode: "required",
        mustChangePassword: true,
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", displayName: "管理员", isSuperAdmin: true },
        sessionId: "s-1",
      };
    case "bootstrap":
      return { authenticated: false, mode: "required", bootstrapRequired: true };
    // Local mode, fresh boot: the server reports the built-in local admin and
    // offers the explicit entry; the store claims a real session.
    case "local":
      return {
        authenticated: true,
        mode: "local-only",
        localAdmin: true,
        localEntryAvailable: true,
        tenantId: "t-1",
        account: { id: "local-admin", username: "local-admin", displayName: "Local Admin", isSuperAdmin: true },
      };
    // Local mode after an explicit logout/switch: the gate is shown with the
    // passwordless local entry beside the credential form.
    case "local-switched":
      return { authenticated: false, mode: "local-only", localEntryAvailable: true };
    default:
      return { authenticated: false, mode: "required", bootstrapRequired: false };
  }
};

const stub: FetchLike = async (input, init) => {
  const url = String(input);
  const path = url.split("?")[0] ?? url;
  const method = (init?.method ?? "GET").toUpperCase();
  const body = typeof init?.body === "string" ? (JSON.parse(init.body) as Record<string, unknown>) : {};
  const route = `${method} ${path}`;

  switch (route) {
    case "GET /v1/auth/session":
      if (scenario() === "pending") return nothing();
      return json(200, sessionBody());
    case "POST /v1/auth/login":
      if (scenario() === "rate-limit") {
        return json(429, { error: "too many login attempts", code: "rate_limited" }, { "Retry-After": "30" });
      }
      if (scenario() === "denied") {
        return json(403, { error: "forbidden", code: "bot_browser_forbidden" });
      }
      if (body.username !== "admin" || body.password !== (scenario() === "bootstrap" ? setupPassword : password)) {
        return json(401, { error: "invalid username or password", code: "invalid_credentials" });
      }
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_test",
        mustChangePassword: false,
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    case "POST /v1/auth/bootstrap":
      if (body.token !== "setup-token-123") {
        return json(401, { error: "the setup token is invalid", code: "invalid_setup_token" });
      }
      return json(200, { bootstrapped: true, mustChangePassword: false });
    case "POST /v1/auth/local-session":
      return json(200, {
        authenticated: true,
        mode: "local-only",
        token: "keel_local_test",
        sessionId: "s-local",
        localAdmin: true,
        localEntryAvailable: true,
        mustChangePassword: false,
        tenantId: "t-1",
        account: { id: "local-admin", username: "local-admin", displayName: "Local Admin", isSuperAdmin: true },
      });
    case "POST /v1/auth/password":
      if (body.currentPassword !== setupPassword) {
        return json(401, { error: "the current password is not valid", code: "invalid_credentials" });
      }
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_test_2",
        mustChangePassword: false,
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    case "POST /v1/auth/logout":
      return json(200, { authenticated: false });
    case "GET /v1/auth/whoami":
      return json(200, {
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", displayName: "管理员", kind: "human", isSuperAdmin: false },
        permissions: { "session.read": "own" },
      });
    case "GET /v1/capabilities":
      return json(200, { features: {} });
    case "GET /v1/sessions":
      return expired
        ? json(401, { error: "authentication required", code: "invalid_session" })
        : json(200, { sessions: [] });
    default:
      return json(404, { error: "not found" });
  }
};

const http = new KeelHttp("", stub);
store.useHTTPForTest(http);
void store.reconnect();

function Harness() {
  return (
    <View style={{ flex: 1, flexDirection: "column", padding: 8, gap: 8 }}>
      {/* A signed-in session replaces the gate with the product; the harness
          stands in for the product with the one action this slice owns. */}
      <If when={store.auth() === "ok"}>
        <View testID="harness-signed-in" style={{ flexDirection: "column", gap: 8 }}>
          <Text testID="harness-signed-in-label">已进入应用</Text>
          <Button
            testID="harness-logout"
            variant="outline"
            label="退出登录"
            accessibilityLabel="退出登录"
            onPress={() => void store.logout()}
          />
          <Button
            testID="harness-expire"
            variant="outline"
            label="模拟会话过期"
            accessibilityLabel="模拟会话过期"
            onPress={() => {
              expired = true;
              void store.refreshSessions();
            }}
          />
        </View>
      </If>
      <LoginScreen />
    </View>
  );
}

void restoreAppearance();
mount(Harness);
