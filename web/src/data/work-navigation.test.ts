import { afterEach, expect, test } from "nsh/test";
import type { SessionSummary } from "./contract";
import { KeelApiError } from "./http";
import { resetPermissions, setEffectivePermissions } from "./permissions";
import { workNavigation, botActivityAt, projectLatestSession, sessionsNewestFirst, visibleSharedSessions, visibleWorkSessions } from "./work-navigation";
import type { PinSnapshot, ProjectDetail, WorkApi, WorkProject } from "./work-contract";

const project: WorkProject = {
  projectId: "project-a", name: "项目 A", description: "", logo: {}, createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-01T00:00:00Z",
};
const initialDetail: ProjectDetail = {
  project,
  members: [],
  sessionIds: ["session-linked"],
};
const initialPins: PinSnapshot = { sortVersion: 4, pins: [{ sessionId: "session-old", pinnedAt: "2026-12-01T00:00:00Z", sortKey: 10, sortVersion: 4 }] };
const grant = () => setEffectivePermissions({
  "session.read": "tenant", "session.pin": "tenant", "project.read": "tenant", "project.manage": "tenant",
}, false);

function apiFor(detail: ProjectDetail = { ...initialDetail, members: [...initialDetail.members], sessionIds: [...initialDetail.sessionIds] }): WorkApi {
  return {
    async listProjects() { return [project]; },
    async getProjectDetail() { return detail; },
    async createProject() { return project; },
    async addProjectMember(_projectId, botId) { detail.members = [...detail.members, { botId }]; },
    async removeProjectMember(_projectId, botId) { detail.members = detail.members.filter((member) => member.botId !== botId); },
    async listSessionPins() { return initialPins; },
    async pinSession() {},
    async unpinSession() {},
    async reorderSessionPins(ids, sortVersion) {
      return { sortVersion: sortVersion + 1, pins: ids.map((sessionId, index) => ({ sessionId, pinnedAt: "2026-12-02T00:00:00Z", sortKey: ids.length - index, sortVersion: sortVersion + 1 })) };
    },
  };
}

afterEach(() => {
  workNavigation.resetForTest();
  resetPermissions();
});

test("work navigation: three views share one session set and keep shared rows in Sessions only", () => {
  const rows: SessionSummary[] = [
    { sessionId: "mine", updatedAt: "2026-12-02T00:00:00Z", lastUserMessageAt: "2026-12-01T00:00:00Z", bot: { id: "bot-a", name: "A", title: "" } },
    { sessionId: "shared", updatedAt: "2026-12-03T00:00:00Z", sharedWithMe: true, lastUserMessageAt: "2026-12-03T00:00:00Z", bot: { id: "bot-a", name: "A", title: "" } },
  ];
  expect(sessionsNewestFirst(rows).map((row) => row.sessionId)).toEqual(["shared", "mine"]);
  expect(visibleWorkSessions(rows).map((row) => row.sessionId)).toEqual(["mine"]);
  expect(visibleSharedSessions(rows).map((row) => row.sessionId)).toEqual(["shared"]);
  expect(botActivityAt(rows).get("bot-a")).toBe("2026-12-01T00:00:00Z");
});

test("work navigation: project preview chooses newest created session, not recently updated session", () => {
  const rows: SessionSummary[] = [
    { sessionId: "older-created", createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-03T00:00:00Z", projectChips: [{ projectId: "project-a", name: "项目 A" }] },
    { sessionId: "newer-created", createdAt: "2026-12-02T00:00:00Z", updatedAt: "2026-12-02T00:00:00Z", projectChips: [{ projectId: "project-a", name: "项目 A" }] },
  ];
  expect(projectLatestSession(rows).get("project-a")?.sessionId).toBe("newer-created");
});

test("work navigation: adding/removing members re-reads detail without changing linked sessions", async () => {
  grant();
  const detail = { ...initialDetail, members: [], sessionIds: ["session-linked"] };
  const api = apiFor(detail);
  workNavigation.setApiForTest(api);

  expect(await workNavigation.addProjectMember("project-a", "bot-a")).toBe(true);
  expect(workNavigation.projectDetails()["project-a"]?.members.map((member) => member.botId)).toEqual(["bot-a"]);
  expect(workNavigation.projectDetails()["project-a"]?.sessionIds).toEqual(["session-linked"]);

  expect(await workNavigation.removeProjectMember("project-a", "bot-a")).toBe(true);
  expect(workNavigation.projectDetails()["project-a"]?.members).toEqual([]);
  expect(workNavigation.projectDetails()["project-a"]?.sessionIds).toEqual(["session-linked"]);
});

test("work navigation: a member response from a stale permission scope cannot repopulate state", async () => {
  grant();
  let finishWrite: (() => void) | undefined;
  const write = new Promise<void>((resolve) => { finishWrite = resolve; });
  const api = apiFor();
  api.addProjectMember = async () => { await write; };
  workNavigation.setApiForTest(api);

  const pending = workNavigation.addProjectMember("project-a", "bot-a");
  setEffectivePermissions({ "session.read": "tenant", "project.manage": "tenant", "session.pin": "tenant" }, false);
  finishWrite?.();
  expect(await pending).toBe(false);
  expect(workNavigation.projectDetails()["project-a"]).toBeUndefined();
});

test("work navigation: stale pin order refreshes server state after 409", async () => {
  grant();
  let reads = 0;
  const api = apiFor();
  api.listSessionPins = async () => {
    reads += 1;
    return reads === 1 ? initialPins : {
      sortVersion: 5,
      pins: [{ sessionId: "session-server-order", pinnedAt: "2026-12-03T00:00:00Z", sortKey: 1, sortVersion: 5 }],
    };
  };
  api.reorderSessionPins = async () => { throw new KeelApiError(409, "sort version conflict"); };
  workNavigation.setApiForTest(api);

  await workNavigation.pinTo("session-new", "top");
  expect(reads).toBe(2);
  expect(workNavigation.pins()).toEqual({ sortVersion: 5, pins: [{ sessionId: "session-server-order", pinnedAt: "2026-12-03T00:00:00Z", sortKey: 1, sortVersion: 5 }] });
});
