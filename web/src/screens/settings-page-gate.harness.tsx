// TUI harness · settings page-level permission gate (issue #368, finding 2).
//
// `settings-nav.ts` declares each section's permission key, and
// `SettingsSectionGate` draws the permission face. The gate must be a real
// gate — not a backdrop painted over a page whose own read already went out —
// so this harness answers `/settings/checkpoints` with a real `KeelHttp` whose
// `fetch` is stubbed and records every `/v1/` path it was asked for. The
// scenario decides whether the whoami answer carries `session.read`:
//
//   denied     whoami carries no session.read: the gate must show its
//              permission face, must not mount the section body, and must send
//              no checkpoint-policy read
//   allowed    whoami carries session.read: the section mounts and its read
//              goes out (the control, so the assertion above is not vacuous)
//   pending    whoami is delayed: the gate shows its loading face and the
//              page sends no read while the answer is unknown
//
// The sent paths are a diagnostic line the test reads (`gate-requests=`), the
// same way `work-navigation.harness.tsx` reports its state: the test file runs
// in its own engine, so only what the app renders crosses the boundary.
import { host, mount, signal, Text, View } from "nsh";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import { SettingsScreen } from "./settings";

const scenario = (): string => String(host.params.scenario ?? "denied");

/** Every `METHOD path` this launch's transport was asked for. */
const sent = signal<string[]>([]);

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const account = {
  id: "acc-operator",
  username: "operator",
  displayName: "Operator",
  isSuperAdmin: false,
};

const permissions = (): Record<string, "own"> =>
  scenario() === "allowed" ? { "session.read": "own" } : {};

const stub: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  const method = (init?.method ?? "GET").toUpperCase();
  sent.set([...sent(), `${method} ${path}`]);
  switch (`${method} ${path}`) {
    case "GET /v1/auth/session":
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_gate",
        sessionId: "s-gate",
        tenantId: "t-local",
        account,
      });
    case "GET /v1/auth/whoami":
      if (scenario() === "pending") {
        // The answer never lands: `waitFor` on the loading face is the
        // assertion, and no read may go out meanwhile.
        await new Promise(() => {});
      }
      return json(200, { tenantId: "t-local", account: { ...account, kind: "human" }, permissions: permissions() });
    case "GET /v1/capabilities":
      return json(200, { features: {} });
    case "GET /v1/sessions":
      return json(200, { sessions: [{ sessionId: "s-policy", title: "检查点会话" }] });
    case "GET /v1/sessions/s-policy/checkpoint-policy":
      return json(200, {
        tenant: { enabled: true, thresholdTokens: 0, retainTokens: 4000, maxCheckpoints: 0, ttlHours: 0, manualCompact: true, policyVersion: "v1" },
        effective: { enabled: true, thresholdTokens: 0, retainTokens: 4000, maxCheckpoints: 0, ttlHours: 0, manualCompact: true, policyVersion: "v1" },
        narrowed: [],
        revision: 1,
        source: "tenant",
      });
    default:
      return json(404, { error: `unexpected ${method} ${path}` });
  }
};

store.setNativeShellForTest(false);
store.useHTTPForTest(new KeelHttp("", stub));
void store.reconnect();
// The page is the real screen at its real address, not a section in isolation:
// the gate and the page's own read effect are both in this tree.
store.openSettingsSection("checkpoints");

mount(() => (
  <View style={{ flex: 1, flexDirection: "column" }}>
    <Text testID="harness-gate-requests">{`gate-requests=${JSON.stringify(sent())}`}</Text>
    <View style={{ flex: 1 }}>
      <SettingsScreen />
    </View>
  </View>
));
