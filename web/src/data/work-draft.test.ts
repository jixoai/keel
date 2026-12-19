// The per-Bot draft contract (#530 / #371): opening a draft creates nothing;
// the first send creates exactly one Session and writes one message; failures
// keep the draft text, and a message-write failure reuses the created Session.
import { afterEach, expect, test } from "nsh/test";
import type { BotView } from "./identity";
import { store } from "./store";
import { workDraft } from "./work-draft";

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

const originalCreate = store.createBotSession;
const originalSend = store.sendFirstMessage;

afterEach(() => {
  store.createBotSession = originalCreate;
  store.sendFirstMessage = originalSend;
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
  const result = await workDraft.submit("bot-1");
  expect(result.sessionId).toBe("s-1");
  expect(calls).toEqual(["create:bot-1", "send:s-1:第一条消息"]);
  expect(workDraft.entry("bot-1").text).toBe("");
  expect(workDraft.entry("bot-1").createdSessionId).toBe(null);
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
  const first = workDraft.submit("bot-1");
  const second = workDraft.submit("bot-1");
  release?.();
  await Promise.all([first, second]);
  expect(creates).toBe(1);
  expect(sends).toBe(1);
});

test("draft: a create failure keeps the text and creates nothing", async () => {
  store.createBotSession = async () => ({ error: "服务不可用" });
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "不要丢");
  const result = await workDraft.submit("bot-1");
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
  store.sendFirstMessage = async (sessionId) => {
    sent.push(sessionId);
    return sent.length === 1 ? { ok: false, error: "网络中断" } : { ok: true };
  };
  workDraft.open("bot-1");
  workDraft.setText("bot-1", "重试我");
  const first = await workDraft.submit("bot-1");
  expect(first.sessionId).toBeUndefined();
  expect(workDraft.entry("bot-1").createdSessionId).toBe("s-1");
  expect(workDraft.entry("bot-1").text).toBe("重试我");
  expect(workDraft.entry("bot-1").error).toContain("复用这条会话");

  const second = await workDraft.submit("bot-1");
  expect(second.sessionId).toBe("s-1");
  expect(creates).toBe(1);
  expect(sent).toEqual(["s-1", "s-1"]);
});
