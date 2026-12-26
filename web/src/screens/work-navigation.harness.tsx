// Work navigation harness (#293 review fixes): mounts the real screen and the
// real store signals without a live service.
//
//   export-off / export-on  — the same row with/without the `session.export`
//                             capability (P2-1: the menu hides, never disables).
//   account-switch          — a deterministic A→logout→B switch plus a fake
//                             WorkApi, so the test can prove the search text,
//                             hits, sheet, source session and members do not
//                             cross accounts (P2-2).
//   source-gone             — the source session disappears while the New
//                             Project sheet is open (submit must not carry its
//                             id).
//   roster-stable           — a team→Bot roster (one unteamed employee) whose
//                             first level must not move when a row is opened or
//                             a Session updates (Owner 2026-12-26).
// The diagnostic Text lines are the harness's only test surface beyond the
// product UI: tests read the state the app owns, not a second copy in the test
// process.
import { host, mount, signal, Text, View } from "nsh";
import {
  resetCapabilitiesForTest,
  setClientCapabilities,
  setDeploymentCapabilities,
} from "../data/capabilities";
import { KeelHttp, KeelApiError, type FetchLike } from "../data/http";
import { FixtureBoard } from "../data/fixture-board";
import { fixtureBotId } from "../data/fixture-identity";
import { setIconUploaderForTest } from "../data/blob-image";
import { setIconRendererForTest } from "../data/icon-save";
import { setIconSaveAvailableForTest } from "../data/icon-image";
import type { IdentityApi } from "../data/identity-api";
import { botAccess } from "../data/bots";
import { setEffectivePermissions } from "../data/permissions";
import { sessionQueryAccess } from "../data/session-query";
import { store } from "../data/store";
import type { BotView, TeamBotView } from "../data/identity";
import { workNavigation } from "../data/work-navigation";
import type { CreateProjectInput, PinSnapshot, ProjectDetail, WorkApi, WorkProject } from "../data/work-contract";
import { WorkNavigation } from "./work-navigation";

const scenario = () => String(host.params.scenario ?? "export-off");
const exportOn = scenario() === "export-on";
const apiScenario = scenario() === "source-gone" || scenario() === "account-switch";
/** The team→Bot roster scenarios: the success path (roster-stable), the
 * degraded team index (no team_bot.read, read failure, pending), and team
 * paging (roster-teams-paging). */
const rosterScenario = scenario().startsWith("roster-");
const ROSTER_NO_TEAM_READ = scenario() === "roster-no-team-read";
const ROSTER_TEAM_ERROR = scenario() === "roster-team-error";
const ROSTER_TEAMS_PENDING = scenario() === "roster-teams-pending";
const ROSTER_TEAMS_PAGING = scenario() === "roster-teams-paging";
/** Scenario: the first project/pin read succeeds, then a host event makes the
 * next refresh fail (the stale-data/error-face case). */
const refreshScenario = scenario() === "refresh-failure";

const capturedCreate = signal("");
/** The icon save path renders a blob; this harness has no file endpoint, so it
 * records the blob's MIME as the upload answer and returns a stable fileId. */
const capturedLogoMime = signal("");
// A TUI harness injects the host capability the product's TUI lacks: the
// renderer is exercised by its own unit test; this one drives the UI flow.
setIconSaveAvailableForTest(true);
setIconRendererForTest(async () => new Blob(["harness-icon-png"], { type: "image/png" }));
setIconUploaderForTest(async (blob) => {
  capturedLogoMime.set(blob.type);
  return { fileId: "harness-logo-image" };
});

const json = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

const project: WorkProject = {
  projectId: "project-new",
  name: "新项目",
  description: "",
  logo: {},
  createdAt: "2026-12-14T09:00:00Z",
  updatedAt: "2026-12-14T09:00:00Z",
};
const detail: ProjectDetail = { project, members: [], sessionIds: [] };

const workApi: WorkApi = {
  async listProjects() { return []; },
  async getProjectDetail() { return detail; },
  async createProject(input: CreateProjectInput) {
    capturedCreate.set(JSON.stringify(input));
    return { ...project, name: input.name };
  },
  async addProjectMember() {},
  async removeProjectMember() {},
  async listSessionPins(): Promise<PinSnapshot> { return { pins: [], sortVersion: 0 }; },
  async pinSession() {},
  async unpinSession() {},
  async reorderSessionPins(): Promise<PinSnapshot> { return { pins: [], sortVersion: 0 }; },
};

const identityApi = {
  async listAccounts() { return { items: [], limit: 100, hasMore: false }; },
  ...workApi,
  async sessionSearch() {
    return {
      scope: "messages",
      messages: [
        { sessionId: "s-other", seq: 1, kind: "user.message", role: "user", sessionTitle: "另一条会话", snippet: "发布准备的历史消息" },
      ],
      hasMore: false,
    };
  },
} as unknown as IdentityApi;

// Project × Board harness scenarios: the section's five states. The Project's
// member Bot is the sample Board actor (handle == Bot ID), so the success path
// joins real fixture tasks; permission/empty/error vary one fact at a time.
const boardScenario = scenario().startsWith("project-board-");
const HARNESS_PROJECT_ID = "project-board-harness";
const harnessProject: WorkProject = {
  projectId: HARNESS_PROJECT_ID,
  name: "发布准备",
  description: "发布版本的验收、审批与资料整理。",
  logo: {},
  createdAt: "2026-12-14T09:00:00Z",
  updatedAt: "2026-12-14T09:00:00Z",
};
const harnessProjectDetail = (memberBotId: string): ProjectDetail => ({
  project: harnessProject,
  members: [{ botId: memberBotId }],
  sessionIds: [],
});
const projectBoardWorkApi: WorkApi = {
  ...workApi,
  async listProjects() { return [harnessProject]; },
  async getProjectDetail() {
    return harnessProjectDetail(scenario() === "project-board-empty" ? "bot-without-board-content" : fixtureBotId("support"));
  },
};

// Refresh-failure scenario: the first read answers a Project and one Pin; a
// host event flips the read to failing, so a second `refresh()` proves the
// screen must not keep the previous rows beside the error face.
const refreshProject: WorkProject = {
  projectId: "project-refresh",
  name: "刷新失败项目",
  description: "",
  logo: {},
  createdAt: "2026-12-14T09:00:00Z",
  updatedAt: "2026-12-14T09:00:00Z",
};
const refreshDetail: ProjectDetail = { project: refreshProject, members: [], sessionIds: [] };
let refreshFails = false;
/** The Pin read's own failure. It is independent of the Project read so the
 * retry path can keep failing (or recover) while the Project face stays in its
 * error state. */
let pinsFail = false;
/** The message each failing Pin read carries: the retry's failure is
 * distinguishable from the first one, so a test can tell a refreshed note
 * from a stale one. */
let pinsFailureMessage = "置顶读取失败";
let pinsReads = 0;
const refreshFailureApi: WorkApi = {
  ...workApi,
  async listProjects() {
    if (refreshFails) throw new Error("项目读取失败");
    return [refreshProject];
  },
  async getProjectDetail() {
    if (refreshFails) throw new Error("项目详情读取失败");
    return refreshDetail;
  },
  async listSessionPins(): Promise<PinSnapshot> {
    pinsReads += 1;
    if (pinsFail) throw new Error(pinsReads > 1 ? `${pinsFailureMessage}（重试仍失败）` : pinsFailureMessage);
    return { sortVersion: 2, pins: [{ sessionId: "s-work", pinnedAt: "2026-12-14T08:30:00Z", sortKey: 1, sortVersion: 2 }] };
  },
};
/** Retry outcome: while `retryFails` stays true every retry fails; the test
 * flips it off through a host event to prove recovery too. */
const setRefreshOutcome = (projectsFail: boolean, pinsStillFail: boolean) => {
  if (projectsFail) refreshFails = true;
  pinsFail = pinsStillFail;
  pinsReads = 0;
};

// The team→Bot roster scenarios' fixture: an unteamed employee (the OwnerBot
// shape), a team with two Bots, and one Session per team Bot. Names are ASCII
// so the assertion does not depend on a collation order (the CJK code-unit
// cases live in data/work-navigation.test.ts).
const rosterBot = (botId: string, name: string): BotView => ({
  botId,
  name,
  profileId: `profile-${botId}`,
  modelKind: "text",
  defaultModel: { providerId: "s2api", modelId: "deepseek-v4.1-flash" },
  harness: { tools: [], context: { instruction: "", permissions: [] } },
  archived: false,
});
const ROSTER_OWNER = rosterBot("bot-owner", "OwnerBot");
const ROSTER_ALICE = rosterBot("bot-alice", "Alice");
const ROSTER_BOB = rosterBot("bot-bob", "Bob");
const ROSTER_TEAM: TeamBotView = {
  teamBotId: "team-alpha",
  name: "Alpha",
  mission: "一线支持",
  roster: [{ botId: ROSTER_ALICE.botId, role: "captain" }, { botId: ROSTER_BOB.botId, role: "member" }],
  revision: 1,
  hash: "harness-alpha-v1",
  archived: false,
};
// The paging scenario: a first page of 100 teams holding only Alpha, then a
// second page that lands Beta (bot-bob moves out of 「未加入团队」). The team
// count proves the second page was requested, not a client-side re-computation.
// The paging scenario's first page holds only Alpha with Alice; Bob stays
// unteamed until the second page brings Beta with Bob in its roster.
const ROSTER_ALPHA_FIRST_PAGE: TeamBotView = { ...ROSTER_TEAM, roster: [{ botId: ROSTER_ALICE.botId, role: "captain" }], hash: "harness-alpha-page1-v1" };
const ROSTER_BETA_TEAM: TeamBotView = { ...ROSTER_TEAM, teamBotId: "team-beta", name: "Beta", roster: [{ botId: ROSTER_BOB.botId, role: "member" }], hash: "harness-beta-v1" };
let rosterTeamReads = 0;
const rosterApi = {
  async listAccounts() { return { items: [], limit: 100, hasMore: false }; },
  async listBots() { return { items: [ROSTER_BOB, ROSTER_OWNER, ROSTER_ALICE], limit: 100, hasMore: false }; },
  async listTeamBots(limit?: number) {
    rosterTeamReads += 1;
    if (ROSTER_TEAM_ERROR) throw new KeelApiError(500, "团队索引读取失败", [], undefined, undefined, {}, "req-team-500");
    if (ROSTER_TEAMS_PENDING) return new Promise(() => {});
    if (ROSTER_TEAMS_PAGING) {
      return (limit ?? 100) > 100
        ? { items: [ROSTER_ALPHA_FIRST_PAGE, ROSTER_BETA_TEAM], limit: limit ?? 100, hasMore: false }
        : { items: [ROSTER_ALPHA_FIRST_PAGE], limit: 100, hasMore: true };
    }
    return { items: [ROSTER_TEAM], limit: limit ?? 100, hasMore: false };
  },
} as unknown as IdentityApi;

const fetchStub: FetchLike = async (input) => {
  const path = String(input).split("?")[0];
  if (path === "/v1/sessions") return json(200, { sessions: [] });
  return json(404, { error: "not found" });
};

store.skipBootForTest();
store.identity.set({
  tenantId: "t-work",
  accountId: "owner",
  username: "owner",
  displayName: "Owner",
  disabled: false,
  isSuperAdmin: false,
  permissions: {},
});
const rosterPermissions = (): Record<string, "own" | "team" | "tenant" | "all"> => ({
  "session.read": "own",
  "bot.read": "own",
  "session.pin": "own",
  "project.read": "own",
  ...(ROSTER_NO_TEAM_READ ? {} : { "team_bot.read": "own" as const }),
});

setEffectivePermissions(
  rosterScenario
    ? rosterPermissions()
    : { "session.read": "own", "session.delete": "own", "project.read": "own", "project.manage": "own", "session.pin": "own" },
  false,
);
store.mergeSessionsForTest([
  {
    sessionId: "s-work",
    title: "发布准备",
    updatedAt: "2026-12-14T08:00:00Z",
    lastMessageAt: "2026-12-14T08:00:00Z",
    // Owned by the signed-in account: the delete entry is owner-bound (P3-1).
    ownerAccountId: "owner",
    bot: { id: "bot-a", name: "运营助手", title: "运营" },
  },
  {
    sessionId: "s-shared",
    title: "同事的会话",
    updatedAt: "2026-12-14T07:00:00Z",
    lastMessageAt: "2026-12-14T07:00:00Z",
    sharedWithMe: true,
    ownerAccountId: "someone-else",
    ownerDisplayName: "同事",
    bot: { id: "bot-a", name: "运营助手", title: "运营" },
  },
  {
    // A pre-A4 row that recorded no owner: not explicitly shared with me, so
    // it is not provably someone else's, and hiding it from every delete path
    // would strand a session the reader may own. The server's owner-relation
    // decision stays authoritative (a refusal is reported, not pre-empted).
    sessionId: "s-legacy",
    title: "早期会话",
    updatedAt: "2026-12-14T06:00:00Z",
    lastMessageAt: "2026-12-14T06:00:00Z",
    bot: { id: "bot-a", name: "运营助手", title: "运营" },
  },
]);

resetCapabilitiesForTest();
setClientCapabilities({ "session.search": true, "session.export": exportOn, board: boardScenario });
setDeploymentCapabilities({ features: { "session.search": true, "session.export": exportOn, board: boardScenario } });

if (apiScenario) {
  store.setIdentityTransport(identityApi);
  store.useHTTPForTest(new KeelHttp("", fetchStub));
}

if (rosterScenario) {
  botAccess.resetForTest();
  store.setIdentityTransport(rosterApi);
  store.auth.set("ok");
  store.mergeSessionsForTest([
    { sessionId: "s-roster-alice", title: "Alice 的会话", updatedAt: "2026-12-14T08:00:00Z", lastMessageAt: "2026-12-14T08:00:00Z", bot: { id: ROSTER_ALICE.botId, name: ROSTER_ALICE.name, title: "一线支持" } },
    { sessionId: "s-roster-bob", title: "Bob 的会话", updatedAt: "2026-12-14T07:00:00Z", lastMessageAt: "2026-12-14T07:00:00Z", bot: { id: ROSTER_BOB.botId, name: ROSTER_BOB.name, title: "一线支持" } },
  ]);
}

if (boardScenario) {
  // `project-board-permission` holds project.read but not board.read; the other
  // scenarios hold both. The section must show the missing key, never an empty
  // list or a dead join.
  setEffectivePermissions(
    {
      "session.read": "own",
      "project.read": "own",
      "project.manage": "own",
      "session.pin": "own",
      ...(scenario() === "project-board-permission" ? {} : { "board.read": "tenant" as const }),
    },
    false,
  );
  workNavigation.setApiForTest(projectBoardWorkApi);
  const board = new FixtureBoard();
  if (scenario() === "project-board-error") {
    board.boardTasks = async () => {
      throw new KeelApiError(500, "Board 读取失败", [], undefined, "internal", {}, "req-board-500");
    };
  }
  store.setBoardTransport(board);
}

if (refreshScenario) {
  workNavigation.setApiForTest(refreshFailureApi);
}

// The Work surface's default mode is Bots; this harness reads the Sessions row
// whose menu carries the export action. The Project section scenarios start in
// Projects mode but the Project is expanded by the test after the async
// projection arrives (a module-level toggle would be cleared by ensureLoaded's
// first scope change).
if (rosterScenario) {
  workNavigation.selectMode("bots");
} else if (boardScenario || refreshScenario) {
  workNavigation.selectMode("projects");
} else {
  workNavigation.selectMode("sessions");
}

const switchAccount = (): void => {
  store.resetAuthForTest();
  store.identity.set({
    tenantId: "t-work",
    accountId: "owner-b",
    username: "owner-b",
    displayName: "Owner B",
    disabled: false,
    isSuperAdmin: false,
    permissions: {},
  });
  setEffectivePermissions(
    { "session.read": "own", "project.read": "own", "project.manage": "own", "session.pin": "own" },
    false,
  );
  store.auth.set("ok");
};

const stateLine = (): string => `state=${JSON.stringify({
  account: store.identity()?.accountId ?? null,
  search: workNavigation.searchText(),
  hits: sessionQueryAccess.hits().length,
  open: workNavigation.createOpen(),
  source: workNavigation.sourceSessionId(),
  members: workNavigation.memberIds(),
})}`;

// The test drives the account switch and the disappearing source through host
// events: a control button would sit behind the open sheet and be covered.
host.on("work-harness:switch-account", () => switchAccount());
host.on("work-harness:drop-source", () => store.sessions.set([]));
host.on("work-harness:fail-refresh", () => {
  setRefreshOutcome(true, true);
  void workNavigation.refresh();
});
host.on("work-harness:pin-retry-succeeds", () => {
  setRefreshOutcome(true, false);
});
/** The Owner's defect: a Bot reply (or opening its Session) refreshes that
 * Bot's activity. The first level must keep its order regardless. */
host.on("work-harness:bump-roster-session", () => {
  store.mergeSessionsForTest([
    { sessionId: "s-roster-bob", title: "Bob 的新会话", updatedAt: new Date().toISOString(), lastMessageAt: new Date().toISOString(), bot: { id: ROSTER_BOB.botId, name: ROSTER_BOB.name, title: "一线支持" } },
  ]);
});

mount(() => (
  <View style={{ flex: 1 }}>
    <Text testID="harness-work-state">{stateLine()}</Text>
    {apiScenario ? <Text testID="harness-created">{`captured=${capturedCreate()}`}</Text> : null}
    <Text testID="harness-logo-mime">{`logo-mime=${capturedLogoMime()}`}</Text>
    <WorkNavigation onSelect={() => {}} activeId={null} wide={true} />
  </View>
));
