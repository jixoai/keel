// The local desktop's administrator session against the real KeelHttp
// (change keel-local-admin, issue #148): a fresh boot enters without a
// credential form; logout and a password switch stick across a reload; the
// explicit "continue as local administrator" entry restores it. `can()`
// follows the whoami answer, so these cases assert the admin set through the
// same gate the product uses.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { KeelHttp, currentSessionToken, rememberLocalLogoutPending, type FetchLike } from "./http";
import { can } from "./permissions";
import { store } from "./store";

// The refusal sentences are user-facing copy and follow the client locale;
// pin the language this suite's assertions are written in.
setLocale("zh-CN");

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

type TimerCallback = (...args: unknown[]) => void;

/**
 * Run `body` with `setTimeout` captured instead of scheduled. Firing the
 * returned callbacks is the deterministic form of "wait and see whether a
 * retry loop appears": it does not depend on a 20ms wall-clock window, and a
 * retry scheduled at any delay is observed.
 */
async function captureTimers(body: () => Promise<void>): Promise<TimerCallback[]> {
  const realSetTimeout = globalThis.setTimeout;
  const pending: TimerCallback[] = [];
  (globalThis as { setTimeout: typeof setTimeout }).setTimeout = ((
    callback: TimerCallback,
    _ms?: number,
    ...args: unknown[]
  ) => {
    pending.push(() => callback(...args));
    return 0 as unknown as ReturnType<typeof setTimeout>;
  }) as typeof setTimeout;
  try {
    await body();
  } finally {
    (globalThis as { setTimeout: typeof setTimeout }).setTimeout = realSetTimeout;
  }
  return pending;
}

/** Flush promise reactions so a same-tick retry would have run. */
async function flushMicrotasks(): Promise<void> {
  for (let i = 0; i < 8; i += 1) await Promise.resolve();
}

const localAdminAccount = {
  id: "00000000-0000-0000-0000-00000000a002",
  username: "local-admin",
  displayName: "Local Admin",
  isSuperAdmin: true,
};

const localAdminSession = () => ({
  authenticated: true,
  mode: "local-only",
  localAdmin: true,
  localEntryAvailable: true,
  tenantId: "t-local",
  account: localAdminAccount,
});

const claimedSession = () => ({
  ...localAdminSession(),
  token: "keel_sess_local",
  sessionId: "s-local",
  expiresAt: "2030-01-01T00:00:00Z",
});

const switchedSession = () => ({
  authenticated: false,
  mode: "local-only",
  localEntryAvailable: true,
});

let sessionDoc: Record<string, unknown> = {};
let whoamiDoc: Record<string, unknown> = {};
let claimCalls = 0;
let loginCalls = 0;
let logoutCalls = 0;
let claimHeader: string | null = null;
let claimFail: "http-500" | "network" | null = null;
let logoutFail = false;
let logoutLostResponse = false;

const fetchImpl: FetchLike = async (input, init) => {
  const path = String(input).split("?")[0];
  const method = (init?.method ?? "GET").toUpperCase();
  switch (`${method} ${path}`) {
    case "GET /v1/auth/session":
      return json(200, sessionDoc);
    case "POST /v1/auth/local-session": {
      claimCalls += 1;
      const raw = init?.headers;
      claimHeader =
        raw instanceof Headers
          ? raw.get("X-Keel-Local-Session")
          : ((raw as Record<string, string> | undefined)?.["X-Keel-Local-Session"] ?? null);
      // The native claim's failure paths (issue #198): the server answers 500,
      // or the request never gets an answer. Both must land on the native
      // retry face, not the credential form.
      if (claimFail === "http-500") return json(500, { error: "internal_error" });
      if (claimFail === "network") throw new TypeError("network connection lost");
      sessionDoc = claimedSession();
      return json(200, claimedSession());
    }
    case "POST /v1/auth/login":
      loginCalls += 1;
      sessionDoc = { authenticated: false, mode: "local-only", localEntryAvailable: true };
      whoamiDoc = {
        tenantId: "t-local",
        account: { id: "acc-operator", username: "operator", displayName: "Operator", kind: "human", isSuperAdmin: false },
        permissions: { "session.read": "own" },
      };
      return json(200, {
        authenticated: true,
        mode: "local-only",
        localEntryAvailable: true,
        token: "keel_sess_operator",
        tenantId: "t-local",
        account: { id: "acc-operator", username: "operator", displayName: "Operator", isSuperAdmin: false },
      });
    case "POST /v1/auth/logout":
      logoutCalls += 1;
      if (logoutFail) return json(500, { error: "internal_error" });
      // The server commits the opt-out, then the answer never reaches the
      // client (a lost response / network drop).
      sessionDoc = switchedSession();
      if (logoutLostResponse) throw new TypeError("network connection lost");
      return json(200, { authenticated: false, mode: "local-only", localEntryAvailable: true });
    case "GET /v1/auth/whoami":
      return json(200, whoamiDoc);
    case "GET /v1/capabilities":
      return json(200, { features: {} });
    case "GET /v1/sessions":
      return json(200, { sessions: [] });
    default:
      return json(404, { error: "not found" });
  }
};

const prepare = (doc: Record<string, unknown>, whoami: Record<string, unknown>, native = false) => {
  sessionDoc = doc;
  whoamiDoc = whoami;
  claimCalls = 0;
  loginCalls = 0;
  logoutCalls = 0;
  claimHeader = null;
  claimFail = null;
  logoutFail = false;
  logoutLostResponse = false;
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  store.resetAuthForTest();
  // `resetAuthForTest` restores the launch fact (false in this test host);
  // a native case plays the packaged shell explicitly.
  store.setNativeShellForTest(native);
};

const localAdminWhoami = () => ({
  tenantId: "t-local",
  account: { ...localAdminAccount, kind: "local" },
  permissions: { "app.read": "all", "session.read": "all", "board.read": "all" },
});

test("本机模式：启动即进入主界面并取得管理员会话，无凭证表单", async () => {
  prepare(localAdminSession(), localAdminWhoami());

  await store.reconnect();

  // The store claims the real local-admin session exactly once on boot, with
  // the CSRF preflight header a cross-site simple POST cannot set.
  expect(claimCalls).toBe(1);
  expect(claimHeader).toBe("1");
  expect(loginCalls).toBe(0);
  expect(store.auth()).toBe("ok");
  expect(store.localMode()).toBe(true);
  expect(store.localAdmin()).toBe(true);
  expect(store.identity()?.username).toBe("local-admin");
  // can() is the admin set, not a name check.
  expect(can("app.read")).toBe(true);
  expect(can("session.read")).toBe(true);
  expect(can("board.read")).toBe(true);
  // The claimed session is the transport's bearer.
  expect(currentSessionToken()).toBe("keel_sess_local");
});

test("本机模式：退出后停在登录门，刷新不会静默恢复本机管理员", async () => {
  prepare(localAdminSession(), localAdminWhoami());
  await store.reconnect();
  expect(store.auth()).toBe("ok");

  await store.logout();
  expect(store.auth()).toBe("required");
  expect(store.localAdmin()).toBe(false);
  expect(store.localEntryAvailable()).toBe(true);
  expect(store.authNotice()).toContain("已安全退出登录");
  const afterLogout = claimCalls;

  // A reload probes the same deployment; the server answers anonymous, and the
  // store must not silently claim the local admin again.
  await store.reconnect();
  expect(store.auth()).toBe("required");
  expect(store.localAdmin()).toBe(false);
  expect(claimCalls).toBe(afterLogout);
});

test("本机模式：退出失败不谎报成功，下次探测先重试 opt-out", async () => {
  prepare(localAdminSession(), localAdminWhoami());
  await store.reconnect();
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);

  logoutFail = true;
  const ok = await store.logout();
  // The server never confirmed, so the app must stay signed in and must not
  // show the success sentence.
  expect(ok).toBe(false);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);
  expect(store.authNotice()).toBe(null);
  expect(store.localLogoutPending()).toBe(true);
  expect(store.authError()).toContain("退出登录没有完成");
  const afterFailure = claimCalls;

  // The next boot retries the opt-out before it may map the ambient local
  // admin back into the app.
  logoutFail = false;
  await store.reconnect();
  expect(store.auth()).toBe("required");
  expect(store.localAdmin()).toBe(false);
  expect(store.localLogoutPending()).toBe(false);
  expect(claimCalls).toBe(afterFailure);
});

test("本机模式：退出响应丢失但服务端已 opt-out，刷新停在登录门", async () => {
  prepare(localAdminSession(), localAdminWhoami());
  await store.reconnect();
  expect(store.auth()).toBe("ok");

  // The server commits the opt-out, but both the logout answer and the retry
  // answer are lost. The reload must still land at the gate because the
  // session document is anonymous, and it must not claim.
  logoutLostResponse = true;
  const ok = await store.logout();
  expect(ok).toBe(false);
  expect(store.auth()).toBe("ok");
  expect(store.localLogoutPending()).toBe(true);
  const beforeReload = claimCalls;

  await store.reconnect();
  expect(store.auth()).toBe("required");
  expect(store.localAdmin()).toBe(false);
  expect(store.localLogoutPending()).toBe(true);
  expect(claimCalls).toBe(beforeReload);
});

test("本机模式：没有传输客户端时退出不谎报成功", async () => {
  prepare(localAdminSession(), localAdminWhoami());
  await store.reconnect();
  expect(store.auth()).toBe("ok");

  store.useHTTPForTest(null);
  const ok = await store.logout();
  expect(ok).toBe(false);
  expect(store.auth()).toBe("ok");
  expect(store.authNotice()).toBe(null);
  expect(store.authError()).toContain("无法退出登录");
});

test("本机模式：显式「以本机管理员继续」恢复管理员身份", async () => {
  prepare(switchedSession(), localAdminWhoami());
  await store.reconnect();
  expect(store.auth()).toBe("required");
  expect(store.localEntryAvailable()).toBe(true);
  expect(claimCalls).toBe(0);

  const ok = await store.enterLocalAdmin();
  expect(ok).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);
  expect(store.identity()?.username).toBe("local-admin");
  expect(can("app.read")).toBe(true);
});

test("本机模式：切到密码账号后刷新仍是该账号，不回弹本机管理员", async () => {
  prepare(switchedSession(), {});
  await store.reconnect();
  expect(store.auth()).toBe("required");

  const ok = await store.login("operator", "correct-password-123");
  expect(ok).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(false);
  expect(store.identity()?.username).toBe("operator");
  expect(can("session.read")).toBe(true);
  expect(can("app.read")).toBe(false);

  // A reload without the password bearer starts at the gate (the stub now
  // answers anonymous); the local admin is never re-claimed.
  store.resetAuthForTest();
  await store.reconnect();
  expect(store.auth()).toBe("required");
  expect(store.localAdmin()).toBe(false);
  expect(claimCalls).toBe(0);
});

// ---- the native shell (issue #189) ----------------------------------------

test("原生壳：无会话启动自动以本机管理员进入，不停在登录门", async () => {
  prepare(switchedSession(), localAdminWhoami(), true);
  await store.reconnect();

  // The native flag is the launch fact (played by the test seam), not the
  // session document.
  expect(store.nativeShell()).toBe(true);
  // The store claims the explicit local entry itself; there is no `login()`
  // and no form.
  expect(claimCalls).toBe(1);
  expect(loginCalls).toBe(0);
  expect(store.auth()).toBe("ok");
  expect(store.localMode()).toBe(true);
  expect(store.localAdmin()).toBe(true);
  expect(store.identity()?.username).toBe("local-admin");
  expect(can("app.read")).toBe(true);
});

test("原生壳：残留的密码账号会话被本机管理员身份覆盖", async () => {
  const operatorSession = {
    authenticated: true,
    mode: "local-only",
    localEntryAvailable: true,
    token: "keel_sess_operator",
    sessionId: "s-operator",
    tenantId: "t-local",
    account: { id: "acc-operator", username: "operator", displayName: "Operator", isSuperAdmin: false },
  };
  prepare(operatorSession, localAdminWhoami(), true);

  await store.reconnect();

  // The native app locks the local administrator: a leftover password bearer
  // (an older build's session, or the same OS user's browser login) is
  // replaced by a fresh local-admin session, not entered with.
  expect(claimCalls).toBe(1);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);
  expect(store.identity()?.username).toBe("local-admin");
  expect(can("app.read")).toBe(true);
});

test("原生壳：旧的退出待确认标记被忽略，不调用 logout 且仍自动进入", async () => {
  prepare(switchedSession(), localAdminWhoami(), true);
  // A previous (now removed) native logout could have left this flag in
  // storage. The native shell has no logout control, so it must neither retry
  // an opt-out nor stop at the gate.
  rememberLocalLogoutPending(true);

  await store.reconnect();

  expect(logoutCalls).toBe(0);
  expect(claimCalls).toBe(1);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);
  expect(store.localLogoutPending()).toBe(false);
});

test("原生壳：claim 500 落到 native 重试面，不回退密码登录", async () => {
  prepare(switchedSession(), localAdminWhoami(), true);
  claimFail = "http-500";

  const retryTimers = await captureTimers(() => store.reconnect());

  // A failed claim is not a lost identity and not a reason to show a form:
  // the launch is still native, so the native gate owns the retry.
  expect(store.nativeShell()).toBe(true);
  expect(store.auth()).toBe("required");
  expect(store.authError()).toContain("无法以本机管理员进入");
  expect(store.authError()).toContain("请重试");
  expect(store.identity()).toBe(null);
  expect(store.localAdmin()).toBe(false);
  expect(can("app.read")).toBe(false);
  expect(claimCalls).toBe(1);
  expect(loginCalls).toBe(0);

  // The failed probe does not start a retry loop: the retry face's button is
  // the only retry, so another claim does not appear on its own. Fire every
  // timer the probe scheduled (deterministic, no 20ms wall-clock window).
  for (const fire of retryTimers) fire();
  await flushMicrotasks();
  expect(claimCalls).toBe(1);

  // The reader retries (`NativeAdminGate`'s 重试 calls reconnect) after the
  // server recovers; the claim runs once more and enters without a credential
  // exchange.
  claimFail = null;
  await store.reconnect();
  expect(claimCalls).toBe(2);
  expect(loginCalls).toBe(0);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);
  expect(store.identity()?.username).toBe("local-admin");
  expect(store.authError()).toBe(null);
});

test("原生壳：claim 网络错误同样落到重试面，身份不发明", async () => {
  prepare(switchedSession(), localAdminWhoami(), true);
  claimFail = "network";

  await store.reconnect();

  expect(store.nativeShell()).toBe(true);
  expect(store.auth()).toBe("required");
  expect(store.authError()).toContain("无法以本机管理员进入");
  expect(store.authError()).toContain("network connection lost");
  expect(store.identity()).toBe(null);
  expect(store.localAdmin()).toBe(false);
  expect(claimCalls).toBe(1);
  expect(loginCalls).toBe(0);

  // The retry face's reconnect is the only retry: after the service recovers
  // it claims once more and enters without a credential exchange.
  claimFail = null;
  await store.reconnect();
  expect(claimCalls).toBe(2);
  expect(loginCalls).toBe(0);
  expect(store.auth()).toBe("ok");
  expect(store.localAdmin()).toBe(true);
  expect(store.identity()?.username).toBe("local-admin");
  expect(store.authError()).toBe(null);
});

test("Web（非原生）：无会话启动停在登录门，不自动 claim", async () => {
  prepare(switchedSession(), localAdminWhoami(), false);
  await store.reconnect();

  expect(store.nativeShell()).toBe(false);
  expect(claimCalls).toBe(0);
  expect(store.auth()).toBe("required");
  expect(store.localEntryAvailable()).toBe(true);
});
