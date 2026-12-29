// Preview-only wrappers for the production page-level composites that are not
// the workspace/chat surfaces: entry points are named after the preview
// manifest entries so the generated page registry imports them; each wrapper
// mounts the REAL production screen over the fixture store (app-fixture.ts)
// and drives the state the manifest declares through the real store seams.
import { cleanup, effect, View, type ViewStyle } from "nsh";
import { color, space } from "../../../src/ui/kit";
import { store } from "../../../src/data/store";
import { boardStore } from "../../../src/data/board";
import { workNavigation } from "../../../src/data/work-navigation";
import { identityAccess } from "../../../src/data/identity-access";
import { botAccess } from "../../../src/data/bots";
import { appFixtureClient, applyFixturePermissions, APP_PREVIEW_RUN_ID, APP_PREVIEW_SESSION_ID, APP_PREVIEW_TEAM_ID, bootAppFixture, resetAppPreview, scriptedIdentityClient, setAppFixtureFailure } from "./app-fixture";
import { PreviewGate, usePreviewReady } from "./state-ready";
import { paletteOpen, setPaletteQuery, CommandPalette as ProdCommandPalette } from "../../../src/screens/command-palette";
import { SessionModelPicker as ProdSessionModelPicker, pickerOpen } from "../../../src/screens/model-picker";
import { openSessionShare, shares } from "../../../src/data/shares";
import { ShareDialog as ProdShareDialog } from "../../../src/screens/share-dialog";
import { openSessionFreeze, FreezeDialog as ProdFreezeDialog } from "../../../src/screens/session-freeze";
import { requestDelete, DeleteDialog as ProdDeleteDialog } from "../../../src/screens/delete-dialog";
import { SandboxesSection as ProdSandboxesSection, loadSandboxTree } from "../../../src/screens/sandbox-tree";
import { AttachmentRow as ProdAttachmentRow, type AttachmentRowSource } from "../../../src/screens/attachment-row";
import { KeelHarnessChatView } from "../../../src/embed/chat-view";
import { PluginsScreen as ProductionPluginsScreen } from "../../../src/screens/plugins";
import { IdentityChapter as ProdIdentityChapter } from "../../../src/screens/books/identity";
import { RecordsChapter as ProdRecordsChapter } from "../../../src/screens/books/records";
import { TeamsChapter as ProdTeamsChapter } from "../../../src/screens/books/teams";
import { EmployeeDetailPanel as ProdEmployeeDetailPanel, selectBotSection } from "../../../src/screens/books/bots";
import { BooksChapterRoute as ProdBooksChapterRoute } from "../../../src/screens/books/chapters";
import { TeamRunPage as ProdTeamRunPage } from "../../../src/screens/books/run";
import { GonePage as ProdGonePage, BoardPage as ProdBoardPage } from "../../../src/screens/board/page";
import { SessionStatusPane as ProdSessionStatusPane } from "../../../src/screens/session-status-pane";
import { SystemBarOverlays as ProdSystemBarOverlays } from "../../../src/screens/system-bar";
import { LoginScreen } from "../../../src/screens/login";
import { WorkspaceColumns } from "../../../src/screens/workspace-columns";
import { Conversation } from "../../../src/screens/conversation";
import { WorkNavigation } from "../../../src/screens/work-navigation";
import { SessionList } from "../../../src/screens/session-list";
import { setSandboxFetch } from "../../../src/data/sandboxes";
import { fixtureAccountId, fixtureBotId } from "../../../src/data/fixture-identity";
import type { AttachmentPart, ConversationView, InputView } from "../../../src/data/contract";
import { setEffectivePermissions } from "../../../src/data/permissions";
import { KeelApiError } from "../../../src/data/http";

const frame = (): ViewStyle => ({ width: "100%", flex: 1, minHeight: 0, overflow: "hidden", backgroundColor: color.background });

/** Run `apply` after the fixture boot settles; restore base permissions and UI
 * state on cleanup. */
function usePreviewState(state: () => string, apply: (state: string) => void | Promise<void>, cleanupExtra?: () => void) {
  effect(() => {
    const current = state();
    void (async () => {
      await bootAppFixture();
      resetAppPreview();
      await applyFixturePermissions();
      await apply(current);
    })();
    cleanup(() => {
      cleanupExtra?.();
      resetAppPreview();
    });
  });
}

// ---- settings-side page wrappers are in settings-preview.tsx ----------------

// ---- board ----------------------------------------------------------------

const boardFixture = (state: string) => {
  // Real fixture tasks (FixtureBoard): the real BoardApi owns the rows; only
  // the state script swaps the read/stream for the declared failure faces.
  const client = appFixtureClient();
  const base = {
    boardMe: () => client.boardMe(),
    boardChannels: (after?: string, limit?: number) => client.boardChannels(after, limit),
    boardActors: (limit?: number) => client.boardActors(limit),
    boardStream: () => () => {},
  };
  if (state === "loading") return { ...base, boardTasks: () => new Promise<never>(() => {}) };
  if (state === "empty") return { ...base, boardTasks: async () => ({ tasks: [], cursor: "0" }) };
  if (state === "error") return { ...base, boardTasks: async () => { throw new Error("board network failure"); } };
  if (state === "permission-denied") return { ...base, boardChannels: async () => { throw new KeelApiError(403, "forbidden"); }, boardTasks: async () => { throw new KeelApiError(403, "forbidden"); } };
  if (state === "disabled") return { ...base, boardChannels: async () => { throw new KeelApiError(404, "board disabled", [], undefined, "board_disabled"); }, boardTasks: async () => { throw new KeelApiError(404, "board disabled", [], undefined, "board_disabled"); } };
  return { ...base, boardTasks: (query: Parameters<typeof client.boardTasks>[0]) => client.boardTasks(query) };
};

/** BoardPage: the real board route adapter + BoardSurface at queue/task/sync/
 * automation, over a real BoardApi whose failure faces are scripted (the same
 * shapes a live server answers). */
export function BoardPage(props: { state?: string; boardView?: string; boardTask?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const view = () => (props.boardView ?? "queue") as "queue" | "task" | "sync" | "automation";
  const task = () => props.boardTask ?? null;
  usePreviewState(state, async (current) => {
    const fixture = boardFixture(current);
    store.setBoardTransport(fixture as never);
    boardStore.reset();
    if (current === "permission-denied") setEffectivePermissions({ "board.read": "tenant" } as never, false);
    if (current === "disabled") setEffectivePermissions({ "board.read": "tenant", "board.manage": "tenant" } as never, false);
    if (view() === "sync") store.openBoard("sync");
    else if (view() === "automation") store.openBoard("automation");
    else store.openBoard("queue", task());
  });
  return (
    <View testID="preview-page-board" accessibilityLabel={`BoardPage 页面预览 · ${view()} · ${state()}`} style={{ flex: 1, minHeight: 0, backgroundColor: color.background }}>
      <ProdBoardPage />
    </View>
  );
}

/** GonePage: the retired /superagent 404 placeholder (no data read). */
export function GonePage(props: { state?: string }) {
  bootAppFixture();
  effect(() => { cleanup(() => resetAppPreview()); });
  return (
    <View testID="preview-page-gone" accessibilityLabel="GonePage 页面预览" style={frame()}>
      <ProdGonePage />
    </View>
  );
}

// ---- plugins / books ------------------------------------------------------

/** PluginsScreen: real plugin page over the fixture plugin transport with the
 * declared state (loading / empty / error / 403 permission). */
export function PluginsScreen(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["plugin.read"] : []);
    const base = {
      plugins: async () => ({ generation: 1, plugins: [{ id: "demo.plugin", version: "1.0.0", state: "enabled", provides: {}, requires: [], tools: [], hooks: [], triggers: [], diagnostics: [] }], tools: [] }),
      triggers: async () => ({ triggers: [] }),
    };
    if (current === "loading") store.setPluginTransport({ plugins: () => new Promise<never>(() => {}), triggers: () => new Promise<never>(() => {}) });
    else if (current === "empty") store.setPluginTransport({ ...base, plugins: async () => ({ generation: 1, plugins: [], tools: [] }) });
    else if (current === "error") store.setPluginTransport({ ...base, plugins: async () => { throw new Error("插件清单读取失败（示例错误）"); } });
    else if (current === "permission-denied") { await applyFixturePermissions(["plugin.read", "plugin.lifecycle.install", "plugin.invoke"]); store.setPluginTransport({ ...base, plugins: async () => { throw new KeelApiError(403, "没有权限读取插件（示例）", [], undefined, "forbidden"); } }); }
    else store.setPluginTransport(base as never);
    store.route.set("plugins");
    void store.loadPlugins();
  });
  return (
    <View testID="preview-page-plugins" accessibilityLabel={`PluginsScreen 页面预览 · ${state()}`} style={frame()}>
      <ProductionPluginsScreen />
    </View>
  );
}

/** IdentityChapter: real accounts/groups chapter over the fixture identity
 * transport. Each state is driven through the real transport seam BEFORE the
 * screen mounts (PreviewGate): loading = reads that never settle, empty = an
 * empty directory, error = a 500 read, permission = stripped account.read. */
export function IdentityChapter(props: { state?: string; section?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const section = () => (props.section === "groups" ? "groups" : "accounts") as "accounts" | "groups";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["account.read", "permission.read", "account.manage", "permission.manage", "bot.read"] : []);
    identityAccess.resetForTest();
    store.openIdentitySection(section());
    if (current === "loading") {
      store.setIdentityTransport(scriptedIdentityClient({ listAccounts: () => new Promise<never>(() => {}), listPermissionGroups: () => new Promise<never>(() => {}), listBots: () => new Promise<never>(() => {}) }));
    } else if (current === "empty") {
      store.setIdentityTransport(scriptedIdentityClient({ listAccounts: async () => ({ items: [], limit: 100, hasMore: false }), listPermissionGroups: async () => ({ items: [], limit: 100, hasMore: false }), listBots: async () => ({ items: [], limit: 100, hasMore: false }) }));
    } else if (current === "error") {
      store.setIdentityTransport(scriptedIdentityClient({ listAccounts: async () => { throw new KeelApiError(500, "账号读取失败（示例错误）"); }, listPermissionGroups: async () => { throw new KeelApiError(500, "权限组读取失败（示例错误）"); } }));
    }
  });
  return (
    <View testID="preview-page-identity" accessibilityLabel={`IdentityChapter 页面预览 · ${section()} · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}><ProdIdentityChapter /></View></PreviewGate>
    </View>
  );
}

/** RecordsChapter: real audit ledger chapter over the fixture identity
 * transport. loading/empty/error/permission/disabled are all real faces of the
 * chapter's RecordsPageMachine: a pending ledger read, an empty ledger, a 500
 * read, a stripped audit.read, and a 404/405/501 route ("待接入" disabled). */
export function RecordsChapter(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["audit.read"] : []);
    identityAccess.resetForTest();
    store.openChapter("records");
    if (current === "loading") {
      store.setIdentityTransport(scriptedIdentityClient({ listAuditEvents: () => new Promise<never>(() => {}) }));
    } else if (current === "empty") {
      store.setIdentityTransport(scriptedIdentityClient({ listAuditEvents: async () => ({ items: [], limit: 100, hasMore: false }) }));
    } else if (current === "error") {
      store.setIdentityTransport(scriptedIdentityClient({ listAuditEvents: async () => { throw new KeelApiError(500, "审计台账读取失败（示例错误）"); } }));
    } else if (current === "disabled") {
      store.setIdentityTransport(scriptedIdentityClient({ listAuditEvents: async () => { throw new KeelApiError(404, "the audit route has not landed"); } }));
    }
  });
  return (
    <View testID="preview-page-records" accessibilityLabel={`RecordsChapter 页面预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}><ProdRecordsChapter /></View></PreviewGate>
    </View>
  );
}

/** TeamsChapter: real team index / team page over the fixture identity
 * transport (default / loading / empty / error / permission). */
export function TeamsChapter(props: { state?: string; teamView?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const teamView = () => props.teamView ?? "index";
  const ready = usePreviewReady(state, async (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["team_bot.read", "team_bot.manage", "bot.read"] : []);
    store.openChapter("teams");
    if (teamView() === "team") {
      store.openTeam(APP_PREVIEW_TEAM_ID);
      return;
    }
    if (current === "loading") {
      store.setIdentityTransport(scriptedIdentityClient({ listTeamBots: () => new Promise<never>(() => {}) }));
      void botAccess.loadTeams();
      return;
    }
    if (current === "empty") {
      store.setIdentityTransport(scriptedIdentityClient({ listTeamBots: async () => ({ items: [], limit: 100, hasMore: false }) }));
    } else if (current === "error") {
      store.setIdentityTransport(scriptedIdentityClient({ listTeamBots: async () => { throw new KeelApiError(500, "团队索引读取失败（示例错误）"); } }));
    } else if (current === "permission-denied") {
      store.setIdentityTransport(scriptedIdentityClient({ listTeamBots: async () => { throw new KeelApiError(403, "没有权限读取团队", [], undefined, "missing_relation", { requiredKey: "team_bot.read" }); } }));
    }
    await botAccess.loadTeams();
  });
  return (
    <View testID="preview-page-teams" accessibilityLabel={`TeamsChapter 页面预览 · ${teamView()} · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}><ProdTeamsChapter /></View></PreviewGate>
    </View>
  );
}

/** BooksChapterRoute: route-driven chapter body (identity/records/teams/board/
 * gone/fallback) over the fixture store. */
export function BooksChapterRoute(props: { state?: string; chapter?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const chapter = () => props.chapter ?? "identity";
  usePreviewState(state, async () => {
    store.openChapter(chapter() === "records" ? "records" : chapter() === "teams" ? "teams" : chapter() === "board" ? "board" : chapter() === "gone" ? "workspace" : "identity");
    if (chapter() === "gone") store.openGone();
  });
  return (
    <View testID="preview-page-books-chapter" accessibilityLabel={`BooksChapterRoute 预览 · ${chapter()} · ${state()}`} style={frame()}>
      <ProdBooksChapterRoute />
    </View>
  );
}

/** EmployeeDetailPanel: the Work main-column Bot detail over the fixture
 * identity transport. */
export function EmployeeDetailPanel(props: { state?: string; variant?: string }) {
  bootAppFixture();
  const botId = fixtureBotId("support");
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["bot.read"] : []);
    store.openBot(botId);
    if (current === "loading") {
      store.setIdentityTransport(scriptedIdentityClient({ getBot: () => new Promise<never>(() => {}), listBotKeys: () => new Promise<never>(() => {}) }));
    } else if (current === "error") {
      store.setIdentityTransport(scriptedIdentityClient({ getBot: async () => { throw new KeelApiError(500, "Bot 详情读取失败（示例错误）", [], undefined, undefined, {}, "k-bot-1"); } }));
    } else if (current === "permission-denied") {
      store.setIdentityTransport(scriptedIdentityClient({ getBot: async () => { throw new KeelApiError(403, "permission denied", [], undefined, "missing_relation", { requiredKey: "bot.read" }); } }));
    } else {
      store.setIdentityTransport(appFixtureClient() as never);
      if (props.variant === "capabilities") selectBotSection("capabilities");
    }
  });
  return (
    <View testID="preview-page-bot-detail" accessibilityLabel={`EmployeeDetailPanel 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}>
        <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
          <ProdEmployeeDetailPanel botId={botId} onClose={() => {}} onOpenSession={() => {}} />
        </View>
      </PreviewGate>
    </View>
  );
}

/** TeamRunPage: the team run topology over the fixture run projection.
 * default = the fixture's live run; loading = a ledger read that never settles;
 * empty = no summary/events/tasks/subagents; error = a 500 ledger read. The
 * 403 permission face is an honest UNSUPPORTED tab: the run's own read is
 * deliberately degraded to gaps on a refused relation, so this wrapper does
 * not claim a dedicated permission state. */
export function TeamRunPage(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions();
    store.openTeamRun(APP_PREVIEW_TEAM_ID, APP_PREVIEW_RUN_ID);
    if (current === "loading") {
      store.setIdentityTransport(scriptedIdentityClient({ sessionEvents: () => new Promise<never>(() => {}) }));
    } else if (current === "empty") {
      // No projection sources at all: every source read method is absent (not
      // merely answering []), which is the machine's empty face (nodes <= 1,
      // no sources, no startedAt).
      store.sessions.set([]);
      store.setIdentityTransport(scriptedIdentityClient({
        listSessions: async () => [],
        sessionEvents: undefined,
        teamTasks: undefined,
        listSubagents: undefined,
        listSubagentTree: undefined,
      }));
    } else if (current === "error") {
      store.setIdentityTransport(scriptedIdentityClient({ sessionEvents: async () => { throw new KeelApiError(500, "服务暂时没有响应", [], undefined, undefined, {}, "k-run-1"); } }));
    }
  });
  return (
    <View testID="preview-page-run" accessibilityLabel={`TeamRunPage 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}><ProdTeamRunPage teamId={APP_PREVIEW_TEAM_ID} runId={APP_PREVIEW_RUN_ID} /></View></PreviewGate>
    </View>
  );
}

/** SessionStatusPane: the real status pane for the fixture session. */
export function SessionStatusPane(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["session.read"] : []);
    if (current === "empty") { store.activeId.set(null); return; }
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    if (current === "loading") store.setPluginTransport({ plugins: () => new Promise<never>(() => {}), triggers: () => new Promise<never>(() => {}) });
    if (current === "error") store.setPluginTransport({ plugins: async () => { throw new Error("插件读取失败（示例错误）"); }, triggers: async () => ({ triggers: [] }) });
  });
  return (
    <View testID="preview-page-status-pane" accessibilityLabel={`SessionStatusPane 预览 · ${state()}`} style={{ flex: 1, minHeight: 0, flexDirection: "row", backgroundColor: color.background }}>
      <View style={{ flex: 1, maxWidth: 420, minWidth: 0, minHeight: 0, flexDirection: "column", borderWidth: 1, borderColor: color.border }}><ProdSessionStatusPane /></View>
    </View>
  );
}

/** SystemBarOverlays: the root overlays (closed by default). */
export function SystemBarOverlays(_props: { state?: string }) {
  bootAppFixture();
  effect(() => { cleanup(() => resetAppPreview()); });
  return (
    <View testID="preview-page-system-bar" accessibilityLabel="SystemBarOverlays 预览" style={frame()}>
      <ProdSystemBarOverlays />
    </View>
  );
}

/** CommandPalette: the real palette opened over the fixture command catalog. */
/** CommandPalette: the real palette over a scripted command transport.
 * default = open with a catalog result; loading = a catalog read that never
 * settles; empty = a catalog with no commands; error = a 500 catalog read;
 * disabled (清空可输入状态) = closed palette, no dialog mounted (the only
 * "disabled" face the palette has: an unopened command surface, not a fake
 * enabled look-alike). */
export function CommandPalette(props: { state?: string; variant?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions();
    store.openChapter("workspace");
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    const commands = current === "empty" ? [] : [{ name: "compact", source: "builtin", summary: "压缩当前会话上下文", argsSchema: { type: "object" }, danger: "write", idempotent: true, targets: ["web", "native", "tui"], requiredPermissions: [], available: true }];
    if (current === "loading") store.setCommandTransport({ commandCatalog: () => new Promise<never>(() => {}), executeCommand: async () => ({ requestId: "noop", command: "compact", source: "builtin", status: "ok" }) });
    else if (current === "error") store.setCommandTransport({ commandCatalog: async () => { throw new KeelApiError(500, "命令目录读取失败（示例错误）"); }, executeCommand: async () => ({ requestId: "noop", command: "compact", source: "builtin", status: "ok" }) });
    else store.setCommandTransport({ commandCatalog: async () => ({ commands, truncated: false, generation: 1 }), executeCommand: async () => ({ requestId: "noop", command: "compact", source: "builtin", status: "ok" }) });
    setPaletteQuery("");
    paletteOpen.set(current !== "disabled" && props.variant !== "results");
    void store.loadCommands({ force: true });
  });
  return (
    <View testID="preview-page-palette" accessibilityLabel={`CommandPalette 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><ProdCommandPalette /></PreviewGate>
    </View>
  );
}

/** SessionModelPicker: the real model picker dialog opened over the fixture
 * registry, driven to the declared state. */
export function SessionModelPicker(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    pickerOpen.set(current !== "disabled");
    store.sessionSelection.set(current === "empty" || current === "error" ? null : { providerId: "s2api", modelId: "deepseek-v4.1-flash" });
    if (current === "loading") { store.registryLoaded.set(false); store.models.set([]); store.providers.set([]); store.modelsError.set(null); }
    else if (current === "empty") { store.registryLoaded.set(true); store.models.set([]); store.providers.set([]); store.modelsError.set(null); }
    else if (current === "error") { store.registryLoaded.set(true); store.models.set([]); store.providers.set([]); store.modelsError.set("model registry unavailable (preview)"); }
    else if (current === "default") { store.registryLoaded.set(true); void store.loadRegistry(); }
  });
  return (
    <View testID="preview-page-model-picker" accessibilityLabel={`SessionModelPicker 预览 · ${state()}`} style={frame()}>
      <ProdSessionModelPicker />
    </View>
  );
}

/** ShareDialog: the real share dialog opened on a fixture Bot with its seeded
 * share tuple (and the fixture's account/group directory). */
export function ShareDialog(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, async (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["session.share", "bot.manage"] : []);
    const botId = fixtureBotId("support");
    if (current === "loading") {
      store.setIdentityTransport(scriptedIdentityClient({ listShares: () => new Promise<never>(() => {}) }));
    } else if (current === "empty") {
      store.setIdentityTransport(scriptedIdentityClient({ listShares: async () => [] }));
    } else if (current === "error") {
      store.setIdentityTransport(scriptedIdentityClient({ listShares: async () => { throw new KeelApiError(500, "共享列表读取失败（示例错误）"); } }));
    } else if (current === "permission-denied") {
      store.setIdentityTransport(scriptedIdentityClient({ listShares: async () => { throw new KeelApiError(403, "permission denied", [], undefined, "missing_relation", { requiredKey: "bot.manage" }); } }));
    } else {
      store.setIdentityTransport(appFixtureClient() as never);
    }
    openSessionShare(botId, "客服一号");
  });
  return (
    <View testID="preview-page-share" accessibilityLabel={`ShareDialog 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><ProdShareDialog /></PreviewGate>
    </View>
  );
}

/** FreezeDialog: the real freeze dialog opened on the fixture session. */
export function FreezeDialog(_props: { state?: string }) {
  bootAppFixture();
  usePreviewState(() => "default", async () => {
    const row = store.sessions().find((candidate) => candidate.sessionId === APP_PREVIEW_SESSION_ID);
    if (row) openSessionFreeze(row);
  });
  return (
    <View testID="preview-page-freeze" accessibilityLabel="FreezeDialog 预览" style={frame()}>
      <ProdFreezeDialog />
    </View>
  );
}

/** DeleteDialog: the real delete confirmation raised for the fixture session. */
export function DeleteDialog(_props: { state?: string }) {
  bootAppFixture();
  usePreviewState(() => "default", async () => {
    requestDelete(APP_PREVIEW_SESSION_ID, "发布准备周报");
  });
  return (
    <View testID="preview-page-delete" accessibilityLabel="DeleteDialog 预览" style={frame()}>
      <ProdDeleteDialog />
    </View>
  );
}

/** SandboxesSection: the real sandbox tree + detail over the sandbox transport
 * stub (loading / empty / error / permission / default). */
export function SandboxesSection(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, async (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["sandbox.read", "sandbox.manage"] : []);
    const respond = (status: number, body: unknown): Response => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
    setSandboxFetch(async (input) => {
      const path = String(input).split("?")[0];
      if (current === "loading") return new Promise<Response>(() => {});
      if (current === "error") return respond(500, { error: "sandbox store unavailable" });
      if (current === "permission-denied") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
      if (current === "empty") return respond(200, { sandboxes: [] });
      return respond(200, { sandboxes: [{ sandboxId: "device://local", deviceId: "local", parentAddress: "", ownerBotId: "owner", access: "read,write,delete", allowPaths: [], denyPaths: [], allowCommands: [], denyCommands: [], createdAt: "", updatedAt: "" }, { sandboxId: "sandbox://local/support", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", access: "read,write", allowPaths: [], denyPaths: [], allowCommands: [], denyCommands: [], createdAt: "", updatedAt: "" }] });
    });
    // The production section only mounts its tree under Settings › 设备 ›
    // Sandbox, whose effect calls loadSandboxTree; this preview mounts the
    // section directly, so it starts the same read itself. Not awaited: the
    // loading state's read is deliberately pending.
    void loadSandboxTree();
  });
  return (
    <View testID="preview-page-sandboxes" accessibilityLabel={`SandboxesSection 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}><View style={{ padding: space.lg }}><ProdSandboxesSection /></View></PreviewGate>
    </View>
  );
}

/** AttachmentRow: the real attachment row with the real `source` seam supplied
 * per state (ready / loading / empty=none / error / forbidden / file-forbidden). */
export function AttachmentRow(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async () => {});
  const part = (overrides: Partial<AttachmentPart> = {}): AttachmentPart => ({
    fileId: "11111111-1111-4111-8111-111111111111", name: "shot.png", mime: "image/png", size: 39_037, kind: "image", width: 1280, height: 720,
    thumbStatus: "ready", thumbnailUrl: "/v1/files/11111111-1111-4111-8111-111111111111/thumbnail", downloadUrl: "/v1/files/11111111-1111-4111-8111-111111111111",
    delivery: { native: false, reason: "delivery is decided during an attempt and is not stored with this message" }, ...overrides,
  });
  const source = (): AttachmentRowSource => {
    switch (state()) {
      case "loading": return { part: part(), status: "loading" as never };
      case "error": return { part: part(), status: "error" as never, reason: "投影读取失败（示例错误）" };
      case "permission-denied": return { part: part(), status: "forbidden" as never };
      case "disabled": return { part: part(), status: "ready" as never, access: "forbidden" as never };
      case "empty": return { part: part({ thumbStatus: "none", thumbnailUrl: undefined }), status: "ready" as never, access: "ok" as never };
      default: return { part: part(), status: "ready" as never, access: "ok" as never };
    }
  };
  const item = { fileId: "11111111-1111-4111-8111-111111111111", name: "shot.png", mime: "image/png", size: 39_037 };
  return (
    <View testID="preview-page-attachment" accessibilityLabel={`AttachmentRow 预览 · ${state()}`} style={{ padding: space.lg, backgroundColor: color.background }}>
      <ProdAttachmentRow item={item} index={0} sessionId={APP_PREVIEW_SESSION_ID} seq={1} source={source()} />
    </View>
  );
}

/** Real projection shapes for the embed's Conversation, written in the frozen
 * chat-surface TurnView contract (the shape the fixture transport's core
 * engine produces): default transcript, an empty session, and a failed turn
 * whose banner carries the server's error message. */
const CHAT_INPUT = (seq: number, text: string): InputView => ({ seq, requestId: `req_${seq}`, text, delivery: "queue", consumed: true, createdAt: Date.now() - 600_000 + seq * 1000 });
const CHAT_DEFAULT_VIEW: ConversationView = {
  sessionId: APP_PREVIEW_SESSION_ID,
  turns: [
    {
      turnId: "t_1",
      ordinal: 1,
      origin: "user_prompt",
      status: "completed",
      visibleInputs: [CHAT_INPUT(1, "把本周发布检查清单整理一下，并确认灰度比例。")],
      workSegments: [
        {
          segmentId: "seg_1",
          triggerInput: CHAT_INPUT(1, "把本周发布检查清单整理一下，并确认灰度比例。"),
          startedAt: Date.now() - 600_000,
          endedAt: Date.now() - 570_000,
          toolCalls: [{ toolCallId: "call-1", name: "list_checks", args: {}, result: { ok: true, checks: 4 }, startedAt: Date.now() - 585_000, finishedAt: Date.now() - 575_000 }],
          assistantText: "发布检查清单已生成：构建、灰度 5% 先验、回滚预案。共 4 项检查通过；工作区干净。",
        },
      ],
      assistantOutput: "发布检查清单已生成：构建、灰度 5% 先验、回滚预案。共 4 项检查通过；工作区干净。",
      postTurnEvents: [],
      runSummary: { turns: 1, tokensIn: 820, tokensOut: 140, stopReason: "done", durationMs: 1800, provider: "s2api", model: "deepseek-v4.1-flash" },
    },
  ],
  decisions: [],
  queue: [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 5 },
};
const CHAT_ERROR_VIEW: ConversationView = {
  sessionId: APP_PREVIEW_SESSION_ID,
  turns: [
    {
      turnId: "t_err",
      ordinal: 1,
      origin: "user_prompt",
      status: "failed",
      visibleInputs: [CHAT_INPUT(1, "把本周发布检查清单整理一下。")],
      workSegments: [],
      error: "无法连接 Keel 服务（示例错误）",
      postTurnEvents: [],
    },
  ],
  decisions: [],
  queue: [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 2 },
};
const CHAT_EMPTY_VIEW: ConversationView = {
  sessionId: "demo-empty",
  turns: [],
  decisions: [],
  queue: [],
  commands: [],
  busy: false,
  stopping: false,
  connection: { status: "open", lastSeq: 0 },
};

/** ChatViewEmbed: the real KeelHarnessChatView over the fixture session. */
export function ChatViewEmbed(props: { state?: string; readOnly?: boolean }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions();
    // Empty = the fixture's truly empty session; error = the fixture's
    // session endpoints answer a scripted 500 and opening the session records
    // the product's own "打开会话失败" notice; loading = the session list still
    // in flight; default = the fixture session's real transcript. The fixture
    // also answers the chat surface's own routes through the shared fetch:
    // /events/stream (empty SSE), /events (list), /events/range, /decisions,
    // /input and /stop, so openSession() runs its real attach path with no
    // live chat server.
    if (current === "error") setAppFixtureFailure({ routes: ["/v1/sessions/demo-chat", "/v1/sessions/demo-chat/events", "/v1/sessions/demo-chat/events/stream", "/v1/sessions/demo-chat/events/range", "/v1/sessions/demo-chat/decisions", "/v1/sessions/demo-chat/pending-inputs"], status: 500, error: "无法连接 Keel 服务（示例错误）" });
    if (current === "loading") {
      // The session's projection has not arrived yet: the embed mounts the
      // real Conversation loading face (active session, no projection).
      store.conversation.set(null);
      store.activeId.set(APP_PREVIEW_SESSION_ID);
      return;
    }
    // The embed's Conversation reads the store's own conversation view; the
    // fixture chat routes answer empty SSE, so the wrapper seeds the real
    // projection shapes (default transcript / no turns on an open session =
    // the real welcome face / server error with the failing turn's banner)
    // exactly as the fixture transport's core engine does.
    if (current === "empty") {
      store.setIdentityTransport(appFixtureClient() as never);
      store.activeId.set("demo-empty");
      store.conversation.set(CHAT_EMPTY_VIEW);
      return;
    }
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    if (current === "default" || current === "disabled") store.conversation.set(CHAT_DEFAULT_VIEW);
    else if (current === "error") {
      store.conversation.set(CHAT_ERROR_VIEW);
      store.turnError.set({ sessionId: APP_PREVIEW_SESSION_ID, turnId: "t_err", text: "无法连接 Keel 服务（示例错误）", retryable: true });
    }
  });
  return (
    <View testID="preview-page-chat-embed" accessibilityLabel={`ChatViewEmbed 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}>
        <KeelHarnessChatView sessionId={state() === "empty" ? "demo-empty" : "demo-chat"} layout="wide" readOnly={props.readOnly === true || state() === "disabled"} />
      </PreviewGate>
    </View>
  );
}

/** WorkspacePage: the real WorkspaceColumns (WorkNavigation + Conversation +
 * optional SessionStatusPane) over the fixture store. Each declared state is
 * installed before the screen mounts: default transcript, loading (sessions
 * still loading, no conversation projection), empty (no sessions / no open
 * session), error (session read failure + failing turn banner), permission
 * (session.read stripped: WorkNavigation's real permission face). */
export function WorkspacePage(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const ready = usePreviewReady(state, (current) => {
    applyFixturePermissions(current === "permission-denied" ? ["session.read", "project.read", "project.manage", "session.pin"] : []);
    store.openChapter("workspace");
    workNavigation.mode.set("sessions");
    if (current === "loading") {
      store.sessionsLoading.set(true);
      store.activeId.set(APP_PREVIEW_SESSION_ID);
      store.conversation.set(null);
      return;
    }
    if (current === "empty") {
      store.sessions.set([]);
      store.activeId.set(null);
      store.conversation.set(null);
      return;
    }
    if (current === "error") {
      store.sessionsError.set("无法连接 Keel 服务：示例网络错误。");
      store.activeId.set(APP_PREVIEW_SESSION_ID);
      store.conversation.set(CHAT_ERROR_VIEW);
      store.turnError.set({ sessionId: APP_PREVIEW_SESSION_ID, turnId: "t_err", text: "模型连接超时（示例错误）", retryable: true });
      return;
    }
    if (current === "permission-denied") {
      store.sessions.set([]);
      store.activeId.set(null);
      store.conversation.set(null);
      return;
    }
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    store.conversation.set(CHAT_DEFAULT_VIEW);
  });
  return (
    <View testID="preview-page-workspace" accessibilityLabel={`WorkspacePage 预览 · ${state()}`} style={frame()}>
      <PreviewGate ready={ready}>
        <WorkspaceColumns
          testID="workspace-content"
          sidebar={<WorkNavigation onSelect={(id) => void store.openSession(id)} activeId={store.activeId()} wide />}
          main={<Conversation wide />}
          sidePane={<ProdSessionStatusPane />}
          sidePaneOpen
          onSidePaneOpenChange={() => {}}
        />
      </PreviewGate>
    </View>
  );
}

/** AuthGate: the real login gate / LoginScreen driven by real store auth
 * states (checking / required / bootstrap / must-change / offline / denied). */
export function AuthGate(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    store.authNotice.set(null);
    store.authError.set(null);
    store.authDenied.set(false);
    store.mode.set("http");
    store.auth.set("required");
    if (current === "loading") { store.mode.set("checking"); store.auth.set("unknown"); }
    else if (current === "empty") store.auth.set("bootstrap");
    else if (current === "disabled") store.auth.set("must-change");
    else if (current === "error") { store.mode.set("offline"); store.sessionsError.set("无法连接 Keel 服务（示例错误）"); }
    else if (current === "permission-denied") { store.authDenied.set(true); store.authError.set("你没有使用此部署的权限（示例 403）。"); }
    else if (current === "default") { store.authNotice.set("已退出登录（示例提示）。"); store.auth.set("required"); }
  });
  return (
    <View testID="preview-page-auth-gate" accessibilityLabel={`AuthGate 预览 · ${state()}`} style={frame()}>
      <LoginScreen />
    </View>
  );
}
