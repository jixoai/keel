// The board data layer's decisions, pinned without rendering: normalized
// merges, cursor de-duplication, the strict `moves` rule, lease arithmetic with
// an injected clock, query round-trips, the optimistic write/rollback path and
// the sync/automation reads.
import { afterEach, beforeEach, expect, test } from "nsh/test";
import { setLocale } from "nsh/i18n";
import type { BoardApi, BoardCache, BoardChannelView, BoardMessageView, BoardTaskView } from "./board-wire";
import {
  boardActorAvatarFileId,
  boardActorAvatarUrl,
  boardFailureCopy,
  boardFailureOf,
  boardAvailableMoves,
  boardEventRefLabel,
  boardLabelFilterTitle,
  boardLabelView,
  boardLeaseFacts,
  boardNeedsFact,
  boardPlatformLabel,
  boardProviderErrorCopy,
  boardQueryFromSearch,
  boardRenderableMoves,
  boardSearchOf,
  boardStateIcon,
  boardStateLabel,
  boardStateTone,
  boardStore,
  boardThreadRefLabel,
  boardWatcherActionLabel,
  compareBoardRef,
  defaultBoardQuery,
  effectiveTaskState,
  insertQueueId,
  interimMovesForState,
  matchesBoardQuery,
  newTaskChannelSelectable,
  normalizeNewTaskChannel,
  queryToTaskQuery,
  queueRowOf,
  taskMoves,
  visibleQueue,
} from "./board";

import {
  emptyBoardCache,
  mergeChannels,
  mergeEvent,
  mergeMessage,
  mergeTask,
  parseChannelAdminView,
  parseStreamFrame,
  parseTask,
  taskQueryParams,
} from "./board-wire";
import { FixtureBoard } from "./fixture-board";
import { KeelApiError, KeelHttp, type FetchLike } from "./http";
import { setEffectivePermissions } from "./permissions";
import { store } from "./store";

// These assertions pin the Chinese copy the board shipped with; the locale is
// explicit because the default device locale is English.
beforeEach(() => setLocale("zh-CN"));
afterEach(() => setLocale(null));

const NOW = Date.parse("2026-11-27T10:00:00.000Z");

const sleep = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));
const waitFor = async (predicate: () => boolean, what: string, timeout = 2000): Promise<void> => {
  const start = Date.now();
  for (;;) {
    if (predicate()) return;
    if (Date.now() - start > timeout) throw new Error(`timed out waiting for ${what}`);
    await sleep(5);
  }
};

const task = (overrides: Partial<BoardTaskView> = {}): BoardTaskView => ({
  state: "ready",
  owner: "acct-chenmo",
  by: "acct-chenmo",
  needs: [],
  epoch: 1,
  claim: null,
  blocked: null,
  result: null,
  reason: null,
  moves: ["claim", "reply"],
  ...overrides,
});

const message = (id: string, overrides: Partial<BoardMessageView> = {}): BoardMessageView => ({
  id,
  channel: "work",
  text: `任务 ${id}`,
  createdAt: "2026-11-27T09:00:00.000Z",
  labels: {},
  task: task(),
  ...overrides,
});

function cacheWith(root: BoardMessageView): BoardCache {
  return mergeMessage(emptyBoardCache(), root);
}

test("board：七态词表与租约到期按 ready 呈现", () => {
  expect(boardStateLabel("waiting")).toBe("等待依赖");
  expect(boardStateLabel("paused")).toBe("paused");
  const claimed = task({
    state: "claimed",
    claim: { actor: "acct-chenmo", until: "2026-11-27T10:00:30.000Z" },
  });
  expect(effectiveTaskState(claimed, NOW)).toBe("claimed");
  expect(effectiveTaskState(claimed, NOW + 31_000)).toBe("ready");
});

test("board：租约倒计时在 60 秒内变警告、到点变危险，持有者归属不冒充", () => {
  const claimed = task({
    state: "claimed",
    claim: { actor: "acct-chenmo", until: "2026-11-27T10:01:00.000Z" },
  });
  const fresh = boardLeaseFacts(claimed, NOW, { hasToken: true, leaseSeconds: 900 });
  expect(fresh.remainingSeconds).toBe(60);
  expect(fresh.tone).toBe("normal");
  expect(fresh.holder).toBe("this-tab");
  const mine = boardLeaseFacts(claimed, NOW + 30_000, { hasToken: false, mine: true });
  expect(mine.text).toBe("剩余 30 秒");
  expect(mine.tone).toBe("warning");
  expect(mine.holder).toBe("another-tab");
  const expired = boardLeaseFacts(claimed, NOW + 61_000, { hasToken: false, mine: false });
  expect(expired.expired).toBe(true);
  expect(expired.text).toBe("租约已到期");
  expect(expired.tone).toBe("danger");
  expect(expired.holder).toBe("someone");
});

test("board：队列按服务端顺序过滤，pool/archived/标签/频道都在客户端兜底", () => {
  const root = message("812", {
    channel: "work/production",
    labels: { priority: "high" },
    task: task({ state: "ready", for: null }),
  });
  const cache = cacheWith(root);
  const row = queueRowOf(cache, "812");
  expect(row).toBeDefined();
  const open = defaultBoardQuery();
  expect(visibleQueue(cache, ["812"], open, NOW)).toHaveLength(1);
  expect(visibleQueue(cache, ["812"], { ...open, channel: "work" }, NOW)).toHaveLength(1);
  expect(visibleQueue(cache, ["812"], { ...open, channel: "ops" }, NOW)).toHaveLength(0);
  expect(visibleQueue(cache, ["812"], { ...open, labelKey: "priority", labelValue: "high" }, NOW)).toHaveLength(1);
  expect(visibleQueue(cache, ["812"], { ...open, labelKey: "priority", labelValue: "low" }, NOW)).toHaveLength(0);
  expect(visibleQueue(cache, ["812"], { ...open, for: "pool" }, NOW)).toHaveLength(1);
  expect(visibleQueue(cache, ["812"], { ...open, archived: true }, NOW)).toHaveLength(0);
  // The server's order is kept: a newer id is appended, never sorted in front.
  expect(insertQueueId(["798", "812"], "809")).toEqual(["798", "809", "812"]);
  expect(insertQueueId(["798", "812"], "900")).toEqual(["798", "812", "900"]);
});

test("board：项目筛选按 Bot actor 的 by/owner/for 命中，解析前一条都不显示", () => {
  let cache = cacheWith(message("812", { task: task({ owner: "acct-chenmo", by: "acct-chenmo" }) }));
  cache = mergeMessage(cache, message("824", { task: task({ owner: "acct-other", by: "acct-other", for: "actor-project" }) }));
  const project = { ...defaultBoardQuery(), project: "p-1" };
  // The Project's actor set includes one Bot; only that Bot's row matches.
  expect(visibleQueue(cache, ["812", "824"], project, NOW, new Set(["actor-project"])).map((row) => row.id)).toEqual(["824"]);
  expect(visibleQueue(cache, ["812", "824"], project, NOW, new Set(["acct-chenmo"])).map((row) => row.id)).toEqual(["812"]);
  // A filter with no resolved actor set (still reading, denied, or an
  // unrelated Bot) is empty, never "all rows".
  expect(visibleQueue(cache, ["812", "824"], project, NOW, new Set())).toHaveLength(0);
  expect(visibleQueue(cache, ["812", "824"], project, NOW, undefined)).toHaveLength(0);
  expect(visibleQueue(cache, ["812", "824"], project, NOW, new Set(["actor-other"]))).toHaveLength(0);
  // Without a Project filter the actor set is irrelevant.
  expect(visibleQueue(cache, ["812", "824"], defaultBoardQuery(), NOW, new Set())).toHaveLength(2);
});

test("board：筛选 search 往返一致，任务查询按 board 的 label=key=value 编码", () => {
  const query = {
    ...defaultBoardQuery(),
    state: "ready" as const,
    channel: "work/production",
    labelKey: "priority",
    labelValue: "high",
    owner: "acct-chenmo",
    for: "pool",
    archived: true,
    project: "p-1",
  };
  const search = boardSearchOf(query);
  expect(boardQueryFromSearch(search)).toEqual(query);
  expect(search).toContain("project=p-1");
  // The Project filter is client-side: it never reaches the board task query.
  expect("project" in queryToTaskQuery(query)).toBe(false);
  expect(boardQueryFromSearch("?state=claimed&for=all")).toEqual({ ...defaultBoardQuery(), state: "claimed" });
  const params = taskQueryParams({ state: "ready", channel: "work", labels: [{ key: "priority", value: "high" }] });
  expect(params).toContain("state=ready");
  expect(params).toContain("channel=work");
  expect(params).toContain("label=priority%3Dhigh");
  expect(taskQueryParams({ state: "all" })).toContain("state=all");
  // Archive is a server-maintained label, never a board query parameter.
  const archive = queryToTaskQuery({ ...defaultBoardQuery(), archived: true, state: "all" });
  expect(archive.labels).toEqual([{ key: "board.archived", value: "true" }]);
  expect("archived" in archive).toBe(false);
  const archiveParams = taskQueryParams(archive);
  expect(archiveParams).toContain("label=board.archived%3Dtrue");
  expect(archiveParams.some((value) => value.startsWith("archived="))).toBe(false);
  // The default open view must not request the archive label.
  expect(queryToTaskQuery(defaultBoardQuery()).labels).toBeUndefined();
});

test("board：租约过期后 token 动作即使有 token 也不可用，claim 为首选", () => {
  const claimed = task({
    state: "claimed",
    claim: { actor: "acct-chenmo", until: "2026-11-27T10:00:00.000Z" },
    moves: ["claim", "renew", "release", "release.force", "takeover", "complete", "fail", "block", "reply"],
  });
  const expired = boardAvailableMoves(claimed, { hasToken: true, mine: true, now: NOW + 1000 });
  expect(expired).toEqual(["claim", "release.force", "takeover", "reply"]);
  expect(expired).not.toContain("complete");
  expect(expired).not.toContain("renew");
  expect(expired).not.toContain("release");
  expect(expired).not.toContain("fail");
  expect(expired).not.toContain("block");
  // Before expiry the token holder keeps the settlement moves.
  const live = boardAvailableMoves(claimed, { hasToken: true, mine: true, now: NOW - 1000 });
  expect(live).toContain("complete");
  expect(live).toContain("renew");
  // A stale token from another actor never unlocks settlement moves once
  // identity is known.
  const stale = boardAvailableMoves(claimed, { hasToken: true, mine: false, identityKnown: true, now: NOW - 1000 });
  expect(stale).not.toContain("complete");
  expect(stale).not.toContain("renew");
  expect(stale).not.toContain("release");
  // If /me is unavailable, the token itself is the only fence; the server
  // still rejects it if it is stale.
  const unknown = boardAvailableMoves(claimed, { hasToken: true, mine: false, identityKnown: false, now: NOW - 1000 });
  expect(unknown).toContain("complete");
  expect(unknown).toContain("renew");
});

test("board：UI 动作去掉 takeover/force-release，丢失 token 只留可执行动作", () => {
  const claimed = task({
    state: "claimed",
    claim: { actor: "acct-chenmo", until: "2026-11-27T10:00:00.000Z" },
    moves: ["renew", "release", "release.force", "takeover", "complete", "fail", "block", "reply"],
  });
  const lost = boardRenderableMoves(claimed, { hasToken: false, mine: true, now: NOW - 1000 });
  expect(lost).toEqual(["reply"]);
  const holder = boardRenderableMoves(claimed, { hasToken: true, mine: true, now: NOW - 1000 });
  expect(holder).toContain("complete");
  expect(holder).not.toContain("takeover");
  expect(holder).not.toContain("release.force");
});

test("board：标签与平台错误只出产品文案，不出 key=value/provider 原文", () => {
  expect(boardLabelView("board.task", "ready")).toBeNull();
  expect(boardLabelView("priority", "high")?.text).toBe("高优先级");
  expect(boardLabelView("team", "payments")?.text).toBe("支付团队");
  expect(boardLabelView("foo", "bar")?.text).toBe("bar");
  expect(boardLabelFilterTitle("priority", "high")).toBe("优先级 · 高优先级");
  expect(boardLabelFilterTitle("foo", "hotel")).toBe("hotel");
  expect(boardLabelFilterTitle("foo", "")).toBe("标签");
  expect(boardLabelFilterTitle("board.archived", "true")).toBe("系统标签");
  expect(boardEventRefLabel("slack:evt_9a1c")).toBe("Slack 事件 9a1c");
  expect(boardEventRefLabel("reaction:slack:C_SUPPORT:1700009999.000100|thread")).toBe("Slack 事件 17000099");
  expect(boardThreadRefLabel("slack:#work-production")).toBe("Slack 线程 · #work-production");
  expect(boardThreadRefLabel("slack:C08:174.002")).toBe("Slack 线程");
  expect(boardWatcherActionLabel("post")).toBe("发布消息");
  expect(boardPlatformLabel("slack")).toBe("Slack");
  expect(boardProviderErrorCopy("provider answered 429")).toBe("平台限流，稍后重试");
  expect(boardProviderErrorCopy("provider timeout")).toBe("平台响应超时");
  expect(boardProviderErrorCopy("signature window expired")).toBe("平台签名已过期，需要重新投递");
});

test("board：moves 是唯一动作来源；缺失时只读，未知动作被忽略", () => {
  expect(taskMoves(task({ moves: ["claim", "reply"] }))).toEqual(["claim", "reply"]);
  expect(taskMoves(task({ moves: ["claim", "fly", "complete"] }))).toEqual(["claim", "complete"]);
  expect(taskMoves(task({ moves: undefined }))).toEqual([]);
  expect(taskMoves(undefined)).toEqual([]);
});

test("board：已删除的命令桥动作与镜像只读语义不再可执行", () => {
  // `answer` was the superagent command bridge's action; the bridge is gone,
  // so a stale/unknown token must never render as a button.
  expect(taskMoves(task({ moves: ["answer", "claim", "reply"] }))).toEqual(["claim", "reply"]);
  const cached = task({ state: "blocked", moves: ["answer", "claim", "reply"] });
  const incoming = task({ state: "ready", moves: undefined });
  expect(interimMovesForState(cached, incoming)).toEqual(["claim", "reply"]);
  // The old mirror/readOnly/bridge payload is not part of the task view.
  const parsed = parseTask({
    state: "ready",
    owner: "acct",
    by: "acct",
    needs: [],
    epoch: 1,
    mirror: { source: "superagent", readOnly: true, bridge: true },
  });
  expect(parsed === undefined).toBe(false);
  expect(Object.prototype.hasOwnProperty.call(parsed, "mirror")).toBe(false);
});

test("board：缓存按 id 合并，线程根更新不把自己塞进回复，回复追加一次", () => {
  let cache = cacheWith(message("812"));
  cache = mergeMessage(cache, message("812", { text: "改过的标题" }));
  expect(cache.threads["812"]).toBeUndefined();
  expect(cache.messages["812"]?.text).toBe("改过的标题");
  cache = {
    ...cache,
    threads: { "812": { message: cache.messages["812"]!, replies: [], cursor: "812", replyCount: 0 } },
  };
  cache = mergeMessage(cache, message("813", { re: "812", text: "第一条", task: null }));
  cache = mergeMessage(cache, message("813", { re: "812", text: "第一条（编辑）", task: null }));
  expect(cache.threads["812"]?.replies).toHaveLength(1);
  expect(cache.threads["812"]?.replies[0]?.text).toBe("第一条（编辑）");
});

test("board：SSE 帧有 data 是事件，无 data 是隐藏事件只推进游标", () => {
  const hidden = parseStreamFrame("812", "");
  expect(hidden?.event).toBe(null);
  const shown = parseStreamFrame(
    "813",
    JSON.stringify({
      cursor: "813",
      type: "task.claimed",
      createdAt: "2026-11-27T09:00:00.000Z",
      message: message("812", { task: task({ state: "claimed" }) }),
    }),
  );
  expect(shown?.event?.type).toBe("task.claimed");
  let cache = cacheWith(message("812"));
  cache = mergeEvent(cache, shown!.event!);
  expect(cache.tasks["812"]?.state).toBe("claimed");
  // An event without a message leaves the cache exactly as it was.
  expect(mergeEvent(cache, { cursor: "814", type: "task.renewed", createdAt: "" })).toBe(cache);
});

test("board：needs 事实不把未加载的前置冒充完成", () => {
  let cache = cacheWith(message("798", { task: task({ state: "waiting", needs: ["806", "807"] }) }));
  cache = mergeMessage(cache, message("806", { task: task({ state: "completed" }) }));
  const facts = boardNeedsFact(cache, cache.tasks["798"]!);
  expect(facts.find((fact) => fact.id === "806")?.done).toBe(true);
  expect(facts.find((fact) => fact.id === "807")?.done).toBe(false);
  expect(facts.find((fact) => fact.id === "807")?.state).toBe("unknown");
});

test("board：错误分类与文案区分 404/403/board_disabled", () => {
  expect(boardFailureOf(new KeelApiError(404, "not found", [], undefined, "not_found")).kind).toBe("not_found");
  expect(boardFailureOf(new KeelApiError(403, "no", [], undefined, "forbidden", { requiredKey: "board.write" })).kind).toBe("permission");
  expect(boardFailureOf(new KeelApiError(404, "off", [], undefined, "board_disabled")).kind).toBe("disabled");
  expect(boardFailureCopy({ kind: "disabled", message: "" }).title).toBe("任务看板未启用");
  expect(boardFailureCopy({ kind: "not_found", message: "" }).description).toContain("地址没有对应到");
});

test("board：前端错误消息不被当作服务端 CJK 剥离", () => {
  setLocale("en");
  // Same rule as http.ts: only a server sentence is subject to the English CJK
  // guard; a frontend-produced message already carries UI copy.
  const failure = boardFailureOf(new Error("看板读取失败"));
  expect(failure.kind).toBe("network");
  expect(failure.message).toBe("看板读取失败");
});

test("board：读失败与写不确定是两档文案（issue #197 P1-6）", () => {
  const failure = { kind: "network" as const, message: "fetch failed" };
  const write = boardFailureCopy(failure);
  const read = boardFailureCopy(failure, "read");
  // A write may have landed; a read never did.
  expect(write.title).toBe("连接中断，结果未确认");
  expect(write.description).toContain("可能已经写入");
  expect(write.action).toBe("refresh");
  expect(read.title).toBe("没能读到这一页");
  expect(read.description).toContain("没有写入任何内容");
  expect(read.description).not.toContain("可能已经写入");
  expect(read.action).toBe("retry");
});

test("board：状态 tone/icon 对齐 DESIGN §3.3（claimed=info+play，blocked=warning+message）", () => {
  const expected = {
    waiting: ["outline", "clock"],
    ready: ["default", "inbox"],
    claimed: ["info", "play"],
    blocked: ["warning", "message"],
    completed: ["success", "check"],
    failed: ["destructive", "alert"],
    canceled: ["secondary", "x"],
  } as const;
  for (const [state, [tone, icon]] of Object.entries(expected)) {
    expect(boardStateTone(state)).toBe(tone);
    expect(boardStateIcon(state)).toBe(icon);
  }
  // Unknown tokens never borrow a confident state's colour or glyph.
  expect(boardStateTone("new-state")).toBe("secondary");
  expect(boardStateIcon("new-state")).toBe("clock");
});

test("board：fixture 的读、写、claim token 与同步重试走同一套契约", async () => {
  const fixture = new FixtureBoard();
  const page = await fixture.boardTasks({ state: "open" });
  expect(page.tasks.length).toBeGreaterThanOrEqual(4);
  expect(page.tasks.every((summary) => summary.message.task !== undefined)).toBe(true);
  const claimed = await fixture.boardClaim("809", { lease: 60, token: "test-token" });
  expect(claimed.claim?.token).toBe("test-token");
  expect(claimed.message?.task?.state).toBe("claimed");
  const completed = await fixture.boardComplete("809", { epoch: 2, token: "test-token", result: "已交付" });
  expect(completed.message?.task?.state).toBe("completed");
  expect(completed.message?.task?.result).toBe("已交付");
  const dead = await fixture.boardSyncInbox();
  expect(dead.dead.length).toBeGreaterThan(0);
  await fixture.boardSyncRetryInbox(dead.dead[0].id, dead.dead[0].key);
  expect((await fixture.boardSyncInbox()).dead.length).toBe(dead.dead.length - 1);
  await fixture.boardWatcherEnable("triage-inbox", false);
  const watchers = await fixture.boardWatchers();
  expect(watchers.watchers.find((watcher) => watcher.id === "triage-inbox")?.enabled).toBe(false);
});

test("board store：打开、认领、完成；刷新/换标签页丢 token 后不再冒充持有者", async () => {
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new FixtureBoard());
  boardStore.reset();
  try {
    await boardStore.open();
    expect(boardStore.phase()).toBe("ready");
    expect(boardStore.queueIds()).toContain("812");
    expect(boardStore.channels().map((channel) => channel.path)).toContain("work/production");
    // #812 is claimed by this account in the fixture but this tab holds no
    // token — exactly the reload case.
    const row = boardStore.cache().tasks["812"]!;
    expect(boardStore.isMyActor(row.claim?.actor)).toBe(true);
    expect(boardStore.heldByThisTab("812")).toBe(false);
    // Claim #809, then complete it with the token the write returned.
    await boardStore.claim("809");
    expect(boardStore.cache().tasks["809"]?.state).toBe("claimed");
    expect(boardStore.heldByThisTab("809")).toBe(true);
    await boardStore.complete("809", "完成");
    expect(boardStore.cache().tasks["809"]?.state).toBe("completed");
    expect(boardStore.heldByThisTab("809")).toBe(false);
    // A reply lands in the thread and only once.
    await boardStore.openThread("809");
    const before = boardStore.cache().threads["809"]?.replies.length ?? 0;
    await boardStore.reply("补一条工作日志");
    expect((boardStore.cache().threads["809"]?.replies.length ?? 0)).toBe(before + 1);
    expect(boardStore.cache().threads["809"]?.replies.at(-1)?.text).toBe("补一条工作日志");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：响应丢失后同一草稿/表单重试只落一条", async () => {
  class LostResponse extends FixtureBoard {
    creates = 0;
    replies = 0;
    override async boardCreateTask(input: Parameters<FixtureBoard["boardCreateTask"]>[0]) {
      this.creates += 1;
      const value = await super.boardCreateTask(input);
      if (this.creates === 1) throw new Error("network lost after write");
      return value;
    }
    override async boardReply(input: Parameters<FixtureBoard["boardReply"]>[0]) {
      this.replies += 1;
      const value = await super.boardReply(input);
      if (this.replies === 1) throw new Error("network lost after write");
      return value;
    }
  }
  const transport = new LostResponse();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    const before = await transport.boardTasks({ state: "all" });
    expect(await boardStore.createTask({ channel: "work", text: "同一个表单" })).toBeNull();
    const id = await boardStore.createTask({ channel: "work", text: "同一个表单" });
    expect(id).not.toBeNull();
    const after = await transport.boardTasks({ state: "all" });
    expect(after.tasks.length).toBe(before.tasks.length + 1);
    expect(transport.creates).toBe(2);

    await boardStore.openThread(id!);
    const repliesBefore = boardStore.cache().threads[id!]?.replies.length ?? 0;
    expect(await boardStore.reply("同一条草稿")).toBe(false);
    expect(await boardStore.reply("同一条草稿")).toBe(true);
    expect(boardStore.cache().threads[id!]?.replies.length).toBe(repliesBefore + 1);
    expect(transport.replies).toBe(2);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：写失败回滚乐观状态并保留服务器错误码", async () => {
  class Failing extends FixtureBoard {
    override async boardComplete(): Promise<never> {
      throw new KeelApiError(409, "claim lost", [], undefined, "claim_lost", {}, "req-claim-1");
    }
  }
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new Failing());
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.claim("809");
    expect(boardStore.cache().tasks["809"]?.state).toBe("claimed");
    const ok = await boardStore.complete("809", "不会写回");
    expect(ok).toBe(false);
    expect(boardStore.cache().tasks["809"]?.state).toBe("claimed");
    expect(boardStore.actionError()?.failure.code).toBe("claim_lost");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board HTTP：live schedule 走 DELETE，dead 走 clear", async () => {
  const calls: Array<{ url: string; method: string }> = [];
  const fetchImpl = (async (url: unknown, init?: RequestInit) => {
    calls.push({ url: String(url), method: String(init?.method ?? "GET") });
    return {
      ok: true,
      status: 200,
      headers: { get: () => null },
      json: async () => ({}),
      text: async () => "",
    };
  }) as unknown as FetchLike;
  const http = new KeelHttp("", fetchImpl);
  expect(await http.boardScheduleCancel("live-1", { status: "pending" })).toBeNull();
  expect(calls.at(-1)?.method).toBe("DELETE");
  expect(calls.at(-1)?.url).toContain("/v1/board/schedules/live-1");
  expect(await http.boardScheduleCancel("dead-1", { status: "dead" })).toBeNull();
  expect(calls.at(-1)?.method).toBe("POST");
  expect(calls.at(-1)?.url).toContain("/v1/board/schedules/dead-1/clear");
});

test("board HTTP：新建任务只在 claim 时携带 lease（issue #187）", async () => {
  const bodies: string[] = [];
  const fetchImpl = (async (_url: unknown, init?: RequestInit) => {
    bodies.push(String(init?.body ?? ""));
    return {
      ok: true,
      status: 201,
      headers: { get: () => null },
      json: async () => ({
        task: {
          id: "1",
          channel: "work",
          text: "测试",
          createdAt: new Date().toISOString(),
          task: { state: "ready", owner: "account:1", by: "account:1", needs: [], epoch: 1 },
        },
      }),
      text: async () => "",
    };
  }) as unknown as FetchLike;
  const http = new KeelHttp("", fetchImpl);

  // The sheet always has a default 900s lease; an unchecked claim must not
  // send it, or the board answers 400 "lease: `lease` goes with `claim`".
  await http.boardCreateTask({ channel: "work", text: "普通任务", claim: false, lease: 900 });
  const ordinary = JSON.parse(bodies.at(-1)!) as Record<string, unknown>;
  expect(ordinary.lease).toBeUndefined();
  expect(ordinary.claim).toBeUndefined();

  await http.boardCreateTask({ channel: "work", text: "认领任务", claim: true, lease: 30 });
  const claimed = JSON.parse(bodies.at(-1)!) as Record<string, unknown>;
  expect(claimed.claim).toBe(true);
  expect(claimed.lease).toBe(30);
});

test("board：claim token 是 32 字节 base64url（43 字符），与服务器校验一致 (issue #747)", async () => {
  // The board's protocol validator refuses anything but a 32-byte base64url
  // token ("token: a claim token is 32 bytes in base64url: 43 characters");
  // the old generator emitted 32 chars of per-byte modulo alphabet, so every
  // claim / create-with-claim answered 400 on a real server.
  class Recording extends FixtureBoard {
    tokens: string[] = [];
    override async boardCreateTask(input: Parameters<FixtureBoard["boardCreateTask"]>[0]) {
      if (input.token) this.tokens.push(input.token);
      return await super.boardCreateTask(input);
    }
    override async boardClaim(id: string, input: { lease?: number; token?: string }) {
      if (input.token) this.tokens.push(input.token);
      return await super.boardClaim(id, input);
    }
  }
  const transport = new Recording();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    const id = await boardStore.createTask({ channel: "work", text: "认领创建", claim: true, lease: 900 });
    expect(id).not.toBeNull();
    await boardStore.release(id!);
    // A plain claim from the card also carries a freshly generated token.
    await boardStore.claim("809");
    expect(transport.tokens.length).toBeGreaterThanOrEqual(2);
    for (const token of transport.tokens) {
      expect(token).toMatch(/^[A-Za-z0-9_-]{43}$/);
      // Decoding the base64url unpadded string yields exactly 32 bytes.
      const padded = token.replace(/-/g, "+").replace(/_/g, "/");
      const binary = globalThis.atob(padded + "=");
      expect(binary.length).toBe(32);
    }
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board：sync_disabled 是配置态，不是任务不存在 (issue #187)", () => {
  const failure = boardFailureOf(
    new KeelApiError(404, "the board sync is disabled for this tenant", [], undefined, "sync_disabled"),
  );
  expect(failure.kind).toBe("sync_disabled");
  expect(boardFailureCopy(failure).title).toBe("同步未启用");
});

test("board store：同步关闭时进入 disabled 面，不显示重试错误页 (issue #187)", async () => {
  class SyncOff extends FixtureBoard {
    override async boardSyncEntries(): Promise<never> {
      throw new KeelApiError(404, "the board sync is disabled for this tenant", [], undefined, "sync_disabled");
    }
  }
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new SyncOff());
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.loadSync();
    expect(boardStore.syncPhase()).toBe("disabled");
    expect(boardStore.syncError()?.kind).toBe("sync_disabled");
    expect(boardStore.sync()).toBeNull();
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：status 读仍可用时用 syncEnabled=false 进入 disabled，不再读 entries (issue #197)", async () => {
  class StatusOff extends FixtureBoard {
    reads = 0;
    override async boardSyncStatus() {
      return {
        keys: [],
        outbox: { pending: 0, leased: 0, done: 0, dead: 0 },
        syncEnabled: false,
      };
    }
    override async boardSyncEntries(): Promise<never> {
      this.reads += 1;
      throw new Error("entries must not be read while the status says sync is off");
    }
  }
  const fixture = new StatusOff();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(fixture);
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.loadSync();
    expect(boardStore.syncPhase()).toBe("disabled");
    expect(boardStore.syncError()).toBeNull();
    expect(boardStore.sync()).toBeNull();
    expect(fixture.reads).toBe(0);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：频道管理加载、切换、改名、归档与所有者 (issue #187)", async () => {
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new FixtureBoard());
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.loadChannelAdmin();
    expect(boardStore.channelAdminPhase()).toBe("ready");
    expect(boardStore.channelAdmin().some((channel) => channel.path === "work")).toBe(true);
    expect(boardStore.canManageChannels()).toBe(true);

    // Slice B2: the data layer owns state + read + stream only. The address is
    // written by the board runtime's query notification (`runtime.test.ts`
    // pins the guarded app URL write), so the app's route search is untouched
    // here and an embedded view never writes the host's route.
    const routeBefore = store.routeSearch();
    await boardStore.setActiveChannel("work/production");
    expect(boardStore.activeChannel()).toBe("work/production");
    expect(boardStore.query().channel).toBe("work/production");
    expect(store.routeSearch()).toBe(routeBefore);

    expect(await boardStore.updateChannel({ path: "work", displayName: "工作台" })).toBe(true);
    expect(boardStore.channelLabel("work")).toBe("工作台");
    expect(await boardStore.updateChannel({ path: "work", archived: true })).toBe(true);
    expect(boardStore.channelAdmin().find((channel) => channel.path === "work")?.archived).toBe(true);
    // Archived channels are not a new choice anywhere (filter bar, new task,
    // automation), but an already-addressed path stays readable (review P2).
    expect(boardStore.channelChoices().some((channel) => channel.path === "work")).toBe(false);
    expect(boardStore.channelChoices("work").some((channel) => channel.path === "work")).toBe(true);
    expect(await boardStore.updateChannel({ path: "work", archived: false })).toBe(true);
    expect(boardStore.channelChoices().some((channel) => channel.path === "work")).toBe(true);

    // Add an account that is not already an owner and prove the count grows
    // (review P2.4: the old test always re-added the existing owner).
    const before = boardStore.channelAdmin().find((channel) => channel.path === "work");
    const existing = new Set((before?.owners ?? []).map((owner) => owner.accountId));
    const candidate = boardStore
      .actors()
      .map((actor) => actor.id.replace(/^account:/, "").split("+")[0])
      .find((id) => id && !existing.has(id));
    expect(candidate).toBeDefined();
    expect(await boardStore.updateChannelOwner("work", candidate!, "add")).toBe(true);
    const after = boardStore.channelAdmin().find((channel) => channel.path === "work");
    expect(after?.owners.length).toBe(existing.size + 1);
    expect(await boardStore.updateChannelOwner("work", candidate!, "remove")).toBe(true);
    expect(boardStore.channelAdmin().find((channel) => channel.path === "work")?.owners.length).toBe(existing.size);

    // Archiving the active channel clears the queue filter in state only; the
    // address write belongs to the runtime's query notification (slice B2).
    await boardStore.setActiveChannel("work");
    expect(await boardStore.updateChannel({ path: "work", archived: true })).toBe(true);
    expect(boardStore.activeChannel()).toBe("");
    expect(store.routeSearch()).toBe(routeBefore);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：子频道继承父频道所有者并标记 inheritedFrom (issue #203)", async () => {
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new FixtureBoard());
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.loadChannelAdmin();
    const inherited = boardStore.channelAdmin().find((channel) => channel.path === "work/production");
    expect(inherited?.owners.length).toBe(1);
    expect(inherited?.owners[0].inheritedFrom).toBe("work");
    expect(inherited?.owners[0].canRemove).toBe(false);

    // A direct grant on the child sits next to the inherited row.
    const ownerIds = new Set((inherited?.owners ?? []).map((owner) => owner.accountId));
    const candidate = boardStore
      .actors()
      .map((actor) => actor.id.replace(/^account:/, "").split("+")[0])
      .find((id) => id && !ownerIds.has(id));
    expect(candidate).toBeDefined();
    expect(await boardStore.updateChannelOwner("work/production", candidate!, "add")).toBe(true);
    const withDirect = boardStore.channelAdmin().find((channel) => channel.path === "work/production");
    expect(withDirect?.owners.length).toBe(2);
    const direct = withDirect?.owners.find((owner) => owner.accountId === candidate);
    expect(direct?.inheritedFrom).toBeUndefined();
    expect(direct?.canRemove).toBe(true);
    const inheritedRow = withDirect?.owners.find((owner) => owner.accountId === inherited?.owners[0].accountId);
    expect(inheritedRow?.inheritedFrom).toBe("work");
    expect(inheritedRow?.canRemove).toBe(false);

    // Removing the direct child grant leaves the inherited owner and its label.
    expect(await boardStore.updateChannelOwner("work/production", candidate!, "remove")).toBe(true);
    const after = boardStore.channelAdmin().find((channel) => channel.path === "work/production");
    expect(after?.owners.length).toBe(1);
    expect(after?.owners[0].accountId).toBe(inherited?.owners[0].accountId);
    expect(after?.owners[0].inheritedFrom).toBe("work");

    // P2.1: a direct grant duplicated by the inherited grant is removable.
    const inheritedAccount = inherited?.owners[0].accountId;
    expect(inheritedAccount).toBeDefined();
    expect(await boardStore.updateChannelOwner("work/production", inheritedAccount!, "add")).toBe(true);
    const duplicate = boardStore
      .channelAdmin()
      .find((channel) => channel.path === "work/production")
      ?.owners.find((owner) => owner.accountId === inheritedAccount);
    expect(duplicate?.canRemove).toBe(true);
    expect(await boardStore.updateChannelOwner("work/production", inheritedAccount!, "remove")).toBe(true);
    const final = boardStore.channelAdmin().find((channel) => channel.path === "work/production");
    expect(final?.owners.length).toBe(1);
    expect(final?.owners[0].inheritedFrom).toBe("work");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board wire：频道所有者 inheritedFrom 与群组行透传 (issue #203)", () => {
  const view = parseChannelAdminView({
    path: "frontdesk/night",
    lastIndex: 900,
    messages: 0,
    threads: 0,
    archived: false,
    owners: [
      {
        subjectType: "account",
        subjectId: "account:direct",
        accountId: "account:direct",
        displayName: "Direct",
        canRemove: true,
      },
      {
        subjectType: "account",
        subjectId: "account:parent",
        accountId: "account:parent",
        displayName: "Parent",
        inheritedFrom: "frontdesk",
        canRemove: false,
      },
      {
        subjectType: "group",
        subjectId: "group:tenant-admin",
        displayName: "tenant-admin",
        canRemove: false,
      },
    ],
  });
  expect(view?.owners[0].inheritedFrom).toBeUndefined();
  expect(view?.owners[0].canRemove).toBe(true);
  expect(view?.owners[1].inheritedFrom).toBe("frontdesk");
  expect(view?.owners[2].subjectType).toBe("group");
  expect(view?.owners[2].subjectId).toBe("group:tenant-admin");
  expect(view?.owners[2].accountId).toBeUndefined();
  expect(view?.owners[2].canRemove).toBe(false);
});

test("board store：自动化创建监视器与定时任务 (issue #187)", async () => {
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new FixtureBoard());
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.loadAutomation();
    expect(await boardStore.createWatcher({ channel: "work", text: "收到新任务", types: ["message.posted"] })).toBe(true);
    expect(boardStore.automation()?.watchers.length ?? 0).toBeGreaterThan(0);
    expect(await boardStore.createSchedule({ channel: "work", text: "每天提醒", everySeconds: 86400 })).toBe(true);
    expect(boardStore.automation()?.schedules.some((schedule) => schedule.channel === "work")).toBe(true);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：/me 缺失时身份未知但队列仍可用", async () => {
  class NoMe extends FixtureBoard {
    override async boardMe(): Promise<never> {
      throw new KeelApiError(404, "not found", [], undefined, "not_found", {}, "req-me-1");
    }
  }
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new NoMe());
  boardStore.reset();
  try {
    await boardStore.open();
    expect(boardStore.phase()).toBe("ready");
    expect(boardStore.me()).toBeNull();
    expect(boardStore.meLoaded()).toBe(false);
    expect(boardStore.meFailure()?.status).toBe(404);
    expect(boardStore.queueIds()).toContain("812");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：新建任务携带 needs/指派/即时认领与租约", async () => {
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new FixtureBoard());
  boardStore.reset();
  try {
    await boardStore.open();
    const id = await boardStore.createTask({
      channel: "work",
      text: "带前置与认领的新任务",
      needs: ["806"],
      for: null,
      claim: true,
      lease: 30,
    });
    expect(id).not.toBeNull();
    const task = boardStore.cache().tasks[id!]!;
    expect(task.needs).toEqual(["806"]);
    expect(task.state).toBe("claimed");
    expect(boardStore.heldByThisTab(id!)).toBe(true);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：写失败时若实时事件已推进状态，回滚不覆盖新视图", async () => {
  class Racy extends FixtureBoard {
    release: (() => void) | null = null;
    override async boardComplete(): Promise<never> {
      await new Promise<void>((resolve) => {
        this.release = resolve;
      });
      throw new KeelApiError(409, "claim lost", [], undefined, "claim_lost");
    }
  }
  const transport = new Racy();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    await boardStore.claim("809");
    const pending = boardStore.complete("809", "not written");
    await waitFor(() => transport.release !== null, "write in flight");
    // A live event moves #809 to blocked while the write is still pending.
    boardStore.applyFrameForTest({
      id: "900",
      event: {
        cursor: "900",
        type: "task.blocked",
        createdAt: "2026-11-27T10:00:00.000Z",
        payload: {},
        message: {
          id: "809",
          channel: "work",
          text: "补齐退款审计日志",
          createdAt: "2026-11-27T09:00:00.000Z",
          labels: {},
          task: { state: "blocked", owner: "a", by: "a", needs: [], epoch: 1, blocked: { reason: "newer" }, moves: [] },
        },
      },
    });
    transport.release?.();
    expect(await pending).toBe(false);
    expect(boardStore.cache().tasks["809"]?.state).toBe("blocked");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：schedule 取消按状态走 DELETE/clear，dead 行走 clear 并移除行", async () => {
  const calls: Array<{ id: string; status?: string }> = [];
  class Recorder extends FixtureBoard {
    override async boardScheduleCancel(id: string, opts: { reason?: string; status?: string } = {}) {
      calls.push({ id, status: opts.status });
      return await super.boardScheduleCancel(id, opts);
    }
  }
  setEffectivePermissions({ "board.read": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new Recorder());
  boardStore.reset();
  try {
    await boardStore.loadAutomation();
    expect(boardStore.automation()?.schedules.some((schedule) => schedule.id === "stuck-reminder")).toBe(true);
    expect(boardStore.automation()?.schedules.find((schedule) => schedule.id === "stuck-reminder")?.status).toBe("dead");
    await boardStore.cancelSchedule("stuck-reminder");
    expect(calls.at(-1)).toEqual({ id: "stuck-reminder", status: "dead" });
    expect(boardStore.automation()?.schedules.some((schedule) => schedule.id === "stuck-reminder")).toBe(false);
    await boardStore.cancelSchedule("morning-queue");
    expect(calls.at(-1)).toEqual({ id: "morning-queue", status: "pending" });
    expect(boardStore.automation()?.schedules.some((schedule) => schedule.id === "morning-queue")).toBe(false);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：离开/回到任务面只回收并重连 SSE，不重建缓存", async () => {
  class StreamCount extends FixtureBoard {
    starts = 0;
    override boardStream(opts: Parameters<FixtureBoard["boardStream"]>[0]) {
      this.starts += 1;
      opts.onState("live", 0);
      return () => opts.onState("closed", 0);
    }
  }
  const transport = new StreamCount();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    expect(transport.starts).toBe(1);
    const ids = [...boardStore.queueIds()];
    boardStore.stopLive();
    expect(boardStore.liveStatus()).toBe("closed");
    boardStore.resumeLive();
    expect(transport.starts).toBe(2);
    expect(boardStore.queueIds()).toEqual(ids);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：断线不轮询；手动重连从最后 cursor 重开并只追赶一次", async () => {
  class Reconnectable extends FixtureBoard {
    reads = 0;
    streams: Array<Parameters<FixtureBoard["boardStream"]>[0]> = [];
    override async boardTasks(query: Parameters<FixtureBoard["boardTasks"]>[0]) {
      this.reads += 1;
      return await super.boardTasks(query);
    }
    override boardStream(opts: Parameters<FixtureBoard["boardStream"]>[0]) {
      this.streams.push(opts);
      opts.onState("live", 0);
      return () => opts.onState("closed", 0);
    }
  }
  const transport = new Reconnectable();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    expect(transport.reads).toBe(1);
    const ids = [...boardStore.queueIds()];
    boardStore.liveCursor.set("41");
    transport.streams[0].onState("reconnecting", 1);
    expect(boardStore.liveStatus()).toBe("reconnecting");
    // No hidden timer may re-read the list while the stream is down. The
    // board store's only interval is the 1s lease clock; wait past it.
    await sleep(1200);
    expect(transport.reads).toBe(1);

    boardStore.reconnect();
    expect(transport.streams.length).toBe(2);
    expect(transport.streams[1].after).toBe("41");
    await waitFor(() => boardStore.liveStatus() === "live", "live after reconnect");
    // The catch-up read happens on live, under the same query, exactly once.
    await waitFor(() => transport.reads === 2, "one catch-up read");
    expect(boardStore.queueIds()).toEqual(ids);
    expect(new Set(boardStore.queueIds()).size).toBe(boardStore.queueIds().length);
    // The reconnected feed still advances the cursor for hidden events.
    transport.streams[1].onFrame({ id: "825", event: null });
    expect(boardStore.liveCursor()).toBe("825");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：恢复读到的旧分页 cursor 不回退 Last-Event-ID", async () => {
  class OlderPage extends FixtureBoard {
    override async boardTasks(query: Parameters<FixtureBoard["boardTasks"]>[0]) {
      const page = await super.boardTasks(query);
      return { ...page, cursor: "40" };
    }
  }
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new OlderPage());
  boardStore.reset();
  try {
    await boardStore.open();
    boardStore.liveCursor.set("50");
    await boardStore.refresh();
    expect(boardStore.liveCursor()).toBe("50");
    boardStore.liveCursor.set("");
    await boardStore.refresh();
    expect(boardStore.liveCursor()).toBe("40");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：重连页面不丢 replay 插入的新任务，也不丢已加载分页 (issue #185 P1/P2)", async () => {
  class OverflowReplay extends FixtureBoard {
    reads = 0;
    streams: Array<Parameters<FixtureBoard["boardStream"]>[0]> = [];
    override async boardTasks(query: Parameters<FixtureBoard["boardTasks"]>[0]) {
      this.reads += 1;
      const ids =
        query.after === "50"
          ? Array.from({ length: 10 }, (_, index) => String(51 + index))
          : Array.from({ length: 50 }, (_, index) => String(1 + index));
      const limit = query.limit ?? 50;
      return {
        tasks: ids.slice(0, limit).map((id) => ({ message: message(id), replies: 0 })),
        cursor: ids[ids.length - 1] ?? "0",
      };
    }
    override boardStream(opts: Parameters<FixtureBoard["boardStream"]>[0]) {
      this.streams.push(opts);
      if (this.streams.length === 1) {
        opts.onState("live", 0);
        return () => opts.onState("closed", 0);
      }
      if (this.streams.length === 2) {
        // The replay lands before the catch-up page response: the newest root
        // is not on page 1, so a page reset would make it invisible.
        opts.onFrame({
          id: "1005",
          event: {
            cursor: "1005",
            type: "message.created",
            createdAt: "2026-11-27T10:00:00.000Z",
            payload: {},
            message: message("999"),
          },
        });
        opts.onState("live", 0);
      }
      return () => opts.onState("closed", 0);
    }
  }
  const transport = new OverflowReplay();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    expect(boardStore.queueIds().length).toBe(50);
    expect(boardStore.hasMore()).toBe(true);
    await boardStore.loadMore();
    expect(boardStore.queueIds().length).toBe(60);
    boardStore.reconnect();
    await waitFor(() => transport.reads === 3, "catch-up page");
    await waitFor(() => boardStore.queueIds().includes("999"), "replay row kept");
    const ids = boardStore.queueIds();
    expect(ids.length).toBe(61);
    expect(new Set(ids).size).toBe(ids.length);
    expect(ids).toContain("60");
    expect(ids).toContain("999");
    expect(ids[ids.length - 1]).toBe("999");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：offline（401/403/404 形态）保持缓存，手动重连恢复", async () => {
  class OfflineFirst extends FixtureBoard {
    streams: Array<Parameters<FixtureBoard["boardStream"]>[0]> = [];
    override boardStream(opts: Parameters<FixtureBoard["boardStream"]>[0]) {
      this.streams.push(opts);
      opts.onState(this.streams.length === 1 ? "offline" : "live", this.streams.length === 1 ? 1 : 0);
      return () => opts.onState("closed", 0);
    }
  }
  const transport = new OfflineFirst();
  setEffectivePermissions({ "board.read": "tenant", "board.write": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(transport);
  boardStore.reset();
  try {
    await boardStore.open();
    expect(boardStore.liveStatus()).toBe("offline");
    const ids = [...boardStore.queueIds()];
    expect(ids.length).toBeGreaterThan(0);
    boardStore.reconnect();
    expect(transport.streams.length).toBe(2);
    await waitFor(() => boardStore.liveStatus() === "live", "offline reconnect");
    expect(boardStore.queueIds()).toEqual(ids);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board：uint64 ref 比较与插入不使用 Number 精度", () => {
  const high = "9007199254740993";
  const low = "9007199254740992";
  expect(compareBoardRef(high, low)).toBe(1);
  expect(compareBoardRef(low, high)).toBe(-1);
  expect(compareBoardRef("18446744073709551615", high)).toBe(1);
  expect(insertQueueId([high], low)).toEqual([low, high]);
});

test("board store：无 board.manage 时 sync/automation 直接给权限面，不发请求", async () => {
  let calls = 0;
  const fixture = new FixtureBoard();
  const original = fixture.boardSyncEntries.bind(fixture);
  fixture.boardSyncEntries = async () => {
    calls += 1;
    return await original();
  };
  setEffectivePermissions({ "board.read": "tenant" }, false);
  store.setBoardTransport(fixture);
  boardStore.reset();
  try {
    await boardStore.loadSync();
    expect(boardStore.syncPhase()).toBe("permission");
    expect(calls).toBe(0);
    await boardStore.loadAutomation();
    expect(boardStore.automationPhase()).toBe("permission");
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
    setEffectivePermissions({}, false);
  }
});

test("board store：watcher 开关失败时回滚到原值", async () => {
  class ReadOnlyAutomation extends FixtureBoard {
    override async boardWatcherEnable(): Promise<never> {
      throw new KeelApiError(409, "switched by someone else", [], undefined, "conflict");
    }
  }
  setEffectivePermissions({ "board.read": "tenant", "board.manage": "tenant" }, false);
  store.setBoardTransport(new ReadOnlyAutomation());
  boardStore.reset();
  try {
    await boardStore.loadAutomation();
    const start = boardStore.automation()?.watchers.find((watcher) => watcher.id === "triage-inbox")?.enabled;
    expect(start).toBe(true);
    const ok = await boardStore.setWatcherEnabled("triage-inbox", false);
    expect(ok).toBe(false);
    expect(boardStore.automation()?.watchers.find((watcher) => watcher.id === "triage-inbox")?.enabled).toBe(true);
  } finally {
    boardStore.reset();
    store.setBoardTransport(null);
  }
});

test("board store：新建任务频道默认取活跃频道，而不是上次的残留值 (issue #187 residual P2)", () => {
  const channel = (path: string, archived = false): BoardChannelView => ({
    path,
    lastIndex: 0,
    messages: 0,
    threads: 0,
    archived,
  });
  // channelChoices() excludes archived rows, so an archived tmp2 is absent.
  const choices = [channel("work"), channel("work/production"), channel("tmp3")];
  // The active channel wins; a previous sheet's value is not an input here.
  expect(normalizeNewTaskChannel("work/production", choices)).toBe("work/production");
  expect(normalizeNewTaskChannel("work", choices)).toBe("work");
  // 全部频道 (empty active) falls back to the first selectable channel.
  expect(normalizeNewTaskChannel("", choices)).toBe("work");
  // An archived/absent active channel also falls back to the first channel.
  expect(normalizeNewTaskChannel("tmp2", choices)).toBe("work");
  expect(normalizeNewTaskChannel("", [])).toBe("");
  // The explicit path just created is the one exception, kept when present.
  expect(normalizeNewTaskChannel("work", choices, "tmp3")).toBe("tmp3");
  // Submit gate: archived/absent and empty are not submittable; a live path is.
  expect(newTaskChannelSelectable("tmp2", choices)).toBe(false);
  expect(newTaskChannelSelectable("", choices)).toBe(false);
  expect(newTaskChannelSelectable("work", choices)).toBe(true);
});

test("board actor avatar：存储图片走 /v1/files/<id>，外部绝对 URL 原样，其余回退字母 (issue #325)", () => {
  const fileId = "11111111-1111-4111-8111-111111111111";
  // A Bot's stored image projects as the platform blob route.
  expect(boardActorAvatarFileId(`/v1/files/${fileId}`)).toBe(fileId);
  expect(boardActorAvatarFileId(`https://keel.example/v1/files/${fileId}`)).toBe(fileId);
  expect(boardActorAvatarUrl(`/v1/files/${fileId}`)).toBe("");
  // A synced platform's avatar is an absolute URL, rendered as-is.
  expect(boardActorAvatarUrl("https://avatars.githubusercontent.com/u/1?size=64")).toBe(
    "https://avatars.githubusercontent.com/u/1?size=64",
  );
  expect(boardActorAvatarFileId("https://avatars.githubusercontent.com/u/1?size=64")).toBe("");
  // Legacy/absent values keep the letter fallback: no reference, no image.
  for (const legacy of ["", " ", "铖", "🚀", "/avatars/team.png", "data:image/svg+xml,%3Csvg/%3E"]) {
    expect(boardActorAvatarFileId(legacy)).toBe("");
    expect(boardActorAvatarUrl(legacy)).toBe("");
  }
});
