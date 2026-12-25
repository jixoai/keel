// The identity invalidation stream's client behavior — change keel-harness-v2.
//
// These cases pin the acceptance facts the server tests cannot: a fact re-reads
// the loaded projections without a manual refresh, a stale fact stays
// quiet until the board was opened, a burst coalesces into one re-read,
// heartbeats do not cause requests, and a 401 closes the stream for good (no
// reconnect with the old cookie) while returning to the login gate.
import { expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { botAccess } from "./bots";
import { KeelApiError, KeelHttp, currentSessionToken, type FetchLike } from "./http";
import { identityAccess } from "./identity-access";
import { identityStream, resetIdentityStreamForTest } from "./identity-stream";

// The session-expiry notice follows the client locale; pin the language asserted.
setLocale("zh-CN");
import { can, setEffectivePermissions } from "./permissions";
import { resetSharesForTest } from "./shares";
import { store } from "./store";

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));

const waitFor = async (predicate: () => boolean, what: string, timeoutMs = 2000): Promise<number> => {
  const start = Date.now();
  for (;;) {
    if (predicate()) return Date.now() - start;
    if (Date.now() - start > timeoutMs) throw new Error(`timed out waiting for ${what}`);
    await sleep(5);
  }
};

const json = (status: number, body: unknown) => ({
  ok: status >= 200 && status < 300,
  status,
  headers: { get: () => null },
  json: async () => body,
  text: async () => JSON.stringify(body),
});

const frame = (kind: string): string =>
  `event: identity\ndata: ${JSON.stringify({ kind, at: new Date().toISOString() })}\n\n`;

/** A live SSE body whose chunks the case pushes by hand. */
const liveStream = () => {
  const chunks: string[] = [];
  let notify: (() => void) | null = null;
  let closed = false;
  return {
    body: {
      getReader: () => ({
        read: async () => {
          for (;;) {
            if (chunks.length) {
              const text = chunks.shift() as string;
              return { done: false, value: new Uint8Array([...text].map((c) => c.charCodeAt(0))) };
            }
            if (closed) return { done: true, value: undefined };
            await new Promise<void>((resolve) => {
              notify = resolve;
            });
          }
        },
        releaseLock: () => {},
        cancel: async () => {},
      }),
    },
    push: (text: string) => {
      chunks.push(text);
      notify?.();
      notify = null;
    },
    close: () => {
      closed = true;
      notify?.();
      notify = null;
    },
  };
};

const setup = (
  fetchImpl: FetchLike,
  permissions: Record<string, "own" | "team" | "tenant" | "all"> = { "app.read": "tenant" },
): void => {
  resetIdentityStreamForTest();
  identityAccess.resetForTest();
  botAccess.resetForTest();
  resetSharesForTest();
  store.skipBootForTest();
  store.useHTTPForTest(new KeelHttp("", fetchImpl));
  store.resetAuthForTest();
  setEffectivePermissions(permissions, false);
  store.auth.set("ok");
};

test("identity stream: an accounts fact re-reads accounts within 2s, once per burst", async () => {
  const stream = liveStream();
  let streamRequests = 0;
  let accountCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      streamRequests += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/accounts") {
      accountCalls += 1;
      return json(200, {
        accounts: [
          {
            accountId: "acc-1",
            username: "lina",
            displayName: "李娜",
            kind: "human",
            isSuperAdmin: false,
          },
        ],
      });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "account.read": "tenant" });
  await identityAccess.loadAccounts();
  expect(accountCalls).toBe(1);

  identityStream.sync("ok");
  expect(streamRequests).toBeGreaterThanOrEqual(1);
  expect(identityStream.state()).toBe("connecting");

  const elapsed = await waitFor(() => accountCalls === 1 && identityStream.state() === "open", "stream open");
  expect(elapsed).toBeLessThan(2000);

  stream.push(frame("accounts"));
  const latency = await waitFor(() => accountCalls === 2, "accounts re-read");
  expect(latency).toBeLessThan(2000);

  // A burst of the same fact inside one coalescing window is one request.
  stream.push(frame("accounts"));
  stream.push(frame("accounts"));
  stream.push(frame("accounts"));
  await waitFor(() => accountCalls === 3, "coalesced re-read");
  await sleep(120);
  expect(accountCalls).toBe(3);

  identityStream.stop();
  expect(identityStream.state()).toBe("closed");
});

test("identity stream: a permissions fact re-reads whoami and revokes the local capability", async () => {
  const stream = liveStream();
  let whoamiCalls = 0;
  let groupCalls = 0;
  let accountCalls = 0;
  let whoamiPermissions: Record<string, string> = {
    "app.read": "tenant",
    "account.read": "tenant",
    "permission.read": "tenant",
    "session.read": "own",
  };
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      whoamiCalls += 1;
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: whoamiPermissions,
      });
    }
    if (path === "/v1/accounts") {
      accountCalls += 1;
      return json(200, { accounts: [] });
    }
    if (path === "/v1/permission-groups") {
      groupCalls += 1;
      return json(200, { groups: [] });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, {
    "app.read": "tenant",
    "account.read": "tenant",
    "permission.read": "tenant",
  });
  await store.loadIdentity();
  expect(whoamiCalls).toBe(1);
  identityAccess.ensureIndexes();
  await waitFor(() => !identityAccess.accountsLoading() && !identityAccess.groupsLoading(), "indexes");
  expect(accountCalls).toBe(1);
  expect(groupCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  // The server's next whoami answer no longer carries session.read. The fact
  // alone must make the UI's can() follow the server within 2s.
  whoamiPermissions = {
    "app.read": "tenant",
    "account.read": "tenant",
    "permission.read": "tenant",
  };
  stream.push(frame("permissions"));
  const latency = await waitFor(() => whoamiCalls >= 2, "whoami re-read");
  expect(latency).toBeLessThan(2000);
  await waitFor(() => identityAccess.groupsLoading() === false && groupCalls >= 2, "groups re-read");
  expect(groupCalls).toBeGreaterThanOrEqual(2);
  expect(accountCalls).toBeGreaterThanOrEqual(2);
  // loadIdentity recorded the new effective set: the revoked capability is no
  // longer offered, while app.read keeps the stream alive.
  expect(can("session.read")).toBe(false);
  expect(can("app.read")).toBe(true);

  identityStream.stop();
});

test("identity stream: losing session.read closes the open session", async () => {
  const stream = liveStream();
  let whoamiCalls = 0;
  let whoamiPermissions: Record<string, string> = {
    "app.read": "tenant",
    "session.read": "own",
  };
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      whoamiCalls += 1;
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: whoamiPermissions,
      });
    }
    // The open's own stream read is out of scope here: the session is open
    // (activeId set) before attach settles, and the revocation must close it
    // regardless of whether a transcript arrived.
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "session.read": "tenant" });
  void store.openSession("s-open");
  await waitFor(() => store.activeId() === "s-open", "session open");

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  // The server's next whoami answer no longer carries session.read: the open
  // session must not outlive the key (DESIGN work-ia 687-689).
  whoamiPermissions = { "app.read": "tenant" };
  stream.push(frame("permissions"));
  await waitFor(() => whoamiCalls >= 1, "whoami re-read");
  await waitFor(() => store.activeId() === null, "the revoked session to close");
  expect(can("session.read")).toBe(false);
  expect(store.conversation()).toBe(null);

  identityStream.stop();
});

test("identity stream: a sessions fact refreshes the session list; heartbeats do nothing", async () => {
  const stream = liveStream();
  let sessionCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      return json(200, { sessions: [] });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "session.read": "tenant" });
  await store.refreshSessions();
  expect(sessionCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  // Keepalives are comments: they must not wake a single request.
  stream.push(": heartbeat 2026-11-22T00:00:00Z\n\n");
  await sleep(120);
  expect(sessionCalls).toBe(1);

  stream.push(frame("sessions"));
  expect(await waitFor(() => sessionCalls === 2, "session list re-read")).toBeLessThan(2000);

  stream.push(frame("sessions"));
  stream.push(frame("sessions"));
  await waitFor(() => sessionCalls === 3, "coalesced session re-read");
  await sleep(120);
  expect(sessionCalls).toBe(3);

  identityStream.stop();
});

test("identity stream: a reconnect re-reads loaded projections (facts are not replayed)", async () => {
  const streams: Array<ReturnType<typeof liveStream>> = [];
  let streamRequests = 0;
  let sessionCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      streamRequests += 1;
      const stream = liveStream();
      streams.push(stream);
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "session.read": "tenant" },
      });
    }
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      return json(200, { sessions: [] });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "session.read": "tenant" });
  await store.refreshSessions();
  expect(sessionCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  // The server/proxy drops the connection; the stream reconnects with backoff.
  streams[0].close();
  await waitFor(() => streamRequests >= 2 && identityStream.state() === "open", "reconnect", 4000);
  // On the second open every loaded projection is re-read once: the gap's facts
  // are not replayed by the server.
  await waitFor(() => sessionCalls >= 2, "resync after reconnect", 4000);

  identityStream.stop();
});

test("identity stream: a 401 closes it, never reconnects, and returns to the login gate", async () => {
  let streamRequests = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      streamRequests += 1;
      return { ok: false, status: 401, headers: { get: () => null }, body: null };
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl);
  expect(store.auth()).toBe("ok");
  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "closed", "stream closed");
  expect(streamRequests).toBe(1);
  expect(store.auth()).toBe("required");
  expect(store.identity()).toBe(null);

  // The reconnect backoff would have fired by now; a dead cookie must not.
  await sleep(900);
  expect(streamRequests).toBe(1);
  expect(identityStream.state()).toBe("closed");
});

test("identity stream: a late 401 from the previous account does not log out the new one", async () => {
  const held = deferred();
  let whoamiCalls = 0;
  const fetchImpl = (async (input: unknown, init?: { method?: string }) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: null };
    }
    if (path === "/v1/auth/login") {
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_b",
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    }
    if (path === "/v1/auth/whoami") {
      whoamiCalls += 1;
      if (whoamiCalls === 1) {
        // Account A's whoami is held, then answers 401: the session that sent it
        // ended while account B was already signed in on the same transport.
        await held.promise;
        return json(401, { error: "invalid session", code: "invalid_session" });
      }
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", kind: "human" },
        permissions: { "app.read": "tenant" },
      });
    }
    if (path === "/v1/capabilities") return json(200, { features: {} });
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/auth/logout") return json(200, { authenticated: false });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  // setup installs the store's real unauthorized handler on this transport.
  setup(fetchImpl, { "app.read": "tenant" });

  // Account A starts a whoami that will answer 401 late (generation captured at
  // send time).
  const late = store.loadIdentity();
  await waitFor(() => whoamiCalls === 1, "account A whoami in flight");

  // Account B signs in on the same transport: http.login moves the session
  // generation (clearAuth + captureSession), so A's late 401 is stale.
  expect(await store.login("admin", "b-password")).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");

  // Releasing A's 401 must not reach the login gate: it belongs to the ended
  // session, not to B.
  held.release();
  await late.catch(() => undefined);
  await sleep(120);

  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(store.authNotice()).toBe(null);
});

test("identity stream: a 401 on a replaced transport does not log out the new session", async () => {
  const held = deferred();
  let oldWhoamiCalls = 0;
  let streamRequests = 0;
  // The old client's fetch: its first whoami is held, then answers 401.
  const oldFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      streamRequests += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: null };
    }
    if (path === "/v1/auth/whoami") {
      oldWhoamiCalls += 1;
      await held.promise;
      return json(401, { error: "invalid session", code: "invalid_session" });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;
  // The replacement client's fetch: a live service where account B signs in.
  const newFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/auth/login") {
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_b",
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", kind: "human" },
        permissions: { "app.read": "tenant" },
      });
    }
    if (path === "/v1/capabilities") return json(200, { features: {} });
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  // The store starts on the old client (the app's own transport).
  setup(oldFetch, { "app.read": "tenant" });
  const late = store.loadIdentity();
  await waitFor(() => oldWhoamiCalls === 1, "old-client whoami in flight");

  // The host replaces the transport (an embedded ChatView installing its own),
  // then account B signs in on the replacement.
  store.installChatTransport({ fetch: newFetch });
  expect(await store.login("admin", "b-password")).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");

  // The old client answers 401 late. Its own generation never moved, but the
  // store's session epoch did: the stale answer must not clear B.
  held.release();
  await late.catch(() => undefined);
  await sleep(150);

  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(store.authNotice()).toBe(null);
});

test("identity stream: a 401 held across a replaced transport cannot clear the new session", async () => {
  const held = deferred();
  let oldStreams = 0;
  // The old transport's stream: its 401 is held until the case releases it.
  const oldFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      oldStreams += 1;
      await held.promise;
      return { ok: false, status: 401, headers: { get: () => null }, body: null };
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;
  // The replacement transport: a live service where account B signs in.
  const replacement = liveStream();
  let replacementStreams = 0;
  const newFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      replacementStreams += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: replacement.body };
    }
    if (path === "/v1/auth/login") {
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_b",
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", kind: "human" },
        permissions: { "app.read": "tenant" },
      });
    }
    if (path === "/v1/capabilities") return json(200, { features: {} });
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(oldFetch, { "app.read": "tenant" });
  identityStream.sync("ok");
  await waitFor(() => oldStreams === 1, "account A stream request held");

  // Account B signs in through a replacement transport: the store epoch
  // advances, and the transport replacement closed the old stream.
  store.installChatTransport({ fetch: newFetch });
  expect(await store.login("admin", "b-password")).toBe(true);
  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(replacementStreams).toBe(1); // the stream resumed on the new transport

  // The old transport answers its held 401 only now. It describes the session
  // that was replaced; B must keep both the stage and the bearer.
  held.release();
  await sleep(150);

  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(store.authNotice()).toBe(null);
  expect(currentSessionToken()).toBe("keel_sess_b");
  expect(oldStreams).toBe(1);

  identityStream.stop();
});

test("identity stream: a 401 on the replacement transport still gates after the swap", async () => {
  const oldStream = liveStream();
  let oldStreams = 0;
  const oldFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      oldStreams += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: oldStream.body };
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;
  // The replacement refuses the session's own token on the stream.
  let replacementStreams = 0;
  const newFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      replacementStreams += 1;
      return { ok: false, status: 401, headers: { get: () => null }, body: null };
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(oldFetch, { "app.read": "tenant" });
  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open" && oldStreams === 1, "old stream open");

  // The host swaps the transport, and the replacement's stream answers 401.
  // The restarted connection captured the epoch installed with the
  // replacement, so this 401 is the live session's own (not a stale one from
  // the old transport): the first replacement attempt must return to the
  // login gate and stay closed.
  store.installChatTransport({ fetch: newFetch });
  await waitFor(() => identityStream.state() === "closed" && store.auth() === "required", "replacement 401 gates");
  expect(store.identity()).toBe(null);
  expect(store.authNotice()).toContain("会话已过期");
  // Exactly one attempt: a connection that captured the pre-swap epoch would
  // be treated as stale, reopen, and only the second attempt would gate.
  expect(replacementStreams).toBe(1);

  // A dead session is not retried on the replacement either.
  await sleep(900);
  expect(store.auth()).toBe("required");
});

test("identity stream: a 401 held across a same-transport sign-in is fenced by the epoch", async () => {
  const held = deferred();
  let streamRequests = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      streamRequests += 1;
      if (streamRequests === 1) {
        await held.promise;
        return { ok: false, status: 401, headers: { get: () => null }, body: null };
      }
      return { ok: true, status: 200, headers: { get: () => null }, body: liveStream().body };
    }
    if (path === "/v1/auth/login") {
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_b",
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", isSuperAdmin: false },
      });
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-b", username: "admin", displayName: "管理员", kind: "human" },
        permissions: { "app.read": "tenant" },
      });
    }
    if (path === "/v1/capabilities") return json(200, { features: {} });
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant" });
  identityStream.sync("ok");
  await waitFor(() => streamRequests === 1 && identityStream.state() === "connecting", "stream request held");

  // B signs in on the same transport: the epoch advances while the old
  // connection is still open (nothing closed it).
  expect(await store.login("admin", "b-password")).toBe(true);
  expect(store.auth()).toBe("ok");

  // The 401 belongs to the superseded session: it must not clear B, and the
  // stream reopens under the live epoch so a revoked token for *that* session
  // still clears (the existing 401 case).
  held.release();
  await waitFor(() => streamRequests === 2, "stream reopened under B");
  await sleep(120);

  expect(store.auth()).toBe("ok");
  expect(store.identity()?.accountId).toBe("acc-b");
  expect(store.authNotice()).toBe(null);
  expect(currentSessionToken()).toBe("keel_sess_b");

  identityStream.stop();
});

test("identity stream: logout closes the transport before the next account", async () => {
  const stream = liveStream();
  let streamRequests = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      streamRequests += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    return json(200, { authenticated: false });
  }) as unknown as FetchLike;

  setup(fetchImpl);
  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  // The store's session teardown closes the stream through the installed
  // closer (the shell is gone; the stream must not outlive the cookie).
  await store.logout();
  expect(identityStream.state()).toBe("closed");
  expect(store.auth()).toBe("required");
  expect(streamRequests).toBe(1);
});

test("identity stream: an all fact re-reads every loaded projection once", async () => {
  const stream = liveStream();
  let accountCalls = 0;
  let sessionCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "account.read": "tenant", "session.read": "tenant" },
      });
    }
    if (path === "/v1/accounts") {
      accountCalls += 1;
      return json(200, {
        accounts: [
          { accountId: "acc-1", username: "lina", displayName: "李娜", kind: "human", isSuperAdmin: false },
        ],
      });
    }
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      return json(200, { sessions: [] });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "account.read": "tenant", "session.read": "tenant" });
  await identityAccess.loadAccounts();
  await store.refreshSessions();
  expect(accountCalls).toBe(1);
  expect(sessionCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  // The control-file probe cannot name a projection: one `all` fact re-reads
  // both loaded projections inside the same coalescing window.
  stream.push(frame("all"));
  expect(
    await waitFor(() => accountCalls === 2 && sessionCalls === 2, "all re-read"),
  ).toBeLessThan(2000);
  await sleep(120);
  expect(accountCalls).toBe(2);
  expect(sessionCalls).toBe(2);

  // A single-kind fact still refreshes only its own projection.
  stream.push(frame("accounts"));
  expect(await waitFor(() => accountCalls === 3, "accounts re-read")).toBeLessThan(2000);
  await sleep(120);
  expect(sessionCalls).toBe(2);

  identityStream.stop();
});

test("identity stream: an all fact never fetches an unloaded or denied sessions projection", async () => {
  const stream = liveStream();
  let sessionCalls = 0;
  let accountCalls = 0;
  // whoami is the server's truth: an `all` fact settles permissions first, so
  // the revocation phase changes the answer this mock returns.
  let whoamiPermissions: Record<string, string> = {
    "app.read": "tenant",
    "account.read": "tenant",
    "session.read": "tenant",
  };
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      return json(200, { sessions: [] });
    }
    if (path === "/v1/accounts") {
      accountCalls += 1;
      return json(200, {
        accounts: [
          { accountId: "acc-1", username: "lina", displayName: "李娜", kind: "human", isSuperAdmin: false },
        ],
      });
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: whoamiPermissions,
      });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  // Phase 1: the reader holds session.read but never opened the session list.
  // The accounts call is the flush marker: the `all` fact did run its re-read
  // window, so sessionCalls === 0 is an assertion about the guard, not about
  // a fact that never flushed.
  setup(fetchImpl, { "app.read": "tenant", "account.read": "tenant", "session.read": "tenant" });
  await identityAccess.loadAccounts();
  expect(accountCalls).toBe(1);
  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  stream.push(frame("all"));
  await waitFor(() => accountCalls === 2, "all flush ran");
  await sleep(120);
  expect(sessionCalls).toBe(0);
  identityStream.stop();

  // Phase 2: the list was loaded, then a coarse fact carries a revocation
  // (`all` re-reads whoami before the projection guard).
  setup(fetchImpl, { "app.read": "tenant", "account.read": "tenant", "session.read": "tenant" });
  await identityAccess.loadAccounts();
  await store.refreshSessions();
  expect(store.sessionsLoaded()).toBe(true);
  expect(sessionCalls).toBe(1);
  whoamiPermissions = { "app.read": "tenant", "account.read": "tenant" };
  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  stream.push(frame("all"));
  // Account calls: 1 (phase 1 load), 2 (phase 1 flush), 3 (phase 2 load),
  // 4 (phase 2 flush). Waiting for 4 proves the revocation settle and the
  // projection re-read ran, so sessionCalls === 1 is the guard holding.
  await waitFor(() => accountCalls === 4, "revoked all flush ran");
  await sleep(120);
  expect(sessionCalls).toBe(1);
  identityStream.stop();
});

const botRow = (instruction: string) => ({
  botId: "bot-1",
  name: "Bot One",
  profileId: "profile-1",
  accountId: "account-1",
  modelKind: "text",
  defaultModel: { providerId: "fake", modelId: "fake" },
  harness: { tools: [], context: { instruction, permissions: [] } },
  archived: false,
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
});

const teamRow = (mission: string) => ({
  teamBotId: "team-1",
  name: "Team One",
  mission,
  roster: [{ botId: "bot-1", role: "captain" }],
  revision: 1,
  hash: "hash-1",
  archived: false,
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
});

test("identity stream: an all fact keeps a dirty Bot draft and updates the list", async () => {
  const stream = liveStream();
  let botListCalls = 0;
  let botDetailCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "bot.read": "tenant" },
      });
    }
    if (path === "/v1/bots") {
      botListCalls += 1;
      return json(200, { bots: [botRow("server instruction")] });
    }
    if (path === "/v1/bots/bot-1") {
      botDetailCalls += 1;
      return json(200, { bot: botRow("server instruction") });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/profiles") return json(200, { profiles: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "bot.read": "tenant" });
  await botAccess.loadBots();
  await botAccess.loadBot("bot-1");
  expect(botListCalls).toBe(1);
  expect(botDetailCalls).toBe(1);

  botAccess.setBotField("instruction", "我的未保存修改");
  expect(botAccess.botChanges().length).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  // A coarse fact refreshes the list but must not overwrite the open editor.
  stream.push(frame("all"));
  await waitFor(() => botListCalls === 2, "bot list refresh");
  await sleep(150);
  expect(botAccess.botDraft()?.instruction).toBe("我的未保存修改");
  expect(botAccess.botChanges().length).toBe(1);
  expect(botAccess.botStale()).toBe(true);
  expect(botDetailCalls).toBe(1);

  // Applying the server detail is explicit and replaces the draft.
  await botAccess.applyStaleBot();
  expect(botAccess.botStale()).toBe(false);
  expect(botAccess.botDraft()?.instruction).toBe("server instruction");
  expect(botAccess.botChanges().length).toBe(0);

  identityStream.stop();
});

test("identity stream: an all fact keeps a dirty TeamBot draft and updates the list", async () => {
  const stream = liveStream();
  let teamListCalls = 0;
  let teamDetailCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "team_bot.read": "tenant" },
      });
    }
    if (path === "/v1/team-bots") {
      teamListCalls += 1;
      return json(200, { teamBots: [teamRow("server mission")] });
    }
    if (path === "/v1/team-bots/team-1") {
      teamDetailCalls += 1;
      return json(200, { teamBot: teamRow("server mission") });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/bots") return json(200, { bots: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "team_bot.read": "tenant" });
  await botAccess.loadTeams();
  await botAccess.loadTeam("team-1");
  expect(teamListCalls).toBe(1);
  expect(teamDetailCalls).toBe(1);

  botAccess.setTeamMission("我的未保存使命");
  expect(botAccess.teamChanges().length).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  stream.push(frame("all"));
  await waitFor(() => teamListCalls === 2, "team list refresh");
  await sleep(150);
  expect(botAccess.teamDraft()?.mission).toBe("我的未保存使命");
  expect(botAccess.teamChanges().length).toBe(1);
  expect(botAccess.teamStale()).toBe(true);
  expect(teamDetailCalls).toBe(1);

  await botAccess.applyStaleTeam();
  expect(botAccess.teamStale()).toBe(false);
  expect(botAccess.teamDraft()?.mission).toBe("server mission");
  expect(botAccess.teamChanges().length).toBe(0);

  identityStream.stop();
});

/** A promise a test releases by hand, for a delayed server response. */
const deferred = (): { promise: Promise<void>; release: () => void } => {
  let release: () => void = () => {};
  const promise = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { promise, release };
};

test("identity stream: an all fact keeps a Bot draft typed while the detail read is in flight", async () => {
  const stream = liveStream();
  let botListCalls = 0;
  let botDetailCalls = 0;
  const heldDetail = deferred();
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "bot.read": "tenant" },
      });
    }
    if (path === "/v1/bots") {
      botListCalls += 1;
      return json(200, { bots: [botRow("server instruction")] });
    }
    if (path === "/v1/bots/bot-1") {
      botDetailCalls += 1;
      if (botDetailCalls === 1) return json(200, { bot: botRow("server instruction") });
      // The `all` refresh's detail read is held: the reader types while it is
      // pending, exactly the window that used to overwrite the draft.
      await heldDetail.promise;
      return json(200, { bot: botRow("server instruction 2") });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/profiles") return json(200, { profiles: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "bot.read": "tenant" });
  await botAccess.loadBots();
  await botAccess.loadBot("bot-1");
  expect(botDetailCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  stream.push(frame("all"));
  await waitFor(() => botListCalls === 2 && botDetailCalls === 2, "held detail refresh");

  // The reader types while the refresh is in flight.
  botAccess.setBotField("instruction", "请求在途时输入");
  expect(botAccess.botChanges().length).toBe(1);
  heldDetail.release();

  await waitFor(() => botAccess.botStale(), "stale after in-flight edit");
  expect(botAccess.botDraft()?.instruction).toBe("请求在途时输入");
  expect(botAccess.botChanges().length).toBe(1);

  // Applying the server detail is explicit and replaces the draft.
  await botAccess.applyStaleBot();
  expect(botAccess.botStale()).toBe(false);
  expect(botAccess.botDraft()?.instruction).toBe("server instruction 2");

  identityStream.stop();
});

test("identity stream: an all fact keeps a TeamBot draft typed while the detail read is in flight", async () => {
  const stream = liveStream();
  let teamListCalls = 0;
  let teamDetailCalls = 0;
  const heldDetail = deferred();
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "team_bot.read": "tenant" },
      });
    }
    if (path === "/v1/team-bots") {
      teamListCalls += 1;
      return json(200, { teamBots: [teamRow("server mission")] });
    }
    if (path === "/v1/team-bots/team-1") {
      teamDetailCalls += 1;
      if (teamDetailCalls === 1) return json(200, { teamBot: teamRow("server mission") });
      await heldDetail.promise;
      return json(200, { teamBot: teamRow("server mission 2") });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/bots") return json(200, { bots: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "team_bot.read": "tenant" });
  await botAccess.loadTeams();
  await botAccess.loadTeam("team-1");
  expect(teamDetailCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");

  stream.push(frame("all"));
  await waitFor(() => teamListCalls === 2 && teamDetailCalls === 2, "held team detail refresh");

  botAccess.setTeamMission("请求在途时输入的使命");
  expect(botAccess.teamChanges().length).toBe(1);
  heldDetail.release();

  await waitFor(() => botAccess.teamStale(), "team stale after in-flight edit");
  expect(botAccess.teamDraft()?.mission).toBe("请求在途时输入的使命");
  expect(botAccess.teamChanges().length).toBe(1);

  await botAccess.applyStaleTeam();
  expect(botAccess.teamStale()).toBe(false);
  expect(botAccess.teamDraft()?.mission).toBe("server mission 2");

  identityStream.stop();
});

test("identity stream: a transport replacement keeps the queue, catches up, and drops old-origin reads", async () => {
  const oldStream = liveStream();
  let oldStreams = 0;
  let oldAccountCalls = 0;
  let oldKeyCalls = 0;
  const heldAccounts = deferred();
  const heldKeys = deferred();
  const oldFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      oldStreams += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: oldStream.body };
    }
    if (path === "/v1/accounts") {
      oldAccountCalls += 1;
      // The old origin's answer is held until after the swap.
      await heldAccounts.promise;
      return json(200, {
        accounts: [
          { accountId: "acc-old", username: "old", displayName: "旧账号", kind: "human", isSuperAdmin: false },
        ],
      });
    }
    if (path === "/v1/accounts/acc-1/keys") {
      oldKeyCalls += 1;
      // No catch-up re-reads this projection: only the transport guard can
      // keep its late answer out.
      await heldKeys.promise;
      return json(200, {
        keys: [{ keyId: "key-old", prefix: "keel_old", accountId: "acc-1", label: "旧密钥" }],
      });
    }
    if (path === "/v1/permission-groups") return json(200, { groups: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  const replacementStream = liveStream();
  let replacementStreams = 0;
  let replacementAccountCalls = 0;
  const newFetch = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      replacementStreams += 1;
      return { ok: true, status: 200, headers: { get: () => null }, body: replacementStream.body };
    }
    if (path === "/v1/accounts") {
      replacementAccountCalls += 1;
      return json(200, {
        accounts: [
          { accountId: "acc-new", username: "new", displayName: "新账号", kind: "human", isSuperAdmin: false },
        ],
      });
    }
    if (path === "/v1/auth/whoami") {
      // The catch-up settles permissions before the projections; without this
      // answer the accounts read would be gated off.
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "account.read": "tenant" },
      });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(oldFetch, { "app.read": "tenant", "account.read": "tenant" });
  // The accounts index is a loaded projection, and its first read is held on
  // the old origin. The key metadata read is held too; the catch-up will not
  // repeat it, so only the transport guard can fence its answer.
  identityAccess.ensureIndexes();
  const heldKeyRead = identityAccess.loadAccountKeys("acc-1");
  await waitFor(() => oldAccountCalls === 1 && oldKeyCalls === 1, "old-origin reads in flight");

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open" && oldStreams === 1, "old stream open");

  // A fact is queued (parsed, still inside its coalescing window) when the
  // host swaps the transport under the stream.
  const seen = identityStream.lastEventAt();
  oldStream.push(frame("accounts"));
  await waitFor(() => identityStream.lastEventAt() !== seen, "fact queued");
  store.installChatTransport({ fetch: newFetch });

  // The replacement's first open performs one catch-up read of the loaded
  // projection; the queued fact coalesces into it rather than doubling it.
  await waitFor(
    () => replacementStreams === 1 && identityStream.state() === "open",
    "replacement stream open",
  );
  await waitFor(() => replacementAccountCalls === 1, "catch-up account read");
  await sleep(150);
  expect(replacementAccountCalls).toBe(1);
  expect(identityAccess.accounts().map((row) => row.accountId)).toEqual(["acc-new"]);

  // The old origin's held answers land after the swap. They belong to the
  // replaced transport: they must not overwrite the replacement's rows or
  // repopulate a projection the catch-up did not re-read.
  heldAccounts.release();
  heldKeys.release();
  await heldKeyRead;
  await sleep(150);
  expect(identityAccess.accounts().map((row) => row.accountId)).toEqual(["acc-new"]);
  expect(identityAccess.accountKeys()).toEqual([]);
  expect(oldAccountCalls).toBeGreaterThanOrEqual(1);
  expect(oldKeyCalls).toBe(1);

  identityStream.stop();
});

test("identity stream: an all fact during the initial session read queues one trailing read", async () => {
  const stream = liveStream();
  let sessionCalls = 0;
  const firstSessionRead = deferred();
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "session.read": "tenant" },
      });
    }
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      if (sessionCalls === 1) {
        await firstSessionRead.promise;
        return json(200, { sessions: [] });
      }
      return json(200, { sessions: [] });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "session.read": "tenant" });
  // The initial list read is in flight when the coarse fact arrives.
  const initial = store.refreshSessions();
  await waitFor(() => sessionCalls === 1, "initial session read in flight");

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  stream.push(frame("all"));
  await sleep(80);

  firstSessionRead.release();
  await initial;
  // The invalidation was not dropped: one trailing read follows the first.
  await waitFor(() => sessionCalls === 2, "trailing session read after the initial one");
  await sleep(120);
  expect(sessionCalls).toBe(2);

  identityStream.stop();
});

test("identity stream: a session read that settles after a logout is dropped", async () => {
  const held = deferred();
  let sessionCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      await held.promise;
      return json(200, { sessions: [{ sessionId: "s-1", title: "旧会话" }] });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "session.read": "tenant" });
  const read = store.refreshSessions();
  await waitFor(() => sessionCalls === 1, "session read in flight");

  // The account ends while the read is in flight. Its late answer must not
  // merge the previous account's rows into the cleared list.
  store.resetAuthForTest();
  expect(store.sessions().length).toBe(0);
  held.release();
  await read;
  expect(store.sessions().length).toBe(0);
  expect(store.sessionsLoaded()).toBe(false);
});

test("identity stream: an all fact during the initial Bot list read queues one trailing read", async () => {
  const stream = liveStream();
  let botListCalls = 0;
  const heldList = deferred();
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/bots") {
      botListCalls += 1;
      if (botListCalls === 1) {
        // The first snapshot predates the commit the `all` fact announces.
        await heldList.promise;
        return json(200, { bots: [botRow("stale instruction")] });
      }
      return json(200, { bots: [botRow("fresh instruction")] });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/auth/whoami") {
      // The `all` flush settles permissions through whoami before the
      // projections; a missing mock would clear permissions and stop the flush
      // before the held Bot-list read ever runs.
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "bot.read": "tenant" },
      });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "bot.read": "tenant" });
  // The Bot page's own entry point: it marks the projection loaded and starts
  // the list read (the gate refreshForEvent checks).
  botAccess.ensureBots();
  await waitFor(() => botListCalls === 1, "first Bot list read in flight");

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  stream.push(frame("all"));
  await sleep(80);

  // The in-flight snapshot cannot carry the commit, so one trailing read runs.
  heldList.release();
  await waitFor(() => botListCalls === 2, "trailing Bot list read");
  await waitFor(() => botAccess.bots()[0]?.harness.context.instruction === "fresh instruction", "fresh list applied");

  identityStream.stop();
});

test("identity stream: an all fact during the initial detail read re-reads after it settles", async () => {
  const stream = liveStream();
  let botDetailCalls = 0;
  const heldDetail = deferred();
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/auth/whoami") {
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "bot.read": "tenant" },
      });
    }
    if (path === "/v1/bots") return json(200, { bots: [botRow("server instruction")] });
    if (path === "/v1/bots/bot-1") {
      botDetailCalls += 1;
      if (botDetailCalls === 1) {
        await heldDetail.promise;
        return json(200, { bot: botRow("stale instruction") });
      }
      return json(200, { bot: botRow("fresh instruction") });
    }
    if (path === "/v1/sessions") return json(200, { sessions: [] });
    if (path === "/v1/profiles") return json(200, { profiles: [] });
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "bot.read": "tenant" });
  await botAccess.loadBots();
  // Open the editor: the detail read is in flight and botDetail() is still null.
  const open = botAccess.loadBot("bot-1");
  await waitFor(() => botDetailCalls === 1, "initial detail read in flight");

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  stream.push(frame("all"));
  await sleep(80);

  heldDetail.release();
  await open;
  // The fact was not dropped: the settled initial answer triggers a re-read.
  await waitFor(() => botDetailCalls === 2, "detail re-read after the initial answer");
  await waitFor(() => botAccess.botDetail()?.harness.context.instruction === "fresh instruction", "fresh detail applied");
  expect(botAccess.botDraft()?.instruction).toBe("fresh instruction");

  identityStream.stop();
});

test("identity stream: logout clears the identity/Bot chapters and drops an in-flight flush", async () => {
  const stream = liveStream();
  const heldAccounts = deferred();
  let accountsEntered = 0;
  let botListCalls = 0;
  let sessionCalls = 0;
  const fetchImpl = (async (input: unknown) => {
    const path = String(input).split("?")[0];
    if (path === "/v1/identity/events") {
      return { ok: true, status: 200, headers: { get: () => null }, body: stream.body };
    }
    if (path === "/v1/accounts") {
      accountsEntered += 1;
      // The phase-2 (flush) read is held so logout happens mid-flush.
      if (accountsEntered > 1) await heldAccounts.promise;
      return json(200, {
        accounts: [
          { accountId: "acc-1", username: "lina", displayName: "李娜", kind: "human", isSuperAdmin: false },
        ],
      });
    }
    if (path === "/v1/bots") {
      botListCalls += 1;
      return json(200, { bots: [botRow("server instruction")] });
    }
    if (path === "/v1/sessions") {
      sessionCalls += 1;
      return json(200, { sessions: [] });
    }
    if (path === "/v1/auth/logout") {
      // store.logout() only clears the local session state after the server
      // confirms; without this answer the case would test the failed-logout
      // path instead of the mid-flush session guard.
      return json(200, { authenticated: false });
    }
    if (path === "/v1/auth/whoami") {
      // The `all` flush calls loadIdentity() first; without a whoami answer the
      // permissions would be cleared and the flush would stop before the held
      // account read is reached.
      return json(200, {
        tenantId: "t-1",
        account: { id: "acc-1", username: "lina", displayName: "李娜", kind: "human" },
        permissions: { "app.read": "tenant", "account.read": "tenant", "bot.read": "tenant", "session.read": "tenant" },
      });
    }
    if (path === "/v1/auth/login") {
      // The second sign-in after the logout re-arms the downstream conditions:
      // permissions and sessionsLoaded are set again, so a flush that ignored
      // the stream session guard would reach the sessions read and be caught.
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_b",
        tenantId: "t-1",
        account: { id: "acc-2", username: "wang", displayName: "王五", isSuperAdmin: false },
      });
    }
    return json(404, { error: "not found" });
  }) as unknown as FetchLike;

  setup(fetchImpl, { "app.read": "tenant", "account.read": "tenant", "bot.read": "tenant", "session.read": "tenant" });
  await identityAccess.loadAccounts();
  await botAccess.loadBots();
  await store.refreshSessions();
  expect(identityAccess.accounts().length).toBe(1);
  expect(botAccess.bots().length).toBe(1);
  expect(sessionCalls).toBe(1);

  identityStream.sync("ok");
  await waitFor(() => identityStream.state() === "open", "stream open");
  stream.push(frame("all"));
  // The flush's account re-read is in flight and held. The flush's later steps
  // (the loaded sessions projection) sit behind this await, so they have not
  // started yet.
  await waitFor(() => accountsEntered === 2, "flush account read in flight");
  expect(sessionCalls).toBe(1);

  // The session ends mid-flush: both chapters drop their rows here.
  await store.logout();
  expect(store.auth()).toBe("required");
  expect(identityAccess.accounts().length).toBe(0);
  expect(botAccess.bots().length).toBe(0);

  // Sign in again: permissions and the loaded sessions flag are re-armed, so
  // the flush's downstream sessions step would run if the stream did not stop
  // this flush at its post-await session check. That makes the assertion below
  // a real proof of the guard, not a consequence of logout clearing the gates.
  expect(await store.login("wang", "b-password")).toBe(true);
  expect(can("session.read")).toBe(true);
  expect(store.sessionsLoaded()).toBe(true);
  const sessionsAfterLogin = sessionCalls;

  // The held read settling afterwards must not repopulate the cleared stores:
  // the flush belongs to the ended session. The loaded sessions projection is
  // the observable downstream step: the stream's post-await session check must
  // stop the flush before it reaches it, so it adds no read.
  heldAccounts.release();
  await sleep(250);
  expect(sessionCalls).toBe(sessionsAfterLogin);
  // The stale accounts answer is dropped by the accounts store's own token, so
  // the next session's index stays empty until its own read.
  expect(identityAccess.accounts().length).toBe(0);
});

