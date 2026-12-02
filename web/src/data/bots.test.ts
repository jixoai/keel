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
        "conflict",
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
        "conflict",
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
});
