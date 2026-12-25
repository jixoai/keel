// The collaboration rail's data — change keel-embeddable-chat-view.
//
// Full collaboration is the captain conversation plus the member task cards
// (`GET /v1/sessions/{id}/team-tasks`) and the subagent records
// (`GET /v1/subagents`). The rail is read-only: it never writes task or run
// state, and a row's only action is a navigation event the host may ignore.
//
// This module is deliberately separate from `data/tasks.ts`: the task panel is
// the run page's tree/event/resource projection, while this rail is the
// session's own short collaboration list. The two reuse the same transport and
// the same labels, never each other's state.
import { signal } from "nsh";
import type { TeamTaskView } from "../data/contract";
import type { SubagentView } from "../data/bots-wire";
import { cardOriginLabel, cardStatusLabel } from "../data/tasks";
import { store } from "../data/store";
import { errorMessageOf } from "../data/http";

export type CollaborationPhase = "idle" | "loading" | "ready" | "unsupported" | "error";

const failureOf = (error: unknown): string =>
  error instanceof Error && error.message ? error.message : errorMessageOf(error);

/** A subagent status in the rail's words. An unknown token stays its own text. */
export function subagentStatusLabel(status: string): string {
  switch (status.toLowerCase()) {
    case "running":
    case "active":
    case "in_progress":
      return "运行中";
    case "completed":
    case "done":
    case "succeeded":
      return "完成";
    case "failed":
    case "error":
      return "失败";
    case "cancelled":
    case "canceled":
    case "stopped":
      return "已停止";
    case "pending":
    case "queued":
      return "等待";
    default:
      return status || "未知";
  }
}

/** The depth line the run page uses (`depth N/M`), with the two special caps
 * spelled out; a fork/task record without a depth stays outside it. */
export function subagentDepthLabel(record: SubagentView): string {
  if (record.origin === "fork") return "分叉不计";
  if (record.depth === undefined) return "";
  const max = record.maxDepth;
  if (max === undefined) return `depth ${record.depth}`;
  if (max < 0) return `depth ${record.depth}/-1 · 不限`;
  if (max === 0) return `depth ${record.depth}/0 · 禁止派生`;
  return `depth ${record.depth}/${max}`;
}

class CollaborationAccess {
  readonly phase = signal<CollaborationPhase>("idle");
  readonly error = signal<string | null>(null);
  readonly tasks = signal<TeamTaskView[]>([]);
  readonly subagents = signal<SubagentView[]>([]);
  readonly sessionId = signal<string | null>(null);
  /** The read's generation: a late answer for a previous session/visibility
   * must not draw into the current rail. */
  private token = 0;
  private attempted = new Set<string>();
  /** The key of the read currently in flight. A newer key may start its own
   * read (it bumps the generation and invalidates the older one), so this is a
   * dedupe for the same read, not a global lock. */
  private loadingKey: string | null = null;

  private keyOf(sessionId: string, team: boolean, subagents: boolean): string {
    return `${sessionId}|${team ? "team" : "-"}|${subagents ? "sub" : "-"}`;
  }

  ensure(sessionId: string, team: boolean, subagents: boolean): void {
    if (!sessionId || (!team && !subagents)) return;
    if (this.sessionId() !== sessionId) {
      // Abandon the previous session's read before clearing its rows: its
      // answer is late the moment the session changed (the generation bump
      // makes every pending continuation a no-op), and the new session must
      // still start its own read instead of queueing behind the old one.
      this.token += 1;
      this.loadingKey = null;
      this.tasks.set([]);
      this.subagents.set([]);
      this.error.set(null);
      this.attempted.clear();
      this.phase.set("idle");
      this.sessionId.set(sessionId);
    }
    const key = this.keyOf(sessionId, team, subagents);
    if (this.attempted.has(key)) return;
    if (this.loadingKey === key) return;
    this.attempted.add(key);
    void this.load(sessionId, team, subagents);
  }

  retry(sessionId: string, team: boolean, subagents: boolean): void {
    this.attempted.clear();
    this.token += 1;
    this.loadingKey = null;
    this.ensure(sessionId, team, subagents);
  }

  private async load(sessionId: string, team: boolean, subagents: boolean): Promise<void> {
    const token = ++this.token;
    this.loadingKey = this.keyOf(sessionId, team, subagents);
    this.phase.set("loading");
    this.error.set(null);
    try {
      const api = store.identityApi();
      let teamSupported = false;
      let subagentSupported = false;
      let failure: string | null = null;
      let tasks: TeamTaskView[] = [];
      let records: SubagentView[] = [];

      if (team) {
        if (!api?.teamTasks) {
          // No projection: the section says so, not "no members".
        } else {
          teamSupported = true;
          try {
            const page = await api.teamTasks(sessionId, 100);
            if (token !== this.token) return;
            tasks = page.tasks ?? [];
          } catch (error) {
            if (token !== this.token) return;
            failure = failureOf(error);
          }
        }
      }

      if (subagents) {
        if (!api?.listSubagents) {
          // Same rule as team: no read, no invented rows.
        } else {
          subagentSupported = true;
          try {
            records = await api.listSubagents(sessionId, 100);
            if (token !== this.token) return;
          } catch {
            // The durable tree answers the same delegation facts when the warm
            // registry is cold or the parent listing is refused.
            try {
              records = api.listSubagentTree ? await api.listSubagentTree(sessionId, 100) : [];
              if (token !== this.token) return;
            } catch (error) {
              if (token !== this.token) return;
              failure = failure ?? failureOf(error);
            }
          }
        }
      }

      this.tasks.set(tasks);
      this.subagents.set(records);
      this.error.set(failure);
      if (!teamSupported && !subagentSupported) {
        this.phase.set("unsupported");
        return;
      }
      this.phase.set("ready");
    } finally {
      // Only the generation that still owns the rail clears its loading key;
      // an abandoned read must not unlock or overwrite the newer read.
      if (token === this.token) this.loadingKey = null;
    }
  }
}

export const collaborationAccess = new CollaborationAccess();

/** The rail's task status: reuses the task log's own labels. */
export const teamTaskStatusLabel = (task: TeamTaskView): string => cardStatusLabel(task.status);
/** The rail's task origin: reuses the task log's own labels. */
export const teamTaskOriginLabel = (task: TeamTaskView): string => cardOriginLabel(task.origin);
