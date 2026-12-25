// The identity parsers: the server's wire shapes stay exactly what it sent.
// Unknown scopes, empty ids and unknown kinds are dropped at the boundary, not
// guessed into a safe-looking value.
import { afterEach, expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import { Storage } from "nsh";
import {
  groupDisplayName,
  identityPage,
  isSuperAdminGroup,
  parseAuthSession,
  parseBot,
  parseBotKey,
  parsePermissionGroupDetail,
  parseShareView,
  parseTeamBot,
  parseWhoAmI,
} from "./identity";
import { LOCALE_STORAGE_KEY } from "../ui/locale";

afterEach(async () => {
  setLocale(null);
  await Storage.removeItem(LOCALE_STORAGE_KEY).catch(() => {});
});

test("whoami: account, bot binding and the effective (key, scope) set", () => {
  const me = parseWhoAmI({
    tenantId: "t-1",
    account: { id: "a-1", username: "admin", displayName: "管理员", kind: "human", isSuperAdmin: true },
    permissions: { "session.read": "own", "bot.invoke": "team", "secret.read": "nope" },
    bot: { id: "support-1" },
    keyId: "k-1",
    keyPrefix: "keel_bot_abc",
  });
  expect(me.accountId).toBe("a-1");
  expect(me.username).toBe("admin");
  expect(me.isSuperAdmin).toBe(true);
  expect(me.botId).toBe("support-1");
  expect(me.keyPrefix).toBe("keel_bot_abc");
  // An unknown scope is dropped rather than widened to a default.
  expect(Object.keys(me.permissions).sort()).toEqual(["bot.invoke", "session.read"]);
  expect(me.permissions["bot.invoke"]).toBe("team");
  expect(me.permissions["secret.read"]).toBe(undefined);
});

test("session: login answer carries the bearer + mustChangePassword; bootstrapRequired is anonymous", () => {
  const signedIn = parseAuthSession({
    authenticated: true,
    mode: "required",
    token: "keel_sess_1",
    account: { id: "a-1", username: "admin", displayName: "管理员", isSuperAdmin: false },
    mustChangePassword: true,
    tenantId: "t-1",
    sessionId: "s-1",
    expiresAt: "2026-11-23T00:00:00Z",
  });
  expect(signedIn.authenticated).toBe(true);
  expect(signedIn.token).toBe("keel_sess_1");
  expect(signedIn.mustChangePassword).toBe(true);
  expect(signedIn.accountId).toBe("a-1");
  expect(signedIn.sessionId).toBe("s-1");

  const anonymous = parseAuthSession({
    authenticated: false,
    mode: "required",
    bootstrapRequired: true,
  });
  expect(anonymous.authenticated).toBe(false);
  expect(anonymous.bootstrapRequired).toBe(true);
  expect(anonymous.mustChangePassword).toBe(false);
});

test("bot: profile, model kind, default model and harness survive; missing arrays stay empty", () => {
  const bot = parseBot({
    botId: "support-1",
    name: "客服一号",
    profileId: "p-1",
    accountId: "a-1",
    modelKind: "text",
    defaultModel: { providerId: "magpie", modelId: "qwen3.8-flash" },
    harness: { tools: ["bash", "", "tasks"], context: { instruction: "回答要简短", permissions: ["session.read"] } },
    archived: false,
  });
  expect(bot.botId).toBe("support-1");
  expect(bot.defaultModel.providerId).toBe("magpie");
  expect(bot.harness.tools).toEqual(["bash", "tasks"]);
  expect(bot.harness.context.permissions).toEqual(["session.read"]);
  const bare = parseBot({ botId: "x", name: "X", profileId: "p", modelKind: "text" });
  expect(bare.harness.tools).toEqual([]);
  expect(bare.defaultModel).toEqual({ providerId: "", modelId: "" });
});

test("team bot: mission + roster; a seat without a bot id is dropped", () => {
  const team = parseTeamBot({
    teamBotId: "support-team",
    name: "客服团队",
    mission: "24 小时内解决客户问题",
    roster: [
      { botId: "support-1", role: "captain" },
      { botId: "", role: "member" },
      { botId: "image-1", role: "member" },
    ],
    revision: 4,
    hash: "h-4",
  });
  expect(team.mission).toBe("24 小时内解决客户问题");
  expect(team.roster.map((seat) => seat.botId)).toEqual(["support-1", "image-1"]);
  expect(team.revision).toBe(4);
  expect(team.hash).toBe("h-4");
});

test("share: a viewer/editor tuple keeps its display facts; a malformed tuple is dropped", () => {
  const account = parseShareView({
    subjectType: "account",
    subjectId: "a-2",
    relation: "editor",
    displayName: "陈墨",
    username: "chenmo",
  });
  expect(account?.relation).toBe("editor");
  expect(account?.displayName).toBe("陈墨");
  expect(account?.username).toBe("chenmo");
  // owner/team_member are not writable share relations, so a server answer
  // carrying one is not rendered as a share.
  expect(parseShareView({ subjectType: "account", subjectId: "a-2", relation: "owner" })).toBe(undefined);
  expect(parseShareView({ subjectType: "tenant", subjectId: "a-2", relation: "viewer" })).toBe(undefined);
  expect(parseShareView({ subjectType: "account", subjectId: "", relation: "viewer" })).toBe(undefined);
});

test("share badges: sharedCount and TeamBot owner survive the parsers", () => {
  const bot = parseBot({ botId: "b-1", name: "B", profileId: "p", modelKind: "text", sharedCount: 2 });
  expect(bot.sharedCount).toBe(2);
  const team = parseTeamBot({ teamBotId: "t-1", name: "T", mission: "m", ownerAccountId: "a-1", sharedCount: 1 });
  expect(team.ownerAccountId).toBe("a-1");
  expect(team.sharedCount).toBe(1);
});

test("bot key: metadata only (no plaintext field exists on the wire shape)", () => {
  const key = parseBotKey({
    keyId: "k-1",
    prefix: "keel_bot_abc",
    accountId: "a-1",
    botId: "support-1",
    label: "CI",
    createdAt: "2026-11-22T00:00:00Z",
    revokedAt: null,
    lastUsedAt: "2026-11-22T01:00:00Z",
  });
  expect(key.keyId).toBe("k-1");
  expect(key.prefix).toBe("keel_bot_abc");
  expect(key.revokedAt).toBe(undefined);
  expect(key.lastUsedAt).toBe("2026-11-22T01:00:00Z");
});

test("group detail: grants keep only known scopes; members keep their account", () => {
  const detail = parsePermissionGroupDetail({
    group: { groupId: "g-1", name: "bot-operator", builtin: true },
    grants: [
      { key: "session.read", scope: "own" },
      { key: "bot.invoke", scope: "wat" },
    ],
    members: [{ accountId: "a-1", addedBy: "a-2" }, { accountId: "" }],
  });
  expect(detail.group.builtin).toBe(true);
  expect(detail.grants).toEqual([{ key: "session.read", scope: "own" }]);
  expect(detail.members.map((member) => member.accountId)).toEqual(["a-1"]);
});

test("pagination: a full page is a lower bound on more, not a total", () => {
  expect(identityPage(["a"], 500)).toEqual({ items: ["a"], limit: 500, hasMore: false });
  expect(identityPage(["a", "b"], 2).hasMore).toBe(true);
  expect(identityPage([], 2).hasMore).toBe(false);
});

test("built-in groups: the server tokens read as the product's role words", () => {
  setLocale("zh-CN");
  expect(groupDisplayName("super-admin")).toBe("超级管理员");
  expect(groupDisplayName("tenant-admin")).toBe("租户管理员");
  expect(groupDisplayName("bot-operator")).toBe("精灵运营");
  expect(groupDisplayName("viewer")).toBe("只读成员");
  expect(groupDisplayName("auditor")).toBe("审计员");
  expect(groupDisplayName("客服组")).toBe("客服组");
  expect(isSuperAdminGroup("super-admin")).toBe(true);
  expect(isSuperAdminGroup("超级管理员")).toBe(true);
  expect(isSuperAdminGroup("tenant-admin")).toBe(false);
});

test("bot: the default reasoning level and avatar are read, not invented", () => {
  const bot = parseBot({
    botId: "reasoning-1",
    name: "R",
    profileId: "p-1",
    modelKind: "text",
    defaultModel: { providerId: "demo", modelId: "demo-llm" },
    defaultReasoning: "high",
    avatar: { kind: "text", text: "K", preset: 0 },
    harness: { tools: [], context: { instruction: "", permissions: [] } },
  });
  expect(bot.defaultReasoning).toBe("high");
  expect(bot.avatar).toEqual({ kind: "text", text: "K", preset: 0 });

  const image = parseBot({ botId: "b", name: "B", profileId: "p", modelKind: "text", avatar: { kind: "image", fileId: "f-1" } });
  expect(image.avatar).toEqual({ kind: "image", fileId: "f-1" });
  const mascot = parseBot({ botId: "b2", name: "B2", profileId: "p", modelKind: "text", avatar: { kind: "mascot", nonce: 0 } });
  expect(mascot.avatar).toEqual({ kind: "mascot", nonce: 0 });

  // A kind-less or unknown-kind document is not projected as a mark.
  const broken = parseBot({ botId: "b3", name: "B3", profileId: "p", modelKind: "text", avatar: { kind: "" } });
  expect(broken.avatar).toBeUndefined();
  const unknown = parseBot({ botId: "b4", name: "B4", profileId: "p", modelKind: "text", avatar: { kind: "sticker" } });
  expect(unknown.avatar).toBeUndefined();
  // An image avatar without a file id has no mark either.
  const noFile = parseBot({ botId: "b5", name: "B5", profileId: "p", modelKind: "text", avatar: { kind: "image" } });
  expect(noFile.avatar).toBeUndefined();
  // Nothing sent means nothing invented.
  const bare = parseBot({ botId: "b6", name: "B6", profileId: "p", modelKind: "text" });
  expect(bare.defaultReasoning).toBeUndefined();
  expect(bare.avatar).toBeUndefined();
});
