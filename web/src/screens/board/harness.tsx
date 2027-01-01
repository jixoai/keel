// TUI harness · the board's five states and permission faces.
//
// A test's module graph is not the app's, so the board transport must be
// installed inside the launched app. `host.params.scenario` picks one:
//
//   success          the scripted tenant (every task state, mirror, archive)
//   loading          the reads never settle
//   empty            readable channels, no tasks
//   no-channels      no readable channel, but the writer can create the first
//   no-channels-reader  same empty board, read-only caller (no create entry)
//   error            the queue read answers 500 (request id carried)
//   permission       the queue read answers 403 (the board.read permission face)
//   disabled         board_disabled 404
//   denied           no board.read and no task.read -> 404 page
//   legacy           task.read only -> migration page
//   reader           board.read only -> queue, no sync/automation tabs
//   stream-disconnect     live, then reconnecting until the 「重连」 action
//   stream-auto-recover   live, reconnecting, then live again on its own
//   stream-offline        offline (401/403/404-shaped), then live on 重连
//   task-stale            a cached task whose thread refresh fails once
//   actor-avatar-images  the sample board with the desktop <Image> path for
//                        actor marks (the TUI host otherwise draws letters)
//   sync-reader      board.read only, deep link to /board/sync -> 403 page
//   sync-error       manage, sync reads answer 500
//   automation-error manage, automation reads answer 500
//   deployment-off   the server reports the board capability false (explicit
//                    [modules.board] enabled = false): the rail entry is hidden
//   gone             the retired /superagent address
//
// The success writes run on the app's own fixture transport; this harness only
// supplies the failing/permission states.
import { effect, host, mount, Text, View, windowSize } from "nsh";
import { KeelApiError, KeelHttp } from "../../data/http";
import type { BoardApi, BoardChannelView, BoardSyncEntryView } from "../../data/board-wire";
import { FixtureBoard } from "../../data/fixture-board";
import { fixtureBotId } from "../../data/fixture-identity";
import type { IdentityApi } from "../../data/identity-api";
import { boardStore } from "../../data/board";
import { setDeploymentCapabilities, setClientCapabilities } from "../../data/capabilities";
import { setEffectivePermissions } from "../../data/permissions";
import type { CreateProjectInput, ProjectDetail, WorkApi, WorkProject } from "../../data/work-contract";
import { store } from "../../data/store";
import { workNavigation } from "../../data/work-navigation";
import { applyAppearance, restoreAppearance } from "../../ui/appearance";
import { restoreLocale } from "../../ui/locale";
import { setStoredIconImagesForTest } from "../../ui/stored-icon";
import { color } from "../../ui/kit";
import { KeelMark } from "../../ui/keel-brand";
import { NativeShell } from "../../ui/solid-glass";
import { AppGlobalActions, AppHeaderMeta, appRouteTitle, shellLabels } from "../app-chrome";
import { mobilePrimaryMax, navigatePrimaryNav, primaryNavItems } from "../books/nav-model";
import { seedEvidenceChrome } from "../evidence-chrome";
import { BoardPage, GonePage } from "./page";
import { channelManageSheet, newScheduleSheet, newTaskSheet, newWatcherSheet } from "./state";

const scenario = (): string => {
  // Static evidence launches carry the state in the page query; a TUI/test
  // launch carries it in host params. Prefer the query when it names one.
  try {
    const fromPage = new URLSearchParams((globalThis as { location?: { search?: string } }).location?.search ?? "").get("scenario");
    if (fromPage) return fromPage;
  } catch {
    // no page location (native/TUI host)
  }
  const params = host.params as Record<string, unknown> | undefined;
  if (typeof params?.scenario === "string") return params.scenario;
  // Static evidence launches (`nsh package --target web` on this harness) have
  // no host launch parameters: the page query names the state, as it does for
  // the product app's `?fixture=1`.
  try {
    const search = (globalThis as { location?: { search?: string } }).location?.search ?? "";
    return new URLSearchParams(search).get("scenario") ?? "success";
  } catch {
    return "success";
  }
};

// The TUI host draws no image bytes, so this one scenario flips the product's
// test seam and mounts the real desktop <Image> path for the board actor mark.
// Only this harness selects it; event ordering is the caller's
// (the scenario must be named at launch, before the board renders).
if (scenario() === "actor-avatar-images") setStoredIconImagesForTest(true);

const NAV_KEYS = {
  "bot.read": "tenant",
  "team_bot.read": "tenant",
  "account.read": "tenant",
  "audit.read": "tenant",
  "session.read": "team",
} as const;
const MANAGER = {
  "board.read": "tenant",
  "board.write": "tenant",
  "board.manage": "tenant",
  "project.read": "tenant",
  "project.manage": "tenant",
  "task.read": "team",
} as const;
const READER = { "board.read": "tenant", "project.read": "tenant", "task.read": "team" } as const;
const LEGACY = { "task.read": "team" } as const;

/** The Project filter scenarios' one Project. `bot-support` is the sample
 * Board actor whose handle is the Bot ID, so the join mirrors a live tenant. */
const PROJECT_ID = "project-filter";
const projectRecord: WorkProject = {
  projectId: PROJECT_ID,
  name: "发布准备",
  description: "发布版本的验收、审批与资料整理。",
  logo: {},
  createdAt: "2026-12-14T09:00:00Z",
  updatedAt: "2026-12-14T09:00:00Z",
};
const projectDetail: ProjectDetail = {
  project: projectRecord,
  members: [{ botId: fixtureBotId("support") }],
  sessionIds: [],
};
const emptyProjectDetail: ProjectDetail = {
  project: { ...projectRecord, projectId: "project-empty", name: "空项目" },
  members: [{ botId: "bot-without-board-content" }],
  sessionIds: [],
};
const emptyProjectScenario = () => scenario() === "project-empty" || scenario() === "project-empty-archived";
const projectApi: WorkApi = {
  async listProjects() {
    if (scenario() === "project-slow") await new Promise((resolve) => setTimeout(resolve, 500));
    if (scenario() === "project-error") throw failure(500, "项目读取失败", "internal", "req-project-500");
    if (emptyProjectScenario()) return [{ ...emptyProjectDetail.project }];
    return [projectRecord];
  },
  async getProjectDetail(projectId: string) {
    if (scenario() === "project-slow") await new Promise((resolve) => setTimeout(resolve, 500));
    if (emptyProjectScenario()) return emptyProjectDetail;
    if (projectId !== PROJECT_ID) throw new KeelApiError(404, "没有找到这个项目。", [], undefined, "not_found");
    return projectDetail;
  },
  async createProject(input: CreateProjectInput) {
    return { ...projectRecord, name: input.name };
  },
  async addProjectMember() {},
  async removeProjectMember() {},
  async listSessionPins() { return { pins: [], sortVersion: 0 }; },
  async pinSession() {},
  async unpinSession() {},
  async reorderSessionPins() { return { pins: [], sortVersion: 0 }; },
};

function permissions(): Record<string, "own" | "team" | "tenant" | "all"> {
  switch (scenario()) {
    case "denied":
      return { ...NAV_KEYS };
    case "legacy":
      return { ...NAV_KEYS, ...LEGACY };
    case "reader":
    case "sync-reader":
    case "automation-reader":
    case "channel-manage-permission":
    case "channel-meta-reader":
    case "no-channels-reader":
      return { ...NAV_KEYS, ...READER };
    case "project-permission":
    case "project-cold-no-read":
      // board.read holds, project.read does not: the filter must name the
      // missing key and never show an unfiltered queue.
      return { ...NAV_KEYS, "board.read": "tenant", "task.read": "team" };
    default:
      return { ...NAV_KEYS, ...MANAGER };
  }
}

function failure(status: number, message: string, code?: string, requestId?: string): KeelApiError {
  return new KeelApiError(status, message, [], undefined, code, {}, requestId);
}

function readOnly(api: BoardApi): BoardApi {
  const tasks = api.boardTasks.bind(api);
  api.boardTasks = async (query) => {
    const page = await tasks(query);
    return {
      ...page,
      tasks: page.tasks.map((summary) => ({
        ...summary,
        message: {
          ...summary.message,
          task: summary.message.task ? { ...summary.message.task, moves: [] } : summary.message.task,
        },
      })),
    };
  };
  const thread = api.boardThread.bind(api);
  api.boardThread = async (id, after, limit) => {
    const view = await thread(id, after, limit);
    return {
      ...view,
      message: {
        ...view.message,
        task: view.message.task ? { ...view.message.task, moves: [] } : view.message.task,
      },
    };
  };
  return api;
}

function stripMoves(api: BoardApi): BoardApi {
  const tasks = api.boardTasks.bind(api);
  api.boardTasks = async (query) => {
    const page = await tasks(query);
    return {
      ...page,
      tasks: page.tasks.map((summary) => ({
        ...summary,
        message: {
          ...summary.message,
          task: summary.message.task ? { ...summary.message.task, moves: undefined } : summary.message.task,
        },
      })),
    };
  };
  const thread = api.boardThread.bind(api);
  api.boardThread = async (id, after, limit) => {
    const view = await thread(id, after, limit);
    return {
      ...view,
      message: {
        ...view.message,
        task: view.message.task ? { ...view.message.task, moves: undefined } : view.message.task,
      },
    };
  };
  return api;
}

function transport(): BoardApi {
  const base = new FixtureBoard();
  const name = scenario();
  if (name === "stream-disconnect") {
    // The first feed reports live, then drops to the reconnect ladder. The
    // queue's own 「重连」 calls boardStream again; the second feed recovers.
    let starts = 0;
    base.boardStream = (opts) => {
      starts += 1;
      if (starts === 1) {
        opts.onState("live", 0);
        const timer = setTimeout(() => opts.onState("reconnecting", 1), 300);
        return () => {
          clearTimeout(timer);
          opts.onState("closed", 0);
        };
      }
      opts.onState("live", 0);
      return () => opts.onState("closed", 0);
    };
    return base;
  }
  if (name === "stream-auto-recover") {
    // The transport's own backoff reaches live again; no button press.
    base.boardStream = (opts) => {
      opts.onState("live", 0);
      const drop = setTimeout(() => opts.onState("reconnecting", 1), 300);
      const recover = setTimeout(() => opts.onState("live", 1), 2500);
      return () => {
        clearTimeout(drop);
        clearTimeout(recover);
        opts.onState("closed", 0);
      };
    };
    return base;
  }
  if (name === "stream-offline") {
    // The transport's offline branch (401/403/404) stops retrying; only the
    // explicit reconnect reopens it.
    let starts = 0;
    base.boardStream = (opts) => {
      starts += 1;
      if (starts === 1) {
        opts.onState("offline", 1);
        return () => opts.onState("closed", 0);
      }
      opts.onState("live", 0);
      return () => opts.onState("closed", 0);
    };
    return base;
  }
  if (name === "task-stale") {
    let reads = 0;
    const thread = base.boardThread.bind(base);
    base.boardThread = async (id, after, limit) => {
      reads += 1;
      if (reads === 2) throw failure(500, "线程读取失败", "internal", "req-thread-stale");
      const view = await thread(id, after, limit);
      if (reads === 1) {
        // A later read fails while the cached root is still on screen.
        setTimeout(() => void boardStore.refreshThread(), 100);
      }
      return view;
    };
    return base;
  }
  if (name === "queue-stale-empty-message") {
    // The first page is a full page (so 「加载更多」 exists); the next page
    // read fails with a plain empty string — no status, no server message.
    // `boardFailureOf` then keeps `message: ""`, which is the only way the
    // queue's localized `refreshFailed` fallback can be reached.
    let reads = 0;
    const pageRead = base.boardTasks.bind(base);
    base.boardTasks = async (query) => {
      reads += 1;
      if (reads > 1) throw "";
      const page = await pageRead({ ...query, limit: 50 });
      const sample = page.tasks[0];
      if (!sample) return page;
      return {
        ...page,
        tasks: Array.from({ length: 50 }, (_, index) => ({
          ...sample,
          message: { ...sample.message, id: `queue-pad-${index}` },
        })),
        cursor: "queue-pad-49",
      };
    };
    return base;
  }
  if (name === "reader" || name === "sync-reader") return readOnly(base);
  if (name === "no-moves") return stripMoves(base);
  if (name === "loading") {
    const never = <T,>(): Promise<T> => new Promise<T>(() => {});
    base.boardChannels = never;
    base.boardTasks = never;
    base.boardActors = never;
    return base;
  }
  if (name === "empty") {
    base.boardTasks = async () => ({ tasks: [], cursor: "0" });
    return base;
  }
  if (name === "task-loading") {
    base.boardThread = () => new Promise(() => {});
    return base;
  }
  if (name === "task-error") {
    base.boardThread = async () => {
      throw failure(500, "线程读取失败", "internal", "req-thread-1");
    };
    return base;
  }
  if (name === "sync-empty") {
    base.boardSyncEntries = async () => ({ entries: [] });
    base.boardSyncStatus = async () => ({ keys: [], outbox: { pending: 0, leased: 0, done: 0, dead: 0 }, syncEnabled: true });
    base.boardSyncInbox = async () => ({ dead: [] });
    base.boardSyncFailures = async () => ({ failures: [] });
    base.boardSyncCredentials = async () => ({ entries: [] });
    return base;
  }
  if (name === "sync-missing") {
    const strip = (row: unknown): BoardSyncEntryView => {
      const entry = { ...(row as BoardSyncEntryView) };
      delete entry.targets;
      delete entry.lag;
      delete entry.failures24h;
      delete entry.oldestPendingAgeSeconds;
      return entry;
    };
    const entries = base.boardSyncEntries.bind(base);
    base.boardSyncEntries = async () => {
      const page = await entries();
      return { ...page, entries: page.entries.map(strip) };
    };
    const status = base.boardSyncStatus.bind(base);
    base.boardSyncStatus = async () => {
      const page = await status();
      return { ...page, keys: page.keys.map(strip), failures24h: undefined, lag: undefined };
    };
    return base;
  }
  if (name === "sync-loading") {
    const never = <T,>(): Promise<T> => new Promise<T>(() => {});
    base.boardSyncEntries = never;
    base.boardSyncStatus = never;
    base.boardSyncInbox = never;
    base.boardSyncFailures = never;
    base.boardSyncCredentials = never;
    return base;
  }
  if (name === "automation-empty") {
    base.boardWatchers = async () => ({ watchers: [] });
    base.boardSchedules = async () => ({ schedules: [] });
    return base;
  }
  if (name === "automation-loading") {
    const never = <T,>(): Promise<T> => new Promise<T>(() => {});
    base.boardWatchers = never;
    base.boardSchedules = never;
    return base;
  }
  if (name === "no-channels" || name === "no-channels-reader" || name === "new-task-no-channel") {
    // A fresh install: no channel yet, but the writer can create the first one
    // (POST /channels) and then create a task in it (issue #146).
    let created: BoardChannelView[] = [];
    base.boardChannels = async () => ({ channels: created, cursor: "0" });
    base.boardCreateChannel = async (path) => {
      const view: BoardChannelView = {
        path,
        lastIndex: 0,
        messages: 0,
        threads: 0,
        can: { read: true, write: true, manage: true },
      };
      created = [...created, view];
      return view;
    };
    base.boardTasks = async () => ({ tasks: [], cursor: "0" });
    return base;
  }
  if (name === "error") {
    base.boardTasks = async () => {
      throw failure(500, "服务暂时没有响应", "internal", "req-board-1");
    };
    return base;
  }
  if (name === "permission") {
    // board.read is granted in the key map, but the deployment refuses the
    // read: the page shows its permission face, not a generic error.
    base.boardTasks = async () => {
      throw failure(403, "forbidden", "permission", "req-board-403");
    };
    return base;
  }
  if (name === "disabled") {
    base.boardTasks = async () => {
      throw failure(404, "board disabled", "board_disabled");
    };
    return base;
  }
  if (name === "me-missing") {
    base.boardMe = async () => {
      throw failure(404, "not found", "not_found", "req-me-1");
    };
    return base;
  }
  if (name === "sync-error") {
    base.boardSyncEntries = async () => {
      throw failure(500, "同步状态不可用", "internal", "req-sync-1");
    };
    return base;
  }
  if (name === "sync-disabled") {
    // The switch route exists while sync is off (issue #197); the reads answer
    // sync_disabled until the switch is turned back on, so the enable path is
    // exercised against the same face a real disabled tenant sees.
    let enabled = false;
    const off = async (): Promise<never> => {
      throw failure(404, "the board sync is disabled for this tenant", "sync_disabled");
    };
    const entries = base.boardSyncEntries.bind(base);
    const status = base.boardSyncStatus.bind(base);
    const inbox = base.boardSyncInbox.bind(base);
    const failures = base.boardSyncFailures.bind(base);
    const credentials = base.boardSyncCredentials!.bind(base);
    base.boardSyncEntries = async () => (enabled ? entries() : off());
    // The status read is the switch's own read and stays available while off;
    // it reports the switch value instead of a 404.
    base.boardSyncStatus = async () =>
      enabled
        ? status()
        : { keys: [], outbox: { pending: 0, leased: 0, done: 0, dead: 0 }, syncEnabled: false };
    base.boardSyncInbox = async (key?: string) => (enabled ? inbox(key) : off());
    base.boardSyncFailures = async (key?: string) => (enabled ? failures(key) : off());
    base.boardSyncCredentials = async () => (enabled ? credentials() : off());
    base.boardSyncSetEnabled = async (next) => {
      enabled = next;
      return { syncEnabled: enabled };
    };
    return base;
  }
  if (name === "sync-switch-error") {
    // The read face is healthy; only the mutation is refused. The switch must
    // roll back to its previous checked state.
    base.boardSyncSetEnabled = async () => {
      throw failure(500, "同步开关保存失败", "internal", "req-sync-switch-1");
    };
    return base;
  }
  if (name === "automation-error") {
    base.boardWatchers = async () => {
      throw failure(500, "自动化状态不可用", "internal", "req-auto-1");
    };
    return base;
  }
  if (name === "channel-meta-reader") {
    // A reader gets the same alias/archive facts from the enriched public
    // channel list, not from the board.manage admin route.
    base.boardChannels = async () => ({
      channels: [
        { path: "work", lastIndex: 900, messages: 12, threads: 4, displayName: "前台", archived: false },
        { path: "ops", lastIndex: 900, messages: 12, threads: 4, displayName: "运营归档", archived: true },
      ],
      cursor: "0",
    });
    return base;
  }
  if (name === "channel-meta") {
    // A fresh board load where the manager metadata already carries an alias
    // and an archived channel: the switcher must use both without opening the
    // management sheet (issue #187 review P1-A).
    const admin = base.boardChannelAdmin.bind(base);
    base.boardChannelAdmin = async () => {
      const page = await admin();
      return {
        channels: page.channels.map((channel) => {
          if (channel.path === "work") return { ...channel, displayName: "前台" };
          if (channel.path === "ops") return { ...channel, displayName: "运营归档", archived: true, archivedAt: new Date().toISOString() };
          return channel;
        }),
      };
    };
    return base;
  }
  if (name === "channel-meta-archived" || name === "channel-meta-empty") {
    // Empty queue so the 新建任务 entry point is the empty state. The archived
    // variant's active channel is archived too: the sheet must not keep it as
    // a hidden value behind the Select placeholder (residual P2).
    base.boardTasks = async () => ({ tasks: [], cursor: "" });
    base.boardChannels = async () => ({
      channels: [
        { path: "work", lastIndex: 900, messages: 0, threads: 0, displayName: "前台", archived: false },
        {
          path: "ops",
          lastIndex: 900,
          messages: 0,
          threads: 0,
          displayName: "运营归档",
          archived: true,
          archivedAt: new Date().toISOString(),
        },
      ],
      cursor: "",
    });
    base.boardChannelAdmin = async () => ({
      channels: [
        {
          path: "work",
          lastIndex: 900,
          messages: 0,
          threads: 0,
          displayName: "前台",
          archived: false,
          owners: [
            {
              subjectType: "account",
              subjectId: "account:lina",
              accountId: "account:lina",
              username: "lina",
              displayName: "李娜",
              canRemove: false,
            },
          ],
        },
        {
          path: "ops",
          lastIndex: 900,
          messages: 0,
          threads: 0,
          displayName: "运营归档",
          archived: true,
          archivedAt: new Date().toISOString(),
          owners: [
            {
              subjectType: "account",
              subjectId: "account:lina",
              accountId: "account:lina",
              username: "lina",
              displayName: "李娜",
              canRemove: false,
            },
          ],
        },
      ],
    });
    return base;
  }
  if (name === "channel-manage-group") {
    // The product's superagent channel is group-owned; the sheet must show the
    // system grants instead of an empty owner list.
    base.boardChannelAdmin = async () => ({
      channels: [
        {
          path: "superagent",
          lastIndex: 900,
          messages: 0,
          threads: 0,
          archived: false,
          owners: [
            {
              subjectType: "group",
              subjectId: "group:tenant-admin",
              displayName: "tenant-admin",
              canRemove: false,
            },
            {
              subjectType: "group",
              subjectId: "group:bot-operator",
              displayName: "bot-operator",
              canRemove: false,
            },
          ],
        },
      ],
    });
    return base;
  }
  if (name === "channel-manage-empty") {
    base.boardChannelAdmin = async () => ({ channels: [] });
    return base;
  }
  if (name === "channel-manage-loading") {
    const never = <T,>(): Promise<T> => new Promise<T>(() => {});
    base.boardChannelAdmin = never;
    return base;
  }
  if (name === "channel-manage-error") {
    base.boardChannelAdmin = async () => {
      throw failure(500, "频道管理不可用", "internal", "req-channel-1");
    };
    return base;
  }
  if (name === "channel-manage-rename-error") {
    base.boardUpdateChannel = async () => {
      throw failure(500, "改名没有保存", "internal", "req-rename-1");
    };
    return base;
  }
  if (name === "project-late-actors") {
    // The Project resolution can finish before the Board's actor read. The
    // page must re-derive when the actors arrive instead of freezing an empty
    // actor set (review P2).
    const actors = base.boardActors.bind(base);
    base.boardActors = async (limit = 200) => {
      await new Promise((resolve) => setTimeout(resolve, 600));
      return actors(limit);
    };
    return base;
  }
  return base;
}

function Harness() {
  let booted = false;
  effect(() => {
    if (booted) return;
    booted = true;
    const params = (host.params ?? {}) as Record<string, unknown>;
    store.skipBootForTest();
    store.resetAuthForTest();
    // The product's App root restores the appearance at boot; the harness
    // stands in for that root, so evidence captures keep the real light/dark
    // mechanism instead of forcing a palette.
    void restoreAppearance();
    void restoreLocale();
    // The board harness stands in for an enabled deployment: both halves of
    // the capability gate say yes (the real app registers the client half and
    // reads /v1/capabilities). Permission faces still come from the key map
    // below, so denied/legacy/reader keep their meaning. The deployment-off
    // scenario is the one exception: the server half is false, as an explicit
    // [modules.board] enabled = false reports.
    seedEvidenceChrome();
    setClientCapabilities({ board: true });
    setDeploymentCapabilities({ features: { board: scenario() !== "deployment-off" } });
    setEffectivePermissions(permissions(), false);
    const base = typeof params.base === "string" ? params.base : "";
    store.setBoardTransport(scenario() === "sse-live" && base ? new KeelHttp(base) : transport());
    // The harness shares the app's singletons across scenarios in one test
    // process. Clear the Work projection and its injected transport first, or
    // a previous project scenario leaves `projectsAvailable` true and the
    // Project select appears on a scenario that never had the key.
    workNavigation.clearSession();
    if (scenario().startsWith("project-")) {
      workNavigation.setApiForTest(projectApi);
    } else {
      workNavigation.setApiForTest(null);
      // The live client would answer `listAccounts`, so `identityApi()` would
      // expose a real Project surface. This stub names no Projects at all: the
      // non-project scenarios keep the filter off.
      store.setIdentityTransport({ listAccounts: async () => ({ items: [], limit: 100, hasMore: false }) } as unknown as IdentityApi);
    }
    store.auth.set("ok");
    boardStore.reset();
    const taskId = typeof params.task === "string" ? params.task : null;
    const search =
      scenario() === "channel-meta" || scenario() === "channel-meta-reader"
        ? "channel=work"
        : scenario() === "channel-meta-archived"
          ? "channel=ops"
          : scenario() === "channel-meta-empty"
            ? "channel=work"
            : scenario() === "project-empty-archived"
              ? "archived=1&project=project-empty"
              : scenario() === "project-empty"
              ? "project=project-empty"
              : scenario() === "project-cold" || scenario() === "project-cold-no-read"
                ? ""
                : scenario().startsWith("project-")
                  ? `project=${PROJECT_ID}`
                  : typeof params.search === "string"
                    ? params.search
                    : "";
    if (scenario() === "sync-reader") store.openBoard("sync");
    else if (scenario().startsWith("sync-")) store.openBoard("sync");
    else if (scenario().startsWith("automation-")) store.openBoard("automation");
    else if (scenario() === "task-loading" || scenario() === "task-error") store.openBoard("queue", "999");
    else if (scenario() === "task-stale") store.openBoard("queue", typeof params.task === "string" ? params.task : "809");
    else if (scenario() === "gone") store.openGone();
    else store.openBoard("queue", taskId, search);
    if (scenario().startsWith("channel-manage")) {
      // The board page's route effect resets the sheets after the first route
      // change; open after that pass so the scenario lands on the sheet.
      setTimeout(async () => {
        // The page's route effect preloads; wait for it before opening the
        // sheet so the test starts from the face a user sees after load.
        await boardStore.ensureChannelAdmin();
        channelManageSheet.show();
      }, 50);
    }
    if (scenario() === "new-task-no-channel" || scenario() === "new-task-channel-missing") {
      // Open the sheet without the regular header entry normalizing its
      // channel: the no-channel and channel-missing disabled reasons need the
      // sheet to sit in those machine faces (issue #747 review).
      setTimeout(() => newTaskSheet.show(), 50);
    }
    if (scenario() === "automation-create-schedule") {
      setTimeout(() => newScheduleSheet.show(), 50);
    }
    if (scenario() === "automation-create-watcher") {
      setTimeout(() => newWatcherSheet.show(), 50);
    }
  });
  return (
    <NativeShell
      items={primaryNavItems()}
      activeId={store.route()}
      onNavigate={navigatePrimaryNav}
      brand={{ name: "Keel", logo: <KeelMark size={24} /> }}
      // Owner 2027-01-01: top-bar LOGO only (sg-v2.14.1 draws the brand in the
      // main toolbar row on every mode, never in the sidebar pane/body).
      brandMode="logo"
      title={appRouteTitle()}
      headerMeta={<AppHeaderMeta />}
      toolbarActions={windowSize().width <= 767 ? undefined : <AppGlobalActions />}
      labels={shellLabels()}
      contentMode="fill"
      mobileNav={true}
      mobileNavMax={mobilePrimaryMax(primaryNavItems().length)}
      forceMobile={windowSize().width <= 767 ? true : undefined}
      appearanceToggle={true}
      onAppearanceChange={applyAppearance}
    >
      <View style={{ flex: 1, minHeight: 0, backgroundColor: color.background }}>
        <View style={{ flex: 1, minHeight: 0 }}>
          <If when={store.route() === "gone"} else={<BoardPage />}>
            <GonePage />
          </If>
          <Text testID="harness-state" style={{ position: "absolute", opacity: 0, width: 1, height: 1, overflow: "hidden" }}>{`route=${store.route()} project=${workNavigation.selectedProjectId() ?? ""} projectActors=${boardStore.projectActors().length}`}</Text>
        </View>
      </View>
    </NativeShell>
  );
}

mount(Harness);
