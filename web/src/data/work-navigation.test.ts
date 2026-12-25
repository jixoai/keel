import { afterEach, expect, test } from "nsh/test";
import type { SessionSummary } from "./contract";
import { KeelApiError } from "./http";
import { resetPermissions, setEffectivePermissions } from "./permissions";
import { store } from "./store";
import { workNavigation, botActivityAt, projectLatestSession, rosterGroups, sessionsNewestFirst, visibleSharedSessions, visibleWorkSessions } from "./work-navigation";
import type { BotView } from "./identity";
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

const botView = (botId: string): BotView => ({
  botId,
  name: botId,
  profileId: "p-1",
  accountId: "a-1",
  modelKind: "text",
  defaultModel: { providerId: "fake", modelId: "fake" },
  harness: { tools: [], context: { instruction: "", permissions: [] } },
  archived: false,
  createdAt: "2026-12-01T00:00:00Z",
});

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

test("work navigation: a failed refresh clears the stale Projects rows/details and surfaces the Pin read error", async () => {
  grant();
  let fail = false;
  const api = apiFor();
  api.listProjects = async () => {
    if (fail) throw new Error("项目读取失败");
    return [project];
  };
  api.listSessionPins = async () => {
    if (fail) throw new Error("置顶读取失败");
    return initialPins;
  };
  workNavigation.setApiForTest(api);

  await workNavigation.refresh();
  expect(workNavigation.projects().map((row) => row.projectId)).toEqual(["project-a"]);
  expect(workNavigation.projectDetails()["project-a"]).toBeDefined();
  expect(workNavigation.pins().pins.map((pin) => pin.sessionId)).toEqual(["session-old"]);
  expect(workNavigation.projectsError()).toBe(null);
  expect(workNavigation.pinsError()).toBe(null);

  // A refresh whose reads fail leaves no trustworthy projection: the error
  // faces replace the previous rows instead of sitting beside them.
  fail = true;
  await workNavigation.refresh();
  expect(workNavigation.projects()).toEqual([]);
  expect(workNavigation.projectDetails()).toEqual({});
  expect(workNavigation.projectsError()).toContain("项目读取失败");
  expect(workNavigation.projectsResolved()).toBe(true);
  // The Pin snapshot is a separate read: its failure is reported, not swallowed.
  expect(workNavigation.pinsError()).toContain("置顶读取失败");
});

test("work navigation: a session teardown clears the search text and project draft", () => {
  workNavigation.searchText.set("发布");
  workNavigation.createOpen.set(true);
  workNavigation.sourceSessionId.set("session-source");
  workNavigation.projectName.set("春季上新");
  workNavigation.projectDescription.set("说明");
  workNavigation.projectLogoText.set("春");
  workNavigation.projectLogoFontSize.set("20");
  workNavigation.projectLogoPattern.set("dots");
  workNavigation.projectLogoStart.set("#111111");
  workNavigation.projectLogoEnd.set("#222222");
  workNavigation.projectLogoAngle.set("90");
  workNavigation.projectLogoShape.set("circle");
  workNavigation.memberIds.set(["bot-a"]);
  workNavigation.createError.set("失败");

  store.resetAuthForTest();

  expect(workNavigation.searchText()).toBe("");
  expect(workNavigation.createOpen()).toBe(false);
  expect(workNavigation.sourceSessionId()).toBe(null);
  expect(workNavigation.projectName()).toBe("");
  expect(workNavigation.projectDescription()).toBe("");
  expect(workNavigation.projectLogoText()).toBe("");
  expect(workNavigation.projectLogoFontSize()).toBe("15");
  expect(workNavigation.projectLogoPattern()).toBe("none");
  expect(workNavigation.projectLogoStart()).toBe("");
  expect(workNavigation.projectLogoEnd()).toBe("");
  expect(workNavigation.projectLogoAngle()).toBe("135");
  expect(workNavigation.projectLogoShape()).toBe("rounded");
  expect(workNavigation.memberIds()).toEqual([]);
  expect(workNavigation.createError()).toBe(null);
});

test("work navigation: a same-account scope refresh keeps the draft; only a session teardown clears it", () => {
  workNavigation.searchText.set("发布");
  workNavigation.projectName.set("春季上新");

  // `clearSession()` also runs when the same account's permission scope or
  // transport changes; the draft being edited must survive that.
  workNavigation.clearSession();
  expect(workNavigation.searchText()).toBe("发布");
  expect(workNavigation.projectName()).toBe("春季上新");

  // A logout/account switch runs the session clearers and drops it.
  store.resetAuthForTest();
  expect(workNavigation.searchText()).toBe("");
  expect(workNavigation.projectName()).toBe("");
});

test("work roster: every active employee, including zero sessions; archived excluded", () => {
  const bots: BotView[] = [
    { ...botView("bot-a"), createdAt: "2026-12-01T00:00:00Z" },
    { ...botView("bot-zero"), createdAt: "2026-12-02T00:00:00Z" },
    { ...botView("bot-archived"), archived: true, createdAt: "2026-12-03T00:00:00Z" },
  ];
  const groups = rosterGroups(bots, [
    { sessionId: "s-a", updatedAt: "2026-12-01T10:00:00Z", bot: { id: "bot-a", name: "A", title: "" } },
  ]);
  expect(groups.map((group) => group.bot.botId)).toEqual(["bot-zero", "bot-a"]);
  expect(groups.find((group) => group.bot.botId === "bot-a")?.sessions.map((row) => row.sessionId)).toEqual(["s-a"]);
  expect(groups.find((group) => group.bot.botId === "bot-zero")?.sessions).toEqual([]);
});

test("work roster: ordering is max(latest session, createdAt) and ignores last_user_message_at", () => {
  const bots: BotView[] = [
    { ...botView("bot-old-session"), createdAt: "2026-11-01T00:00:00Z" },
    { ...botView("bot-new-created"), createdAt: "2026-12-05T00:00:00Z" },
  ];
  const groups = rosterGroups(bots, [
    // The bot answered recently but the owner's last message is old: the row
    // must not move on the reply.
    { sessionId: "s-old", updatedAt: "2026-12-04T00:00:00Z", lastUserMessageAt: "2026-12-01T00:00:00Z", bot: { id: "bot-old-session", name: "A", title: "" } },
  ]);
  expect(groups.map((group) => group.bot.botId)).toEqual(["bot-new-created", "bot-old-session"]);
});

test("work roster: the selected employee is pinned first", () => {
  const bots: BotView[] = [
    { ...botView("bot-a"), createdAt: "2026-12-05T00:00:00Z" },
    { ...botView("bot-b"), createdAt: "2026-12-01T00:00:00Z" },
  ];
  expect(rosterGroups(bots, [], null).map((group) => group.bot.botId)).toEqual(["bot-a", "bot-b"]);
  expect(rosterGroups(bots, [], "bot-b").map((group) => group.bot.botId)).toEqual(["bot-b", "bot-a"]);
});

test("work roster: search matches the employee name, not the session title", () => {
  const bots: BotView[] = [botView("bot-a"), botView("bot-b")];
  expect(rosterGroups(bots, [], null, "bot-b").map((group) => group.bot.botId)).toEqual(["bot-b"]);
});
