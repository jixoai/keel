// The embeddable chat view's runtime seams, pinned without rendering —
// change keel-embeddable-chat-view.
//
// These are the rules a host relies on and a screen test cannot see directly:
// which visibility defaults are on, how a handled action wins over the Keel
// write, and how an external-link callback reports refusal versus handling.
import { expect, test } from "nsh/test";
import { createChatViewRuntime } from "./runtime";
import { extractMentions } from "./mentions";
import type { ChatViewDecisionAnswer, ChatViewSendInput } from "./contract";

const baseProps = () => ({});

test("visibility: plugins default on, every navigation/collaboration surface off", () => {
  const runtime = createChatViewRuntime(baseProps());
  expect(runtime.visibility("plugins")).toBe(true);
  for (const key of ["subagents", "team", "board", "settings", "account", "bot"] as const) {
    expect(runtime.visibility(key)).toBe(false);
  }
  expect(runtime.pluginsVisible()).toBe(true);
});

test("handled actions: only an explicit true wins over the Keel write", async () => {
  const send: ChatViewSendInput = {
    sessionId: "s1",
    text: "hi",
    delivery: "queue",
    attachmentCount: 0,
    mentions: [],
  };
  expect(await createChatViewRuntime(baseProps()).send(send)).toBe(false);
  expect(
    await createChatViewRuntime({ onSend: () => true }).send(send),
  ).toBe(true);
  expect(
    await createChatViewRuntime({ onSend: () => false }).send(send),
  ).toBe(false);
  expect(
    await createChatViewRuntime({
      onSend: () => {
        throw new Error("host bug");
      },
    }).send(send),
  ).toBe(false);
});

test("approval: onDecision and onApproval both run, either may handle", async () => {
  const answer: ChatViewDecisionAnswer = {
    sessionId: "s1",
    decisionId: "d1",
    optionId: "approve",
    question: "发布？",
  };
  const calls: string[] = [];
  const both = createChatViewRuntime({
    onDecision: () => {
      calls.push("decision");
      return false;
    },
    onApproval: () => {
      calls.push("approval");
      return true;
    },
  });
  expect(await both.decision(answer)).toBe(true);
  expect(calls).toEqual(["decision", "approval"]);

  const refusal = createChatViewRuntime({ onDecision: () => false });
  expect(await refusal.decision(answer)).toBe(false);
});

test("openExternal: a false handler refuses, void/true handles, a throw refuses", async () => {
  expect((await createChatViewRuntime({ capabilities: { openExternal: () => false } }).openExternal("https://x.test")).opened).toBe(false);
  expect((await createChatViewRuntime({ capabilities: { openExternal: () => {} } }).openExternal("https://x.test")).opened).toBe(true);
  expect((await createChatViewRuntime({ capabilities: { openExternal: () => true } }).openExternal("https://x.test")).opened).toBe(true);
  const thrown = await createChatViewRuntime({
    capabilities: {
      openExternal: () => {
        throw new Error("no browser");
      },
    },
  }).openExternal("https://x.test");
  expect(thrown.opened).toBe(false);
  expect(thrown.reason).toContain("no browser");
});

test("mentions: token names are deduplicated and never resolved", () => {
  expect(extractMentions("@alice 看一下，@bob 和 @alice")).toEqual(["alice", "bob"]);
  expect(extractMentions("price is $5")).toEqual([]);
  expect(extractMentions("mail a@b.com")).toEqual([]);
  expect(extractMentions("（@知识库）")).toEqual(["知识库"]);
});
