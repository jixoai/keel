import { afterEach, expect, test } from "nsh/test";
import type { SessionSummary } from "./contract";
import { KeelApiError } from "./http";
import { resetPermissions, setEffectivePermissions } from "./permissions";
import { store } from "./store";
import { workNavigation, projectLatestSession, rosterSections, sessionsNewestFirst, visibleSharedSessions, visibleWorkSessions } from "./work-navigation";
import type { BotView, TeamBotView } from "./identity";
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

const teamView = (teamBotId: string, name: string, botIds: string[], archived = false): TeamBotView => ({
  teamBotId,
  name,
  mission: "",
  roster: botIds.map((botId) => ({ botId, role: "member" })),
  revision: 1,
  hash: `hash-${teamBotId}`,
  archived,
});

test("work roster: unteamed section first, then teams by name; Bots by name; archived employee and team excluded", () => {
  const bots: BotView[] = [
    botView("bot-b"),
    botView("bot-a"),
    botView("bot-owner"),
    botView("bot-zeta"),
    { ...botView("bot-archived"), archived: true },
  ];
  const teams: TeamBotView[] = [
    teamView("team-beta", "Beta", ["bot-b"]),
    teamView("team-alpha", "Alpha", ["bot-a"]),
    // The only team of bot-zeta is archived: it counts as unteamed.
    teamView("team-archived", "Archived", ["bot-zeta"], true),
  ];
  const sections = rosterSections(bots, [], teams);
  expect(sections.map((section) => section.id)).toEqual(["unassigned", "team-alpha", "team-beta"]);
  expect(sections[0].kind).toBe("unassigned");
  expect(sections[0].groups.map((group) => group.bot.botId)).toEqual(["bot-owner", "bot-zeta"]);
  expect(sections[1].groups.map((group) => group.bot.botId)).toEqual(["bot-a"]);
  expect(sections[2].groups.map((group) => group.bot.botId)).toEqual(["bot-b"]);
  expect(sections.flatMap((section) => section.groups.map((group) => group.bot.botId))).not.toContain("bot-archived");
});

test("work roster: opening a Bot or a Session reply never reorders the first level (stable order)", () => {
  const bots: BotView[] = [botView("bot-a"), botView("bot-b")];
  const teams: TeamBotView[] = [teamView("team-one", "Alpha", ["bot-a", "bot-b"])];
  const before = rosterSections(bots, [
    { sessionId: "s-b", updatedAt: "2026-12-01T00:00:00Z", bot: { id: "bot-b", name: "bot-b", title: "" } },
  ], teams);
  // The reader opens bot-b and it answers: its activity time moves, and the
  // selected/expanded id is deliberately NOT an input any more.
  const after = rosterSections(bots, [
    { sessionId: "s-b", updatedAt: "2026-12-31T00:00:00Z", bot: { id: "bot-b", name: "bot-b", title: "" } },
    { sessionId: "s-a", updatedAt: "2026-12-30T00:00:00Z", bot: { id: "bot-a", name: "bot-a", title: "" } },
  ], teams);
  expect(after[0].groups.map((group) => group.bot.botId)).toEqual(before[0].groups.map((group) => group.bot.botId));
  expect(after[0].groups.map((group) => group.bot.botId)).toEqual(["bot-a", "bot-b"]);
  // Only the Session list inside the group follows updated_at.
  expect(after[0].groups.find((group) => group.bot.botId === "bot-b")?.sessions.map((row) => row.sessionId)).toEqual(["s-b"]);
});

test("work roster: a Bot in several teams is listed once, under the first team by name", () => {
  const bots: BotView[] = [botView("bot-a"), botView("bot-shared")];
  const teams: TeamBotView[] = [
    teamView("team-beta", "Beta", ["bot-shared"]),
    teamView("team-alpha", "Alpha", ["bot-a", "bot-shared"]),
  ];
  const sections = rosterSections(bots, [], teams);
  // The shared Bot appears once, under Alpha (the first name); Beta has no
  // remaining member, so it renders no empty section.
  expect(sections.map((section) => section.id)).toEqual(["team-alpha"]);
  expect(sections[0].groups.map((group) => group.bot.botId)).toEqual(["bot-a", "bot-shared"]);
});

test("work roster: without team_bot.read the roster is one flat list and invents no team names", () => {
  const bots: BotView[] = [botView("bot-b"), botView("bot-a")];
  const teams: TeamBotView[] = [teamView("team-alpha", "Alpha", ["bot-a", "bot-b"])];
  const sections = rosterSections(bots, [], teams, { teamsReadable: false });
  expect(sections.map((section) => section.kind)).toEqual(["flat"]);
  expect(sections[0].team).toBe(null);
  expect(sections[0].groups.map((group) => group.bot.botId)).toEqual(["bot-a", "bot-b"]);
});

test("work roster: zero-session employees are listed and Sessions stay newest first", () => {
  const bots: BotView[] = [botView("bot-a"), botView("bot-zero")];
  const sections = rosterSections(bots, [
    { sessionId: "s-old", updatedAt: "2026-12-01T00:00:00Z", bot: { id: "bot-a", name: "bot-a", title: "" } },
    { sessionId: "s-new", updatedAt: "2026-12-09T00:00:00Z", bot: { id: "bot-a", name: "bot-a", title: "" } },
  ]);
  expect(sections[0].groups.map((group) => group.bot.botId)).toEqual(["bot-a", "bot-zero"]);
  expect(sections[0].groups[0].sessions.map((row) => row.sessionId)).toEqual(["s-new", "s-old"]);
  expect(sections[0].groups[1].sessions).toEqual([]);
});

test("work roster: CJK team names use the host-independent code-unit order (input order reversed)", () => {
  // 内容运营 (U+5185) < 客服一队 (U+5BA2) in UTF-16 code units; ICU's zh-CN
  // collation gives a different answer, and the NSH engine differs from web.
  // The roster must order the same way on every host, whatever the server
  // returned.
  const bots: BotView[] = [botView("bot-support"), botView("bot-knowledge")];
  const forward: TeamBotView[] = [
    teamView("team-content", "内容运营", ["bot-knowledge"]),
    teamView("team-support", "客服一队", ["bot-support"]),
  ];
  const reversed: TeamBotView[] = [...forward].reverse();
  const expected = ["team-content", "team-support"];
  expect(rosterSections(bots, [], forward).map((section) => section.id)).toEqual(expected);
  expect(rosterSections(bots, [], reversed).map((section) => section.id)).toEqual(expected);
  // The rule does not depend on `Intl`/Collator availability: the documented
  // comparator is plain code-unit order.
  expect("内容运营" < "客服一队").toBe(true);
});

test("work roster: a CJK multi-team Bot is listed once under the first team in code-unit order", () => {
  const bots: BotView[] = [botView("bot-shared"), botView("bot-other")];
  const teams: TeamBotView[] = [
    teamView("team-support", "客服一队", ["bot-shared", "bot-other"]),
    teamView("team-content", "内容运营", ["bot-shared"]),
  ];
  const sections = rosterSections(bots, [], teams);
  // 内容运营 sorts before 客服一队, so bot-shared belongs to 内容运营 only.
  expect(sections.map((section) => section.id)).toEqual(["team-content", "team-support"]);
  expect(sections[0].groups.map((group) => group.bot.botId)).toEqual(["bot-shared"]);
  expect(sections[1].groups.map((group) => group.bot.botId)).toEqual(["bot-other"]);
});

test("work roster: an active team whose Bots all moved to the first team renders no empty section", () => {
  const bots: BotView[] = [botView("bot-shared")];
  const teams: TeamBotView[] = [
    teamView("team-alpha", "Alpha", ["bot-shared"]),
    teamView("team-beta", "Beta", ["bot-shared"]),
  ];
  const sections = rosterSections(bots, [], teams);
  expect(sections.map((section) => section.id)).toEqual(["team-alpha"]);
  expect(sections.every((section) => section.groups.length > 0)).toBe(true);
});

test("work roster: search matches the employee name, not the session title", () => {
  const bots: BotView[] = [botView("bot-a"), botView("bot-b")];
  expect(rosterSections(bots, [], [], { query: "bot-b" }).flatMap((section) => section.groups).map((group) => group.bot.botId)).toEqual(["bot-b"]);
});

test("work navigation: a human-created Bot session is the creator's own work and stays in Bots/Sessions counts without duplicating", () => {
  // #715: the server owns the row under the Bot's Profile Account while the
  // human is createdByAccountId; the creator's editor relation is a self-grant,
  // so the row arrives sharedWithMe=false. It belongs in the roster and in the
  // Sessions count; a true share stays in Sessions only.
  const rows: SessionSummary[] = [
    { sessionId: "created-by-me", updatedAt: "2026-12-05T00:00:00Z", ownerAccountId: "bot-owner", createdByAccountId: "me", sharedWithMe: false, shared: false, bot: { id: "bot-a", name: "A", title: "" } },
    { sessionId: "shared", updatedAt: "2026-12-04T00:00:00Z", ownerAccountId: "other", sharedWithMe: true, bot: { id: "bot-a", name: "A", title: "" } },
  ];
  expect(visibleWorkSessions(rows).map((row) => row.sessionId)).toEqual(["created-by-me"]);
  expect(visibleSharedSessions(rows).map((row) => row.sessionId)).toEqual(["shared"]);
  const sections = rosterSections([botView("bot-a")], rows);
  expect(sections[0].groups[0].sessions.map((row) => row.sessionId)).toEqual(["created-by-me"]);
  // Sessions mode merges work and shared rows; normalRows is the work count, so
  // no session is counted twice.
  const normal = visibleWorkSessions(rows);
  const all = [...normal, ...visibleSharedSessions(rows)];
  expect(all.map((row) => row.sessionId).sort()).toEqual(["created-by-me", "shared"]);
  expect(normal.length).toBe(1);
});
