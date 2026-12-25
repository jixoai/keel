// The identity transport: CSRF on every write, error detail (403 reason, 429
// Retry-After), bounded paging and the exact paths/bodies the server expects.
// The real KeelHttp parsing runs; only fetch is stubbed.
import { expect, test } from "nsh/test";
import { KeelApiError, KeelHttp, errorMessageOf, type FetchLike } from "./http";
import { setLocale } from "nsh/i18n";

// These cases pin the Chinese product vocabulary; the UI follows the
// interface language, so the file fixes it before asserting literals.
setLocale("zh-CN");
interface Call {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: string;
}
const json = (status: number, body: unknown, headers: Record<string, string> = {}): Response =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", ...headers },
  });
/** A fetch stub: one handler per `METHOD path` (before the query string). */
const stub = (handlers: Record<string, (call: Call) => Response>) => {
  const calls: Call[] = [];
  const fetchImpl: FetchLike = async (input, init) => {
    const url = String(input);
    const method = (init?.method ?? "GET").toUpperCase();
    const body = typeof init?.body === "string" ? init.body : "";
    const call: Call = {
      url,
      method,
      headers: (init?.headers as Record<string, string> | undefined) ?? {},
      body,
    };
    calls.push(call);
    const path = url.split("?")[0] ?? url;
    const handler = handlers[`${method} ${path}`];
    if (!handler) return json(404, { error: "not found" });
    return handler(call);
  };
  return { fetchImpl, calls };
};
test("auth: login returns a bearer; every later write carries Authorization", async () => {
  const { fetchImpl, calls } = stub({
    "GET /v1/auth/session": () => json(200, { authenticated: false, mode: "required", bootstrapRequired: false }),
    "POST /v1/auth/login": (call) => {
      expect(call.headers.Authorization).toBeUndefined();
      expect(JSON.parse(call.body)).toEqual({ username: "admin", password: "s3cret-passphrase" });
      return json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_session",
        account: { id: "a-1", username: "admin", isSuperAdmin: true },
        mustChangePassword: false,
      });
    },
    "POST /v1/accounts": (call) => {
      expect(call.headers.Authorization).toBe("Bearer keel_sess_session");
      expect(JSON.parse(call.body)).toEqual({ username: "bob", password: "another-passphrase" });
      return json(201, {
        account: { accountId: "a-2", username: "bob", displayName: "bob", kind: "human", isSuperAdmin: false },
      });
    },
  });
  const http = new KeelHttp("", fetchImpl);
  const session = await http.authSession();
  expect(session.token).toBeUndefined();
  const signedIn = await http.login("admin", "s3cret-passphrase");
  expect(signedIn.authenticated).toBe(true);
  expect(http.token()).toBe("keel_sess_session");
  const created = await http.createAccount({ username: "bob", password: "another-passphrase" });
  expect(created.account.accountId).toBe("a-2");
  expect(created.issuedKey).toBeUndefined();
  // Every write after login carries the bearer (the login itself has none).
  expect(
    calls
      .filter((call) => call.method !== "GET" && !call.url.endsWith("/v1/auth/login"))
      .every((call) => call.headers.Authorization === "Bearer keel_sess_session"),
  ).toBe(true);
});
test("stop: session requests use session_subtree and distinguish 200/202/no-target", async () => {
  let call = 0;
  const { fetchImpl, calls } = stub({
    "POST /v1/sessions/child-1/stop": () => {
      call += 1;
      if (call === 1) {
        return json(200, {
          stopId: "stop-1", epoch: 1, status: "canceled", allTerminal: true,
          targets: [{ runId: "run-1", statusBefore: "pending", statusAfter: "canceled", status: "canceled", terminal: true }],
        });
      }
      if (call === 2) {
        return json(202, {
          stopId: "stop-2", epoch: 2, status: "canceling", allTerminal: false, cancelWaitMs: 5000,
          targets: [{ runId: "run-2", statusBefore: "running", statusAfter: "canceling", status: "canceling", terminal: false }],
        });
      }
      return json(200, { stopId: "stop-3", epoch: 3, status: "canceled", allTerminal: true, targets: [] });
    },
  });
  const http = new KeelHttp("", fetchImpl);
  const terminal = await http.cancelSession("child-1");
  expect(terminal.cancelled).toBe(true);
  expect(terminal.targetCount).toBe(1);
  const canceling = await http.cancelSession("child-1");
  expect(canceling.accepted).toBe(true);
  expect(canceling.cancelled).toBe(false);
  expect(canceling.allTerminal).toBe(false);
  const noTarget = await http.cancelSession("child-1");
  expect(noTarget.accepted).toBe(true);
  expect(noTarget.targetCount).toBe(0);
  expect(noTarget.cancelled).toBe(false);
  for (const sent of calls) {
    expect(JSON.parse(sent.body).scope).toBe("session_subtree");
  }
});
test("auth: login needs no prior session read and no CSRF exchange", async () => {
  const { fetchImpl, calls } = stub({
    "POST /v1/auth/login": () =>
      json(200, { authenticated: true, token: "keel_sess_next", mustChangePassword: true }),
  });
  const http = new KeelHttp("", fetchImpl);
  const session = await http.login("admin", "pass");
  expect(session.mustChangePassword).toBe(true);
  expect(calls.map((call) => call.method + " " + call.url.split("?")[0])).toEqual([
    "POST /v1/auth/login",
  ]);
});
test("auth: a 401 is one shape for an unknown account and a wrong password", async () => {
  const { fetchImpl } = stub({
    "GET /v1/auth/session": () => json(200, { authenticated: false, csrfToken: "anon" }),
    "POST /v1/auth/login": () => json(401, { error: "invalid username or password", code: "invalid_credentials" }),
  });
  const http = new KeelHttp("", fetchImpl);
  let refusal: KeelApiError | null = null;
  try {
    await http.login("nobody", "wrong");
  } catch (error) {
    refusal = error as KeelApiError;
  }
  expect(refusal?.status).toBe(401);
  expect(refusal?.code).toBe("invalid_credentials");
  expect(errorMessageOf(refusal)).toBe("登录已失效，请重新登录。");
});
test("403 keeps the engine's reason and required key", async () => {
  const { fetchImpl } = stub({
    "GET /v1/bots": () =>
      json(403, { error: "forbidden", code: "forbidden", reason: "missing_grant", requiredKey: "bot.read" }),
  });
  const http = new KeelHttp("", fetchImpl);
  let refusal: KeelApiError | null = null;
  try {
    await http.listBots();
  } catch (error) {
    refusal = error as KeelApiError;
  }
  expect(refusal?.status).toBe(403);
  expect(refusal?.reason).toBe("missing_grant");
  expect(refusal?.requiredKey).toBe("bot.read");
  expect(errorMessageOf(refusal)).toContain("bot.read");
});
test("shares: the three families use the same trio; add/revoke keep the tuple body", async () => {
  const { fetchImpl, calls } = stub({
    "GET /v1/sessions/s-1/shares": () =>
      json(200, {
        resourceType: "session",
        resourceId: "s-1",
        shares: [{ subjectType: "account", subjectId: "a-2", relation: "viewer", displayName: "陈墨" }],
      }),
    "POST /v1/bots/support-1/shares": (call) => {
      expect(JSON.parse(call.body)).toEqual({ subjectType: "group", subjectId: "g-1", relation: "editor" });
      return json(201, {
        created: true,
        share: { subjectType: "group", subjectId: "g-1", relation: "editor", displayName: "客服组" },
      });
    },
    "POST /v1/team-bots/support-team/shares/revoke": (call) => {
      expect(call.headers.Authorization).toBe("Bearer keel_sess_share");
      expect(JSON.parse(call.body)).toEqual({ subjectType: "account", subjectId: "a-2", relation: "viewer" });
      return json(200, {
        revoked: true,
        share: { subjectType: "account", subjectId: "a-2", relation: "viewer", displayName: "陈墨" },
      });
    },
    "GET /v1/auth/session": () =>
      json(200, {
        authenticated: true,
        mode: "required",
        token: "keel_sess_share",
        account: { id: "a-1" },
      }),
  });
  const http = new KeelHttp("", fetchImpl);
  await http.authSession();
  const sessionShares = await http.listShares("session", "s-1");
  expect(sessionShares.length).toBe(1);
  expect(sessionShares[0].displayName).toBe("陈墨");
  const added = await http.addShare("bot", "support-1", { subjectType: "group", subjectId: "g-1", relation: "editor" });
  expect(added.created).toBe(true);
  expect(added.share.relation).toBe("editor");
  const revoked = await http.revokeShare("team_bot", "support-team", {
    subjectType: "account",
    subjectId: "a-2",
    relation: "viewer",
  });
  expect(revoked.revoked).toBe(true);
  expect(calls.map((call) => `${call.method} ${call.url.split("?")[0]}`)).toEqual([
    "GET /v1/auth/session",
    "GET /v1/sessions/s-1/shares",
    "POST /v1/bots/support-1/shares",
    "POST /v1/team-bots/support-team/shares/revoke",
  ]);
});
test("429 carries Retry-After as whole seconds", async () => {
  const { fetchImpl } = stub({
    "GET /v1/auth/session": () => json(200, { authenticated: false, csrfToken: "anon" }),
    "POST /v1/auth/login": () => json(429, { error: "too many login attempts" }, { "Retry-After": "42" }),
  });
  const http = new KeelHttp("", fetchImpl);
  let refusal: KeelApiError | null = null;
  try {
    await http.login("admin", "wrong");
  } catch (error) {
    refusal = error as KeelApiError;
  }
  expect(refusal?.status).toBe(429);
  expect(refusal?.retryAfterSeconds).toBe(42);
  expect(errorMessageOf(refusal)).toContain("42");
});
test("listings: the limit is clamped to the API's 1..500 and includeArchived is explicit", async () => {
  const seen: string[] = [];
  const { fetchImpl } = stub({
    "GET /v1/bots": (call) => {
      seen.push(call.url);
      return json(200, { bots: [{ botId: "b1", name: "B", profileId: "p", modelKind: "text" }] });
    },
  });
  const http = new KeelHttp("", fetchImpl);
  const page = await http.listBots(999, true);
  expect(page.limit).toBe(500);
  expect(page.hasMore).toBe(false);
  expect(page.items.map((bot) => bot.botId)).toEqual(["b1"]);
  expect(seen[0]).toContain("limit=500");
  expect(seen[0]).toContain("includeArchived=1");
});
test("listings: a full page reports hasMore as a lower bound", async () => {
  const { fetchImpl } = stub({
    "GET /v1/accounts": () =>
      json(200, {
        accounts: [
          { accountId: "a1", username: "a1", displayName: "A1", kind: "human", isSuperAdmin: false },
          { accountId: "a2", username: "a2", displayName: "A2", kind: "human", isSuperAdmin: false },
        ],
      }),
  });
  const http = new KeelHttp("", fetchImpl);
  const page = await http.listAccounts(2);
  expect(page.items.length).toBe(2);
  expect(page.hasMore).toBe(true);
});
test("writes: team roster CAS, grant scope query and one-time bot key plaintext", async () => {
  const { fetchImpl, calls } = stub({
    "POST /v1/team-bots/support-team/roster": (call) => {
      expect(JSON.parse(call.body)).toEqual({
        roster: [{ botId: "support-1", role: "captain" }],
        expectedRevision: 3,
      });
      return json(200, {
        teamBot: { teamBotId: "support-team", name: "客服", mission: "m", revision: 4, roster: [] },
      });
    },
    "DELETE /v1/permission-groups/g-1/grants/bot.invoke": (call) => {
      expect(call.url).toContain("scope=tenant");
      return json(200, { removed: true });
    },
    "POST /v1/bots/support-1/keys": (call) => {
      expect(JSON.parse(call.body)).toEqual({ label: "CI" });
      return json(201, {
        key: { keyId: "k-1", prefix: "keel_bot_ab", accountId: "a-1", botId: "support-1", label: "CI" },
        plaintext: "keel_bot_abc123",
        notice: "shown once",
      });
    },
  });
  const http = new KeelHttp("", fetchImpl);
  // A signed-in client's token; only the paths/bodies matter here.
  (http as unknown as { token: string }).token = "keel_sess_test";
  const team = await http.updateTeamBotRoster("support-team", [{ botId: "support-1", role: "captain" }], 3);
  expect(team.revision).toBe(4);
  await http.removePermissionGroupGrant("g-1", "bot.invoke", "tenant");
  const issued = await http.issueBotKey("support-1", "CI");
  expect(issued.plaintext).toBe("keel_bot_abc123");
  expect(calls.length).toBe(3);
});
test("whoami: parsed identity is the can() source", async () => {
  const { fetchImpl } = stub({
    "GET /v1/auth/whoami": () =>
      json(200, {
        tenantId: "t-1",
        account: { id: "a-1", username: "admin", isSuperAdmin: true },
        permissions: { "session.read": "own" },
      }),
  });
  const http = new KeelHttp("", fetchImpl);
  const me = await http.whoami();
  expect(me.accountId).toBe("a-1");
  expect(me.permissions["session.read"]).toBe("own");
});
test("work API: project membership/session association and account pin routes preserve the contract", async () => {
  const { fetchImpl, calls } = stub({
    "GET /v1/sessions": () => json(200, { sessions: [{
      sessionId: "s-1", lastUserMessageAt: "2026-12-12T12:00:00Z", latestSessionCreatedAt: "2026-12-12T11:00:00Z",
      bot: { id: "bot-1", name: "客服", title: "客服专员" },
      projectChips: [{ projectId: "p-1", name: "发布", logo: { fileId: "f-1" } }],
    }] }),
    "GET /v1/projects": () => json(200, { projects: [{ projectId: "p-1", name: "发布", description: "d", logo: { fileId: "f-1" }, createdAt: "2026-12-01", updatedAt: "2026-12-02" }] }),
    "GET /v1/projects/p%2Fnew": () => json(200, {
      project: { projectId: "p/new", name: "来源项目", description: "d", logo: {}, createdAt: "2026-12-01", updatedAt: "2026-12-02" },
      members: [{ botId: "bot-selected", bot: { id: "bot-selected", name: "订单", title: "订单专家" } }],
      sessions: [{ sessionId: "session-source" }],
    }),
    "POST /v1/projects": (call) => {
      expect(JSON.parse(call.body)).toEqual({ name: "来源项目", description: "d", logo: {}, memberBotIds: ["bot-selected"], sessionId: "session-source" });
      return json(201, { project: { projectId: "p/new", name: "来源项目", description: "d", logo: {}, createdAt: "2026-12-01", updatedAt: "2026-12-02" } });
    },
    "POST /v1/projects/p-1/members": (call) => {
      expect(JSON.parse(call.body)).toEqual({ botId: "bot-selected" });
      return json(201, { added: true });
    },
    "DELETE /v1/projects/p-1/members/bot%2Fselected": () => json(200, { removed: true }),
    "GET /v1/session-pins": () => json(200, { sortVersion: 7, pins: [{ sessionId: "s-1", pinnedAt: "2026-12-01", sortKey: 1, sortVersion: 7 }] }),
    "PUT /v1/session-pins/s-1": () => json(200, { pinned: true }),
    "DELETE /v1/session-pins/s-1": () => json(200, { unpinned: true }),
    "PUT /v1/session-pins/order": (call) => {
      expect(JSON.parse(call.body)).toEqual({ sessionIds: ["s-2", "s-1"], sortVersion: 7 });
      return json(200, { sortVersion: 8, pins: [{ sessionId: "s-2", pinnedAt: "2026-12-02", sortKey: 2, sortVersion: 8 }] });
    },
  });
  const http = new KeelHttp("", fetchImpl);
  const [session] = await http.listSessions();
  expect(session?.bot?.id).toBe("bot-1");
  expect(session?.lastUserMessageAt).toBe("2026-12-12T12:00:00Z");
  expect(session?.projectChips?.[0]?.projectId).toBe("p-1");
  expect(session?.projectChips?.[0]?.logo).toEqual({ fileId: "f-1" });
  const [projects] = [await http.listProjects()];
  expect(projects[0]?.projectId).toBe("p-1");
  expect(projects[0]?.logo).toEqual({ fileId: "f-1" });
  const created = await http.createProject({ name: "来源项目", description: "d", logo: {}, memberBotIds: ["bot-selected"], sessionId: "session-source" });
  expect(created.projectId).toBe("p/new");
  const detail = await http.getProjectDetail(created.projectId);
  expect(detail.members.map((member) => member.botId)).toEqual(["bot-selected"]);
  expect(detail.sessionIds).toEqual(["session-source"]);
  await http.addProjectMember("p-1", "bot-selected");
  await http.removeProjectMember("p-1", "bot/selected");
  expect((await http.listSessionPins()).sortVersion).toBe(7);
  await http.pinSession("s-1");
  await http.unpinSession("s-1");
  expect((await http.reorderSessionPins(["s-2", "s-1"], 7)).sortVersion).toBe(8);
  expect(calls.map((call) => `${call.method} ${call.url}`)).toEqual([
    "GET /v1/sessions?limit=50",
    "GET /v1/projects?limit=200",
    "POST /v1/projects",
    "GET /v1/projects/p%2Fnew",
    "POST /v1/projects/p-1/members",
    "DELETE /v1/projects/p-1/members/bot%2Fselected",
    "GET /v1/session-pins",
    "PUT /v1/session-pins/s-1",
    "DELETE /v1/session-pins/s-1",
    "PUT /v1/session-pins/order",
  ]);
});
test("decisions: the answer POST carries only optionId (unknown fields are a 400)", async () => {
  const { fetchImpl, calls } = stub({
    "POST /v1/sessions/s-1/decisions/d-1": () => json(200, { status: "answered" }),
  });
  const http = new KeelHttp("", fetchImpl);
  await http.commands("s-1").answerDecision("d-1", "allow");
  expect(calls.length).toBe(1);
  expect(calls[0]?.url).toBe("/v1/sessions/s-1/decisions/d-1");
  // The route decodes with DisallowUnknownFields: an extra `answer` was a 400.
  expect(JSON.parse(calls[0]?.body ?? "{}")).toEqual({ optionId: "allow" });
});
test("decisions: per-question answers carry questionId; skip sends skip alone", async () => {
  const { fetchImpl, calls } = stub({
    "POST /v1/sessions/s-1/decisions/d-1": () => json(200, { status: "open", remaining: 1 }),
  });
  const http = new KeelHttp("", fetchImpl);
  await http.commands("s-1").answerDecision("d-1", "prod", undefined, { questionId: "q1" });
  await http.commands("s-1").answerDecision("d-1", "", undefined, { questionId: "q2", skip: true });
  expect(JSON.parse(calls[0]?.body ?? "{}")).toEqual({ optionId: "prod", questionId: "q1" });
  expect(JSON.parse(calls[1]?.body ?? "{}")).toEqual({ skip: true, questionId: "q2" });
});
test("decisions: the journal read keeps questions, answers, remaining and skipped", async () => {
  const { fetchImpl } = stub({
    "GET /v1/sessions/s-1/decisions": () =>
      json(200, {
        decisions: [
          {
            decisionId: "d-batch",
            kind: "clarify",
            prompt: "A few questions",
            questions: [
              { questionId: "q1", prompt: "Env?", options: [{ id: "prod", label: "Prod" }], skipAllowed: true },
              { questionId: "q2", prompt: "Region?", options: [{ id: "eu", label: "EU" }], skipAllowed: false },
            ],
            answers: { q1: { questionId: "q1", skipped: true } },
            remaining: 1,
            skipAllowed: false,
            status: "open",
          },
        ],
      }),
  });
  const http = new KeelHttp("", fetchImpl);
  const [row] = await http.decisions("s-1");
  expect(row).toMatchObject({
    decisionId: "d-batch",
    remaining: 1,
    skipAllowed: false,
    questions: [
      { questionId: "q1", prompt: "Env?", options: [{ optionId: "prod", label: "Prod" }], skipAllowed: true },
      { questionId: "q2", prompt: "Region?", options: [{ optionId: "eu", label: "EU" }], skipAllowed: false },
    ],
    answers: { q1: { questionId: "q1", skipped: true } },
    status: "open",
  });
});
