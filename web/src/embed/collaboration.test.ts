// The collaboration rail's session boundary — change keel-embeddable-chat-view.
//
// A read for session A may still be in flight when the host opens B. The rail
// must not draw A's late answer into B, and B must not be blocked behind A's
// request. This exercises the generation/loading-key fix directly (the TUI
// harness only proves the steady state).
import { expect, test } from "nsh/test";
import { collaborationAccess } from "./collaboration";
import { store } from "../data/store";
import type { IdentityApi } from "../data/identity-api";
import type { TeamTaskView } from "../data/contract";

const task = (taskId: string, sessionId: string): TeamTaskView => ({
  taskId,
  sessionId,
  title: taskId,
  status: "in_progress",
  origin: "subagent",
  createdAt: "2026-12-03T00:00:00Z",
  updatedAt: "2026-12-03T00:00:00Z",
});

const tick = (ms = 0) => new Promise<void>((resolve) => setTimeout(resolve, ms));

test("collaboration: a late answer for the previous session never lands in the new one", async () => {
  let resolveA!: (value: { tasks: TeamTaskView[]; hasMore: boolean }) => void;
  let resolveB!: (value: { tasks: TeamTaskView[]; hasMore: boolean }) => void;
  const a = new Promise<{ tasks: TeamTaskView[]; hasMore: boolean }>((resolve) => {
    resolveA = resolve;
  });
  const b = new Promise<{ tasks: TeamTaskView[]; hasMore: boolean }>((resolve) => {
    resolveB = resolve;
  });
  store.setIdentityTransport({
    async listAccounts() {
      return { items: [], limit: 100, hasMore: false };
    },
    teamTasks(sessionId: string) {
      return sessionId === "session-a" ? a : b;
    },
    async listSubagents() {
      return [];
    },
  } as unknown as IdentityApi);

  collaborationAccess.ensure("session-a", true, true);
  await tick();
  // The host switches before A answers: B starts its own read instead of
  // queueing behind the in-flight A.
  collaborationAccess.ensure("session-b", true, true);

  resolveA({ tasks: [task("a-task", "session-a")], hasMore: false });
  await tick();
  expect(collaborationAccess.tasks()).toEqual([]);

  resolveB({ tasks: [task("b-task", "session-b")], hasMore: false });
  await tick(10);
  expect(collaborationAccess.sessionId()).toBe("session-b");
  expect(collaborationAccess.tasks().map((row) => row.taskId)).toEqual(["b-task"]);
  expect(collaborationAccess.phase()).toBe("ready");

  store.setIdentityTransport(null);
});
