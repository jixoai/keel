// Project × Board read-only embedding (change keel-project-board-embedding).
//
// The Owner model has no `boards.project_id`: Board is a keel-board tenant
// channel path, and an explicit Project ↔ channel mapping is a later schema
// change (see the change proposal). Until then the two surfaces compose
// existing facts:
//
//   - Project: explicit members plus the Bots of linked Sessions.
//   - Board: a Bot actor's `handle` is its Bot ID; a task's `by` / `owner` /
//     `for` are actor IDs.
//
// Every function here is pure so the attribution (and its rejection) can be
// pinned without a host. The Board screens own the transport and the live
// cache; this module only answers "which rows belong to this Project's Bots".
import type { SessionSummary } from "./contract";
import type { BoardActorView, BoardCache, BoardTaskView } from "./board-wire";
import { compareBoardRef } from "./board-wire";

/** The fields of a Project detail the embedding reads. Keeping the shape local
 * avoids importing the Work API into the Board data layer. */
export interface ProjectBoardProject {
  members: Array<{ botId: string }>;
  sessionIds: string[];
}

/** One Board task as the Project surface shows it (the root is the thread). */
export interface ProjectBoardTask {
  id: string;
  channel: string;
  title: string;
  state: string;
  replies: number;
  createdAt: string;
  task: BoardTaskView;
}

export interface ProjectBoardChannel {
  path: string;
  tasks: ProjectBoardTask[];
}

export interface ProjectBoardWork {
  channels: ProjectBoardChannel[];
  tasks: ProjectBoardTask[];
}

/** The Project's Bots: explicit members plus the Bots of its linked Sessions.
 * A shared Session is not the Project's own work (the Work projection excludes
 * it too), so it contributes no Bot. */
export function projectWorkBotIds(
  project: ProjectBoardProject,
  sessions: SessionSummary[],
): string[] {
  const ids = new Set(project.members.map((member) => member.botId).filter(Boolean));
  const bySession = new Map(sessions.map((row) => [row.sessionId, row]));
  for (const sessionId of project.sessionIds) {
    const row = bySession.get(sessionId);
    if (!row || row.sharedWithMe === true) continue;
    if (row.bot?.id) ids.add(row.bot.id);
  }
  return [...ids];
}

/** Board actor IDs for the Project's Bots. A Board Bot actor's handle is the
 * Bot ID (boardintegration.Identity sets `Handle: bot.ID`), so a handle match is
 * the one stable join; a Bot with no visible Board content simply has no actor
 * and therefore no work. */
export function projectBoardActorIds(
  actors: Array<BoardActorView & { id: string }>,
  botIds: string[],
): string[] {
  const wanted = new Set(botIds.filter(Boolean));
  const ids: string[] = [];
  for (const actor of actors) {
    if (!actor.handle || !wanted.has(actor.handle)) continue;
    if (!actor.id) continue;
    ids.push(actor.id);
  }
  return [...new Set(ids)];
}

/** Does one task belong to the Project's Bots? Attribution is exactly the
 * task's three actor fields; the creator's identity is not inferred from a
 * message body, a label or a channel name. */
export function projectTaskMatches(
  task: Pick<BoardTaskView, "by" | "owner" | "for">,
  actorIds: ReadonlySet<string>,
): boolean {
  if (actorIds.size === 0) return false;
  if (task.by && actorIds.has(task.by)) return true;
  if (task.owner && actorIds.has(task.owner)) return true;
  return !!task.for && actorIds.has(task.for);
}

const titleOf = (text: string): string => (text.split("\n")[0] ?? "").trim();

/** Group the loaded queue into the Project's Board work. Channels are sorted by
 * path; rows newest first, matching the Project surface's "latest work" read.
 * The queue window is the caller's: a row outside the loaded ids is not
 * invented. */
export function projectBoardWorkOf(
  cache: BoardCache,
  ids: string[],
  actorIds: ReadonlySet<string>,
): ProjectBoardWork {
  const tasks: ProjectBoardTask[] = [];
  for (const id of ids) {
    const message = cache.messages[id];
    const task = cache.tasks[id];
    if (!message || !task || task.archived === true) continue;
    if (!projectTaskMatches(task, actorIds)) continue;
    const thread = cache.threads[id];
    tasks.push({
      id,
      channel: message.channel,
      title: titleOf(message.text),
      state: task.state,
      replies: thread?.replyCount ?? thread?.replies.length ?? 0,
      createdAt: message.createdAt,
      task,
    });
  }
  tasks.sort((left, right) => compareBoardRef(right.id, left.id));
  const byChannel = new Map<string, ProjectBoardTask[]>();
  for (const row of tasks) {
    const list = byChannel.get(row.channel) ?? [];
    list.push(row);
    byChannel.set(row.channel, list);
  }
  const channels = [...byChannel.entries()]
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([path, rows]) => ({ path, tasks: rows }));
  return { channels, tasks };
}
