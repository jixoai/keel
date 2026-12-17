// The store's auth stage machine against the real KeelHttp: login loads whoami
// into `can()`, must-change holds the gate, logout clears every local trace.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { KeelHttp, type FetchLike } from "./http";
import { can, effectivePermissions } from "./permissions";
import { store } from "./store";

// The sign-out notice follows the client locale; pin the language asserted.
setLocale("zh-CN");

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

let mustChange = false;
let whoamiPermissions: Record<string, string> = { "session.read": "own" };
let expired = false;
// Held plugin inventory read: a plugin read in flight across a logout.
let pluginGate: Promise<void> | null = null;
let pluginCalls = 0;
const deferred = (): { promise: Promise<void>; release: () => void } => {
  let release: () => void = () => {};
  const promise = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { promise, release };
};

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));

const waitFor = async (predicate: () => boolean, what: string, timeoutMs = 2000): Promise<void> => {
  const start = Date.now();
  for (;;) {
    if (predicate()) return;
    if (Date.now() - start > timeoutMs) throw new Error(`timed out waiting for ${what}`);
    await sleep(5);
  }
};

const fetchImpl: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  const method = (init?.method ?? "GET").toUpperCase();
  switch (`${method} ${path}`) {
    case "GET /v1/auth/session":
      return json(200, { authenticated: false, mode: "required" });
    case "POST /v1/auth/login":
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_test",
        mustChangePassword: mustChange,
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    case "GET /v1/auth/whoami":
      return json(200, {
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", displayName: "管理员", kind: "human", isSuperAdmin: false },
        permissions: whoamiPermissions,
      });
    case "GET /v1/capabilities":
      return json(200, { features: {} });
    case "GET /v1/sessions":
      return expired ? json(401, { error: "authentication required", code: "invalid_session" }) : json(200, { sessions: [] });
    case "POST /v1/auth/logout":
      return json(200, { authenticated: false });
    case "GET /v1/plugins":
      pluginCalls += 1;
      if (pluginGate) await pluginGate;
      return json(200, { plugins: [], packages: [], triggers: [] });
    case "GET /v1/triggers":
      return json(200, { triggers: [] });
    default:
      return json(404, { error: "not found" });
  }
};

const prepare = () => {
  mustChange = false;
  whoamiPermissions = { "session.read": "own" };
  expired = false;
  pluginGate = null;
  pluginCalls = 0;
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  store.resetAuthForTest();
  store.auth.set("required");
};

test("login: whoami feeds can(); an unheld key stays hidden", async () => {
  prepare();
  expect(can("session.read")).toBe(false); // fail closed before the read
  const ok = await store.login("admin", "correct-password-123");
  expect(ok).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.identity()?.username).toBe("admin");
  expect(can("session.read")).toBe(true);
  expect(can("bot.manage")).toBe(false);
  expect(effectivePermissions()).toEqual({ "session.read": "own" });
});

test("must-change: login holds the gate and loads no permissions", async () => {
  prepare();
  mustChange = true;
  const ok = await store.login("admin", "correct-password-123");
  expect(ok).toBe(true);
  expect(store.auth()).toBe("must-change");
  expect(can("session.read")).toBe(false);
});

test("logout: the server session and every local fact are cleared", async () => {
  prepare();
  await store.login("admin", "correct-password-123");
  expect(can("session.read")).toBe(true);
  await store.logout();
  expect(store.auth()).toBe("required");
  expect(store.identity()).toBe(null);
  expect(store.sessions()).toEqual([]);
  expect(can("session.read")).toBe(false);
  expect(store.authNotice()).toContain("已安全退出登录");
});

test("session expiry: a 401 returns to the gate with a reason, not a blank list", async () => {
  prepare();
  await store.login("admin", "correct-password-123");
  expired = true;
  await store.refreshSessions();
  expect(store.auth()).toBe("required");
  expect(store.identity()).toBe(null);
  expect(store.sessions()).toEqual([]);
  expect(store.authNotice()).toContain("会话已过期");
});

test("sessions: a stale 401 from the previous account cannot gate a replacement login", async () => {
  const held401 = deferred();
  let sessionCalls = 0;
  let whoamiCalls = 0;
  const fetchImpl: FetchLike = async (input, init) => {
    const path = String(input).split("?")[0];
    const method = (init?.method ?? "GET").toUpperCase();
    switch (`${method} ${path}`) {
      case "GET /v1/sessions":
        sessionCalls += 1;
        if (sessionCalls === 1) {
          // Account A's read is held; it answers 401 only after B signs in.
          await held401.promise;
          return json(401, { error: "authentication required", code: "invalid_session" });
        }
        return json(200, { sessions: [] });
      case "GET /v1/auth/whoami":
        whoamiCalls += 1;
        return json(200, {
          tenantId: "t-1",
          account: { id: "acc-b", username: "admin", displayName: "管理员", kind: "human" },
          permissions: { "session.read": "own" },
        });
      case "POST /v1/auth/login":
        return json(200, {
          authenticated: true,
          mode: "required",
          token: "keel_sess_b",
          tenantId: "t-1",
          account: { id: "acc-b", username: "admin", displayName: "管理员", isSuperAdmin: false },
        });
      case "GET /v1/capabilities":
        return json(200, { features: {} });
      default:
        return json(404, { error: "not found" });
    }
  };
  const client = new KeelHttp("", fetchImpl);
  store.useHTTPForTest(client);
  store.resetAuthForTest();
  store.auth.set("ok");

  // Account A's session-list read is in flight and held.
  const stale = store.refreshSessions();
  await waitFor(() => sessionCalls === 1, "account A session read in flight");

  // Account B signs in. Its first list read must be a fresh request, not A's
  // held promise: finishSignIn invalidates the previous session's read.
  const signing = store.login("admin", "b-password");
  await waitFor(() => whoamiCalls === 1 && store.identity()?.accountId === "acc-b", "B identity loaded");
  await sleep(60);

  // A's 401 lands while B is signed in. It belongs to the ended session: it
  // must not gate B, clear the bearer or its permissions.
  held401.release();
  await stale;
  expect(await signing).toBe(true);
  await sleep(80);

  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(client.token()).toBe("keel_sess_b");
  expect(can("session.read")).toBe(true);
  expect(store.authNotice()).toBe(null);
  expect(store.sessionsLoading()).toBe(false);
  // B's list was read by its own request, not coalesced with A's held read.
  expect(sessionCalls).toBe(2);
});

test("transport replacement: a held old-client 401 cannot gate the replacement", async () => {
  const held401 = deferred();
  let oldSessionCalls = 0;
  let oldSent = false;
  const oldFetch: FetchLike = async (input, init) => {
    const path = String(input).split("?")[0];
    const method = (init?.method ?? "GET").toUpperCase();
    switch (`${method} ${path}`) {
      case "POST /v1/auth/login":
        return json(200, {
          authenticated: true,
          mode: "required",
          token: "keel_sess_a",
          tenantId: "t-1",
          account: { id: "a-1", username: "admin", displayName: "管理员", isSuperAdmin: false },
        });
      case "GET /v1/auth/whoami":
        return json(200, {
          tenantId: "t-1",
          account: { id: "a-1", username: "admin", displayName: "管理员", kind: "human", isSuperAdmin: false },
          permissions: { "session.read": "own" },
        });
      case "GET /v1/capabilities":
        return json(200, { features: {} });
      case "GET /v1/sessions":
        oldSessionCalls += 1;
        if (oldSessionCalls === 1) return json(200, { sessions: [] });
        // The read from the old client is held; it answers 401 only after the
        // host installed the replacement transport.
        oldSent = true;
        await held401.promise;
        return json(401, { error: "authentication required", code: "invalid_session" });
      default:
        return json(404, { error: "not found" });
    }
  };
  const newFetch: FetchLike = async (input, init) => {
    const path = String(input).split("?")[0];
    const method = (init?.method ?? "GET").toUpperCase();
    if (`${method} ${path}` === "GET /v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  };

  const oldClient = new KeelHttp("", oldFetch);
  store.useHTTPForTest(oldClient);
  store.resetAuthForTest();
  store.auth.set("required");
  let clears = 0;
  store.registerSessionClearer(() => {
    clears += 1;
  });

  expect(await store.login("admin", "a-password")).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("a-1");
  expect(can("session.read")).toBe(true);
  expect(oldClient.token()).toBe("keel_sess_a");

  // The old client's next list read is in flight and held.
  const oldRead = store.refreshSessions();
  await waitFor(() => oldSent, "old-client session read in flight");

  // The host swaps the transport (an embedded ChatView installing its own);
  // no sign-in happens after it. The store stays signed in on the account.
  store.installChatTransport({ fetch: newFetch });
  expect(store.auth()).toBe("ok");

  // The old client's 401 lands only now. It was sent under the replaced
  // transport's session epoch: it must not gate the replacement, clear the
  // bearer/permissions or run a session teardown.
  held401.release();
  await oldRead;
  await sleep(80);

  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("a-1");
  expect(can("session.read")).toBe(true);
  expect(oldClient.token()).toBe("keel_sess_a");
  expect(clears).toBe(0);
  expect(store.authNotice()).toBe(null);
});

test("plugins: a plugin read held across a logout does not wedge the next account", async () => {
  prepare();
  const held = deferred();
  pluginGate = held.promise;
  const first = store.loadPlugins();
  // The inventory read is in flight, and the loading face is up.
  expect(pluginCalls).toBe(1);
  expect(store.pluginsLoading()).toBe(true);

  // The session ends mid-read: the teardown must drop the loading face the
  // stale request will never clear (its finally is token-guarded).
  await store.logout();
  expect(store.pluginsLoading()).toBe(false);
  held.release();
  await first.catch(() => undefined);
  expect(store.pluginsLoading()).toBe(false);

  // The next account's read is not blocked by the previous session's flag.
  pluginGate = null;
  await store.loadPlugins();
  expect(pluginCalls).toBe(2);
  expect(store.pluginsLoading()).toBe(false);
});

test("login: an old request's 401 released while sign-in is in flight cannot clear B", async () => {
  const old401 = deferred();
  const loginGate = deferred();
  let oldSent = false;
  let loginCalls = 0;
  let clears = 0;
  const fetchImpl: FetchLike = async (input, init) => {
    const path = String(input).split("?")[0];
    const method = (init?.method ?? "GET").toUpperCase();
    switch (`${method} ${path}`) {
      case "POST /v1/auth/login":
        loginCalls += 1;
        await loginGate.promise;
        return json(200, {
          authenticated: true,
          mode: "required",
          token: "keel_sess_b",
          tenantId: "t-1",
          account: { id: "acc-b", username: "admin", displayName: "管理员", isSuperAdmin: false },
        });
      case "GET /v1/plugins":
        oldSent = true;
        await old401.promise;
        return json(401, { error: "invalid session", code: "invalid_session" });
      case "GET /v1/auth/whoami":
        return json(200, {
          tenantId: "t-1",
          account: { id: "acc-b", username: "admin", displayName: "管理员", kind: "human" },
          permissions: { "session.read": "own" },
        });
      case "GET /v1/capabilities":
        return json(200, { features: {} });
      case "GET /v1/sessions":
        return json(200, { sessions: [] });
      default:
        return json(404, { error: "not found" });
    }
  };
  const client = new KeelHttp("", fetchImpl);
  store.useHTTPForTest(client);
  store.resetAuthForTest();
  store.auth.set("ok");
  store.registerSessionClearer(() => {
    clears += 1;
  });

  // The session being replaced has a request in flight; its 401 is held.
  const late = client.request("/v1/plugins").catch((error) => error);
  await waitFor(() => oldSent, "old request in flight");

  // B's sign-in begins; its answer is held so the 401 lands mid-transition.
  const signing = store.login("admin", "correct-password-123");
  await waitFor(() => loginCalls === 1, "login in flight");

  // Releasing the old 401 here must not run a 401-driven teardown: the epoch
  // already moved when the sign-in began.
  old401.release();
  await sleep(40);
  expect(clears).toBe(0);
  expect(store.auth()).toBe("ok");
  expect(store.authNotice()).toBe(null);

  loginGate.release();
  expect(await signing).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(client.token()).toBe("keel_sess_b");
  await late;
});
