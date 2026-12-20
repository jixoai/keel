// The Bot write path keeps the server's 409 fields. A create can lose a
// uniqueness race, and the form must receive the username message rather than
// a generic "someone changed it" sentence.
import { afterEach, expect, test } from "nsh/test";
import { KeelApiError } from "./http";
import { botAccess } from "./bots";
import { store } from "./store";
import type { IdentityApi } from "./identity-api";

const page = { items: [], limit: 100, hasMore: false };

afterEach(() => {
  store.setIdentityTransport(null);
  botAccess.resetForTest();
});

test("run-page stop uses the child session and reports accepted 202", async () => {
  const seen: string[] = [];
  store.setIdentityTransport({
    async listAccounts() {
      return page;
    },
    async cancelSession(sessionId: string) {
      seen.push(sessionId);
      return {
        status: "canceling",
        runStatus: "canceling",
        cancelled: false,
        accepted: true,
        allTerminal: false,
        targetCount: 1,
      };
    },
  });
  const result = await botAccess.stopRun("child-session-1");
  expect(seen).toEqual(["child-session-1"]);
  expect(result?.accepted).toBe(true);
  expect(botAccess.runStopNotice() ?? "").toContain("已接受停止请求");
});

test("Bot create: a 409's username field and message survive humanWriteError", async () => {
  const transport: IdentityApi = {
    async listAccounts() {
      return page;
    },
    async createBot() {
      throw new KeelApiError(
        409,
        "username sprite-acceptance is already taken in this tenant",
        [{ field: "username", message: "username sprite-acceptance is already taken in this tenant" }],
        undefined,
        "username_taken",
      );
    },
  };
  store.setIdentityTransport(transport);
  const created = await botAccess.createBot({
    name: "Sprite One",
    account: { username: "sprite-acceptance", displayName: "Sprite One" },
    persona: { name: "Sprite One", instruction: "Be precise." },
    modelKind: "text",
    defaultModel: { providerId: "s2api", modelId: "deepseek-v4.1-flash" },
  });
  expect(created).toBe(null);
  const message = botAccess.botActionError() ?? "";
  expect(message).toContain("username sprite-acceptance is already taken");
  expect(message).not.toContain("对象刚被改过");
  expect(botAccess.botActionFailure()?.code).toBe("username_taken");
  expect(botAccess.botActionFailure()?.issues?.[0]?.field).toBe("username");
});

test("Bot create: a duplicate Bot handle names botId, not username", async () => {
  const transport: IdentityApi = {
    async listAccounts() {
      return page;
    },
    async createBot() {
      throw new KeelApiError(
        409,
        "bot id bot-1 is already taken in this tenant",
        [{ field: "botId", message: "bot id bot-1 is already taken in this tenant" }],
        undefined,
        "bot_id_taken",
      );
    },
  };
  store.setIdentityTransport(transport);
  const created = await botAccess.createBot({
    name: "Sprite One",
    account: { username: "sprite", displayName: "Sprite One" },
    persona: { name: "Sprite One", instruction: "Be precise." },
    modelKind: "text",
    defaultModel: { providerId: "s2api", modelId: "deepseek-v4.1-flash" },
  });
  expect(created).toBe(null);
  expect(botAccess.botActionError() ?? "").toContain("bot id bot-1 is already taken");
  expect(botAccess.botActionFailure()?.code).toBe("bot_id_taken");
  expect(botAccess.botActionFailure()?.issues?.[0]?.field).toBe("botId");
});

test("Bot create: a 400's invalid-username issue survives to the form", async () => {
  const transport: IdentityApi = {
    async listAccounts() {
      return page;
    },
    async createBot() {
      throw new KeelApiError(
        400,
        "username must not contain whitespace or control characters",
        [{ field: "username", message: "username must not contain whitespace" }],
        undefined,
        "invalid_username",
      );
    },
  };
  store.setIdentityTransport(transport);
  const created = await botAccess.createBot({
    name: "Sprite One",
    account: { username: "bad name", displayName: "Sprite One" },
    persona: { name: "Sprite One", instruction: "Be precise." },
    modelKind: "text",
    defaultModel: { providerId: "s2api", modelId: "deepseek-v4.1-flash" },
  });
  expect(created).toBe(null);
  const failure = botAccess.botActionFailure();
  expect(failure?.status).toBe(400);
  expect(failure?.code).toBe("invalid_username");
  expect(failure?.issues?.[0]?.field).toBe("username");
});

test("ensure indexes: the second call is a no-op and reports that it read nothing", async () => {
  // Issue #368 round 3 P2: a page that owns an error face must be able to tell
  // "I requested this read" from "the index was already settled". The answer is
  // the boolean, not the store's error: a no-op must never be reported as a
  // read whose outcome the caller owns.
  let botReads = 0;
  let teamReads = 0;
  const transport: IdentityApi = {
    async listAccounts() {
      return page;
    },
    async listBots() {
      botReads += 1;
      return { items: [], limit: 100, hasMore: false };
    },
    async listTeamBots() {
      teamReads += 1;
      return { items: [], limit: 100, hasMore: false };
    },
  };
  store.setIdentityTransport(transport);

  expect(await botAccess.ensureBots()).toBe(true);
  expect(await botAccess.ensureBots()).toBe(false);
  expect(botReads).toBe(1);

  expect(await botAccess.ensureTeams()).toBe(true);
  expect(await botAccess.ensureTeams()).toBe(false);
  expect(teamReads).toBe(1);

  // A forced re-read is a new read, so the next ensure is a no-op again — the
  // ensure's latch is per principal, not per call.
  await botAccess.loadBots();
  expect(await botAccess.ensureBots()).toBe(false);
  expect(botReads).toBe(2);
});
