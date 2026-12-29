// #715: the session list's 「我的」 filter is the client projection of one
// server fact — the row is mine when I own it OR I created it. A human-created
// Bot session is owned by the Bot's Profile Account while createdByAccountId
// stays the human, so the creator branch is the row's only way into 「我的」.
import { afterEach, expect, test } from "nsh/test";
import type { SessionSummary } from "../data/contract";
import { store } from "../data/store";
import { isMine } from "./session-list";

afterEach(() => {
  store.identity.set(null);
});

const identity = (accountId: string) =>
  store.identity.set({
    tenantId: "t-1",
    accountId,
    disabled: false,
    isSuperAdmin: false,
    permissions: {},
  });

const rowOf = (row: Partial<SessionSummary>): SessionSummary =>
  ({ sessionId: "s-1", ...row }) as SessionSummary;

test("我的：owner 属于当前账号的行算我的", () => {
  identity("me");
  expect(isMine(rowOf({ ownerAccountId: "me" }))).toBe(true);
  expect(isMine(rowOf({ ownerAccountId: "other", createdByAccountId: "other" }))).toBe(false);
});

test("我的：人类创建的 Bot 会话（owner 是 Bot Account）算创建者的", () => {
  identity("human");
  const created = rowOf({
    ownerAccountId: "bot-account",
    createdByAccountId: "human",
    sharedWithMe: false,
    shared: false,
  });
  expect(isMine(created)).toBe(true);
  // 另一个账号看同一行：既非 owner 也非 creator，不算我的。
  identity("other");
  expect(isMine(created)).toBe(false);
  // 真正共享给我的一行（owner/creator 都是对方）不属于「我的」。
  identity("outsider");
  expect(isMine(rowOf({ ownerAccountId: "bot-account", createdByAccountId: "human", sharedWithMe: true }))).toBe(false);
});

test("我的：没有身份时一律不算我的", () => {
  store.identity.set(null);
  expect(isMine(rowOf({ ownerAccountId: "me", createdByAccountId: "me" }))).toBe(false);
});
