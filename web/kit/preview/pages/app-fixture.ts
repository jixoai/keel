// Preview-only app fixture: the real FixtureClient (web/src/data/fixture.ts)
// installed into the production store through its public test seams, so page
// previews mount the real screens against real fixture data — no second fake
// client, no screenshot, no bitmap.
//
// It writes only the signals/transports the production screens already read:
//   - store.useHTTPForTest(new KeelHttp("", fixtureFetch)) answers the settings
//     client routes straight from FixtureClient's own methods;
//   - the identity / board / plugin / skills / command / update transports are
//     the FixtureClient instance itself;
//   - identity, effective permissions, auth and deployment capabilities come
//     from FixtureClient.whoami()/capabilities().
// Every applier restores the default on cleanup via `resetAppPreview`.
import { KeelHttp, type FetchLike } from "../../../src/data/http";
import { FixtureClient } from "../../../src/data/fixture";
import { fixtureRunSessionId, fixtureTenantId, fixtureCurrentAccountId, fixtureAccountId } from "../../../src/data/fixture-identity";
import { store } from "../../../src/data/store";
import { resetCapabilitiesForTest, setClientCapabilities, setDeploymentCapabilities } from "../../../src/data/capabilities";
import { resetPermissions, setEffectivePermissions } from "../../../src/data/permissions";
import type { PermissionScope } from "../../../src/data/identity";
import { identityAccess } from "../../../src/data/identity-access";
import { botAccess } from "../../../src/data/bots";
import { boardStore } from "../../../src/data/board";
import { workNavigation } from "../../../src/data/work-navigation";
import { resetSharesForTest } from "../../../src/data/shares";
import { resetSandboxesForTest } from "../../../src/screens/sandbox-tree";
import { setSandboxFetch } from "../../../src/data/sandboxes";
import { paletteOpen, closePalette } from "../../../src/screens/command-palette";
import { pickerOpen } from "../../../src/screens/model-picker";
import { cancelConfirm } from "../../../src/screens/delete-dialog";
import { resetTeamsUi } from "../../../src/screens/books/teams";
import { resetRunUi } from "../../../src/screens/books/run";
import { resetBotsUi } from "../../../src/screens/books/bots";
import { notificationPanelOpen, soundSettingsOpen } from "../../../src/screens/system-bar";
import { selectPluginPage } from "../../../src/screens/plugins";
import { installPluginRuntime } from "../../../src/plugins";
import { modelPickerPendingSwitch } from "../../../src/weights/workspace-chat/runtime";

export const APP_PREVIEW_SESSION_ID = "demo-chat";
export const APP_PREVIEW_RUN_ID = fixtureRunSessionId;
export const APP_PREVIEW_TEAM_ID = fixtureAccountId("team-support");

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

let fixture: FixtureClient | null = null;
let bootPromise: Promise<FixtureClient> | null = null;
let baseMe: Awaited<ReturnType<FixtureClient["whoami"]>> | null = null;
let installedFetch: FetchLike | null = null;
/** Per-scenario scripted read failure for the shared SettingsApi fetch: a
 * real 5xx/403 answer from the server's routes, never a mocked screen signal. */
let scriptedFailure: { routes: readonly string[]; status: number; error: string } | null = null;
/** Per-route scripted responses for the shared fetch: a route can stay pending
 * (real in-flight state) or answer a chosen body/status (empty document,
 * missing registry, …) instead of the fixture's default answer. */
export type AppFixtureRouteScript = Readonly<Record<string, { readonly status?: number; readonly body?: unknown; readonly pending?: boolean }>>;
let scriptedRoutes: AppFixtureRouteScript | null = null;

export function setAppFixtureFailure(failure: { routes: readonly string[]; status: number; error: string } | null): void {
  scriptedFailure = failure;
}

export function setAppFixtureRoutes(routes: AppFixtureRouteScript | null): void {
  scriptedRoutes = routes;
}

/** The single FixtureClient of this preview process. */
export function appFixtureClient(): FixtureClient {
  fixture ??= new FixtureClient();
  return fixture;
}

/** The real fixture client with a few methods scripted for one preview state:
 * every other read still goes to the FixtureClient, so a state that only needs
 * one route to hang/fail (e.g. a run ledger read) does not fake the rest. */
export function scriptedIdentityClient(overrides: Record<string, unknown>): never {
  const client = appFixtureClient();
  return new Proxy(client, {
    get(target, prop, receiver) {
      if (typeof prop === "string" && Object.prototype.hasOwnProperty.call(overrides, prop)) return overrides[prop];
      const value = Reflect.get(target, prop, receiver);
      return typeof value === "function" ? value.bind(target) : value;
    },
  }) as never;
}

/** The fetch the settings client shares: one route table over FixtureClient. */
function fixtureFetch(): FetchLike {
  return async (input, init) => {
    const client = appFixtureClient();
    const raw = String(input);
    const url = new URL(raw, "http://local");
    const path = url.pathname;
    const method = (init?.method ?? "GET").toUpperCase();
    const body = (): Record<string, unknown> => {
      try { return JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>; } catch { return {}; }
    };
    if (scriptedFailure && scriptedFailure.routes.includes(path)) return json(scriptedFailure.status, { error: scriptedFailure.error });
    if (scriptedRoutes && scriptedRoutes[path]) {
      const script = scriptedRoutes[path]!;
      if (script.pending === true) return new Promise<Response>(() => {});
      return json(script.status ?? 200, script.body ?? {});
    }
    try {
      if (method === "GET" && path === "/v1/auth/whoami") return json(200, await client.whoami());
      if (method === "GET" && path === "/v1/capabilities") return json(200, await client.capabilities());
      if (method === "GET" && path === "/v1/sessions") return json(200, await client.listSessions());
      // The chat surface's own routes, answered from the real fixture source:
      // an empty SSE stream, the event list expressed as the wire rows the
      // live server sends, the range/list fallbacks, decisions/pending inputs,
      // and the command writes the fixture accepts as no-ops.
      const sessionPath = /^\/v1\/sessions\/([^/]+)(\/.*)?$/.exec(path);
      if (sessionPath) {
        const sid = decodeURIComponent(sessionPath[1]!);
        const rest = sessionPath[2] ?? "";
        if (rest === "/events/stream" && method === "GET") {
          const body = new ReadableStream<Uint8Array>({ start(controller) { controller.close(); } });
          return new Response(body, { status: 200, headers: { "content-type": "text/event-stream" } });
        }
        if (rest === "/events" && method === "GET") {
          const after = Number(url.searchParams.get("after") ?? 0);
          const limit = Number(url.searchParams.get("limit") ?? 500);
          const events = await client.source(sid).list(after, limit);
          return json(200, { events: events.map((event) => ({ seq: event.seq, kind: event.kind, payload: event.payload })) });
        }
        if (rest === "/events/range" && method === "GET") {
          return new Response("event: range\ndata: {}\n\n", { status: 200, headers: { "content-type": "text/event-stream" } });
        }
        if (rest === "/decisions" && method === "GET") return json(200, { decisions: [] });
        if (rest === "" && method === "GET") return json(200, { sessionId: sid, pendingInputs: [] });
        if (rest === "/input" && method === "POST") return json(200, { accepted: true });
        if (rest === "/stop" && method === "POST") return json(200, { stopped: true });
        if (rest === "/retry" && method === "POST") return json(200, { accepted: true });
        if (rest.startsWith("/decisions/") && method === "POST") return json(200, { ok: true });
        if (rest.startsWith("/commands/") && method === "POST") return json(200, { ok: true });
        if (sid === "" && method === "DELETE") return json(200, { ok: true });
      }
      if (method === "POST" && path === "/v1/sessions") return json(200, { sessionId: await client.createSession() });
      if (method === "DELETE" && /^\/v1\/sessions\/[^/]+$/.test(path)) { await client.deleteSession(decodeURIComponent(path.slice("/v1/sessions/".length))); return json(200, { ok: true }); }
      if (method === "GET" && path === "/v1/settings/models") return json(200, await client.modelsSettings());
      if (method === "PUT" && path === "/v1/settings/models") {
        const payload = body();
        const document = (payload.document ?? payload) as Record<string, unknown>;
        const revision = typeof payload.expectedRevision === "number" ? payload.expectedRevision : undefined;
        return json(200, await client.saveModelsSettings(document, revision));
      }
      if (method === "DELETE" && path === "/v1/settings/models") {
        const rev = url.searchParams.get("expectedRevision");
        return json(200, await client.resetModelsSettings(rev ? Number(rev) : undefined));
      }
      if (method === "GET" && path === "/v1/providers") return json(200, await client.providers());
      if (method === "GET" && path === "/v1/models") return json(200, await client.models());
      if (method === "GET" && path === "/v1/settings/secrets") return json(200, await client.secrets());
      if (method === "GET" && path === "/v1/media/capabilities") return json(200, { configured: false, capabilities: [], env: [] });
      if (method === "GET" && path === "/v1/realtime/status") return json(503, { error: "realtime gateway is not configured" });
      if (method === "GET" && path === "/v1/settings/update") return json(200, await client.updateStatus());
      if (method === "GET" && path === "/v1/settings/update/check") return json(200, await client.checkUpdate());
      const checkpoint = /^\/v1\/sessions\/([^/]+)\/checkpoint-policy$/.exec(path);
      if (checkpoint && method === "GET") return json(200, await client.checkpointPolicy(decodeURIComponent(checkpoint[1])));
      return json(404, { error: `not served by the preview fixture: ${method} ${path}` });
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      return json(500, { error: message });
    }
  };
}

/** Boot the production store with the real fixture once per preview process. */
export function bootAppFixture(): Promise<FixtureClient> {
  if (bootPromise) return bootPromise;
  bootPromise = (async () => {
    const client = appFixtureClient();
    store.skipBootForTest();
    installedFetch = fixtureFetch();
    store.useHTTPForTest(new KeelHttp("", installedFetch));
    store.setIdentityTransport(client);
    store.setBoardTransport(client);
    store.setPluginTransport(client);
    store.setSkillsTransport(client);
    store.setCommandTransport(client);
    store.auth.set("ok");
    store.authError.set(null);
    store.authDenied.set(false);
    store.authNotice.set(null);
    const me = await client.whoami();
    baseMe = me;
    store.identity.set(me);
    resetCapabilitiesForTest();
    setClientCapabilities({
      board: true,
      "task.panel": true,
      "session.search": true,
      "session.export": true,
      "session.deliverables": true,
      "storage.manage": true,
      "storage.events": false,
      "mcp.apps": false,
    });
    setDeploymentCapabilities(await client.capabilities());
    setEffectivePermissions(me.permissions as Record<string, PermissionScope>, me.isSuperAdmin);
    // The app root installs the first-party plugin runtime (builtin Open
    // Intelligent route, OAR renderer, base slots) before first render; the
    // standalone preview host has no App root, so install it here too.
    installPluginRuntime();
    store.mode.set("http");
    store.sessionsLoading.set(false);
    await store.refreshSessions();
    return client;
  })();
  return bootPromise;
}

/** Applies the fixture's base identity/permissions synchronously from the
 * boot snapshot (a previous state may have stripped keys). Synchronous on
 * purpose: preview wrappers must install their scripted transport BEFORE the
 * screen's permission-gated effects run, or the screen reads the fixture. */
export function applyFixturePermissions(deny: readonly string[] = []): void {
  const me = baseMe ?? (baseMe = { tenantId: fixtureTenantId, accountId: fixtureCurrentAccountId, username: "lina", displayName: "李娜", kind: "human", disabled: false, isSuperAdmin: false, permissions: {} });
  const permissions = { ...(me.permissions as Record<string, PermissionScope>) };
  for (const key of deny) delete permissions[key];
  store.identity.set(me);
  setEffectivePermissions(permissions, me.isSuperAdmin);
}

/** Forget per-session UI state between preview scenarios (module singletons
 * outlive a mount in the preview process). */
export function resetAppPreview(): void {
  scriptedFailure = null;
  scriptedRoutes = null;
  const client = appFixtureClient();
  store.setIdentityTransport(client);
  store.setBoardTransport(client);
  store.setPluginTransport(client);
  store.setSkillsTransport(client);
  store.setCommandTransport(client);
  setSandboxFetch(null);
  closePalette();
  paletteOpen.set(false);
  pickerOpen.set(false);
  cancelConfirm();
  resetSharesForTest();
  identityAccess.resetForTest();
  botAccess.resetForTest();
  resetTeamsUi();
  resetRunUi();
  resetBotsUi();
  selectPluginPage(null);
  notificationPanelOpen.set(false);
  soundSettingsOpen.set(false);
  modelPickerPendingSwitch.set(null);
  boardStore.reset();
  resetSandboxesForTest();
  workNavigation.clearSession();
  store.sessionSelection.set(null);
  store.turnError.set(null);
  store.notice.set(null);
  store.routeSettingsSection.set(null);
  store.routeObjectId.set(null);
  store.routeRunId.set(null);
  store.routeBoardView.set("queue");
  store.routeSection.set("accounts");
  store.routeSearch.set("");
  resetPermissions();
}

export const APP_PREVIEW_IDENTITY = {
  tenantId: fixtureTenantId,
  accountId: fixtureCurrentAccountId,
  displayName: "李娜",
  username: "lina",
};
