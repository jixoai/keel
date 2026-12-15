// Project × Board embedding pure helpers (change keel-project-board-embedding).
//
// The attribution is the whole contract: a Project owns no Board rows, so the
// section may only show a task when its by/owner/for is one of the Project's
// Bot actors. These cases pin the join (handle == botId), the member + linked
// session Bot set, the shared-session exclusion, and the grouping.
import { expect, test } from "nsh/test";
import type { SessionSummary } from "./contract";
import type { BoardMessageView, BoardTaskView } from "./board-wire";
import { emptyBoardCache, mergeMessage } from "./board-wire";
import {
  projectBoardActorIds,
  projectBoardWorkOf,
  projectTaskMatches,
  projectWorkBotIds,
} from "./project-board";

const actor = (id: string, handle?: string) => ({ id, kind: "agent", handle, name: handle ?? id });

const task = (overrides: Partial<BoardTaskView> = {}): BoardTaskView => ({
  state: "ready",
  owner: "account:owner",
  by: "account:owner",
  for: null,
  needs: [],
  epoch: 1,
  ...overrides,
});

const message = (id: string, channel: string, text: string, overrides: Partial<BoardMessageView> = {}): BoardMessageView => ({
  id,
  channel,
  text,
  labels: {},
  reactions: {},
  createdAt: "2026-12-15T08:00:00Z",
  version: 1,
  revision: 1,
  task: task(),
  ...overrides,
});

const cacheWith = (messages: BoardMessageView[]) => {
  let cache = emptyBoardCache();
  for (const row of messages) cache = mergeMessage(cache, row);
  return cache;
};

test("project-board: the Bot set is explicit members plus linked-session Bots, excluding shared", () => {
  const sessions: SessionSummary[] = [
    { sessionId: "s-1", bot: { id: "bot-a", name: "A", title: "" } } as SessionSummary,
    { sessionId: "s-2", bot: { id: "bot-b", name: "B", title: "" } } as SessionSummary,
    { sessionId: "s-3", bot: { id: "bot-c", name: "C", title: "" }, sharedWithMe: true } as SessionSummary,
    { sessionId: "s-4", bot: { id: "bot-d", name: "D", title: "" } } as SessionSummary,
  ];
  const ids = projectWorkBotIds(
    { members: [{ botId: "bot-a" }, { botId: "bot-member" }], sessionIds: ["s-1", "s-2", "s-3", "s-4"] },
    sessions,
  );
  expect(ids.sort()).toEqual(["bot-a", "bot-b", "bot-d", "bot-member"]);
});

test("project-board: the actor join is handle == botId, never a name or a guess", () => {
  const actors = [
    actor("actor-a", "bot-a"),
    actor("actor-b", "bot-b"),
    actor("actor-human", "lina"),
    actor("actor-no-handle"),
  ];
  expect(projectBoardActorIds(actors, ["bot-a", "bot-b"]).sort()).toEqual(["actor-a", "actor-b"]);
  expect(projectBoardActorIds(actors, ["bot-missing"])).toEqual([]);
  // A duplicate actor id (two display rows) is returned once.
  expect(projectBoardActorIds([...actors, actor("actor-a", "bot-a")], ["bot-a"])).toEqual(["actor-a"]);
});

test("project-board: a task belongs by by/owner/for only; an empty set matches nothing", () => {
  const actors = new Set(["actor-a"]);
  expect(projectTaskMatches({ by: "actor-a", owner: "", for: null }, actors)).toBe(true);
  expect(projectTaskMatches({ by: "", owner: "actor-a", for: null }, actors)).toBe(true);
  expect(projectTaskMatches({ by: "", owner: "", for: "actor-a" }, actors)).toBe(true);
  expect(projectTaskMatches({ by: "actor-b", owner: "actor-b", for: "actor-b" }, actors)).toBe(false);
  expect(projectTaskMatches({ by: "actor-a", owner: "", for: null }, new Set())).toBe(false);
});

test("project-board: work groups by channel, newest first, and drops other actors", () => {
  const cache = cacheWith([
    message("798", "work/release", "上线新的渠道对账任务\nsecond line", { task: task({ for: "actor-a" }) }),
    message("824", "work/production", "核对重复退款流水", { task: task({ for: "actor-a" }) }),
    message("812", "work/production", "与项目无关", { task: task({ by: "actor-other", owner: "actor-other" }) }),
    message("826", "ops", "归档任务", { task: task({ owner: "actor-a", archived: true }) }),
  ]);
  const work = projectBoardWorkOf(cache, ["812", "798", "824", "826"], new Set(["actor-a"]));
  expect(work.tasks.map((row) => row.id)).toEqual(["824", "798"]);
  expect(work.channels.map((channel) => channel.path)).toEqual(["work/production", "work/release"]);
  expect(work.tasks.find((row) => row.id === "798")?.title).toBe("上线新的渠道对账任务");
  expect(work.channels.find((channel) => channel.path === "work/release")?.tasks).toHaveLength(1);
  // The loaded window is the only source: an id outside the cache has no row.
  expect(projectBoardWorkOf(cache, ["900"], new Set(["actor-a"])).tasks).toEqual([]);
});
