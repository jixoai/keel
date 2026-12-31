// The board's client state — keel-board-v1 task 14.1/14.2/14.3.
//
// One normalized cache (channels, messages, threads, tasks, actors, labels,
// needs, claims) fed by three reads: the task list, a thread read, and the SSE
// feed. The server's projection is the only task truth; this module never
// folds the event log. Its jobs are:
//
//   - merge server views by id, de-duplicating the feed by cursor;
//   - reconnect with Last-Event-ID and refetch the open page/thread;
//   - hold the claim token in memory only (never localStorage);
//   - run one write at a time per task, with an optimistic face and rollback;
//   - expose sync/watcher/schedule reads with their five states.
//
// The UI imports this module; the store owns the transport seam
// (`store.boardApi()`), and a harness answers it in memory.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import type {
  BoardActorView,
  BoardApi,
  BoardCache,
  BoardChannelAdminView,
  BoardChannelView,
  BoardClaimView,
  BoardEventView,
  BoardLiveStatus,
  BoardMeView,
  BoardMessageView,
  BoardScheduleView,
  BoardSyncCredentialView,
  BoardSyncEntryView,
  BoardSyncFailure,
  BoardSyncInboxItem,
  BoardSyncStatusView,
  BoardTaskClaim,
  BoardTaskQuery,
  BoardTaskView,
  BoardThreadView,
  BoardWatcherDelivery,
  BoardWatcherDeliveryDepth,
  BoardWatcherView,
} from "./board-wire";
import {
  compareBoardRef,
  emptyBoardCache,
  mergeActors,
  mergeChannels,
  mergeMessage,
  mergeTask,
  mergeThread,
  parseMessage,
  parseTasksPage,
  parseThreadView,
  taskQueryParams,
} from "./board-wire";
export { compareBoardRef } from "./board-wire";
import { fileIdFromUrl } from "./attachments";
import { KeelApiError, localizedServerMessage } from "./http";
import { can } from "./permissions";
import { projectTaskMatches } from "./project-board";
import { store } from "./store";

// ---- vocabulary -----------------------------------------------------------

export type BoardStateTab =
  | "open"
  | "waiting"
  | "ready"
  | "claimed"
  | "blocked"
  | "completed"
  | "failed"
  | "canceled"
  | "all";

/** Every state token the queue accepts (DESIGN §4.1.3). The five primary tabs
 * are below; the four working states are the sub-chips that only appear while
 * `open` is selected. Kept as the complete list because the URL, the keyboard
 * bindings and `matchesBoardQuery` all speak this vocabulary. */
export const BOARD_STATE_TABS: BoardStateTab[] = [
  "open",
  "waiting",
  "ready",
  "claimed",
  "blocked",
  "completed",
  "failed",
  "canceled",
  "all",
];

/** The five primary state tabs (DESIGN §4.1.3): 打开 / 完成 / 失败 / 已取消 / 全部.
 * The open states share the `open` tab and are narrowed by a sub-chip. */
export const BOARD_PRIMARY_STATE_TABS: BoardStateTab[] = ["open", "completed", "failed", "canceled", "all"];

/** The sub-chips shown while the `open` tab is selected: 全部打开 / 等待依赖 /
 * 可认领 / 已认领 / 待回复. `open` means "all open states"; the other four are
 * the concrete working states. The URL stays the single `state` value, so old
 * deep links (`?state=claimed`) keep selecting the open tab + claimed chip. */
export const BOARD_OPEN_SUB_TABS: BoardStateTab[] = ["open", "waiting", "ready", "claimed", "blocked"];

/** The primary tab a state belongs to: any working state sits under `open`. */
export const boardPrimaryStateOf = (state: BoardStateTab): BoardStateTab =>
  state === "waiting" || state === "ready" || state === "claimed" || state === "blocked" ? "open" : state;

/** The selected sub-chip while the open tab is shown. `open` maps to the
 * "all open" chip, a concrete state maps to itself. */
export const boardOpenSubStateOf = (state: BoardStateTab): BoardStateTab =>
  boardPrimaryStateOf(state) === "open" ? state : "open";

/** The primary tabs' labels are locale keys: the queue reads them through `t`
 * so a locale switch re-renders every tab. */
export const boardStateTabLabel = (state: BoardStateTab): string => t(`board.state.${state}`);

/** Sub-chip labels differ only for the "all open" chip (`open`); the other
 * four reuse the state words. */
export const boardStateSubLabel = (state: BoardStateTab): string =>
  state === "open" ? t("board.state.openAll") : boardStateTabLabel(state);

/** The seven states plus the queue's two synthetic tabs. An unknown token is
 * printed verbatim instead of being folded into a safe-sounding label. */
const BOARD_STATE_LABEL: Record<string, string> = {
  waiting: "board.state.waiting",
  ready: "board.state.ready",
  claimed: "board.state.claimed",
  blocked: "board.state.blocked",
  completed: "board.state.completed",
  failed: "board.state.failed",
  canceled: "board.state.canceled",
};

export const boardStateLabel = (state: string | undefined): string => {
  if (!state) return t("board.state.unknown");
  const key = BOARD_STATE_LABEL[state];
  return key ? t(key as Parameters<typeof t>[0]) : state;
};

export type BoardTone = "default" | "secondary" | "warning" | "info" | "success" | "destructive" | "outline";

/** DESIGN §3.3's state table: ready is the solid primary badge, claimed is
 * info (never success — green belongs to completed), blocked is warning. */
export const boardStateTone = (state: string | undefined): BoardTone => {
  switch (state) {
    case "ready":
      return "default";
    case "claimed":
      return "info";
    case "blocked":
      return "warning";
    case "waiting":
      return "outline";
    case "completed":
      return "success";
    case "failed":
      return "destructive";
    case "canceled":
      return "secondary";
    default:
      return "secondary";
  }
};

/** Every state also has a glyph: colour is never the only channel. The pair
 * is part of the design contract (DESIGN §3.3), so `board.test.ts` pins it. */
export const boardStateIcon = (
  state: string | undefined,
): "clock" | "check" | "alert" | "inbox" | "play" | "message" | "x" => {
  switch (state) {
    case "ready":
      return "inbox";
    case "claimed":
      return "play";
    case "blocked":
      return "message";
    case "waiting":
      return "clock";
    case "completed":
      return "check";
    case "failed":
      return "alert";
    case "canceled":
      return "x";
    default:
      return "clock";
  }
};

/** The effective state: a claim whose lease lapsed reads as ready, because the
 * next claim may take it. This is presentation only; writes are still fenced
 * by the server. */
export function effectiveTaskState(task: BoardTaskView, now: number): string {
  if (task.state === "claimed" && task.claim) {
    const until = Date.parse(task.claim.until);
    if (Number.isFinite(until) && until <= now) return "ready";
  }
  return task.state;
}

export const terminalState = (state: string): boolean => state === "completed" || state === "failed" || state === "canceled";

const OPEN_STATES = new Set(["waiting", "ready", "claimed", "blocked"]);

/** Is this task open (one of the four working states, including a lapsed
 * claim)? */
export const openTask = (task: BoardTaskView, now: number): boolean => OPEN_STATES.has(effectiveTaskState(task, now));

// ---- the query ------------------------------------------------------------

/** The filter bar's state. The URL (web) and the TUI both write this object;
 * there is no second source. */
export interface BoardQuery {
  state: BoardStateTab;
  channel: string;
  labelKey: string;
  labelValue: string;
  owner: string;
  /** "all" (no filter), "pool" (no assignee), or an actor id. */
  for: string;
  archived: boolean;
  /** The Project filter's id (change keel-project-board-embedding). Board has
   * no project column: the rows are narrowed client-side to this Project's Bot
   * actors. The URL carries it so a task thread keeps the filter. */
  project: string;
}

export const defaultBoardQuery = (): BoardQuery => ({
  state: "open",
  channel: "",
  labelKey: "",
  labelValue: "",
  owner: "",
  for: "all",
  archived: false,
  project: "",
});

export function queryToTaskQuery(query: BoardQuery, after?: string, limit?: number): BoardTaskQuery {
  // board v0.1.1 has no `archived` query parameter. Archived tasks are the
  // server-maintained `board.archived=true` label, so the server filters and
  // paginates them natively; the client still checks task.archived as well.
  const labels: Array<{ key: string; value?: string }> = [];
  if (query.labelKey) {
    labels.push({ key: query.labelKey, ...(query.labelValue ? { value: query.labelValue } : {}) });
  }
  if (query.archived) labels.push({ key: "board.archived", value: "true" });
  return {
    state: query.state,
    ...(query.channel ? { channel: query.channel } : {}),
    ...(labels.length ? { labels } : {}),
    ...(query.owner ? { owner: query.owner } : {}),
    ...(query.for !== "all" && query.for !== "pool" ? { for: query.for } : {}),
    ...(after ? { after } : {}),
    ...(limit ? { limit } : {}),
  };
}

/** The board path's search, the web URL's form (`?state=ready&channel=work`). */
export function boardSearchOf(query: BoardQuery): string {
  const params: string[] = [];
  if (query.state !== "open") params.push(`state=${encodeURIComponent(query.state)}`);
  if (query.channel) params.push(`channel=${encodeURIComponent(query.channel)}`);
  if (query.labelKey) {
    params.push(`label=${encodeURIComponent(query.labelValue ? `${query.labelKey}=${query.labelValue}` : query.labelKey)}`);
  }
  if (query.owner) params.push(`owner=${encodeURIComponent(query.owner)}`);
  if (query.for !== "all") params.push(`for=${encodeURIComponent(query.for)}`);
  if (query.archived) params.push("archived=1");
  if (query.project) params.push(`project=${encodeURIComponent(query.project)}`);
  return params.join("&");
}

/** Parse a URL search (or the TUI's own string) into a query. Unknown values
 * stay out; the defaults are explicit. */
export function boardQueryFromSearch(search: string): BoardQuery {
  const query = defaultBoardQuery();
  const trimmed = search.startsWith("?") ? search.slice(1) : search;
  if (!trimmed) return query;
  for (const pair of trimmed.split("&")) {
    if (!pair) continue;
    const index = pair.indexOf("=");
    const rawKey = index >= 0 ? pair.slice(0, index) : pair;
    const rawValue = index >= 0 ? pair.slice(index + 1) : "";
    let key = rawKey;
    let value = rawValue;
    try {
      key = decodeURIComponent(rawKey);
    } catch {
      /* keep the raw key */
    }
    try {
      value = decodeURIComponent(rawValue);
    } catch {
      /* keep the raw value */
    }
    switch (key) {
      case "state":
        if ((BOARD_STATE_TABS as string[]).includes(value)) query.state = value as BoardStateTab;
        break;
      case "channel":
        query.channel = value;
        break;
      case "label": {
        const cut = value.indexOf("=");
        if (cut >= 0) {
          query.labelKey = value.slice(0, cut);
          query.labelValue = value.slice(cut + 1);
        } else {
          query.labelKey = value;
          query.labelValue = "";
        }
        break;
      }
      case "owner":
        query.owner = value;
        break;
      case "for":
        query.for = value || "all";
        break;
      case "archived":
        query.archived = value === "1" || value === "true";
        // Archived rows are terminal: the archive view is `state=all` unless
        // the URL names another state explicitly.
        if (query.archived && !trimmed.includes("state=")) query.state = "all";
        break;
      case "project":
        query.project = value;
        break;
      default:
        break;
    }
  }
  return query;
}

export const emptyQuery = (query: BoardQuery): boolean =>
  query.state === "open" &&
  !query.channel &&
  !query.labelKey &&
  !query.owner &&
  query.for === "all" &&
  !query.archived &&
  !query.project;

/** A human summary of the active filters (the empty state's copy and the
 * filter bar's badge). */
export function boardQuerySummary(
  query: BoardQuery,
  actorName?: (id: string) => string,
  projectName?: (id: string) => string,
): string {
  const parts: string[] = [];
  if (query.channel) parts.push(t("board.query.channel", { channel: query.channel }));
  if (query.labelKey) parts.push(t("board.query.label", { label: boardLabelFilterTitle(query.labelKey, query.labelValue) }));
  if (query.owner) parts.push(t("board.query.owner", { name: actorName ? actorName(query.owner) : query.owner }));
  if (query.for !== "all") {
    parts.push(query.for === "pool" ? t("board.query.pool") : t("board.query.assignee", { name: actorName ? actorName(query.for) : query.for }));
  }
  if (query.archived) parts.push(t("board.query.archived"));
  if (query.project) parts.push(t("board.query.project", { name: projectName ? projectName(query.project) : query.project }));
  return parts.join(" · ");
}

export const activeFilterCount = (query: BoardQuery): number =>
  (query.channel ? 1 : 0) +
  (query.labelKey ? 1 : 0) +
  (query.owner ? 1 : 0) +
  (query.for !== "all" ? 1 : 0) +
  (query.archived ? 1 : 0) +
  (query.project ? 1 : 0);

// ---- queue rows -----------------------------------------------------------

export interface BoardQueueRow {
  id: string;
  channel: string;
  message: BoardMessageView;
  task: BoardTaskView;
  state: string;
  labels: Record<string, string>;
  replies: number;
  last?: BoardMessageView;
}

/** The row a task root reads as. A root without a task is not a queue row. */
export function queueRowOf(cache: BoardCache, id: string): BoardQueueRow | undefined {
  const message = cache.messages[id];
  const task = cache.tasks[id];
  if (!message || !task) return undefined;
  const thread = cache.threads[id];
  return {
    id,
    channel: message.channel,
    message,
    task,
    state: task.state,
    labels: message.labels ?? {},
    replies: thread?.replyCount ?? thread?.replies.length ?? 0,
    ...(thread?.replies.length ? { last: thread.replies[thread.replies.length - 1] } : {}),
  };
}

const channelMatches = (candidate: string, filter: string): boolean =>
  candidate === filter || candidate.startsWith(filter.endsWith("/") ? filter : `${filter}/`);

/** Does a row belong to the current query? The server already filtered the
 * page; this keeps live events and client-only filters (pool, archive, the
 * Project Bots) honest. `projectActors` is the resolved actor set for
 * `query.project`; a filter without a resolved set matches nothing (fail
 * closed), never "all rows". */
export function matchesBoardQuery(
  cache: BoardCache,
  row: BoardQueueRow,
  query: BoardQuery,
  now: number,
  projectActors?: ReadonlySet<string>,
): boolean {
  const state = effectiveTaskState(row.task, now);
  if (query.state === "open") {
    if (!OPEN_STATES.has(state)) return false;
  } else if (query.state !== "all" && state !== query.state) {
    return false;
  }
  if (query.archived) {
    if (row.task.archived !== true) return false;
  } else if (row.task.archived === true) {
    return false;
  }
  if (query.channel && !channelMatches(row.channel, query.channel)) return false;
  if (query.labelKey) {
    const labels = { ...(row.labels ?? {}), ...(row.message.labels ?? {}) };
    if (labels[query.labelKey] !== query.labelValue) return false;
  }
  if (query.owner && row.task.owner !== query.owner && row.task.by !== query.owner) return false;
  if (query.for !== "all") {
    if (query.for === "pool") {
      if (row.task.for) return false;
    } else if (!row.task.for || row.task.for !== query.for) {
      return false;
    }
  }
  if (query.project && (!projectActors || !projectTaskMatches(row.task, projectActors))) return false;
  // A needs comparison is a server filter; a `needs` query is not exposed by
  // the filter bar.
  return true;
}

/** The visible queue in server order (oldest first; never re-sorted). */
export function visibleQueue(
  cache: BoardCache,
  ids: string[],
  query: BoardQuery,
  now: number,
  projectActors?: ReadonlySet<string>,
): BoardQueueRow[] {
  const rows: BoardQueueRow[] = [];
  for (const id of ids) {
    const row = queueRowOf(cache, id);
    if (!row) continue;
    if (!matchesBoardQuery(cache, row, query, now, projectActors)) continue;
    rows.push(row);
  }
  return rows;
}

/** Insert a live root in root-id order (the queue's fixed order). */
export function insertQueueId(ids: string[], id: string): string[] {
  if (ids.includes(id)) return ids;
  const next = [...ids];
  let at = next.length;
  for (let index = 0; index < next.length; index += 1) {
    if (compareBoardRef(next[index], id) > 0) {
      at = index;
      break;
    }
  }
  next.splice(at, 0, id);
  return next;
}

// ---- lease / needs / time -------------------------------------------------

export interface BoardLeaseFacts {
  expired: boolean;
  remainingSeconds: number;
  text: string;
  tone: "normal" | "warning" | "danger";
  /** 0..1 for a Progress bar; 0 when no claim. */
  fraction: number;
  /** `Held by this tab` / `yours, but not from this tab` / the holder. */
  holder: "this-tab" | "another-tab" | "someone" | "none";
}

const DEFAULT_LEASE_SECONDS = 900;

/** A claim's countdown, rebuilt from local time each second. The server's
 * `until` is the only deadline; a clock skew under ±2s is not compensated. */
export function boardLeaseFacts(
  task: BoardTaskView,
  now: number,
  opts: { hasToken?: boolean; mine?: boolean; leaseSeconds?: number } = {},
): BoardLeaseFacts {
  if (task.state !== "claimed" || !task.claim) {
    return { expired: false, remainingSeconds: 0, text: "", tone: "normal", fraction: 0, holder: "none" };
  }
  const until = Date.parse(task.claim.until);
  if (!Number.isFinite(until)) {
    return { expired: false, remainingSeconds: 0, text: t("board.lease.unknown"), tone: "warning", fraction: 0, holder: "someone" };
  }
  const remaining = Math.max(0, Math.round((until - now) / 1000));
  const total = Math.max(1, opts.leaseSeconds ?? DEFAULT_LEASE_SECONDS);
  const expired = remaining <= 0;
  const holder = opts.hasToken ? "this-tab" : opts.mine ? "another-tab" : "someone";
  const text = expired
    ? t("board.lease.expired")
    : remaining < 60
      ? t("board.lease.remainingSeconds", { seconds: remaining })
      : t("board.lease.remainingClock", { clock: `${Math.floor(remaining / 60)}:${String(remaining % 60).padStart(2, "0")}` });
  return {
    expired,
    remainingSeconds: remaining,
    text,
    tone: expired ? "danger" : remaining < 60 ? "warning" : "normal",
    fraction: Math.max(0, Math.min(1, remaining / total)),
    holder,
  };
}

/** The queue row's right-hand cell: a claimed task's countdown; an open task's
 * age; a finished task's finish time. */
export function boardDeadlineText(
  task: BoardTaskView,
  message: BoardMessageView | undefined,
  now: number,
  latest?: BoardMessageView,
): string {
  const state = effectiveTaskState(task, now);
  if (task.state === "claimed" && state === "ready") return t("board.lease.expired");
  if (state === "claimed") {
    const facts = boardLeaseFacts(task, now);
    return facts.expired ? t("board.lease.expired") : facts.text;
  }
  if (state === "waiting") {
    const created = message?.createdAt;
    const age = boardAgeText(created, now);
    return age ? (boardAgeJustNow(created, now) ? age : t("board.age.ago", { age })) : t("board.state.waiting");
  }
  if (state === "blocked") {
    return task.blocked?.kind === "awaiting_approval" ? t("board.deadline.awaitingApproval") : t("board.deadline.awaitingReply");
  }
  if (state === "completed") return t("board.deadline.completedAt", { time: boardTimeShort(latest?.createdAt ?? message?.createdAt) });
  if (state === "failed") return t("board.deadline.failedAt", { time: boardTimeShort(latest?.createdAt ?? message?.createdAt) });
  if (state === "canceled") return t("board.state.canceled");
  const created = message?.createdAt;
  const age = boardAgeText(created, now);
  return age ? (boardAgeJustNow(created, now) ? age : t("board.age.ago", { age })) : t("board.state.ready");
}

const two = (value: number): string => (value < 10 ? `0${value}` : String(value));

/** `14:02` — one clock language for every row. */
export function boardTimeShort(iso: string | undefined): string {
  if (!iso) return "—";
  const at = new Date(iso);
  if (!Number.isFinite(at.getTime())) return "—";
  return `${two(at.getHours())}:${two(at.getMinutes())}`;
}

/** `14:02:11` — used for live tails and health facts. */
export function boardClock(iso: string | number | undefined): string {
  if (iso === undefined) return "—";
  const at = typeof iso === "number" ? new Date(iso) : new Date(iso);
  if (!Number.isFinite(at.getTime())) return "—";
  return `${two(at.getHours())}:${two(at.getMinutes())}:${two(at.getSeconds())}`;
}

/** `11-28 09:00` — a scheduled future needs its date, not only a clock. */
export function boardDateTime(iso: string | number | undefined): string {
  if (iso === undefined) return "—";
  const at = typeof iso === "number" ? new Date(iso) : new Date(iso);
  if (!Number.isFinite(at.getTime())) return "—";
  return `${two(at.getMonth() + 1)}-${two(at.getDate())} ${two(at.getHours())}:${two(at.getMinutes())}`;
}

/** `3 小时前` (without the 前): 刚刚 / 12 分钟 / 3 小时 / 2 天. */
export function boardAgeText(iso: string | undefined, now: number): string {
  if (!iso) return "";
  const at = Date.parse(iso);
  if (!Number.isFinite(at)) return "";
  const seconds = Math.max(0, Math.round((now - at) / 1000));
  if (seconds < 60) return t("board.age.justNow");
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return t("board.age.minutes", { count: minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t("board.age.hours", { count: hours });
  const days = Math.floor(hours / 24);
  return t("board.age.days", { count: days });
}

/** The age's "just now" bucket, independent of its translated text. */
function boardAgeJustNow(iso: string | undefined, now: number): boolean {
  if (!iso) return false;
  const at = Date.parse(iso);
  if (!Number.isFinite(at)) return false;
  return Math.max(0, Math.round((now - at) / 1000)) < 60;
}

export interface BoardNeedFact {
  id: string;
  state: string;
  title: string;
  done: boolean;
}

/** The task's prerequisites with the state the cache currently holds. An
 * unknown prerequisite is `unknown`, never "done". */
export function boardNeedsFact(cache: BoardCache, task: BoardTaskView): BoardNeedFact[] {
  return task.needs.map((id) => {
    const message = cache.messages[id];
    const needed = cache.tasks[id];
    return {
      id,
      state: needed ? needed.state : "unknown",
      title: message?.text?.split("\n")[0] ?? `#${id}`,
      done: needed?.state === "completed",
    };
  });
}

export function boardNeedsText(cache: BoardCache, task: BoardTaskView): string {
  if (!task.needs.length) return t("board.needs.none");
  const facts = boardNeedsFact(cache, task);
  const done = facts.filter((fact) => fact.done).length;
  const failed = facts.some((fact) => fact.state === "failed" || fact.state === "canceled");
  return failed
    ? t("board.needs.failed", { done, total: facts.length })
    : t("board.needs.progress", { done, total: facts.length });
}

// ---- actors / labels ------------------------------------------------------

export function boardActorName(cache: BoardCache, id: string | null | undefined): string {
  if (!id) return t("board.actor.pool");
  const actor = cache.actors[id];
  if (actor) return actor.name || actor.handle || actor.id;
  return id;
}

/** `@handle` for an actor that has one; an id that names nobody stays raw. */
export function boardActorHandle(cache: BoardCache, id: string | null | undefined): string {
  if (!id) return t("board.actor.pool");
  const actor = cache.actors[id];
  return actor?.handle ? `@${actor.handle}` : boardActorName(cache, id);
}

/** The stored-image file id an actor's `avatar` names, or "". The board
 * projects a Bot's stored image as the platform blob route
 * (`/v1/files/<id>`), the same shape attachments use; `StoredIcon` turns the
 * id into an absolute, ticketed URL for this launch. A legacy text avatar (a
 * glyph) or a synced platform's own URL has no file id here. */
export function boardActorAvatarFileId(avatar: string | null | undefined): string {
  return fileIdFromUrl((avatar ?? "").trim());
}

/** An absolute image URL an actor carries (a synced platform's avatar). The
 * board's external actor documents keep the platform's own https URL; it is
 * rendered as-is, never re-resolved through this deployment's blob route. */
export function boardActorAvatarUrl(avatar: string | null | undefined): string {
  const value = (avatar ?? "").trim();
  return /^https?:\/\/[^\s]+$/i.test(value) ? value : "";
}

export interface BoardLabelFacet {
  key: string;
  values: string[];
}

/** The filter bar's label facets, excluding the reserved `board.*` namespace. */
export function boardLabelFacets(cache: BoardCache): BoardLabelFacet[] {
  return Object.entries(cache.labels)
    .filter(([key]) => !key.startsWith("board."))
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([key, values]) => ({ key, values: [...values] }));
}

/** The task's visible labels: `board.*` labels are system-maintained and are
 * shown separately, never offered as editable content. */
export function boardTaskLabels(task: BoardTaskView, message: BoardMessageView | undefined): {
  system: Record<string, string>;
  user: Record<string, string>;
} {
  const labels = message?.labels ?? {};
  const system: Record<string, string> = {};
  const user: Record<string, string> = {};
  for (const [key, value] of Object.entries(labels)) {
    if (key.startsWith("board.")) system[key] = value;
    else user[key] = value;
  }
  void task;
  return { system, user };
}

// ---- label presentation ---------------------------------------------------

const boardHumanize = (value: string): string => value.replace(/[_-]+/g, " ").trim();

const BOARD_LABEL_KEY_NAMES: Record<string, string> = {
  priority: "board.label.key.priority",
  team: "board.label.key.team",
  source: "board.label.key.source",
  ticket: "board.label.key.ticket",
  channel: "board.label.key.channel",
  owner: "board.label.key.owner",
  for: "board.label.key.assignee",
};

const BOARD_PRIORITY_LABELS: Record<string, string> = {
  urgent: "board.label.priority.urgent",
  high: "board.label.priority.high",
  medium: "board.label.priority.medium",
  normal: "board.label.priority.normal",
  low: "board.label.priority.low",
};

const BOARD_TEAM_LABELS: Record<string, string> = {
  payments: "board.label.team.payments",
  growth: "board.label.team.growth",
  release: "board.label.team.release",
  archive: "board.label.team.archive",
  ops: "board.label.team.ops",
  work: "board.label.team.work",
};

const BOARD_SOURCE_LABELS: Record<string, string> = {
  superagent: "board.label.source.superagent",
  slack: "Slack",
  github: "GitHub",
  linear: "Linear",
  chatsdk: "Chat SDK",
  board: "board.label.source.board",
};

const i18nKey = (key: string): Parameters<typeof t>[0] => key as Parameters<typeof t>[0];

export interface BoardLabelView {
  key: string;
  value: string;
  /** Human-facing text; never `key=value`. */
  text: string;
  tone: BoardTone;
}

/** A user label in product words. `board.*` is system state, not content, so
 * it is omitted; an unknown key keeps only its value as a light tag. */
export function boardLabelView(key: string, rawValue: string | undefined): BoardLabelView | null {
  if (!key || key.startsWith("board.")) return null;
  const value = (rawValue ?? "").trim();
  if (!value) return null;
  if (key === "priority") {
    const label = BOARD_PRIORITY_LABELS[value.toLowerCase()];
    return {
      key,
      value,
      text: label ? t(i18nKey(label)) : t("board.label.fallback.priority", { value: boardHumanize(value) }),
      tone: value.toLowerCase() === "high" || value.toLowerCase() === "urgent" ? "secondary" : "outline",
    };
  }
  if (key === "team") {
    const label = BOARD_TEAM_LABELS[value.toLowerCase()];
    return { key, value, text: label ? t(i18nKey(label)) : t("board.label.fallback.team", { value: boardHumanize(value) }), tone: "outline" };
  }
  if (key === "source") {
    const label = BOARD_SOURCE_LABELS[value.toLowerCase()];
    return { key, value, text: label ? (label.startsWith("board.") ? t(i18nKey(label)) : label) : t("board.label.fallback.source", { value: boardHumanize(value) }), tone: "outline" };
  }
  if (key === "ticket") {
    return { key, value, text: t("board.label.ticketNumber", { id: value.replace(/^#/, "") }), tone: "outline" };
  }
  return { key, value, text: boardHumanize(value), tone: "outline" };
}

export function boardVisibleLabels(labels: Record<string, string> | undefined): BoardLabelView[] {
  const out: BoardLabelView[] = [];
  for (const [key, value] of Object.entries(labels ?? {})) {
    const view = boardLabelView(key, value);
    if (view) out.push(view);
  }
  return out;
}

/** The filter facet's human title; the raw key=value stays in the form value
 * only, never in what the reader sees. */
export function boardLabelFilterTitle(key: string, value: string): string {
  if (!key) return t("board.label.all");
  if (key.startsWith("board.")) return t("board.label.system");
  const view = boardLabelView(key, value);
  const keyKey = BOARD_LABEL_KEY_NAMES[key];
  const keyName = keyKey ? t(i18nKey(keyKey)) : t("board.label.key.label");
  if (view) return keyKey ? `${keyName} · ${view.text}` : view.text;
  return keyName;
}

export function boardPlatformLabel(platform: string | undefined): string {
  switch ((platform ?? "").toLowerCase()) {
    case "slack":
      return "Slack";
    case "github":
      return "GitHub";
    case "linear":
      return "Linear";
    case "chatsdk":
      return "Chat SDK";
    case "superagent":
      return t("board.platform.superagent");
    case "board":
      return t("board.platform.board");
    default:
      return platform ? boardHumanize(platform) : t("board.platform.external");
  }
}

const BOARD_KNOWN_PLATFORMS = new Set(["slack", "github", "linear", "chatsdk", "superagent", "board"]);

/** An inbound event reference (`slack:evt_9a1c`,
 * `reaction:slack:C…:1700009999.000100|…`) becomes a short product reference;
 * the provider's raw id never reaches the reader. */
export function boardEventRefLabel(ref: string | undefined): string {
  const raw = (ref ?? "").trim();
  if (!raw) return t("board.ref.event");
  const parts = raw.split(/[:|]/).map((part) => part.trim()).filter(Boolean);
  const platform = parts.find((part) => BOARD_KNOWN_PLATFORMS.has(part.toLowerCase()));
  const rest = platform ? parts.slice(parts.indexOf(platform) + 1) : parts;
  const candidate =
    rest.find((part) => /^evt[_-]?/i.test(part)) ??
    rest.find((part) => /\d{6,}/.test(part)) ??
    rest[0] ??
    "";
  const short = candidate.replace(/^evt[_-]?/i, "").slice(0, 8);
  const name = platform ? boardPlatformLabel(platform) : "";
  return name
    ? t("board.ref.eventNamed", { platform: name, short: short || "…" })
    : t("board.ref.eventShort", { short: short || "…" });
}

/** A platform thread target (`slack:C08:…`, `slack:#work-production`) becomes
 * "Slack 线程"; only human-readable channel names are kept, never provider
 * coordinates. */
export function boardThreadRefLabel(ref: string | undefined): string {
  const raw = (ref ?? "").trim();
  if (!raw) return t("board.ref.thread");
  const parts = raw.split(/[:|]/).map((part) => part.trim()).filter(Boolean);
  const platform = parts.find((part) => BOARD_KNOWN_PLATFORMS.has(part.toLowerCase()));
  const rest = platform ? parts.slice(parts.indexOf(platform) + 1) : parts;
  const human = rest.find((part) => part.startsWith("#")) ?? rest.find((part) => /^[a-z][a-z0-9_-]*/.test(part) && !/^[a-z]$/.test(part));
  const name = platform ? boardPlatformLabel(platform) : "";
  if (name) return human ? t("board.ref.threadNamed", { platform: name, human }) : t("board.ref.threadNamedBare", { platform: name });
  return human ? human : raw.startsWith("#") ? raw : t("board.ref.thread");
}

/** Provider errors are operator facts, not raw UI copy. Return the product
 * category and its next step; the raw provider sentence stays in server logs. */
export interface BoardProviderErrorDetail {
  summary: string;
  action: string;
}

export function boardProviderErrorDetail(error: string | undefined | null): BoardProviderErrorDetail {
  const raw = (error ?? "").trim();
  if (!raw) return { summary: "", action: "" };
  const lower = raw.toLowerCase().replaceAll("_", " ").replaceAll("-", " ");
  if (lower.includes("429") || lower.includes("rate limit") || lower.includes("rate limited")) {
    return { summary: t("board.provider.rateLimit.summary"), action: t("board.provider.rateLimit.action") };
  }
  if (lower.includes("timeout") || lower.includes("timed out") || lower.includes("deadline")) {
    return { summary: t("board.provider.timeout.summary"), action: t("board.provider.timeout.action") };
  }
  if (lower.includes("signature") && lower.includes("expired")) {
    return { summary: t("board.provider.signatureExpired.summary"), action: t("board.provider.signatureExpired.action") };
  }
  if (
    lower.includes("401") ||
    lower.includes("403") ||
    lower.includes("unauthorized") ||
    lower.includes("forbidden") ||
    lower.includes("permission") ||
    lower.includes("not in channel") ||
    lower.includes("missing scope")
  ) {
    return { summary: t("board.provider.permission.summary"), action: t("board.provider.permission.action") };
  }
  if (
    lower.includes("5xx") ||
    lower.includes("500") ||
    lower.includes("502") ||
    lower.includes("503") ||
    lower.includes("504") ||
    lower.includes("server error") ||
    lower.includes("unavailable") ||
    lower.includes("bad gateway")
  ) {
    return { summary: t("board.provider.unavailable.summary"), action: t("board.provider.unavailable.action") };
  }
  if (lower.includes("hmac") || lower.includes("nonce")) {
    return { summary: t("board.provider.signature.summary"), action: t("board.provider.signature.action") };
  }
  if (lower.includes("connection") || lower.includes("network") || lower.includes("refused") || lower.includes("dns")) {
    return { summary: t("board.provider.network.summary"), action: t("board.provider.network.action") };
  }
  if (lower.includes("permanent")) {
    return { summary: t("board.provider.permanent.summary"), action: t("board.provider.permanent.action") };
  }
  return { summary: t("board.provider.unknown.summary"), action: t("board.provider.unknown.action") };
}

/** The one-line category. Kept for callers that only need the summary. */
export function boardProviderErrorCopy(error: string | undefined | null): string {
  return boardProviderErrorDetail(error).summary;
}

/** Category plus next step, for a row that has room for a sentence. */
export function boardProviderErrorLine(error: string | undefined | null): string {
  const detail = boardProviderErrorDetail(error);
  if (!detail.summary) return "";
  return `${detail.summary} · ${detail.action}`;
}

const BOARD_WATCHER_ACTION_KEYS: Record<string, string> = {
  post: "board.watcherAction.post",
  "assign-by-label": "board.watcherAction.assignByLabel",
  "notify-owner": "board.watcherAction.notifyOwner",
  "wake-session": "board.watcherAction.wakeSession",
  "run-tool": "board.watcherAction.runTool",
};

export function boardWatcherActionLabel(action: string | undefined): string {
  const key = BOARD_WATCHER_ACTION_KEYS[(action ?? "").toLowerCase()];
  if (key) return t(i18nKey(key));
  return action ? t("board.watcherAction.declared") : t("board.watcherAction.unknown");
}

// ---- moves ----------------------------------------------------------------

/** Every action the UI knows how to render. `moves` is the authority: an
 * unknown token is ignored (never guessed). The design's matrix is a server
 * rule reference, not a client fallback. */
export type BoardMove =
  | "claim"
  | "renew"
  | "release"
  | "release.force"
  | "takeover"
  | "complete"
  | "fail"
  | "block"
  | "unblock"
  | "reopen"
  | "assign"
  | "needs"
  | "cancel"
  | "reply";

const KNOWN_MOVES = new Set<string>([
  "claim",
  "renew",
  "release",
  "release.force",
  "takeover",
  "complete",
  "fail",
  "block",
  "unblock",
  "reopen",
  "assign",
  "needs",
  "cancel",
  "reply",
]);

export function taskMoves(task: BoardTaskView | undefined): BoardMove[] {
  if (!task || !Array.isArray(task.moves)) return [];
  return task.moves.filter((move): move is BoardMove => KNOWN_MOVES.has(move));
}

export function hasMove(task: BoardTaskView | undefined, move: BoardMove): boolean {
  return taskMoves(task).includes(move);
}

/** Interim moves while an SSE task with no Phase 2 fields is being re-read:
 * keep only actions whose state still could allow them. This is deliberately
 * conservative; the augmented GET response replaces it. */
export function interimMovesForState(cached: BoardTaskView, incoming: BoardTaskView): BoardMove[] {
  if (incoming.archived === true) return [];
  const allowed: Record<string, BoardMove[]> = {
    waiting: ["assign", "needs", "cancel", "reply"],
    ready: ["claim", "block", "assign", "needs", "cancel", "reply"],
    claimed: ["renew", "release", "release.force", "takeover", "complete", "fail", "block", "reply"],
    blocked: ["unblock", "assign", "needs", "cancel", "reply"],
    completed: ["reply"],
    failed: ["reopen", "cancel", "reply"],
    canceled: ["reply"],
  };
  const list = allowed[incoming.state] ?? [];
  return taskMoves(cached).filter((move) => list.includes(move));
}

/** Moves that need the claim token itself. A reload loses the token, and an
 * expired lease has no holder, so none of these can be fenced from this tab. */
const TOKEN_BEARING_MOVES: BoardMove[] = ["renew", "release", "complete", "fail", "block"];

/** Moves this board version cannot execute: v0.1.1/keel exposes no takeover or
 * force-release endpoint, so the UI never renders them. They may still appear
 * in a server list; that is a protocol token, not a product action. */
const UI_UNSUPPORTED_MOVES: BoardMove[] = ["takeover", "release.force"];

/** The moves this tab may actually render: the server's list minus the
 * token-bearing ones when the claim is mine but its credential is not in this
 * tab (a reload) or the lease has expired. */
export function boardAvailableMoves(
  task: BoardTaskView | undefined,
  opts: { hasToken: boolean; mine: boolean; now: number; identityKnown?: boolean },
): BoardMove[] {
  const moves = taskMoves(task);
  if (!task || task.state !== "claimed" || !task.claim) return moves;
  const until = Date.parse(task.claim.until);
  const expired = Number.isFinite(until) && until <= opts.now;
  // An expired lease has no holder: no token-bearing move can be fenced, even
  // if this tab still has a stale token. Claim becomes primary when the server
  // lists it (the queue presents the task as ready).
  if (expired) return moves.filter((move) => !TOKEN_BEARING_MOVES.includes(move));
  // A token is the fence: when /me is unavailable we cannot prove the claim is
  // ours, but this tab can still try the token-bearing action and let the
  // server reject a stale token. Once identity is known, another actor's claim
  // must not inherit this tab's token.
  if (opts.hasToken && (opts.mine || opts.identityKnown === false)) return moves;
  return moves.filter((move) => !TOKEN_BEARING_MOVES.includes(move));
}

/** `boardAvailableMoves` filtered to what this board version can execute. */
export function boardRenderableMoves(
  task: BoardTaskView | undefined,
  opts: { hasToken: boolean; mine: boolean; now: number; identityKnown?: boolean },
): BoardMove[] {
  return boardAvailableMoves(task, opts).filter((move) => !UI_UNSUPPORTED_MOVES.includes(move));
}

const BOARD_MOVE_KEYS: Record<BoardMove, string> = {
  claim: "board.move.claim",
  renew: "board.move.renew",
  release: "board.move.release",
  "release.force": "board.move.releaseForce",
  takeover: "board.move.takeover",
  complete: "board.move.complete",
  fail: "board.move.fail",
  block: "board.move.block",
  unblock: "board.move.unblock",
  reopen: "board.move.reopen",
  assign: "board.move.assign",
  needs: "board.move.needs",
  cancel: "board.move.cancel",
  reply: "board.move.reply",
};

export const boardMoveLabel = (move: BoardMove): string => t(i18nKey(BOARD_MOVE_KEYS[move]));

/** The primary action: at most one, in product order. */
export const BOARD_PRIMARY_ORDER: BoardMove[] = ["complete", "claim", "unblock", "reopen"];

export function boardPrimaryMove(task: BoardTaskView | undefined): BoardMove | undefined {
  const moves = taskMoves(task);
  return BOARD_PRIMARY_ORDER.find((move) => moves.includes(move));
}

/** Single-letter action keys, bound only while the key's move is present. */
export const BOARD_KEY_MOVES: Record<string, BoardMove> = {
  c: "claim",
  r: "renew",
  l: "release",
  e: "complete",
  f: "fail",
  b: "block",
  u: "unblock",
  o: "reopen",
  a: "assign",
  n: "needs",
  x: "cancel",
};

// ---- failures -------------------------------------------------------------

export type BoardFailureKind =
  | "auth"
  | "permission"
  | "not_found"
  | "disabled"
  | "sync_disabled"
  | "unavailable"
  | "network"
  | "conflict"
  | "invalid";

export interface BoardFailure {
  kind: BoardFailureKind;
  status?: number;
  code?: string;
  message: string;
  requestId?: string;
  missing?: string;
}

/** Classify a read/write failure. 404 is not proof of absence unless the code
 * says so: the board merges "not found" and "not visible" on purpose. */
export function boardFailureOf(error: unknown): BoardFailure {
  if (error instanceof KeelApiError) {
    const code = error.code ?? "";
    if (error.status === 401) {
      return { kind: "auth", status: 401, code, message: t("board.failure.message.auth"), ...(error.requestId ? { requestId: error.requestId } : {}) };
    }
    if (code === "board_disabled") {
      return {
        kind: "disabled",
        status: error.status,
        code,
        message: t("board.failure.message.disabled"),
        ...(error.requestId ? { requestId: error.requestId } : {}),
      };
    }
    if (code === "sync_disabled") {
      // Sync is an opt-in tenant switch. Its 404 is not "missing task": the
      // panel must name the switch instead of showing the task-not-found copy.
      return {
        kind: "sync_disabled",
        status: error.status,
        code,
        message: t("board.failure.message.syncDisabled"),
        ...(error.requestId ? { requestId: error.requestId } : {}),
      };
    }
    if (error.status === 403) {
      return {
        kind: "permission",
        status: 403,
        code,
        message: localizedServerMessage(error.message, t("board.failure.message.permission")),
        ...(error.requiredKey ? { missing: error.requiredKey } : {}),
        ...(error.requestId ? { requestId: error.requestId } : {}),
      };
    }
    if (error.status === 404) {
      return {
        kind: "not_found",
        status: 404,
        code,
        message: t("board.failure.message.notFound"),
        ...(error.requestId ? { requestId: error.requestId } : {}),
      };
    }
    if (error.status === 409) {
      return { kind: "conflict", status: 409, code, message: localizedServerMessage(error.message, t("board.failure.message.conflict")), ...(error.requestId ? { requestId: error.requestId } : {}) };
    }
    if (error.status === 400) {
      return { kind: "invalid", status: 400, code, message: localizedServerMessage(error.message, t("board.failure.message.invalid")), ...(error.requestId ? { requestId: error.requestId } : {}) };
    }
    if (error.status === 503) {
      return { kind: "unavailable", status: 503, code, message: t("board.failure.message.unavailable"), ...(error.requestId ? { requestId: error.requestId } : {}) };
    }
    return { kind: "network", status: error.status, code, message: localizedServerMessage(error.message, t("board.failure.message.readFailed")), ...(error.requestId ? { requestId: error.requestId } : {}) };
  }
  // A non-API error came from this app or its host, so its sentence is already
  // UI copy: apply the same rule as http.ts and never strip it as server prose.
  const message = error instanceof Error && error.message ? error.message : t("board.failure.message.readFailed");
  return { kind: "network", message };
}

/** The error page's copy: a human sentence, then the one next step (design
 * §8.4). `mode` separates a read (sync/automation health) from a write: a read
 * that never arrived must not claim "the write may have landed". */
export function boardFailureCopy(
  failure: BoardFailure,
  mode: "read" | "write" = "write",
): {
  title: string;
  description: string;
  action: "retry" | "login" | "back" | "refresh" | null;
} {
  switch (failure.kind) {
    case "auth":
      return { title: t("board.failure.title.auth"), description: t("board.failure.description.auth"), action: "login" };
    case "permission":
      return {
        title: t("board.failure.title.permission"),
        description: failure.missing
          ? t("board.failure.description.permission", { missing: failure.missing })
          : failure.message,
        action: "back",
      };
    case "not_found":
      return {
        title: t("board.failure.title.notFound"),
        description: t("board.failure.description.notFound"),
        action: "back",
      };
    case "disabled":
      return { title: t("board.failure.title.disabled"), description: t("board.failure.description.disabled"), action: "back" };
    case "sync_disabled":
      return {
        title: t("board.failure.title.syncDisabled"),
        description: t("board.failure.description.syncDisabled"),
        action: "back",
      };
    case "unavailable":
      return { title: t("board.failure.title.unavailable"), description: t("board.failure.description.unavailable"), action: "retry" };
    case "conflict":
      return { title: t("board.failure.title.conflict"), description: failure.message, action: "refresh" };
    case "invalid":
      return { title: t("board.failure.title.invalid"), description: failure.message, action: null };
    case "network":
    default:
      if (mode === "read") {
        return {
          title: t("board.failure.title.readFailed"),
          description: t("board.failure.description.readFailed"),
          action: "retry",
        };
      }
      return { title: t("board.failure.title.network"), description: t("board.failure.description.network"), action: "refresh" };
  }
}

// ---- the data -------------------------------------------------------------

export type BoardPhase = "idle" | "loading" | "ready" | "error" | "permission" | "not_found" | "disabled";
export type BoardSectionPhase = "idle" | "loading" | "ready" | "error" | "permission" | "empty" | "disabled";

export interface BoardSyncData {
  entries: BoardSyncEntryView[];
  status: BoardSyncStatusView;
  dead: BoardSyncInboxItem[];
  failures: BoardSyncFailure[];
  /** key → credential facts from `/sync/credentials` (never a value). */
  credentials: Record<string, BoardSyncCredentialView>;
  /** Whether the credential read answered; false is 未知, not "valid". */
  credentialsKnown: boolean;
}

export interface BoardAutomationData {
  watchers: BoardWatcherView[];
  schedules: BoardScheduleView[];
}

export interface BoardActionFailure {
  taskId: string;
  move: string;
  failure: BoardFailure;
}

export interface BoardNotice {
  tone: "info" | "success" | "warning";
  text: string;
}

/** The header switcher's options. A manager's admin read supplies aliases and
 * archived flags; archived channels are not offered, and the active channel is
 * always present so a deep link keeps a label. A reader without the manage
 * route sees the plain board list. */
export function boardChannelSwitcherItems(
  channels: BoardChannelView[],
  admin: BoardChannelAdminView[],
  adminReady: boolean,
  active: string,
  label: (path: string) => string,
): Array<{ value: string; title: string }> {
  const rows = channels.filter((channel) => {
    const row = adminReady ? admin.find((entry) => entry.path === channel.path) : undefined;
    // The enriched public list carries `archived` for every viewer; the admin
    // list fills it for a manager whose list raced the metadata read.
    const archived = row?.archived ?? channel.archived === true;
    return !archived || channel.path === active;
  });
  return [
    { value: "", title: t("board.channel.all") },
    ...rows.map((channel) => ({ value: channel.path, title: label(channel.path) })),
  ];
}

/** Whether a channel path may be submitted for a new task. Empty is the
 * queue's "全部频道" filter, not a place to create a task: the board requires
 * a channel for a new thread (`POST /v1/board/tasks`). */
export function newTaskChannelSelectable(path: string, choices: BoardChannelView[]): boolean {
  const trimmed = path.trim();
  return trimmed !== "" && choices.some((channel) => channel.path === trimmed);
}

/** Normalize the new-task sheet's channel on every open. The active channel
 * wins when it is selectable (the old `active || first` default), otherwise
 * the first selectable channel, otherwise empty. A previous sheet's value is
 * never preferred over the active channel; it was stale input. `preferred`
 * is only the explicit path just created by the create-channel flow, and is
 * kept when the refreshed list already carries it. */
export function normalizeNewTaskChannel(active: string, choices: BoardChannelView[], preferred = ""): string {
  const created = preferred.trim();
  if (created !== "" && newTaskChannelSelectable(created, choices)) return created;
  if (newTaskChannelSelectable(active, choices)) return active.trim();
  return choices[0]?.path ?? "";
}

const PAGE_LIMIT = 50;

/** A 32-byte base64url token (43 characters, unpadded), generated in this
 * tab. The server validates the exact wire form ("a claim token is 32 bytes in
 * base64url: 43 characters"); a per-byte modulo string is only 32 chars and
 * every claim/create-with-claim answered 400 (issue #747). The server only
 * stores its SHA-256; localStorage never sees it. */
function newClaimToken(): string {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
  const bytes = new Uint8Array(32);
  const cryptoAny = globalThis.crypto as { getRandomValues?: (buffer: Uint8Array) => Uint8Array } | undefined;
  if (cryptoAny?.getRandomValues) {
    cryptoAny.getRandomValues(bytes);
  } else {
    for (let index = 0; index < bytes.length; index += 1) {
      bytes[index] = Math.floor(Math.random() * 256);
    }
  }
  // Standard base64url of 32 bytes: 32 = 3×10 + 2, so 10 full 3-byte groups
  // (40 chars) plus a final 2-byte group (3 chars: 2×6 + 4 bits with 2 zero
  // padding bits dropped) = 43 chars, exactly what the board's validator wants.
  let out = "";
  let index = 0;
  for (; index + 2 < bytes.length; index += 3) {
    const n = (bytes[index] << 16) | (bytes[index + 1] << 8) | bytes[index + 2];
    out += alphabet[(n >> 18) & 63] + alphabet[(n >> 12) & 63] + alphabet[(n >> 6) & 63] + alphabet[n & 63];
  }
  const remaining = bytes.length - index;
  if (remaining === 1) {
    const n = bytes[index];
    out += alphabet[(n >> 2) & 63] + alphabet[(n & 3) << 4];
  } else if (remaining === 2) {
    const n = (bytes[index] << 8) | bytes[index + 1];
    out += alphabet[(n >> 10) & 63] + alphabet[(n >> 4) & 63] + alphabet[(n & 15) << 2];
  }
  return out;
}

/** The board client's in-memory state. One per app; `reset()` on logout. */
class BoardStoreImpl {
  readonly phase = signal<BoardPhase>("idle");
  readonly failure = signal<BoardFailure | null>(null);
  readonly cache = signal<BoardCache>(emptyBoardCache());
  readonly query = signal<BoardQuery>(defaultBoardQuery());
  /** The resolved Project filter (change keel-project-board-embedding). The
   * queue's `query.project` names the Project; these are the actor IDs its Bots
   * own on Board. `projectPhase` is separate from the queue read: resolving the
   * Project (Work API + actor join) is not a Board failure. */
  readonly projectActors = signal<string[]>([]);
  readonly projectPhase = signal<BoardSectionPhase>("idle");
  readonly projectError = signal<string | null>(null);
  readonly queueIds = signal<string[]>([]);
  readonly queueLoading = signal(false);
  readonly queueMore = signal(false);
  readonly queueError = signal<BoardFailure | null>(null);
  readonly queueStale = signal(false);
  readonly hasMore = signal(false);
  /** The board answered an archive query without any `archived` field. */
  readonly archiveUnsupported = signal(false);
  readonly totalLoaded = signal(0);
  readonly channels = signal<BoardChannelView[]>([]);
  /** Whether the channel read answered; an empty list on a failure is not
   * proof that the reader has no readable channel. */
  readonly channelsLoaded = signal(false);
  /** Channel administration (issue #187): display/archive/owner rows behind
   * board.manage. Kept separate from the plain list so a reader never needs the
   * manage route and a manager still sees the full five states. */
  readonly channelAdmin = signal<BoardChannelAdminView[]>([]);
  readonly channelAdminPhase = signal<BoardSectionPhase>("idle");
  /** True after a successful admin read for the current connection; the route
   * effect preloads once so the header uses aliases and hides archived
   * channels before the management sheet is ever opened. */
  readonly channelAdminLoaded = signal(false);
  readonly channelAdminError = signal<BoardFailure | null>(null);
  readonly channelAdminBusy = signal<Record<string, boolean>>({});
  readonly actors = signal<Array<BoardActorView & { id: string }>>([]);
  readonly me = signal<BoardMeView | null>(null);
  /** The identity read answered (true) or failed (false): a board without
   * `GET /me` cannot prove who holds a claim. */
  readonly meLoaded = signal(false);
  readonly meFailure = signal<BoardFailure | null>(null);
  readonly threadId = signal<string | null>(null);
  readonly threadPhase = signal<BoardSectionPhase>("idle");
  readonly threadError = signal<BoardFailure | null>(null);
  readonly threadStale = signal(false);
  readonly replySending = signal(false);
  readonly replyError = signal<BoardFailure | null>(null);
  readonly pendingReplies = signal<Array<{ id: string; text: string; createdAt: string }>>([]);
  readonly liveStatus = signal<BoardLiveStatus>("connecting");
  readonly liveAttempt = signal(0);
  readonly liveCursor = signal("");
  readonly lastEventAt = signal<number | undefined>(undefined);
  readonly actionInFlight = signal<{ taskId: string; move: string } | null>(null);
  readonly actionError = signal<BoardActionFailure | null>(null);
  readonly notice = signal<BoardNotice | null>(null);
  readonly sync = signal<BoardSyncData | null>(null);
  readonly syncPhase = signal<BoardSectionPhase>("idle");
  readonly syncError = signal<BoardFailure | null>(null);
  readonly syncStale = signal(false);
  readonly syncInboxKey = signal("");
  readonly syncRetrying = signal<Record<string, boolean>>({});
  /** The tenant-wide board.sync.enabled switch's own request state (issue
   * #197): busy while the write runs, error after a rollback. */
  readonly syncSwitchBusy = signal(false);
  readonly syncSwitchError = signal<BoardFailure | null>(null);
  readonly automation = signal<BoardAutomationData | null>(null);
  readonly automationPhase = signal<BoardSectionPhase>("idle");
  readonly automationError = signal<BoardFailure | null>(null);
  readonly automationStale = signal(false);
  readonly automationBusy = signal<Record<string, boolean>>({});
  /** The selected watcher's recent deliveries (the read-only drawer). */
  readonly watcherDeliveries = signal<Record<string, BoardWatcherDelivery[]>>({});
  readonly watcherDeliveryDepth = signal<Record<string, BoardWatcherDeliveryDepth>>({});
  readonly watcherDeliveryBusy = signal<string | null>(null);
  /** The wall clock for countdowns; one ticker for every lease row. */
  readonly clock = signal(Date.now());

  private attached: BoardApi | null = null;
  /** True only after an explicit detach from an installed transport, so the
   * embeddable BoardView never falls back to the app's host origin; cleared by
   * `reset()` so a later app/test lifecycle gets its fallback back. */
  private transportAttached = false;
  private opened = false;
  private closeStream: (() => void) | null = null;
  private openToken = 0;
  private queueToken = 0;
  private threadToken = 0;
  private clockTimer: number | undefined;
  private noticeTimer: number | undefined;
  /** Claim credentials: this tab's memory only (never localStorage). */
  private tokens = new Map<string, BoardTaskClaim>();
  /** The pre-write task for a rollback, keyed by root id. */
  private optimistic = new Map<string, { task: BoardTaskView; message: BoardMessageView }>();
  /** Cursors already merged; at-least-once delivery must not double-apply. */
  private seen = new Set<string>();
  /** Stable idempotency keys for retries of the same draft/form. A successful
   * write drops its key; a failed one keeps it while the text is unchanged. */
  private replyKeys = new Map<string, { text: string; key: string }>();
  private newTaskKey: { fingerprint: string; key: string } | null = null;
  private idempotencySeq = 0;
  private augmentTokens = new Map<string, number>();

  /** The transport in force. A harness or the embeddable BoardView installs
   * one before `open()`; `setTransport(null, { detach: true })` (the embed's
   * uninstall) leaves no transport instead of falling back to
   * `store.boardApi()`. */
  api(): BoardApi | null {
    if (this.attached) return this.attached;
    if (this.transportAttached) return null;
    return store.boardApi();
  }

  setTransport(api: BoardApi | null, options: { detach?: boolean } = {}): void {
    this.attached = api;
    this.transportAttached = api === null && options.detach === true;
    // A transport change fences an open() that is still awaiting its boot
    // reads, so the previous transport's answer cannot commit on the new one.
    this.openToken += 1;
    this.queueToken += 1;
    this.threadToken += 1;
  }

  /** Whether the transport implements channel creation. A client that predates
   * POST /v1/board/channels keeps the copy-request empty state instead of
   * offering a button the transport would silently drop (issue #146). */
  canCreateChannel(): boolean {
    return typeof this.api()?.boardCreateChannel === "function";
  }

  /** Drop every read, token and stream (a session change). */
  reset(): void {
    this.close();
    this.opened = false;
    this.phase.set("idle");
    this.failure.set(null);
    this.cache.set(emptyBoardCache());
    this.query.set(defaultBoardQuery());
    this.projectActors.set([]);
    this.projectPhase.set("idle");
    this.projectError.set(null);
    this.queueIds.set([]);
    this.queueLoading.set(false);
    this.queueMore.set(false);
    this.queueError.set(null);
    this.queueStale.set(false);
    this.hasMore.set(false);
    this.archiveUnsupported.set(false);
    this.totalLoaded.set(0);
    this.channels.set([]);
    this.channelsLoaded.set(false);
    this.channelAdmin.set([]);
    this.channelAdminPhase.set("idle");
    this.channelAdminLoaded.set(false);
    this.channelAdminError.set(null);
    this.channelAdminBusy.set({});
    this.actors.set([]);
    this.me.set(null);
    this.meLoaded.set(false);
    this.meFailure.set(null);
    this.threadId.set(null);
    this.threadPhase.set("idle");
    this.threadError.set(null);
    this.threadStale.set(false);
    this.replySending.set(false);
    this.replyError.set(null);
    this.pendingReplies.set([]);
    this.liveStatus.set("connecting");
    this.liveAttempt.set(0);
    this.liveCursor.set("");
    this.lastEventAt.set(undefined);
    this.augmenting.set({});
    this.actionInFlight.set(null);
    this.actionError.set(null);
    this.notice.set(null);
    this.sync.set(null);
    this.syncPhase.set("idle");
    this.syncError.set(null);
    this.syncStale.set(false);
    this.syncInboxKey.set("");
    this.syncRetrying.set({});
    this.syncSwitchBusy.set(false);
    this.syncSwitchError.set(null);
    this.automation.set(null);
    this.automationPhase.set("idle");
    this.automationError.set(null);
    this.automationStale.set(false);
    this.automationBusy.set({});
    this.watcherDeliveries.set({});
    this.watcherDeliveryBusy.set(null);
    this.tokens.clear();
    this.optimistic.clear();
    this.seen.clear();
    this.replyKeys.clear();
    this.newTaskKey = null;
    this.augmentTokens.clear();
    this.transportAttached = false;
    this.openToken += 1;
    this.queueToken += 1;
    this.threadToken += 1;
  }

  /** Close only the SSE feed (leaving the board route); the cache and clock
   * stay, so returning reconnects from the last cursor. */
  stopLive(): void {
    this.closeStream?.();
    this.closeStream = null;
    this.liveStatus.set("closed");
  }

  /** Reconnect after returning to the board (the initial open already
   * connected once; an idempotent open alone would not). */
  resumeLive(): void {
    if (!this.opened || this.closeStream !== null) return;
    this.connectStream();
  }

  /** Reopen the feed now, keeping the cursor, query and cache. The queue's
   * 「重连」 action calls this while offline or during a backoff wait; the
   * transport still owns its own bounded retries. This is not a list refresh:
   * the catch-up read happens only when the stream reaches `live`. */
  reconnect(): void {
    if (!this.opened) {
      void this.open();
      return;
    }
    this.closeStream?.();
    this.closeStream = null;
    this.connectStream(true);
  }

  /** Stop the stream and ticker (leaving the route, or a test teardown). */
  close(): void {
    this.closeStream?.();
    this.closeStream = null;
    if (this.clockTimer !== undefined) {
      clearInterval(this.clockTimer);
      this.clockTimer = undefined;
    }
    if (this.noticeTimer !== undefined) {
      clearTimeout(this.noticeTimer);
      this.noticeTimer = undefined;
    }
    this.liveStatus.set("closed");
  }

  /** One boot read: me/channels/actors, then the queue. Idempotent. */
  async open(): Promise<void> {
    if (this.opened) return;
    this.opened = true;
    const token = ++this.openToken;
    this.phase.set("loading");
    this.failure.set(null);
    this.startClock();
    const api = this.api();
    if (!api) {
      this.phase.set("error");
      this.failure.set({ kind: "network", message: t("board.notice.noTransport") });
      return;
    }
    const [meResult, channelsResult, actorsResult] = await Promise.allSettled([
      api.boardMe ? api.boardMe() : Promise.reject(new Error("board.me unavailable")),
      api.boardChannels(undefined, 100),
      api.boardActors(200),
    ]);
    // A reset/transport replacement while the boot reads were in flight owns
    // the state now: the previous transport's answer must not commit or
    // promote the phase to ready.
    if (token !== this.openToken) return;
    if (channelsResult.status === "fulfilled") {
      const page = channelsResult.value;
      this.channels.set(page.channels);
      this.channelsLoaded.set(true);
      this.cache.set(mergeChannels(this.cache(), page.channels));
    } else {
      const failure = boardFailureOf(channelsResult.reason);
      if (failure.kind === "disabled" || failure.kind === "permission" || failure.kind === "auth" || failure.kind === "not_found") {
        this.phase.set(failure.kind === "disabled" ? "disabled" : failure.kind === "permission" ? "permission" : failure.kind === "not_found" ? "not_found" : "error");
        this.failure.set(failure);
        return;
      }
      // A channel read failure does not hide an otherwise readable queue: the
      // queue read carries its own channel filter.
    }
    if (actorsResult.status === "fulfilled") {
      const page = actorsResult.value;
      this.actors.set(page.actors);
      this.cache.set(mergeActors(this.cache(), page.actors));
    }
    if (meResult.status === "fulfilled") {
      this.me.set(meResult.value);
      this.meLoaded.set(true);
      this.meFailure.set(null);
    } else {
      // `/me` is a Phase 2 contract addition. An older board answers 404;
      // the page keeps working, but it must say that identity (and therefore
      // claim recovery) is unverified instead of silently treating the viewer
      // as a stranger.
      this.me.set(null);
      this.meLoaded.set(false);
      this.meFailure.set(boardFailureOf(meResult.reason));
    }
    await this.loadQueue(true);
    if (token !== this.openToken) return;
    if (this.phase() !== "error" && this.phase() !== "permission" && this.phase() !== "not_found" && this.phase() !== "disabled") {
      this.phase.set("ready");
      this.connectStream();
    }
  }

  /** Re-read the first page (a manual refresh; keeps the query). */
  async refresh(): Promise<void> {
    if (!this.opened) {
      await this.open();
      return;
    }
    await this.loadQueue(true);
  }

  /** Replace the query in memory and return it. The caller owns the URL. */
  private applyQuery(patch: Partial<BoardQuery>): BoardQuery {
    const next = { ...this.query(), ...patch };
    this.query.set(next);
    return next;
  }

  /** Replace the query and read the first page. The caller owns the URL. */
  async setQuery(patch: Partial<BoardQuery>): Promise<void> {
    this.applyQuery(patch);
    await this.loadQueue(true);
    this.connectStream();
  }

  /** Record the Project filter resolution. The queue applies
   * `projectActors` only while `projectPhase` is ready; any other phase keeps
   * the rows filtered out (fail closed) and the screen shows the reason. */
  setProjectFilter(phase: BoardSectionPhase, actors: string[] = [], error: string | null = null): void {
    this.projectPhase.set(phase);
    this.projectActors.set(phase === "ready" ? [...new Set(actors)] : []);
    this.projectError.set(error);
  }

  /** The actor set the queue intersects with, or undefined when no Project
   * filter is active. A Project query without a resolved set is an empty set,
   * never "all rows". */
  projectActorSet(): ReadonlySet<string> | undefined {
    if (!this.query().project) return undefined;
    return new Set(this.projectActors());
  }

  async clearQuery(): Promise<void> {
    await this.setQuery(defaultBoardQuery());
  }

  async loadMore(): Promise<void> {
    if (!this.hasMore() || this.queueMore() || this.queueLoading()) return;
    await this.loadQueue(false);
  }

  /** Reconcile a catch-up page with the rows this tab already has. The page is
   * authoritative for its own ids; loaded later pages and rows inserted by a
   * concurrent SSE replay are kept when they still match the current query.
   * A page reset must never erase a replay-inserted task (issue #185 P1) or
   * collapse already-loaded pagination (P2). */
  private reconcileQueueIds(pageIds: string[]): string[] {
    const cache = this.cache();
    const query = this.query();
    const now = this.clock();
    const projectActors = this.projectActorSet();
    const inPage = new Set(pageIds);
    const matches = (id: string): boolean => {
      const row = queueRowOf(cache, id);
      return row !== undefined && matchesBoardQuery(cache, row, query, now, projectActors);
    };
    const extras = this.queueIds().filter((id) => !inPage.has(id) && matches(id));
    let merged = [...pageIds];
    for (const id of extras) merged = insertQueueId(merged, id);
    return merged;
  }

  private async loadQueue(reset: boolean): Promise<void> {
    const api = this.api();
    if (!api) return;
    const token = ++this.queueToken;
    if (reset) {
      this.queueLoading.set(true);
      this.queueError.set(null);
    } else {
      this.queueMore.set(true);
    }
    const after = reset ? undefined : this.queueIds().length ? this.queueIds()[this.queueIds().length - 1] : undefined;
    try {
      const page = await api.boardTasks(queryToTaskQuery(this.query(), after, PAGE_LIMIT));
      if (token !== this.queueToken) return;
      let cache = this.cache();
      for (const summary of page.tasks) {
        cache = mergeMessage(cache, summary.message);
        if (summary.last) cache = mergeMessage(cache, summary.last);
        const existing = cache.threads[summary.message.id];
        cache = {
          ...cache,
          threads: {
            ...cache.threads,
            [summary.message.id]: {
              message: cache.messages[summary.message.id] ?? summary.message,
              replies: existing?.replies ?? [],
              cursor: existing?.cursor ?? "",
              replyCount: summary.replies,
              ...(existing?.older !== undefined ? { older: existing.older } : {}),
            },
          },
        };
      }
      this.cache.set(cache);
      const ids = page.tasks.map((summary) => summary.message.id);
      if (reset) {
        const merged = this.reconcileQueueIds(ids);
        this.queueIds.set(merged);
        this.totalLoaded.set(merged.length);
      } else {
        const existing = this.queueIds();
        const merged = [...existing];
        for (const id of ids) if (!merged.includes(id)) merged.push(id);
        this.queueIds.set(merged);
        this.totalLoaded.set(merged.length);
      }
      // An archive page from a board that has no `archived` field can never
      // satisfy the filter; stop paging instead of walking the whole queue.
      const archiveUnsupported =
        this.query().archived &&
        page.tasks.length > 0 &&
        page.tasks.every((summary) => summary.message.task?.archived !== true);
      this.archiveUnsupported.set(archiveUnsupported);
      this.hasMore.set(!archiveUnsupported && ids.length >= PAGE_LIMIT);
      this.advanceLiveCursor(page.cursor);
      this.queueStale.set(false);
      if (reset) {
        this.phase.set("ready");
        this.failure.set(null);
      }
    } catch (error) {
      if (token !== this.queueToken) return;
      const failure = boardFailureOf(error);
      this.queueError.set(failure);
      if (reset) {
        if (failure.kind === "permission") this.phase.set("permission");
        else if (failure.kind === "disabled") this.phase.set("disabled");
        else if (failure.kind === "not_found") this.phase.set("not_found");
        else if (failure.kind === "auth") this.phase.set("error");
        else this.phase.set("error");
        this.failure.set(failure);
      } else {
        this.queueStale.set(true);
      }
    } finally {
      if (token === this.queueToken) {
        this.queueLoading.set(false);
        this.queueMore.set(false);
      }
    }
  }

  // ---- thread -------------------------------------------------------------

  async openThread(id: string): Promise<void> {
    this.threadId.set(id);
    await this.loadThread(id, true);
  }

  closeThread(): void {
    this.threadId.set(null);
    this.threadPhase.set("idle");
    this.threadError.set(null);
    this.threadStale.set(false);
    this.replyError.set(null);
  }

  async refreshThread(): Promise<void> {
    const id = this.threadId();
    if (id) await this.loadThread(id, true);
  }

  private async loadThread(id: string, reset: boolean): Promise<void> {
    const api = this.api();
    if (!api) return;
    const token = ++this.threadToken;
    if (reset) {
      this.threadPhase.set("loading");
      this.threadError.set(null);
    }
    try {
      const view = await api.boardThread(id);
      if (token !== this.threadToken) return;
      this.mergeThreadView(view);
      this.threadPhase.set("ready");
      this.threadStale.set(false);
    } catch (error) {
      if (token !== this.threadToken) return;
      const failure = boardFailureOf(error);
      this.threadError.set(failure);
      if (this.cache().threads[id]) {
        this.threadStale.set(true);
        this.threadPhase.set("ready");
      } else {
        this.threadPhase.set("error");
      }
    }
  }

  private mergeThreadView(view: BoardThreadView): void {
    let cache = mergeThread(this.cache(), view);
    // The root's task is authoritative for the queue row; make sure the task
    // cache sees the same view when the server carries one.
    if (view.message.task) cache = mergeTask(cache, view.message.id, view.message.task);
    this.cache.set(cache);
  }

  /** A reply write. The composer keeps its draft on failure. */
  async reply(text: string): Promise<boolean> {
    const id = this.threadId();
    const api = this.api();
    const trimmed = text.trim();
    if (!id || !api || !trimmed) return false;
    const pendingId = `pending-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    this.pendingReplies.update((list) => [...list, { id: pendingId, text: trimmed, createdAt: new Date().toISOString() }]);
    this.replySending.set(true);
    this.replyError.set(null);
    const root = this.cache().messages[id];
    const saved = this.replyKeys.get(id);
    const key =
      saved && saved.text === trimmed
        ? saved.key
        : `ui-reply-${id}-${Date.now()}-${++this.idempotencySeq}`;
    this.replyKeys.set(id, { text: trimmed, key });
    try {
      const body = await api.boardReply({
        re: id,
        text: trimmed,
        idempotencyKey: key,
        ...(root?.revision !== undefined ? { ifRevision: root.revision } : {}),
      });
      this.replyKeys.delete(id);
      this.pendingReplies.update((list) => list.filter((item) => item.id !== pendingId));
      const message = body.message ?? parseMessage((body as unknown as { message?: unknown }).message);
      if (message) {
        this.cache.set(mergeMessage(this.cache(), message));
      }
      await this.refreshThread();
      return true;
    } catch (error) {
      const failure = boardFailureOf(error);
      this.replyError.set(failure);
      this.pendingReplies.update((list) => list.filter((item) => item.id !== pendingId));
      return false;
    } finally {
      this.replySending.set(false);
    }
  }

  // ---- claim tokens -------------------------------------------------------

  tokenFor(taskId: string): BoardTaskClaim | undefined {
    return this.tokens.get(taskId);
  }

  /** Is the claim held by this tab (the token is here and unexpired)? */
  heldByThisTab(taskId: string, now = this.clock()): boolean {
    const token = this.tokens.get(taskId);
    if (!token) return false;
    const until = Date.parse(token.until);
    return Number.isFinite(until) ? until > now : true;
  }

  isMyActor(actor: string | undefined): boolean {
    if (!actor) return false;
    const me = this.me();
    if (me?.actor && me.actor === actor) return true;
    if (me?.account?.id && me.account.id === actor) return true;
    return false;
  }

  // ---- writes -------------------------------------------------------------

  /** One action, with an optimistic face and rollback. `patch` is what the
   * reader should see while the write is in flight. */
  private async act<T>(
    taskId: string,
    move: string,
    patch: BoardTaskView | null,
    call: () => Promise<T>,
    result: (value: T) => BoardMessageView | undefined,
    okText: string,
  ): Promise<boolean> {
    if (this.actionInFlight()) return false;
    const message = this.cache().messages[taskId];
    const task = this.cache().tasks[taskId];
    if (patch && task && message) {
      this.optimistic.set(taskId, { task, message });
      this.cache.set(mergeTask(this.cache(), taskId, patch));
    }
    this.actionInFlight.set({ taskId, move });
    this.actionError.set(null);
    try {
      const value = await call();
      const next = result(value);
      if (next) {
        // A live event may already be newer than this write's response; keep
        // the newer view (the message's version is monotonic).
        const current = this.cache().messages[next.id];
        if (!current || (current.version ?? 0) <= (next.version ?? 0)) {
          this.cache.set(mergeMessage(this.cache(), next));
          if (next.task) this.cache.set(mergeTask(this.cache(), next.id, next.task));
        }
      }
      this.optimistic.delete(taskId);
      this.flash(okText);
      return true;
    } catch (error) {
      const saved = this.optimistic.get(taskId);
      if (saved) {
        // Roll back only if the cache still holds the optimistic face. A live
        // event during the write already moved it on; restoring the old view
        // would undo newer server truth.
        const current = this.cache().tasks[taskId];
        const stillOptimistic =
          current !== undefined && patch !== null && JSON.stringify(current) === JSON.stringify(patch);
        if (stillOptimistic) this.cache.set(mergeTask(this.cache(), taskId, saved.task));
        this.optimistic.delete(taskId);
      }
      const failure = boardFailureOf(error);
      this.actionError.set({ taskId, move, failure });
      this.flash(failure.message, "warning");
      return false;
    } finally {
      this.actionInFlight.set(null);
    }
  }

  private mutationMessage(value: unknown): BoardMessageView | undefined {
    if (!value || typeof value !== "object") return undefined;
    const row = value as Record<string, unknown>;
    // board's writes answer `{task: MessageView}` (the field predates the
    // task/message split). A harness may answer `{message: MessageView}`.
    const message = parseMessage(row.task) ?? parseMessage(row.message);
    return message;
  }

  private mutationClaim(value: unknown): BoardTaskClaim | undefined {
    if (!value || typeof value !== "object") return undefined;
    const row = value as Record<string, unknown>;
    const claim = row.claim && typeof row.claim === "object" ? (row.claim as Record<string, unknown>) : null;
    if (!claim) return undefined;
    const epoch = typeof claim.epoch === "number" ? claim.epoch : Number(claim.epoch);
    if (!Number.isFinite(epoch)) return undefined;
    return {
      epoch,
      until: String(claim.until ?? ""),
      ...(typeof claim.token === "string" && claim.token ? { token: claim.token } : {}),
    };
  }

  async claim(taskId: string, leaseSeconds?: number): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    const token = newClaimToken();
    const lease = leaseSeconds ?? DEFAULT_LEASE_SECONDS;
    const until = new Date(this.clock() + lease * 1000).toISOString();
    const patch: BoardTaskView = {
      ...task,
      state: "claimed",
      epoch: task.epoch + 1,
      claim: { actor: this.me()?.actor ?? task.owner, until },
    };
    return await this.act(
      taskId,
      "claim",
      patch,
      () => api.boardClaim(taskId, { lease, token }),
      (value) => {
        const message = this.mutationMessage(value);
        const claim = this.mutationClaim(value);
        if (claim) this.tokens.set(taskId, { ...claim, token: claim.token ?? token });
        else this.tokens.set(taskId, { epoch: patch.epoch, token, until });
        return message;
      },
      t("board.notice.claimed", { id: taskId }),
    );
  }

  async renew(taskId: string, leaseSeconds?: number): Promise<boolean> {
    const api = this.api();
    const token = this.tokens.get(taskId) ?? this.tokensByTask(taskId);
    if (!api || !token?.token) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    const until = new Date(this.clock() + (leaseSeconds ?? DEFAULT_LEASE_SECONDS) * 1000).toISOString();
    const patch: BoardTaskView = { ...task, claim: { actor: task.claim?.actor ?? "", until } };
    return await this.act(
      taskId,
      "renew",
      patch,
      () => api.boardRenew(taskId, { epoch: token.epoch, token: token.token ?? "", ...(leaseSeconds ? { lease: leaseSeconds } : {}) }),
      (value) => {
        const message = this.mutationMessage(value);
        const untilValue = (value as { until?: unknown })?.until;
        this.tokens.set(taskId, { ...token, ...(typeof untilValue === "string" ? { until: untilValue } : { until }) });
        return message;
      },
      t("board.notice.renewed", { time: boardTimeShort(this.tokens.get(taskId)?.until ?? until) }),
    );
  }

  async release(taskId: string): Promise<boolean> {
    const api = this.api();
    const token = this.tokens.get(taskId) ?? this.tokensByTask(taskId);
    if (!api || !token?.token) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "release",
      { ...task, state: "ready", claim: null },
      () => api.boardRelease(taskId, { epoch: token.epoch, token: token.token }),
      (value) => {
        this.tokens.delete(taskId);
        return this.mutationMessage(value);
      },
      t("board.notice.released", { id: taskId }),
    );
  }

  async forceRelease(taskId: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "release.force",
      { ...task, state: "ready", claim: null },
      () => api.boardRelease(taskId, { force: true }),
      (value) => {
        this.tokens.delete(taskId);
        return this.mutationMessage(value);
      },
      t("board.notice.forceReleased", { id: taskId }),
    );
  }

  async takeover(taskId: string): Promise<boolean> {
    const api = this.api();
    if (!api?.boardTakeover) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "takeover",
      task,
      () => api.boardTakeover!(taskId),
      (value) => {
        const claim = this.mutationClaim(value);
        if (claim) this.tokens.set(taskId, { ...claim, token: claim.token ?? newClaimToken() });
        return this.mutationMessage(value);
      },
      t("board.notice.takeover", { id: taskId }),
    );
  }

  async complete(taskId: string, resultText?: string): Promise<boolean> {
    const api = this.api();
    const token = this.tokens.get(taskId) ?? this.tokensByTask(taskId);
    if (!api || !token?.token) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "complete",
      { ...task, state: "completed", claim: null, result: resultText ?? null },
      () => api.boardComplete(taskId, { epoch: token.epoch, token: token.token ?? "", ...(resultText ? { result: resultText } : {}) }),
      (value) => {
        this.tokens.delete(taskId);
        return this.mutationMessage(value);
      },
      t("board.notice.completed", { id: taskId }),
    );
  }

  async fail(taskId: string, reason: string): Promise<boolean> {
    const api = this.api();
    const token = this.tokens.get(taskId) ?? this.tokensByTask(taskId);
    if (!api || !token?.token) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "fail",
      { ...task, state: "failed", claim: null, reason },
      () => api.boardFail(taskId, { epoch: token.epoch, token: token.token ?? "", reason }),
      (value) => {
        this.tokens.delete(taskId);
        return this.mutationMessage(value);
      },
      t("board.notice.failed", { id: taskId }),
    );
  }

  async block(taskId: string, reason: string, kind?: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    const token = this.tokens.get(taskId);
    const patch: BoardTaskView = {
      ...task,
      state: "blocked",
      claim: null,
      blocked: { reason, ...(kind ? { kind } : {}) },
    };
    return await this.act(
      taskId,
      "block",
      patch,
      () =>
        api.boardBlock(taskId, {
          reason,
          ...(kind ? { kind } : {}),
          ...(token?.token ? { epoch: token.epoch, token: token.token } : {}),
        }),
      (value) => {
        if (token?.token) this.tokens.delete(taskId);
        return this.mutationMessage(value);
      },
      t("board.notice.blocked", { id: taskId }),
    );
  }

  async unblock(taskId: string, replyText?: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "unblock",
      { ...task, state: task.needs.length ? "waiting" : "ready", blocked: null },
      () => api.boardUnblock(taskId, { ...(replyText ? { reply: replyText } : {}) }),
      (value) => this.mutationMessage(value),
      t("board.notice.unblocked"),
    );
  }

  async reopen(taskId: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "reopen",
      { ...task, state: "ready" },
      () => api.boardReopen(taskId),
      (value) => this.mutationMessage(value),
      t("board.notice.reopened", { id: taskId }),
    );
  }

  async assign(taskId: string, actor: string | null): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "assign",
      { ...task, for: actor },
      () => api.boardAssign(taskId, { for: actor }),
      (value) => this.mutationMessage(value),
      actor ? t("board.notice.assigned", { id: taskId }) : t("board.notice.assignedPool", { id: taskId }),
    );
  }

  async setNeeds(taskId: string, needs: string[]): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "needs",
      { ...task, needs: [...needs], state: task.state === "waiting" || task.state === "ready" ? (needs.length ? "waiting" : "ready") : task.state },
      () => api.boardNeeds(taskId, needs),
      (value) => this.mutationMessage(value),
      t("board.notice.needsUpdated"),
    );
  }

  async cancel(taskId: string, reason: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    const task = this.cache().tasks[taskId];
    if (!task) return false;
    return await this.act(
      taskId,
      "cancel",
      { ...task, state: "canceled", claim: null, reason },
      () => api.boardCancel(taskId, { reason }),
      (value) => {
        this.tokens.delete(taskId);
        return this.mutationMessage(value);
      },
      t("board.notice.canceled", { id: taskId }),
    );
  }

  /** The board no longer exposes the deleted superagent command bridge, so
   * there is no `answer` action to send from this client. A blocked task is
   * answered in the super-agent surface; the board sees the resulting reply. */

  /** Whether the transport implements channel administration. The header
   * switcher works without it; the t("board.channel.manage") entry is only shown when the
   * route exists, so it never offers a dead action (issue #187). */
  canManageChannels(): boolean {
    const api = this.api();
    return (
      can("board.manage") &&
      typeof api?.boardChannelAdmin === "function" &&
      typeof api?.boardUpdateChannel === "function" &&
      typeof api?.boardUpdateChannelOwner === "function"
    );
  }

  /** The display label for a channel: the operator alias when one is loaded,
   * otherwise the immutable board path. */
  channelLabel(path: string): string {
    if (!path) return t("board.channel.all");
    const row = this.channelAdmin().find((channel) => channel.path === path);
    if (row?.displayName?.trim()) return row.displayName.trim();
    const publicRow = this.channels().find((channel) => channel.path === path);
    return publicRow?.displayName?.trim() || path;
  }

  /** Whether a channel is archived. The admin list is authoritative for a
   * manager; every other viewer reads the public list's enriched mark. */
  channelArchived(path: string): boolean {
    const row = this.channelAdmin().find((channel) => channel.path === path);
    if (row) return row.archived;
    return this.channels().find((channel) => channel.path === path)?.archived === true;
  }

  /** Channels a new choice may offer. Archived channels stay readable by path
   * (the queue can still filter to one already active), but no create or
   * switch selector offers them (review P2). Pass the current value so a
   * filter keeps showing the channel it is already on. */
  channelChoices(include = ""): BoardChannelView[] {
    return this.channels().filter((channel) => channel.path === include || !this.channelArchived(channel.path));
  }

  /** The active channel is the queue's channel filter; one source (the query
   * state), so the header, the filter bar and the switcher agree. */
  activeChannel(): string {
    return this.query().channel;
  }

  async setActiveChannel(path: string): Promise<void> {
    // State + read + stream only (change keel-embeddable-board-view, slice B2).
    // The address is written by the board surface's query observation (via
    // the runtime), never by the data layer: an embedded view must not touch
    // the host's route, and the app's runtime still writes the URL when the
    // serialized search differs.
    this.applyQuery({ channel: path });
    await this.loadQueue(true);
    this.connectStream();
  }

  /** Load the channel administration view. Permission and unsupported states
   * never issue a request; the sheet keeps the plain list in that case. */
  /** Load once per connection; the board page calls this on route entry so
   * the switcher never needs the sheet to show aliases/hide archives. */
  async ensureChannelAdmin(): Promise<void> {
    if (this.channelAdminLoaded() || this.channelAdminPhase() === "loading") return;
    if (!can("board.manage")) {
      this.channelAdminPhase.set("permission");
      return;
    }
    await this.loadChannelAdmin();
  }

  async loadChannelAdmin(): Promise<void> {
    if (!can("board.manage")) {
      this.channelAdminPhase.set("permission");
      this.channelAdminError.set(null);
      return;
    }
    const api = this.api();
    if (!api?.boardChannelAdmin) {
      this.channelAdminPhase.set("error");
      this.channelAdminError.set({ kind: "network", message: t("board.notice.noChannelAdmin") });
      return;
    }
    this.channelAdminPhase.set("loading");
    this.channelAdminError.set(null);
    try {
      const page = await api.boardChannelAdmin();
      this.channelAdmin.set(page.channels);
      this.channelAdminLoaded.set(true);
      this.channelAdminPhase.set(page.channels.length ? "ready" : "empty");
    } catch (error) {
      const failure = boardFailureOf(error);
      this.channelAdminError.set(failure);
      if (this.channelAdmin().length > 0) {
        // Keep the rows the manager already saw; the sheet shows the error as
        // a stale note instead of blanking the list.
        this.channelAdminPhase.set("ready");
      } else {
        this.channelAdminPhase.set(failure.kind === "permission" ? "permission" : "error");
      }
    }
  }

  /** Rename (display alias; the path is immutable) or archive a channel. */
  async updateChannel(input: { path: string; displayName?: string; archived?: boolean }): Promise<boolean> {
    const api = this.api();
    if (!api?.boardUpdateChannel) return false;
    const key = `${input.path}:update`;
    this.channelAdminBusy.update((current) => ({ ...current, [key]: true }));
    this.channelAdminError.set(null);
    try {
      const updated = await api.boardUpdateChannel(input);
      this.replaceChannelAdmin(updated);
      if (input.archived === true && this.activeChannel() === updated.path) {
        // An archived channel is not an active choice; clear the queue filter
        // so the header does not keep offering it. `setActiveChannel` no
        // longer writes the URL; the surface's query observation does.
        await this.setActiveChannel("");
      }
      this.flash(input.archived === true ? t("board.notice.channelArchived", { path: updated.path }) : input.archived === false ? t("board.notice.channelRestored", { path: updated.path }) : t("board.notice.channelUpdated", { path: updated.path }));
      return true;
    } catch (error) {
      this.channelAdminError.set(boardFailureOf(error));
      return false;
    } finally {
      this.channelAdminBusy.update((current) => {
        const next = { ...current };
        delete next[key];
        return next;
      });
    }
  }

  async updateChannelOwner(path: string, accountId: string, action: "add" | "remove"): Promise<boolean> {
    const api = this.api();
    if (!api?.boardUpdateChannelOwner) return false;
    const key = `${path}:owners`;
    this.channelAdminBusy.update((current) => ({ ...current, [key]: true }));
    this.channelAdminError.set(null);
    try {
      const updated = await api.boardUpdateChannelOwner({ path, accountId, action });
      this.replaceChannelAdmin(updated);
      this.flash(action === "add" ? t("board.notice.ownerAdded") : t("board.notice.ownerRemoved"));
      return true;
    } catch (error) {
      this.channelAdminError.set(boardFailureOf(error));
      return false;
    } finally {
      this.channelAdminBusy.update((current) => {
        const next = { ...current };
        delete next[key];
        return next;
      });
    }
  }

  private replaceChannelAdmin(updated: BoardChannelAdminView): void {
    this.channelAdmin.update((current) => {
      const found = current.some((channel) => channel.path === updated.path);
      return found ? current.map((channel) => (channel.path === updated.path ? updated : channel)) : [...current, updated];
    });
  }

  /** Keep a just-created channel in the choice list even if the follow-up
   * public-list read raced the create. The create response proves it exists,
   * so the new-task sheet can keep the explicit path instead of falling back
   * to another channel. */
  rememberChannel(path: string): void {
    const trimmed = path.trim();
    if (trimmed === "" || this.channels().some((channel) => channel.path === trimmed)) return;
    this.channels.update((rows) => [...rows, { path: trimmed, lastIndex: 0, messages: 0, threads: 0 }]);
  }

  /** Create a channel (POST /v1/board/channels). The creator becomes its owner,
   * so this is the fresh-install bootstrap: the zero-channel empty state can
   * offer a usable workspace with no configuration step (issue #146). The
   * channel list is re-read because the create answer carries no `can` block.
   * Returns the channel path, or null (the failure is in actionError). */
  async createChannel(path: string): Promise<string | null> {
    const api = this.api();
    const create = api?.boardCreateChannel?.bind(api);
    if (!api || !create) return null;
    const normalized = path.trim().replace(/^\/+|\/+$/g, "");
    if (!normalized) return null;
    this.actionInFlight.set({ taskId: "channel", move: "create" });
    this.actionError.set(null);
    try {
      const created = await create(normalized);
      const page = await api.boardChannels(undefined, 100);
      this.channels.set(page.channels);
      this.channelsLoaded.set(true);
      this.cache.set(mergeChannels(this.cache(), page.channels));
      if (this.channelAdminPhase() === "ready" || this.channelAdminPhase() === "empty") {
        void this.loadChannelAdmin();
      }
      this.flash(t("board.notice.channelCreated", { path: created.path }));
      return created.path;
    } catch (error) {
      this.actionError.set({ taskId: "channel", move: "create", failure: boardFailureOf(error) });
      return null;
    } finally {
      this.actionInFlight.set(null);
    }
  }

  /** A new task (the NewTask sheet). Returns the new root id. */
  async createTask(input: {
    channel: string;
    text: string;
    labels?: Record<string, string>;
    needs?: string[];
    for?: string | null;
    claim?: boolean;
    lease?: number;
  }): Promise<string | null> {
    const api = this.api();
    if (!api) return null;
    const token = input.claim ? newClaimToken() : undefined;
    const fingerprint = JSON.stringify([
      input.channel,
      input.text,
      input.labels ?? {},
      input.needs ?? [],
      input.for ?? null,
      input.claim === true,
      input.lease ?? null,
    ]);
    if (!this.newTaskKey || this.newTaskKey.fingerprint !== fingerprint) {
      this.newTaskKey = {
        fingerprint,
        key: `ui-new-${Date.now()}-${++this.idempotencySeq}`,
      };
    }
    const idempotencyKey = this.newTaskKey.key;
    this.actionInFlight.set({ taskId: "new", move: "create" });
    this.actionError.set(null);
    try {
      const value = await api.boardCreateTask({
        ...input,
        ...(token ? { token } : {}),
        idempotencyKey,
      });
      const message = value.message;
      if (message) {
        this.cache.set(mergeMessage(this.cache(), message));
        if (message.task) {
          this.cache.set(mergeTask(this.cache(), message.id, message.task));
          this.queueIds.update((ids) => insertQueueId(ids, message.id));
        }
        if (value.claim && token) this.tokens.set(message.id, { ...value.claim, token: value.claim.token ?? token });
        this.newTaskKey = null;
        this.flash(t("board.notice.taskCreated", { id: message.id }));
        return message.id;
      }
      return null;
    } catch (error) {
      const failure = boardFailureOf(error);
      this.actionError.set({ taskId: "new", move: "create", failure });
      return null;
    } finally {
      this.actionInFlight.set(null);
    }
  }

  /** A claim that answers an auth/token situation from another path; looks a
   * token up by the task's claim actor when a page was restored. */
  private tokensByTask(taskId: string): BoardTaskClaim | undefined {
    return this.tokens.get(taskId);
  }

  /** Re-read one task through the augmented GET after an SSE frame carried
   * no Phase 2 fields. Per-task tokens keep two events from racing. */
  private async augmentTask(id: string): Promise<void> {
    const api = this.api();
    if (!api) return;
    const token = (this.augmentTokens.get(id) ?? 0) + 1;
    this.augmentTokens.set(id, token);
    try {
      const view = await api.boardThread(id);
      if (this.augmentTokens.get(id) !== token) return;
      this.mergeThreadView(view);
    } catch {
      /* keep the conservative interim view; a later event or manual refresh retries */
    } finally {
      if (this.augmentTokens.get(id) === token) {
        this.augmenting.update((current) => {
          const next = { ...current };
          delete next[id];
          return next;
        });
      }
    }
  }

  // ---- stream -------------------------------------------------------------

  /** Advance the replay cursor; a stale page read from a concurrent reconcile
   * must never move `Last-Event-ID` backwards. */
  private advanceLiveCursor(cursor: string | undefined): void {
    if (!cursor) return;
    const current = this.liveCursor();
    if (!current) {
      this.liveCursor.set(cursor);
      return;
    }
    if (compareBoardRef(cursor, current) > 0) this.liveCursor.set(cursor);
  }

  private connectStream(manual = false): void {
    const api = this.api();
    if (!api) return;
    this.closeStream?.();
    this.seen.clear();
    this.liveStatus.set("connecting");
    this.closeStream = api.boardStream({
      after: this.liveCursor() || undefined,
      query: queryToTaskQuery(this.query()),
      onState: (status, attempt) => {
        const was = this.liveStatus();
        // A manual reconnect starts a fresh transport attempt counter; keep
        // the UI in 重连中 (not 连接中) until the first frame proves recovery.
        const next = status === "connecting" && attempt === 0 && manual ? "reconnecting" : status;
        this.liveStatus.set(next);
        this.liveAttempt.set(attempt);
        if (next === "live" && (manual || was === "reconnecting" || was === "offline")) {
          this.flash(t("board.notice.liveResumed"));
          void this.loadQueue(true);
          if (this.threadId()) void this.refreshThread();
        }
      },
      onFrame: (frame) => this.mergeFrame(frame),
    });
  }

  /** Roots whose SSE task view lacked Phase 2 fields and are being re-read
   * through the augmented GET path. */
  readonly augmenting = signal<Record<string, boolean>>({});

  /** Test seam: deliver one SSE frame through the same cursor/seen gates as
   * the live feed. A test can prove hidden/duplicate/out-of-order frames do
   * not overwrite the queue. */
  applyFrameForTest(frame: { id: string; event: BoardEventView | null }): void {
    this.mergeFrame(frame);
  }

  private mergeFrame(frame: { id: string; event: BoardEventView | null }): void {
    if (this.seen.has(frame.id)) return;
    const current = this.liveCursor();
    if (current && compareBoardRef(frame.id, current) <= 0) return;
    this.seen.add(frame.id);
    this.liveCursor.set(frame.id);
    if (!frame.event) {
      // A hidden event advances the cursor only.
      return;
    }
    this.lastEventAt.set(Date.now());
    let cache = this.cache();
    const event = frame.event;
    const incoming = event.message;
    if (incoming) {
      let effective = incoming;
      let needsAugment = false;
      const cachedTask = cache.tasks[incoming.id];
      if (incoming.task && cachedTask && cachedTask.moves !== undefined && incoming.task.moves === undefined) {
        // The SSE feed carries the board's raw projection; `moves` and
        // `archived` exist only on the augmented GET response. Treat such an
        // event as an invalidation: keep viewer-dependent facts, prune the
        // old moves to the new state (never show an illegal claim), and
        // refetch the task through the augmented read.
        const interim: BoardTaskView = {
          ...incoming.task,
          moves: interimMovesForState(cachedTask, incoming.task),
          ...(cachedTask.archived !== undefined ? { archived: cachedTask.archived } : {}),
          ...(cachedTask.origin ? { origin: cachedTask.origin } : {}),
          ...(cachedTask.copies ? { copies: cachedTask.copies } : {}),
        };
        effective = { ...incoming, task: interim };
        needsAugment = true;
      }
      const activeThread = this.threadId();
      const belongs = activeThread ? effective.id === activeThread || effective.re === activeThread : false;
      if (belongs) {
        cache = mergeMessage(cache, effective);
        const thread = activeThread ? cache.threads[activeThread] : undefined;
        if (
          thread &&
          effective.id !== activeThread &&
          !thread.replies.some((reply: BoardMessageView) => reply.id === effective.id)
        ) {
          // A reply we did not have: the server may have trimmed the page.
          // Refetch rather than leave a hole.
          void this.refreshThread();
        }
      } else {
        cache = mergeMessage(cache, effective);
      }
      this.cache.set(cache);
      if (needsAugment) {
        this.augmenting.update((current) => ({ ...current, [incoming.id]: true }));
        void this.augmentTask(incoming.id);
      }
      // A root's task drives the queue's membership. Only re-evaluate when the
      // event carries a task root; replies leave the row alone.
      if (effective.task) {
        const row = queueRowOf(this.cache(), incoming.id);
        const ids = this.queueIds();
        if (row) {
          const inQuery = matchesBoardQuery(this.cache(), row, this.query(), Date.now(), this.projectActorSet());
          if (inQuery && !ids.includes(row.id)) this.queueIds.set(insertQueueId(ids, row.id));
          if (!inQuery && ids.includes(row.id)) this.queueIds.set(ids.filter((id) => id !== row.id));
        } else if (ids.includes(effective.id)) {
          this.queueIds.set(ids.filter((id) => id !== effective.id));
        }
      }
    }
  }

  // ---- sync ---------------------------------------------------------------

  /** `board.manage` is the sync/automation gate; an account without it gets
   * the permission face without an API call. */
  canManage(): boolean {
    return can("board.manage");
  }

  /** Whether this transport can write the tenant sync switch. An older board
   * transport keeps the read-only badge; no dead switch is offered. */
  canSwitchSync(): boolean {
    const api = this.api();
    return this.canManage() && typeof api?.boardSyncSetEnabled === "function";
  }

  async loadSync(): Promise<void> {
    if (!this.canManage()) {
      this.syncPhase.set("permission");
      this.syncError.set(null);
      return;
    }
    const api = this.api();
    if (!api) {
      this.syncPhase.set("error");
      this.syncError.set({ kind: "network", message: t("board.notice.noTransport") });
      return;
    }
    this.syncPhase.set("loading");
    this.syncError.set(null);
    try {
      // The status read stays available while sync is off (it is the switch's
      // own read), so the disabled face uses the server's value instead of
      // inferring it from a 404. Every other sync read is still gated.
      const status = await api.boardSyncStatus();
      if (status.syncEnabled === false) {
        this.sync.set(null);
        this.syncPhase.set("disabled");
        this.syncStale.set(false);
        return;
      }
      const [entries, inbox, failures, credentials] = await Promise.all([
        api.boardSyncEntries(),
        api.boardSyncInbox(),
        api.boardSyncFailures(),
        api.boardSyncCredentials
          ? api.boardSyncCredentials().catch(() => null)
          : Promise.resolve(null),
      ]);
      const credentialMap: Record<string, BoardSyncCredentialView> = {};
      for (const entry of credentials?.entries ?? []) credentialMap[entry.key] = entry;
      this.sync.set({
        entries: entries.entries,
        status,
        dead: inbox.dead,
        failures: failures.failures,
        credentials: credentialMap,
        credentialsKnown: credentials !== null,
      });
      this.syncPhase.set(entries.entries.length || status.keys.length ? "ready" : "empty");
      this.syncStale.set(false);
    } catch (error) {
      const failure = boardFailureOf(error);
      this.syncError.set(failure);
      if (failure.kind === "sync_disabled") {
        // The tenant switch is off: every sync route answers 404 sync_disabled.
        // That is a configuration state, not an unhealthy entry, so the panel
        // renders the disabled face instead of an error/retry loop.
        this.sync.set(null);
        this.syncPhase.set("disabled");
      } else if (this.sync()) {
        this.syncStale.set(true);
        this.syncPhase.set("ready");
      } else {
        this.syncPhase.set(failure.kind === "permission" ? "permission" : "error");
      }
    }
  }

  /** Flip the tenant's board.sync.enabled switch (issue #197). The UI face is
   * optimistic; a failed write restores the previous data/phase and surfaces
   * the failure, so the switch never claims a state the server refused. */
  async setSyncEnabled(enabled: boolean): Promise<boolean> {
    const api = this.api();
    if (!api?.boardSyncSetEnabled || !this.canManage()) return false;
    const previous = this.sync();
    const previousPhase = this.syncPhase();
    const previousError = this.syncError();
    this.syncSwitchBusy.set(true);
    this.syncSwitchError.set(null);
    if (previous) {
      this.sync.set({ ...previous, status: { ...previous.status, syncEnabled: enabled } });
    }
    try {
      const result = await api.boardSyncSetEnabled(enabled);
      const effective = result.syncEnabled;
      if (previous) {
        this.sync.set({ ...previous, status: { ...previous.status, syncEnabled: effective } });
      }
      this.flash(effective ? t("board.notice.syncEnabled") : t("board.notice.syncDisabled"));
      // Re-read so the page reflects the real routes (entries vanish when the
      // switch is off; the disabled face appears instead of an empty success).
      await this.loadSync();
      return true;
    } catch (error) {
      // Roll back to the exact face the reader saw before the attempt.
      this.sync.set(previous);
      this.syncPhase.set(previousPhase);
      this.syncError.set(previousError);
      this.syncSwitchError.set(boardFailureOf(error));
      this.flash(t("board.notice.syncToggleFailed"), "warning");
      return false;
    } finally {
      this.syncSwitchBusy.set(false);
    }
  }

  async retryInbox(id: string, key: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    this.syncRetrying.update((current) => ({ ...current, [id]: true }));
    try {
      await api.boardSyncRetryInbox(id, key);
      await this.loadSync();
      this.flash(t("board.notice.requeued"));
      return true;
    } catch (error) {
      this.syncError.set(boardFailureOf(error));
      return false;
    } finally {
      this.syncRetrying.update((current) => {
        const next = { ...current };
        delete next[id];
        return next;
      });
    }
  }

  async retryOutbox(id: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    this.syncRetrying.update((current) => ({ ...current, [id]: true }));
    try {
      await api.boardSyncRetryOutbox(id);
      await this.loadSync();
      this.flash(t("board.notice.requeued"));
      return true;
    } catch (error) {
      this.syncError.set(boardFailureOf(error));
      return false;
    } finally {
      this.syncRetrying.update((current) => {
        const next = { ...current };
        delete next[id];
        return next;
      });
    }
  }

  /** Retry every dead letter of the selected key (or every key). */
  async retryAllDead(): Promise<void> {
    const data = this.sync();
    if (!data) return;
    const key = this.syncInboxKey();
    const dead = data.dead.filter((item) => !key || item.key === key);
    for (const item of dead) await this.retryInbox(item.id, item.key);
    const failed = data.failures.filter((item) => !key || item.key === key);
    for (const item of failed) await this.retryOutbox(item.delivery);
  }

  // ---- automation ---------------------------------------------------------

  async loadAutomation(): Promise<void> {
    if (!this.canManage()) {
      this.automationPhase.set("permission");
      this.automationError.set(null);
      return;
    }
    const api = this.api();
    if (!api) {
      this.automationPhase.set("error");
      this.automationError.set({ kind: "network", message: t("board.notice.noTransport") });
      return;
    }
    this.automationPhase.set("loading");
    this.automationError.set(null);
    try {
      const [watchers, schedules] = await Promise.all([api.boardWatchers(), api.boardSchedules()]);
      this.automation.set({ watchers: watchers.watchers, schedules: schedules.schedules });
      this.automationPhase.set(watchers.watchers.length || schedules.schedules.length ? "ready" : "empty");
      this.automationStale.set(false);
    } catch (error) {
      const failure = boardFailureOf(error);
      this.automationError.set(failure);
      if (this.automation()) {
        this.automationStale.set(true);
        this.automationPhase.set("ready");
      } else {
        this.automationPhase.set(failure.kind === "permission" ? "permission" : "error");
      }
    }
  }

  async createWatcher(input: {
    channel: string;
    text: string;
    types?: string[];
    labels?: Record<string, string>;
    bot?: string;
  }): Promise<boolean> {
    const api = this.api();
    if (!api?.boardWatcherCreate) return false;
    this.automationBusy.update((current) => ({ ...current, "new-watcher": true }));
    this.automationError.set(null);
    try {
      await api.boardWatcherCreate(input);
      await this.loadAutomation();
      this.flash(t("board.notice.watcherCreated"));
      return true;
    } catch (error) {
      this.automationError.set(boardFailureOf(error));
      return false;
    } finally {
      this.automationBusy.update((current) => {
        const next = { ...current };
        delete next["new-watcher"];
        return next;
      });
    }
  }

  async createSchedule(input: {
    channel: string;
    text: string;
    everySeconds?: number;
    times?: number;
    labels?: Record<string, string>;
  }): Promise<boolean> {
    const api = this.api();
    if (!api?.boardScheduleCreate) return false;
    this.automationBusy.update((current) => ({ ...current, "new-schedule": true }));
    this.automationError.set(null);
    try {
      await api.boardScheduleCreate(input);
      await this.loadAutomation();
      this.flash(t("board.notice.scheduleCreated"));
      return true;
    } catch (error) {
      this.automationError.set(boardFailureOf(error));
      return false;
    } finally {
      this.automationBusy.update((current) => {
        const next = { ...current };
        delete next["new-schedule"];
        return next;
      });
    }
  }

  async setWatcherEnabled(id: string, enabled: boolean): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    this.automationBusy.update((current) => ({ ...current, [id]: true }));
    const before = this.automation();
    if (before) {
      this.automation.set({
        ...before,
        watchers: before.watchers.map((watcher) => (watcher.id === id ? { ...watcher, enabled } : watcher)),
      });
    }
    try {
      const updated = await api.boardWatcherEnable(id, enabled);
      const data = this.automation();
      if (data) {
        this.automation.set({
          ...data,
          watchers: data.watchers.map((watcher) => (watcher.id === id ? { ...watcher, ...updated } : watcher)),
        });
      }
      this.flash(enabled ? t("board.notice.watcherEnabled", { id }) : t("board.notice.watcherDisabled", { id }));
      return true;
    } catch (error) {
      if (before) this.automation.set(before);
      this.automationError.set(boardFailureOf(error));
      this.flash(t("board.notice.toggleFailed"), "warning");
      return false;
    } finally {
      this.automationBusy.update((current) => {
        const next = { ...current };
        delete next[id];
        return next;
      });
    }
  }

  async setScheduleEnabled(id: string, enabled: boolean): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    this.automationBusy.update((current) => ({ ...current, [id]: true }));
    const before = this.automation();
    if (before) {
      this.automation.set({
        ...before,
        schedules: before.schedules.map((schedule) =>
          schedule.id === id
            ? { ...schedule, status: enabled ? "pending" : "disabled", nextRunAt: schedule.nextRunAt }
            : schedule,
        ),
      });
    }
    try {
      const updated = await api.boardScheduleEnable(id, enabled);
      const data = this.automation();
      if (data) {
        this.automation.set({
          ...data,
          schedules: data.schedules.map((schedule) => (schedule.id === id ? { ...schedule, ...updated } : schedule)),
        });
      }
      this.flash(enabled ? t("board.notice.scheduleResumed") : t("board.notice.schedulePaused"));
      return true;
    } catch (error) {
      if (before) this.automation.set(before);
      this.automationError.set(boardFailureOf(error));
      this.flash(t("board.notice.toggleFailed"), "warning");
      return false;
    } finally {
      this.automationBusy.update((current) => {
        const next = { ...current };
        delete next[id];
        return next;
      });
    }
  }

  async cancelSchedule(id: string, reason = t("board.auto.cancelReasonDefault")): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    this.automationBusy.update((current) => ({ ...current, [id]: true }));
    const status = this.automation()?.schedules.find((schedule) => schedule.id === id)?.status;
    try {
      const updated = await api.boardScheduleCancel(id, { reason, status });
      const data = this.automation();
      if (data) {
        // A dead plan is removed (`null`); a live plan answers its canceled
        // view and stays in the list.
        const schedules = updated
          ? data.schedules.map((schedule) => (schedule.id === id ? { ...schedule, ...updated } : schedule))
          : data.schedules.filter((schedule) => schedule.id !== id);
        this.automation.set({ ...data, schedules });
      }
      this.flash(t("board.notice.scheduleCanceled"));
      return true;
    } catch (error) {
      this.automationError.set(boardFailureOf(error));
      return false;
    } finally {
      this.automationBusy.update((current) => {
        const next = { ...current };
        delete next[id];
        return next;
      });
    }
  }

  async retryWatcherDelivery(watcherId: string, seq: string): Promise<boolean> {
    const api = this.api();
    if (!api) return false;
    try {
      await api.boardWatcherRetryDelivery(watcherId, seq);
      await this.loadAutomation();
      await this.loadWatcherDeliveries(watcherId);
      this.flash(t("board.notice.requeued"));
      return true;
    } catch (error) {
      this.automationError.set(boardFailureOf(error));
      return false;
    }
  }

  /** The watcher's recent deliveries (read-only). */
  async loadWatcherDeliveries(id: string): Promise<void> {
    const api = this.api();
    if (!api) return;
    this.watcherDeliveryBusy.set(id);
    try {
      const result = await api.boardWatcherDeliveries(id);
      this.watcherDeliveries.update((current) => ({ ...current, [id]: result.deliveries }));
      if (result.depth) this.watcherDeliveryDepth.update((current) => ({ ...current, [id]: result.depth! }));
    } catch (error) {
      this.automationError.set(boardFailureOf(error));
    } finally {
      this.watcherDeliveryBusy.set(null);
    }
  }

  /** Retry every dead delivery of one watcher (the row's own action). */
  async retryWatcherDead(id: string): Promise<void> {
    const api = this.api();
    if (!api) return;
    this.watcherDeliveryBusy.set(id);
    try {
      const result = await api.boardWatcherDeliveries(id);
      this.watcherDeliveries.update((current) => ({ ...current, [id]: result.deliveries }));
      if (result.depth) this.watcherDeliveryDepth.update((current) => ({ ...current, [id]: result.depth! }));
      for (const delivery of result.deliveries) {
        if (delivery.state === "dead" || delivery.lastError) {
          await api.boardWatcherRetryDelivery(id, delivery.event);
        }
      }
      await this.loadAutomation();
      this.flash(t("board.notice.requeued"));
    } catch (error) {
      this.automationError.set(boardFailureOf(error));
    } finally {
      this.watcherDeliveryBusy.set(null);
    }
  }

  // ---- misc ---------------------------------------------------------------

  flash(text: string, tone: BoardNotice["tone"] = "success"): void {
    this.notice.set({ tone, text });
    if (this.noticeTimer !== undefined) clearTimeout(this.noticeTimer);
    this.noticeTimer = setTimeout(() => this.notice.set(null), 4000) as unknown as number;
  }

  dismissNotice(): void {
    this.notice.set(null);
  }

  private startClock(): void {
    if (this.clockTimer !== undefined) return;
    this.clock.set(Date.now());
    this.clockTimer = setInterval(() => this.clock.set(Date.now()), 1000) as unknown as number;
  }
}

/** The token map is keyed by the root id. */
export const boardStore = new BoardStoreImpl();
export { BoardStoreImpl as BoardStore };
export type { BoardApi, BoardEventView, BoardMessageView, BoardTaskView, BoardThreadView, BoardClaimView };
