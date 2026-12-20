import { restoreAppearance } from "../../ui/appearance";

// Evidence harnesses mount without App.tsx's boot: apply the stored appearance
// (the app's own key) so a packaged harness can be captured in light or dark.
// TUI harness · the 员工 / 团队 / 运行 chapters in their non-success states —
// change keel-bot-identity-access, A4.4b.
//
// A harness is needed because a test's module graph is not the app's: the seam
// has to be installed inside the launched app. The scenario arrives in the
// launch parameters (`host.params.scenario`):
//
//   bot-loading / bot-empty / bot-error / bot-permission
//   team-loading / team-empty / team-error / team-permission
//   run-error        the team reads, the session ledger answers 500
//   run-permission   the team reads, the session relation is refused
//
// The success faces are driven by the app's own fixture transport
// (`?fixture=1` / `host.params.fixture`), not here.
import { effect, host, mount, signal, Text, View } from "nsh";
import { setIconUploaderForTest } from "../../data/blob-image";
import { setIconRendererForTest } from "../../data/icon-save";
import { setIconSaveAvailableForTest } from "../../data/icon-image";
import { canAny, setEffectivePermissions } from "../../data/permissions";
import { setClientCapabilities, setDeploymentCapabilities } from "../../data/capabilities";
import { KeelApiError } from "../../data/http";
import type { IdentityApi } from "../../data/identity-api";
import type { AccountView, BotView, PermissionScope, TeamBotView } from "../../data/identity";
import type { ProfileView, RoleView } from "../../data/bots-wire";
import type { SessionSummary } from "../../data/contract";
import { identityAccess } from "../../data/identity-access";
import { identityStream } from "../../data/identity-stream";
import { botAccess } from "../../data/bots";
import { store } from "../../data/store";
import { color } from "../../ui/kit";
import { seedEvidenceChrome } from "../evidence-chrome";
import { BooksChapterRoute } from "./chapters";
import { EmployeeDetailPanel, BotDialogs } from "./bots";
import { WorkDraftPanel } from "../work-draft-panel";
import { workDraft } from "../../data/work-draft";
import { WorkNavigation } from "../work-navigation";

const scenario = (): string => String(host.params.scenario ?? "bot-empty");
const chapter = (): string => String(host.params.chapter ?? "bots");

const pageOf = <T,>(items: T[]) => ({ items, limit: 100, hasMore: false });

const BOT_ID = "bot-1";
const TEAM_ID = "team-1";
const RUN_ID = "run-1";

const ACCOUNT: AccountView = {
  accountId: "acc-1",
  username: "lina",
  displayName: "李娜",
  kind: "human",
  isSuperAdmin: false,
};

const BOT: BotView = {
  botId: BOT_ID,
  name: "客服一号",
  profileId: "profile-1",
  accountId: ACCOUNT.accountId,
  modelKind: "text",
  defaultModel: { providerId: "s2api", modelId: "deepseek-v4.1-flash" },
  harness: { tools: ["search_orders"], context: { instruction: "客服一线", permissions: ["session.read"] } },
  archived: false,
};

const TEAM: TeamBotView = {
  teamBotId: TEAM_ID,
  name: "客服团队",
  mission: "在 4 小时内解决客户问题，无法解决时升级人工。",
  roster: [{ botId: BOT_ID, role: "captain" }],
  revision: 1,
  hash: "harness-team-v1",
  archived: false,
};

const PROFILE: ProfileView = { profileId: "profile-1", accountId: ACCOUNT.accountId, roleId: "role-1" };
const ROLE: RoleView = { roleId: "role-1", name: "客服专员" };
const SUMMARY: SessionSummary = {
  sessionId: RUN_ID,
  createdAt: new Date().toISOString(),
  updatedAt: new Date().toISOString(),
  runStatus: "running",
  title: "本周退款原因分析",
};

const failure = (): KeelApiError =>
  new KeelApiError(500, "服务暂时没有响应", [], undefined, undefined, {}, "k-test-1");

const forbidden = (): KeelApiError =>
  new KeelApiError(403, "permission denied", [], undefined, "missing_relation", {
    reason: "missing_relation",
    requiredKey: "session.read",
  });

const apiFor = (name: string): IdentityApi => ({
  async listAccounts() {
    return pageOf([ACCOUNT]);
  },
  async listPermissionGroups() {
    return pageOf([]);
  },
  async listProfiles() {
    return pageOf([PROFILE]);
  },
  async listRoles() {
    return pageOf([ROLE]);
  },
  async listBots() {
    if (name === "bot-loading") return new Promise(() => {});
    if (name === "bot-error") throw failure();
    if (name === "bot-empty") return pageOf([]);
    return pageOf([BOT]);
  },
  async getBot() {
    if (name === "bot-detail-loading") return new Promise(() => {});
    if (name === "bot-detail-error") throw failure();
    if (name === "bot-not-found") {
      throw new KeelApiError(404, "bot not found", [], undefined, "not_found", {}, "k-test-1");
    }
    return BOT;
  },
  async updateBot(_botId, input) {
    return {
      ...BOT,
      ...(input.name !== undefined ? { name: input.name } : {}),
      ...(input.avatar !== undefined ? { avatar: input.avatar ?? undefined } : {}),
    };
  },
  async createBot(input) {
    if (name === "bot-create-pending") {
      // Long enough for the test to inspect the disabled busy form.
      await new Promise((resolve) => setTimeout(resolve, 5000));
      return { ...BOT, botId: "bot-pending", name: input.name };
    }
    if (name === "bot-create-forbidden") {
      throw new KeelApiError(403, "permission denied", [], undefined, "missing_grant", {
        reason: "missing_grant",
        requiredKey: "role.manage",
      });
    }
    return { ...BOT, name: input.name };
  },
  async listTeamBots() {
    if (name === "team-loading") return new Promise(() => {});
    if (name === "team-error") throw failure();
    if (name === "team-empty") return pageOf([]);
    return pageOf([TEAM]);
  },
  async getTeamBot() {
    if (name === "team-detail-loading") return new Promise(() => {});
    if (name === "team-detail-error") throw failure();
    return TEAM;
  },
  async listSessions() {
    if (name === "group-error") throw failure();
    if (name === "group-loading") return new Promise(() => {});
    if (name === "group-empty") return [];
    return [SUMMARY];
  },
  async sessionEvents() {
    if (name === "run-error") throw failure();
    if (name === "run-permission") throw forbidden();
    return [];
  },
  async teamTasks() {
    if (name === "run-permission") throw forbidden();
    return { tasks: [], hasMore: false };
  },
  async listSubagents() {
    if (name === "run-permission") throw forbidden();
    return [];
  },
});

const ALL_KEYS: Record<string, PermissionScope> = {
  "bot.read": "tenant",
  "board.read": "tenant",
  "task.read": "team",
  "bot.create": "tenant",
  "bot.manage": "tenant",
  "bot.bind": "tenant",
  "bot.invoke": "tenant",
  "team_bot.read": "tenant",
  "team_bot.manage": "tenant",
  "account.read": "tenant",
  "account.manage": "tenant",
  "role.manage": "tenant",
  "profile.manage": "tenant",
  "permission.read": "tenant",
  "session.read": "team",
  "session.write": "tenant",
  "session.delete": "tenant",
  "session.pin": "tenant",
  "audit.read": "tenant",
};

identityAccess.resetForTest();
botAccess.resetForTest();
store.skipBootForTest();
store.setIdentityTransport(apiFor(scenario()));
// The create dialog reads the model registry; a harness has no model route.
store.models.set([
  { providerId: "s2api", modelId: "deepseek-v4.1-flash", selectable: true, executable: true },
]);
store.registryLoaded.set(true);
seedEvidenceChrome();
const withoutProfileManage = (): Record<string, PermissionScope> => {
  const keys = { ...ALL_KEYS };
  delete keys["role.manage"];
  delete keys["profile.manage"];
  return keys;
};
const operatorKeys = (): Record<string, PermissionScope> => ({
  "bot.read": "tenant",
  "board.read": "tenant",
  "task.read": "team",
  "bot.create": "tenant",
  "session.read": "team",
});
const identityOnlyKeys = (): Record<string, PermissionScope> => ({
  "bot.read": "tenant",
  "account.manage": "tenant",
  "role.manage": "tenant",
  "profile.manage": "tenant",
});
/** Identity document keys plus `bot.create`: exactly the server's inline Bot
 * create gate, and the predicate the sprite entry must use. */
const identityBotCreateKeys = (): Record<string, PermissionScope> => ({
  ...identityOnlyKeys(),
  "bot.create": "tenant",
});
const draftPermissionKeys = (): Record<string, PermissionScope> => ({
  "bot.read": "tenant",
  "session.read": "team",
  "bot.invoke": "tenant",
});
const detailPermissionKeys = (): Record<string, PermissionScope> => ({
  "session.write": "tenant",
});
const groupPermissionKeys = (): Record<string, PermissionScope> => ({
  "bot.read": "tenant",
});
seedEvidenceChrome();
setClientCapabilities({ board: true });
setDeploymentCapabilities({ features: { board: true } });
setEffectivePermissions(
  scenario() === "bot-permission"
    ? { "session.read": "team" }
    : scenario() === "team-permission"
      ? { "bot.read": "tenant", "session.read": "team" }
      : scenario() === "no-profile-manage"
        ? withoutProfileManage()
        : scenario() === "bot-operator"
          ? operatorKeys()
          : scenario() === "identity-only"
            ? identityOnlyKeys()
            : scenario() === "identity-bot-create"
              ? identityBotCreateKeys()
              : scenario() === "draft-permission"
                ? draftPermissionKeys()
                : scenario() === "detail-permission"
                  ? detailPermissionKeys()
                  : scenario() === "group-permission"
                    ? groupPermissionKeys()
                    : ALL_KEYS,
  false,
);
const object = typeof host.params.object === "string" && host.params.object !== "" ? host.params.object : null;
if (chapter() === "teams") {
  store.openChapter("teams");
  if (object !== null) store.openTeam(object);
} else if (chapter() === "run") store.openTeamRun(TEAM_ID, RUN_ID);
else {
  store.openChapter("workspace");
  if (object !== null) store.openBot(object);
}

// The avatar save path renders a blob; this harness has no file endpoint, so it
// records the upload answer and returns a stable image reference. The TUI
// product disables the save; the harness injects the renderer it lacks.
setIconSaveAvailableForTest(true);
setIconRendererForTest(async () => new Blob(["harness-avatar-png"], { type: "image/png" }));
setIconUploaderForTest(async (blob) => ({ fileId: blob.type === "image/svg+xml" ? "harness-avatar-svg" : "harness-avatar-png" }));

function Harness() {
  // The app root owns these reads; this harness stands in for that root.
  effect(() => {
    identityStream.sync(store.auth());
    if (canAny(["bot.read", "bot.manage"])) botAccess.ensureBots();
    if (canAny(["team_bot.read", "team_bot.manage"])) botAccess.ensureTeams();
  });
  return (
    <View style={{ flex: 1, minHeight: 0, backgroundColor: color.background }}>
      <Text testID="harness-draft-sent" style={{ position: "absolute", opacity: 0, width: 1, height: 1, overflow: "hidden" }}>{`sent=${JSON.stringify(retrySent())}`}</Text>
      <Text testID="harness-bot-avatar" style={{ position: "absolute", opacity: 0, width: 1, height: 1, overflow: "hidden" }}>{`avatar=${JSON.stringify(botAccess.botDetail()?.avatar ?? null)}`}</Text>
      <View style={{ flex: 1, minHeight: 0 }}>
        <If when={scenario() === "draft-error" || scenario() === "draft-permission" || scenario() === "draft-retry"} else={
          <If when={chapter() !== "teams" && chapter() !== "run"} else={<BooksChapterRoute />}>
            <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "row" }}>
              <View style={{ width: 340, flexShrink: 0, minHeight: 0 }}>
                <WorkNavigation onSelect={(id) => void store.openSession(id)} activeId={store.activeId()} wide />
              </View>
              <If when={store.routeObjectId() !== null}>
                <EmployeeDetailPanel
                  botId={store.routeObjectId() ?? ""}
                  onClose={() => store.closeBot()}
                  onOpenSession={(id) => void store.openSession(id)}
                />
              </If>
            </View>
          </If>
        }>
          <WorkDraftPanel botId={BOT_ID} onOpenSession={() => {}} />
        </If>
      </View>
      <BotDialogs />
    </View>
  );
}

// The draft failure face needs a draft: open it and give the create failure a
// real banner (the panel reads the per-Bot entry, not a standalone error prop).
if (scenario() === "draft-error") {
  workDraft.open(BOT_ID);
  workDraft.setText(BOT_ID, "这条消息没有发出去");
  workDraft.setError(BOT_ID, "创建会话失败：服务暂时没有响应");
}
if (scenario() === "draft-permission") {
  workDraft.open(BOT_ID);
  workDraft.setText(BOT_ID, "只读草稿");
}
if (scenario() === "detail-revoke") {
  setTimeout(() => {
    setEffectivePermissions({}, false);
    void botAccess.refreshForEvent(new Set(["bots"]));
  }, 800);
}
if (scenario() === "group-loading") {
  store.sessionsError.set(null);
  store.sessionsLoading.set(true);
}
if (scenario() === "group-empty") {
  store.sessionsError.set(null);
  store.sessions.set([]);
  store.sessionsLoading.set(false);
}
if (scenario() === "group-error") {
  store.sessionsError.set("服务暂时没有响应");
  store.sessionsLoading.set(false);
}
const retrySent = signal<{ text: string; pending: number } | null>(null);
if (scenario() === "draft-retry") {
  store.createBotSession = async () => ({ sessionId: "sess-retry" });
  store.sendFirstMessage = async (_sessionId, text, pending) => {
    retrySent.set({ text, pending: pending?.length ?? 0 });
    return { ok: true };
  };
  workDraft.open(BOT_ID);
  workDraft.setText(BOT_ID, "旧文本");
  workDraft.setError(BOT_ID, "会话已创建，但第一条消息没有发出去：网络中断。重试会复用这条会话。");
}

void restoreAppearance();
mount(Harness);
