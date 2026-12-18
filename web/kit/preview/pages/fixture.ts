// Preview-only fixture for the production page/page-level composite previews.
//
// The wrappers under this directory import the real screens; this module seeds
// the same production store those screens read, so nothing is re-implemented.
// It runs only inside the standalone ComponentsPreview package: no product
// module imports this directory (scripts/preview-boundary.mjs enforces that).
//
// Every applier writes the signals the real screen already reads and restores
// the default on cleanup. No applier reads a signal, so the wrapper effect
// never re-runs itself.
import { store } from "../../../src/data/store";
import { setClientCapabilities, resetCapabilitiesForTest } from "../../../src/data/capabilities";
import { setEffectivePermissions } from "../../../src/data/permissions";
import { workNavigation } from "../../../src/data/work-navigation";
import type {
  ConversationView,
  DecisionView,
  QueueItemView,
  SessionSummary,
  TurnView,
  WorkSegment,
} from "../../../src/data/contract";
import type { ProjectDetail, WorkApi, WorkProject } from "../../../src/data/work-contract";

export const PREVIEW_SESSION_ID = "preview-release";
export const PREVIEW_ERROR_SESSION_ID = "preview-release";

const NOW = Date.parse("2026-12-18T09:30:00Z");

const bot = { id: "bot-preview", name: "运营助手", title: "发布运营" };
const botSecond = { id: "bot-atlas", name: "资料助手", title: "知识库" };

/** Real SessionSummary rows: owned, shared, frozen, pending decision, queued. */
export const PREVIEW_SESSIONS: SessionSummary[] = [
  {
    sessionId: PREVIEW_SESSION_ID,
    title: "发布准备 · v0.26",
    createdAt: "2026-12-18T08:00:00Z",
    updatedAt: "2026-12-18T09:32:00Z",
    lastMessageAt: "2026-12-18T09:32:00Z",
    lastUserMessageAt: "2026-12-18T09:30:00Z",
    ownerAccountId: "owner",
    bot,
    runStatus: "ready",
    projectChips: [{ projectId: "project-release", name: "发布准备", logo: {} }],
    lastMessage: "发布检查清单已生成，等待确认是否执行灰度发布。",
  },
  {
    sessionId: "preview-waiting",
    title: "灰度批次确认",
    updatedAt: "2026-12-18T09:10:00Z",
    lastMessageAt: "2026-12-18T09:10:00Z",
    ownerAccountId: "owner",
    bot: botSecond,
    runStatus: "waiting",
    pendingDecision: true,
    lastMessage: "请选择灰度比例：5% / 20% / 50%。",
  },
  {
    sessionId: "preview-frozen",
    title: "发布后回滚预案",
    updatedAt: "2026-12-17T18:20:00Z",
    lastMessageAt: "2026-12-17T18:20:00Z",
    ownerAccountId: "owner",
    bot,
    frozen: true,
    frozenByDisplayName: "Owner",
    freezeReason: "等待评审",
    lastMessage: "回滚脚本与检查点已记录。",
  },
  {
    sessionId: "preview-shared",
    title: "同事的验收记录",
    updatedAt: "2026-12-17T16:00:00Z",
    lastMessageAt: "2026-12-17T16:00:00Z",
    sharedWithMe: true,
    ownerAccountId: "someone-else",
    ownerDisplayName: "林澈",
    bot: botSecond,
    lastMessage: "桌面端与移动端验收都通过了。",
  },
  {
    sessionId: "preview-queued",
    title: "发布说明草稿",
    updatedAt: "2026-12-17T12:00:00Z",
    lastMessageAt: "2026-12-17T12:00:00Z",
    ownerAccountId: "owner",
    bot: botSecond,
    runStatus: "queued",
    queue: { position: 2, etaKnown: true, etaSeconds: 90 },
    lastMessage: "补充升级步骤与下载页链接。",
  },
];

const input = (seq: number, text: string, delivery: "queue" | "guide" = "queue") => ({
  seq,
  requestId: `req-${seq}`,
  text,
  delivery,
  createdAt: NOW - (10 - seq) * 60_000,
});

const segment = (id: string, calls: WorkSegment["toolCalls"], assistantText?: string): WorkSegment => ({
  segmentId: id,
  startedAt: NOW - 8 * 60_000,
  endedAt: NOW - 7 * 60_000,
  toolCalls: calls,
  assistantText,
});

const completedTurn: TurnView = {
  turnId: "t_1",
  ordinal: 1,
  origin: "user_prompt",
  status: "completed",
  visibleInputs: [input(1, "帮我整理发布检查清单，并确认当前分支状态。")],
  workSegments: [
    segment("seg-1", [
      {
        toolCallId: "call-git-status",
        name: "bash",
        args: { command: "git status --short && git log -1 --oneline" },
        result: { stdout: "clean\n9f2c1ab chore(release): prepare v0.26.0" },
        startedAt: NOW - 8 * 60_000,
        finishedAt: NOW - 7 * 60_000 + 4_000,
      },
      {
        toolCallId: "call-checklist",
        name: "read",
        args: { path: "docs/release-checklist.md" },
        result: { content: "构建 · 证据 · 下载页 · SHA 对表" },
        startedAt: NOW - 7 * 60_000 + 4_000,
        finishedAt: NOW - 7 * 60_000 + 9_000,
      },
    ], "工作区干净，HEAD 是 `9f2c1ab`。"),
  ],
  assistantOutput: [
    "## 发布检查清单",
    "",
    "- [x] 工作区干净，HEAD `9f2c1ab`",
    "- [x] 发布说明包含升级步骤",
    "- [ ] 灰度批次确认（等待你的选择）",
    "",
    "```bash",
    "pnpm release:verify",
    "```",
  ].join("\n"),
  postTurnEvents: [],
  runSummary: { turns: 1, tokensIn: 1820, tokensOut: 640, stopReason: "stop", durationMs: 38_000, provider: "openai", model: "gpt-5" },
};

const followUpTurn: TurnView = {
  turnId: "t_2",
  ordinal: 2,
  origin: "queue_drain",
  status: "running",
  visibleInputs: [input(2, "把灰度比例写进发布说明。", "guide")],
  workSegments: [
    segment("seg-2", [], "正在更新发布说明…"),
  ],
  assistantOutput: "",
  postTurnEvents: [],
};

const failedTurn: TurnView = {
  turnId: "t_3",
  ordinal: 3,
  origin: "user_prompt",
  status: "failed",
  visibleInputs: [input(3, "再跑一次发布验证。")],
  workSegments: [],
  error: "模型连接超时（示例错误）",
  postTurnEvents: [],
};

const openDecision: DecisionView = {
  decisionId: "dec-preview-grey",
  seq: 4,
  kind: "choice",
  question: "本次灰度发布使用哪个批次比例？",
  options: [
    { optionId: "five", label: "5% 内部先验", description: "最小暴露面，观察 30 分钟" },
    { optionId: "twenty", label: "20% 灰度", description: "覆盖主要租户" },
    { optionId: "fifty", label: "50% 灰度", description: "接近全量，风险更高" },
  ],
  recommendation: "five",
  status: "open",
  allowFreeText: false,
};

const queueItem: QueueItemView = {
  requestId: "req-queue-1",
  text: "发布完成后把下载页链接同步给值班同事。",
  delivery: "queue",
  createdAt: NOW - 60_000,
};

const conversation = (turns: TurnView[], decisions: DecisionView[] = []): ConversationView => ({
  sessionId: PREVIEW_SESSION_ID,
  turns,
  decisions,
  queue: turns.length ? [queueItem] : [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 12 },
});

function defaultTurns(): TurnView[] {
  return [completedTurn, followUpTurn];
}

/** The error face: a failed last turn plus the composer's turn error banner. */
const errorTurns = (): TurnView[] => [completedTurn, failedTurn];

/** The empty face: the store has an open session whose projection has no rows. */
const emptyConversation = (): ConversationView => ({
  sessionId: PREVIEW_SESSION_ID,
  turns: [],
  decisions: [],
  queue: [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 0 },
});

const previewProject: WorkProject = {
  projectId: "project-release",
  name: "发布准备",
  description: "v0.26 发布、灰度与回滚预案。",
  logo: {},
  createdAt: "2026-12-15T09:00:00Z",
  updatedAt: "2026-12-18T09:00:00Z",
};

const previewProjectDetail: ProjectDetail = {
  project: previewProject,
  members: [{ botId: bot.id, bot: { id: bot.id, name: bot.name, title: bot.title } }],
  sessionIds: [PREVIEW_SESSION_ID, "preview-frozen"],
};

/** The same WorkApi the real WorkNavigation reads; every read resolves from
 * this fixture and every write is a no-op (the preview never mutates data). */
export const PREVIEW_WORK_API: WorkApi = {
  async listProjects() { return [previewProject]; },
  async getProjectDetail(projectId: string) { return projectId === previewProject.projectId ? previewProjectDetail : { project: { ...previewProject, projectId }, members: [], sessionIds: [] }; },
  async createProject(inputValue) { return { ...previewProject, projectId: "project-created", name: inputValue.name }; },
  async addProjectMember() {},
  async removeProjectMember() {},
  async listSessionPins() { return { pins: [{ sessionId: PREVIEW_SESSION_ID, pinnedAt: "2026-12-18T08:30:00Z", sortKey: 1, sortVersion: 1 }], sortVersion: 1 }; },
  async pinSession() {},
  async unpinSession() {},
  async reorderSessionPins(ids) { return { pins: ids.map((sessionId, index) => ({ sessionId, pinnedAt: "2026-12-18T08:30:00Z", sortKey: index, sortVersion: 2 })), sortVersion: 2 }; },
};

/** A transport whose reads succeed with no rows: the real empty Work face. */
export const EMPTY_WORK_API: WorkApi = {
  async listProjects() { return []; },
  async getProjectDetail(projectId: string) { return { project: { ...previewProject, projectId, name: "" }, members: [], sessionIds: [] }; },
  async createProject(inputValue) { return { ...previewProject, name: inputValue.name }; },
  async addProjectMember() {},
  async removeProjectMember() {},
  async listSessionPins() { return { pins: [], sortVersion: 1 }; },
  async pinSession() {},
  async unpinSession() {},
  async reorderSessionPins() { return { pins: [], sortVersion: 1 }; },
};

const PERMISSIONS = {
  "session.read": "own" as const,
  "session.delete": "own" as const,
  "session.pin": "own" as const,
  "project.read": "own" as const,
  "project.manage": "own" as const,
};

const PERMISSIONS_NO_SESSION_READ = {
  "session.delete": "own" as const,
  "session.pin": "own" as const,
  "project.read": "own" as const,
  "project.manage": "own" as const,
};

let booted = false;

/** Boot the fixture once per preview process. Real signals, real screens. */
export function bootPreviewFixture(): void {
  if (booted) return;
  booted = true;
  store.skipBootForTest();
  store.auth.set("ok");
  store.identity.set({
    tenantId: "tenant-preview",
    accountId: "owner",
    username: "owner",
    displayName: "Owner",
    disabled: false,
    isSuperAdmin: false,
    permissions: {},
  });
  setEffectivePermissions(PERMISSIONS, false);
  resetCapabilitiesForTest();
  setClientCapabilities({ board: true });
  // The page previews exercise the list/work surfaces, not the server-backed
  // message search; leave those capabilities off so typing cannot start a read.
  store.sessionsLoading.set(false);
  store.sessionsLoaded.set(true);
  store.sessionsError.set(null);
  store.sessions.set(PREVIEW_SESSIONS);
  store.activeId.set(PREVIEW_SESSION_ID);
  store.conversation.set(conversation(defaultTurns(), [openDecision]));
  store.connection.set({ status: "open", lastSeq: 12 });
  store.sessionFreeze.set({ frozen: false });
  store.turnError.set(null);
  workNavigation.setApiForTest(PREVIEW_WORK_API);
  workNavigation.mode.set("sessions");
}

export function applyConversationState(state: string): void {
  bootPreviewFixture();
  store.activeId.set(PREVIEW_SESSION_ID);
  store.turnError.set(null);
  store.sessionFreeze.set({ frozen: false });
  store.connection.set({ status: "open", lastSeq: 12 });
  switch (state) {
    case "loading":
      store.conversation.set(null);
      return;
    case "empty":
      store.conversation.set(emptyConversation());
      return;
    case "error":
      store.conversation.set(conversation(errorTurns()));
      store.turnError.set({ sessionId: PREVIEW_SESSION_ID, turnId: "t_3", text: "模型连接超时（示例错误）", retryable: true });
      store.connection.set({ status: "reconnecting", lastSeq: 8 });
      return;
    case "disabled":
      store.conversation.set(conversation(defaultTurns(), [openDecision]));
      store.sessionFreeze.set({
        frozen: true,
        frozenAt: "2026-12-18T09:00:00Z",
        frozenByAccountId: "owner",
        frozenByDisplayName: "Owner",
        freezeReason: "发布冻结（示例）",
      });
      return;
    case "success":
    case "default":
    default:
      store.conversation.set(conversation(defaultTurns(), [openDecision]));
  }
}

export function applySessionListState(state: string): void {
  bootPreviewFixture();
  store.sessions.set(PREVIEW_SESSIONS);
  store.sessionsLoading.set(false);
  store.sessionsError.set(null);
  switch (state) {
    case "loading":
      store.sessionsLoading.set(true);
      return;
    case "empty":
      store.sessions.set([]);
      return;
    case "error":
      store.sessions.set([]);
      store.sessionsError.set("无法连接 Keel 服务：示例网络错误。确认服务已启动后重试。");
      return;
    case "permission-denied":
      store.sessions.set([]);
      store.sessionsError.set("无权限读取会话（缺少 session.read）。");
      return;
    case "success":
    case "default":
    default:
      return;
  }
}

export function applyWorkNavigationState(state: string): void {
  bootPreviewFixture();
  setEffectivePermissions(PERMISSIONS, false);
  store.sessions.set(PREVIEW_SESSIONS);
  store.sessionsLoading.set(false);
  store.sessionsError.set(null);
  switch (state) {
    case "loading":
      store.sessionsLoading.set(true);
      return;
    case "empty":
      store.sessions.set([]);
      // The Projects mode's empty face is a real read result: clear the same
      // projection the fake API filled and drop the read transport so a late
      // ensureLoaded cannot repopulate it after this state is applied.
      workNavigation.setApiForTest(EMPTY_WORK_API);
      workNavigation.projects.set([]);
      workNavigation.projectDetails.set({});
      return;
    case "error":
      store.sessions.set([]);
      store.sessionsError.set("无法连接 Keel 服务：示例网络错误。确认服务已启动后重试。");
      return;
    case "permission-denied":
      setEffectivePermissions(PERMISSIONS_NO_SESSION_READ, false);
      return;
    case "success":
    case "default":
    default:
      workNavigation.setApiForTest(PREVIEW_WORK_API);
      workNavigation.projects.set([previewProject]);
      workNavigation.projectDetails.set({ [previewProject.projectId]: previewProjectDetail });
      return;
  }
}
