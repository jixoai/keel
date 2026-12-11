// Native settings page (issue #189): the full settings screen as the packaged
// shell renders it, with the real store and the real `SettingsScreen`.
//
// Like `native-shell.harness.tsx`, this does NOT set the native flag: the real
// launch (`nsh test --target macos` + KEEL_AGENT_URL) decides, so the evidence
// is the same detection path the app uses. The section is pinned to 通用 so the
// account card is on screen without a navigation step.
import { mount } from "nsh";
import { KeelHttp, type FetchLike } from "../data/http";
import { store } from "../data/store";
import { settingsSection, SettingsScreen } from "./settings";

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
        token: "keel_sess_native_settings",
        sessionId: "s-native-settings",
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
settingsSection.set("general");
store.openSettings();

mount(SettingsScreen);
