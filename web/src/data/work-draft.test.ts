// The per-Bot draft contract (#530 / #371): opening a draft creates nothing;
// the first send creates exactly one Session and writes one message (with its
// attachments); failures keep the draft text, and a message-write failure
// reuses the created Session. A result that lands after logout or a draft
// switch is stale and never restores words anywhere.
import { afterEach, expect, test } from "nsh/test";
import type { BotView } from "./identity";
import { store, type PendingAttachment } from "./store";
import { registerDraftComposerPurge, workDraft } from "./work-draft";

const bot = (botId: string): BotView => ({
  botId,
  name: botId,
  profileId: "p-1",
  accountId: "a-1",
  modelKind: "text",
  defaultModel: { providerId: "fake", modelId: "fake" },
  harness: { tools: [], context: { instruction: "", permissions: [] } },
  archived: false,
  createdAt: "2026-12-01T00:00:00Z",
});

const attachment = (name: string): PendingAttachment => ({ name, mime: "image/png", size: 3 });

const originalCreate = store.createBotSession;
const originalSend = store.sendFirstMessage;
const originalDelete = store.deleteSession;

afterEach(() => {
  store.createBotSession = originalCreate;
  store.sendFirstMessage = originalSend;
  store.deleteSession = originalDelete;
  registerDraftComposerPurge(() => {});
  workDraft.clearAccount();
});

test("draft: opening and typing create no Session", () => {
  let creates = 0;
  store.createBotSession = async () => {
    creates += 1;
    return { sessionId: "s-1" };
  };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "把退款整理成清单");
  expect(creates).toBe(0);
  expect(workDraft.entry("bot-1").text).toBe("把退款整理成清单");
});

test("draft: the first send creates one Session and writes one message", async () => {
  const calls: string[] = [];
  store.createBotSession = async (botId) => {
    calls.push(`create:${botId}`);
    return { sessionId: "s-1" };
  };
  store.sendFirstMessage = async (sessionId, text) => {
    calls.push(`send:${sessionId}:${text}`);
    return { ok: true };
  };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "第一条消息");
  const result = await workDraft.submit("bot-1", "第一条消息", []);
  expect(result.sessionId).toBe("s-1");
  expect(calls).toEqual(["create:bot-1", "send:s-1:第一条消息"]);
  expect(workDraft.entry("bot-1").text).toBe("");
  expect(workDraft.entry("bot-1").createdSessionId).toBe(null);
});

test("draft: the first send uploads the draft's attachments", async () => {
  const files = [attachment("receipt.png")];
  let sent: PendingAttachment[] = [];
  store.createBotSession = async () => ({ sessionId: "s-1" });
  store.sendFirstMessage = async (_sessionId, _text, pending) => {
    sent = pending ?? [];
    return { ok: true };
  };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "看图");
  const result = await workDraft.submit("bot-1", "看图", files);
  expect(result.sessionId).toBe("s-1");
  expect(sent).toEqual(files);
});

test("draft: an attachment without text still creates and sends", async () => {
  let calls: string[] = [];
  store.createBotSession = async () => {
    calls.push("create");
    return { sessionId: "s-1" };
  };
  store.sendFirstMessage = async (_sessionId, text, pending) => {
    calls.push(`send:${text}:${pending?.length ?? 0}`);
    return { ok: true };
  };
  workDraft.open("bot-1");
  const result = await workDraft.submit("bot-1", "   ", [attachment("only.png")]);
  expect(result.sessionId).toBe("s-1");
  expect(calls).toEqual(["create", "send::1"]);
});

test("draft: one in-flight guard per Bot means a double press sends once", async () => {
  let creates = 0;
  let sends = 0;
  let release: (() => void) | undefined;
  const gate = new Promise<void>((resolve) => { release = resolve; });
  store.createBotSession = async () => {
    creates += 1;
    await gate;
    return { sessionId: "s-1" };
  };
  store.sendFirstMessage = async () => {
    sends += 1;
    return { ok: true };
  };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "连按");
  const first = workDraft.submit("bot-1", "连按", []);
  const second = workDraft.submit("bot-1", "连按", []);
  release?.();
  await Promise.all([first, second]);
  expect(creates).toBe(1);
  expect(sends).toBe(1);
});

test("draft: a create failure keeps the text and creates nothing", async () => {
  store.createBotSession = async () => ({ error: "服务不可用" });
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "不要丢");
  const result = await workDraft.submit("bot-1", "不要丢", []);
  expect(result.sessionId).toBeUndefined();
  expect(workDraft.entry("bot-1").text).toBe("不要丢");
  expect(workDraft.entry("bot-1").createdSessionId).toBe(null);
  expect(workDraft.entry("bot-1").error).toContain("创建会话失败");
});

test("draft: a message failure keeps the created Session and the retry reuses it", async () => {
  let creates = 0;
  const sent: string[] = [];
  store.createBotSession = async () => {
    creates += 1;
    return { sessionId: "s-1" };
  };
  store.sendFirstMessage = async (sessionId, _text, pending) => {
    sent.push(`${sessionId}:${pending?.length ?? 0}`);
    return sent.length === 1 ? { ok: false, error: "网络中断" } : { ok: true };
  };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "重试我");
  const first = await workDraft.submit("bot-1", "重试我", [attachment("keep.png")]);
  expect(first.sessionId).toBeUndefined();
  expect(workDraft.entry("bot-1").createdSessionId).toBe("s-1");
  expect(workDraft.entry("bot-1").text).toBe("重试我");
  expect(workDraft.entry("bot-1").pending.length).toBe(1);
  expect(workDraft.entry("bot-1").error).toContain("复用这条会话");

  const second = await workDraft.submit("bot-1", "重试我", workDraft.entry("bot-1").pending);
  expect(second.sessionId).toBe("s-1");
  expect(creates).toBe(1);
  expect(sent).toEqual(["s-1:1", "s-1:1"]);
});

test("draft: a result after logout is stale and does not resurrect the draft", async () => {
  let release: (() => void) | undefined;
  const gate = new Promise<void>((resolve) => { release = resolve; });
  let purged = 0;
  registerDraftComposerPurge(() => { purged += 1; });
  store.createBotSession = async () => {
    await gate;
    return { sessionId: "s-1" };
  };
  store.sendFirstMessage = async () => ({ ok: true });
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "SECRET-DRAFT");
  const pending = workDraft.submit("bot-1", "SECRET-DRAFT", []);
  workDraft.clearAccount();
  release?.();
  const result = await pending;
  expect(result.stale).toBe(true);
  expect(workDraft.entries()).toEqual({});
  expect(purged).toBe(1);
});

test("draft: setDraft never re-creates an entry cleared by logout", () => {
  workDraft.open("bot-1");
  workDraft.clearAccount();
  workDraft.setDraft("bot-1", "SECRET", []);
  expect(workDraft.entries()["bot-1"]).toBeUndefined();
  workDraft.open("bot-1");
  expect(workDraft.entry("bot-1").text).toBe("");
});

test("draft: a message failure can abandon the empty Session it created", async () => {
  let deleted: string | null = null;
  store.createBotSession = async () => ({ sessionId: "s-1" });
  store.sendFirstMessage = async () => ({ ok: false, error: "网络中断" });
  store.deleteSession = async (sessionId) => { deleted = sessionId; return true; };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "重试我");
  await workDraft.submit("bot-1", "重试我", []);
  expect(await workDraft.abandon("bot-1")).toBe(true);
  expect(deleted).toBe("s-1");
  expect(workDraft.entries()).toEqual({});
});

test("draft: a failed abandon keeps the draft and its empty Session id", async () => {
  store.createBotSession = async () => ({ sessionId: "s-1" });
  store.sendFirstMessage = async () => ({ ok: false, error: "网络中断" });
  store.deleteSession = async () => false;
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "重试我");
  await workDraft.submit("bot-1", "重试我", []);
  expect(await workDraft.abandon("bot-1")).toBe(false);
  expect(workDraft.entry("bot-1").createdSessionId).toBe("s-1");
  expect(workDraft.entry("bot-1").error).toContain("放弃失败");
});

test("draft: exitToSession closes the draft and clears the shared composer", () => {
  let purged = 0;
  registerDraftComposerPurge(() => { purged += 1; });
  workDraft.open("bot-1");
  workDraft.suspendComposer("KEEP", []);
  workDraft.exitToSession();
  expect(workDraft.botId()).toBe(null);
  expect(workDraft.takeSuspendedComposer()).toBe(null);
  expect(purged).toBe(1);
});
