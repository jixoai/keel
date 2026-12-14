// The development fixture's task-panel fidelity — change keel-harness-v2, W4
// follow-ups. The fixture is the run surface's demo read, so its tree must have
// the projection's own shape: members are cards whose parent is an own card,
// ancestors are the parents that live elsewhere, the stream is the asked
// session's own ledger only, and the event page is the newest N.
import { expect, test } from "nsh/test";
import {
  FixtureIdentity,
  FIXTURE_BOT_AVATAR_SUPPORT_FILE_ID,
  FIXTURE_PROJECT_LOGO_FILE_ID,
  fixtureBotId,
  fixtureForkSessionId,
  fixtureRunSessionId,
} from "./fixture-identity";
import { fixtureBlobUrl } from "./blob-image";
import { KeelApiError } from "./http";

test("fixture taskPanel: 成员只认本会话卡的子卡，事件流不抄别的会话", async () => {
  const identity = new FixtureIdentity();
  const run = await identity.taskPanel(fixtureRunSessionId);
  expect(run.cards?.map((card) => card.taskId)).toEqual(["task-captain", "task-captain-summary"]);
  // Only the fork's parent is an own card. The order/knowledge/aftersales cards
  // have parents elsewhere (or none), so they are not members of this session.
  expect(run.members?.map((card) => card.taskId)).toEqual(["task-refund-fork"]);
  const memberIds = new Set(run.members?.map((card) => card.taskId));
  expect(memberIds.has("task-knowledge")).toBe(false);
  expect(memberIds.has("task-aftersales")).toBe(false);
  expect(memberIds.has("task-refund")).toBe(false);
  // A member's row lives in its own session: its events do not appear in this
  // session's stream.
  expect(run.events?.some((event) => event.taskId === "task-knowledge")).toBe(false);
  expect(run.events?.some((event) => event.taskId === "task-refund-fork")).toBe(false);
});

test("fixture taskPanel: 祖先与 parentTaskId 跟投影一致", async () => {
  const identity = new FixtureIdentity();
  const refund = await identity.taskPanel(fixtureForkSessionId);
  // The asked session's own rows are the rows whose sessionId is that session.
  expect(refund.cards?.map((card) => card.taskId).sort()).toEqual(["task-refund", "task-refund-fork"]);
  const fork = refund.cards?.find((card) => card.taskId === "task-refund-fork");
  expect(fork?.parentTaskId).toBe("task-captain");
  // Both external parents are named, not copied: the order card (the refund
  // row's parent) and the captain card (the fork's parent).
  expect(refund.ancestors?.map((card) => card.taskId).sort()).toEqual(["task-captain", "task-order"]);
  for (const ancestor of refund.ancestors ?? []) {
    expect(ancestor.member).toBe(true);
  }
});

test("fixture taskPanel: 事件页保留最新 N 条并说明截断", async () => {
  const identity = new FixtureIdentity();
  const full = await identity.taskPanel(fixtureRunSessionId);
  const paged = await identity.taskPanel(fixtureRunSessionId, 1, 2);
  const allSeqs = (full.events ?? []).map((event) => event.seq);
  expect(paged.events?.map((event) => event.seq)).toEqual(allSeqs.slice(-2));
  expect(paged.limits?.eventsTruncated).toBe(true);
  expect(paged.limits?.eventLimit).toBe(2);
  expect(paged.members).toHaveLength(1);
  expect(paged.limits?.truncated).toBe(false);
});

test("fixture Bot key: keel_bot_ shape and a live account/profile chain", async () => {
  const identity = new FixtureIdentity();
  const bots = await identity.listBots(100, true);
  const target = bots.items.find((bot) => bot.name === "客服一号");
  expect(target !== undefined).toBe(true);
  const issued = await identity.issueBotKey(target!.botId, "fixture-check");
  expect(issued.plaintext.startsWith("keel_bot_")).toBe(true);
  expect(issued.key.prefix.startsWith("keel_bot_")).toBe(true);
  expect(issued.key.accountId).toBe(target!.accountId);
});

test("fixture work navigation: project creation persists only the selected members and source session", async () => {
  const identity = new FixtureIdentity();
  const selectedBotId = fixtureBotId("order");
  const created = await identity.createProject({
    name: "发布验收",
    description: "只关联来源会话，成员来自最终选择。",
    logo: { fileId: FIXTURE_PROJECT_LOGO_FILE_ID },
    memberBotIds: [selectedBotId],
    sessionId: "demo-approval",
  });
  expect(created.logo).toEqual({ fileId: FIXTURE_PROJECT_LOGO_FILE_ID });
  expect(fixtureBlobUrl(FIXTURE_PROJECT_LOGO_FILE_ID)?.startsWith("data:image/svg+xml")).toBe(true);
  const detail = await identity.getProjectDetail(created.projectId);
  expect(detail.members.map((member) => member.botId)).toEqual([selectedBotId]);
  expect(detail.sessionIds).toEqual(["demo-approval"]);
  await identity.removeProjectMember(created.projectId, selectedBotId);
  const afterRemoval = await identity.getProjectDetail(created.projectId);
  expect(afterRemoval.members).toEqual([]);
  expect(afterRemoval.sessionIds).toEqual(["demo-approval"]);

  const row = identity.enrichWorkSession({ sessionId: "demo-approval", updatedAt: "2026-12-14T00:00:00Z" });
  expect(row.bot?.id).toBe(fixtureBotId("support"));
  expect(row.projectChips?.some((chip) => chip.projectId === created.projectId)).toBe(true);

  const empty = await identity.createProject({ name: "空成员项目", description: "", logo: {}, memberBotIds: [] });
  const emptyDetail = await identity.getProjectDetail(empty.projectId);
  expect(emptyDetail.members).toEqual([]);
  expect(emptyDetail.sessionIds).toEqual([]);
});

test("fixture icons: project and Bot avatars resolve to real image bytes", async () => {
  const identity = new FixtureIdentity();
  const projects = await identity.listProjects();
  expect(projects[0]?.logo).toEqual({ fileId: FIXTURE_PROJECT_LOGO_FILE_ID });
  expect(fixtureBlobUrl(FIXTURE_PROJECT_LOGO_FILE_ID)?.startsWith("data:image/svg+xml")).toBe(true);
  const bots = await identity.listBots(100, true);
  const support = bots.items.find((bot) => bot.name === "客服一号");
  expect(support?.avatar).toEqual({ kind: "image", fileId: FIXTURE_BOT_AVATAR_SUPPORT_FILE_ID });
  expect(fixtureBlobUrl(FIXTURE_BOT_AVATAR_SUPPORT_FILE_ID)?.startsWith("data:image/svg+xml")).toBe(true);
  // The fixture write edge mirrors the live one: a text avatar is refused.
  let refused = false;
  try {
    await identity.updateBot(support!.botId, { avatar: { kind: "text", text: "客" } });
  } catch (error) {
    refused = error instanceof KeelApiError && error.status === 400;
  }
  expect(refused).toBe(true);
});

test("fixture work navigation: account pins reorder, unpin and reject stale versions", async () => {
  const identity = new FixtureIdentity();
  const first = await identity.listSessionPins();
  expect(first.pins.map((pin) => pin.sessionId)).toEqual(["demo-chat"]);
  await identity.pinSession("demo-approval");
  const added = await identity.listSessionPins();
  expect(added.pins.map((pin) => pin.sessionId).sort()).toEqual(["demo-approval", "demo-chat"]);

  let conflict = false;
  try {
    await identity.reorderSessionPins(["demo-approval", "demo-chat"], first.sortVersion);
  } catch (error) {
    conflict = error instanceof KeelApiError && error.status === 409;
  }
  expect(conflict).toBe(true);

  const reordered = await identity.reorderSessionPins(["demo-approval", "demo-chat"], added.sortVersion);
  expect(reordered.pins.map((pin) => pin.sessionId)).toEqual(["demo-approval", "demo-chat"]);
  await identity.unpinSession("demo-approval");
  expect((await identity.listSessionPins()).pins.map((pin) => pin.sessionId)).toEqual(["demo-chat"]);
});
