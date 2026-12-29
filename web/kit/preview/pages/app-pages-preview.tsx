// Preview-only wrappers for the production page-level composites that are not
// the workspace/chat surfaces: entry points are named after the preview
// manifest entries so the generated page registry imports them; each wrapper
// mounts the REAL production screen over the fixture store (app-fixture.ts)
// and drives the state the manifest declares through the real store seams.
import { cleanup, effect, View, type ViewStyle } from "nsh";
import { color, space } from "../../../src/ui/kit";
import { store } from "../../../src/data/store";
import { boardStore } from "../../../src/data/board";
import { identityAccess } from "../../../src/data/identity-access";
import { botAccess } from "../../../src/data/bots";
import { appFixtureClient, applyFixturePermissions, APP_PREVIEW_RUN_ID, APP_PREVIEW_SESSION_ID, APP_PREVIEW_TEAM_ID, bootAppFixture, resetAppPreview } from "./app-fixture";
import { paletteOpen, CommandPalette as ProdCommandPalette } from "../../../src/screens/command-palette";
import { SessionModelPicker as ProdSessionModelPicker, pickerOpen } from "../../../src/screens/model-picker";
import { openSessionShare, shares } from "../../../src/data/shares";
import { ShareDialog as ProdShareDialog } from "../../../src/screens/share-dialog";
import { openSessionFreeze, FreezeDialog as ProdFreezeDialog } from "../../../src/screens/session-freeze";
import { requestDelete, DeleteDialog as ProdDeleteDialog } from "../../../src/screens/delete-dialog";
import { SandboxesSection as ProdSandboxesSection } from "../../../src/screens/sandbox-tree";
import { AttachmentRow as ProdAttachmentRow, type AttachmentRowSource } from "../../../src/screens/attachment-row";
import { KeelHarnessChatView } from "../../../src/embed/chat-view";
import { PluginsScreen as ProductionPluginsScreen } from "../../../src/screens/plugins";
import { IdentityChapter as ProdIdentityChapter } from "../../../src/screens/books/identity";
import { RecordsChapter as ProdRecordsChapter } from "../../../src/screens/books/records";
import { TeamsChapter as ProdTeamsChapter } from "../../../src/screens/books/teams";
import { EmployeeDetailPanel as ProdEmployeeDetailPanel } from "../../../src/screens/books/bots";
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
import type { AttachmentPart } from "../../../src/data/contract";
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
    boardStream: () => ({ stop() {} }),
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
 * transport (default / loading / empty / error / permission). */
export function IdentityChapter(props: { state?: string; section?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const section = () => (props.section === "groups" ? "groups" : "accounts") as "accounts" | "groups";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["account.read", "permission.read", "account.manage", "permission.manage", "bot.read"] : []);
    store.openIdentitySection(section());
    if (current === "loading") identityAccess.resetForTest();
    if (current === "empty") {
      store.setIdentityTransport({
        listAccounts: async () => ({ items: [], limit: 100, hasMore: false }),
        listPermissionGroups: async () => ({ items: [], limit: 100, hasMore: false }),
        listBots: async () => ({ items: [], limit: 100, hasMore: false }),
        listAuditEvents: async () => ({ items: [], limit: 100, hasMore: false }),
      } as never);
    } else if (current === "error") {
      store.setIdentityTransport({
        listAccounts: async () => { throw new Error("账号读取失败（示例错误）"); },
        listPermissionGroups: async () => { throw new Error("权限组读取失败（示例错误）"); },
        listBots: async () => ({ items: [], limit: 100, hasMore: false }),
      } as never);
    } else if (current === "default") {
      store.setIdentityTransport(appFixtureClient() as never);
    }
  });
  return (
    <View testID="preview-page-identity" accessibilityLabel={`IdentityChapter 页面预览 · ${section()} · ${state()}`} style={frame()}>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}><ProdIdentityChapter /></View>
    </View>
  );
}

/** RecordsChapter: real audit ledger chapter over the fixture identity
 * transport (default / loading / empty / error / permission / disabled). */
export function RecordsChapter(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["audit.read"] : []);
    store.openChapter("records");
    if (current === "empty") {
      store.setIdentityTransport({
        listAccounts: async () => ({ items: [], limit: 100, hasMore: false }),
        listAuditEvents: async () => ({ items: [], limit: 100, hasMore: false }),
      } as never);
    } else if (current === "error") {
      store.setIdentityTransport({
        listAccounts: async () => ({ items: [], limit: 100, hasMore: false }),
        listAuditEvents: async () => { throw new Error("审计台账读取失败（示例错误）"); },
      } as never);
    } else if (current === "disabled") {
      store.setIdentityTransport({ listAccounts: async () => ({ items: [], limit: 100, hasMore: false }) } as never);
    } else if (current === "default") {
      store.setIdentityTransport(appFixtureClient() as never);
    }
  });
  return (
    <View testID="preview-page-records" accessibilityLabel={`RecordsChapter 页面预览 · ${state()}`} style={frame()}>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "column" }}><ProdRecordsChapter /></View>
    </View>
  );
}

/** TeamsChapter: real team index / team page over the fixture identity
 * transport (default / loading / empty / error / permission). */
export function TeamsChapter(props: { state?: string; teamView?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  const teamView = () => props.teamView ?? "index";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["team_bot.read", "team_bot.manage", "bot.read"] : []);
    store.openChapter("teams");
    if (teamView() === "team") {
      store.openTeam(APP_PREVIEW_TEAM_ID);
      return;
    }
    if (current === "empty") {
      store.setIdentityTransport({
        listTeamBots: async () => ({ items: [], limit: 100, hasMore: false }),
        listBots: async () => ({ items: [], limit: 100, hasMore: false }),
        listAccounts: async () => ({ items: [], limit: 100, hasMore: false }),
      } as never);
    } else if (current === "error") {
      store.setIdentityTransport({
        listTeamBots: async () => { throw new Error("团队索引读取失败（示例错误）"); },
        listBots: async () => ({ items: [], limit: 100, hasMore: false }),
        listAccounts: async () => ({ items: [], limit: 100, hasMore: false }),
      } as never);
    } else if (current === "default") {
      store.setIdentityTransport(appFixtureClient() as never);
    }
  });
  return (
    <View testID="preview-page-teams" accessibilityLabel={`TeamsChapter 页面预览 · ${teamView()} · ${state()}`} style={frame()}>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}><ProdTeamsChapter /></View>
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
export function EmployeeDetailPanel(_props: { state?: string }) {
  bootAppFixture();
  const botId = fixtureBotId("support");
  usePreviewState(() => "default", async () => {
    store.openBot(botId);
  });
  return (
    <View testID="preview-page-bot-detail" accessibilityLabel="EmployeeDetailPanel 预览" style={frame()}>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
        <ProdEmployeeDetailPanel botId={botId} onClose={() => {}} onOpenSession={() => {}} />
      </View>
    </View>
  );
}

/** TeamRunPage: the team run topology over the fixture run projection. */
export function TeamRunPage(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["team_bot.read", "team_bot.manage"] : []);
    store.openTeamRun(APP_PREVIEW_TEAM_ID, APP_PREVIEW_RUN_ID);
  });
  return (
    <View testID="preview-page-run" accessibilityLabel={`TeamRunPage 预览 · ${state()}`} style={frame()}>
      <View style={{ flex: 1, minHeight: 0, flexDirection: "row" }}><ProdTeamRunPage teamId={APP_PREVIEW_TEAM_ID} runId={APP_PREVIEW_RUN_ID} /></View>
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
export function CommandPalette(props: { state?: string; variant?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    if (current === "loading") store.setCommandTransport({ commandCatalog: () => new Promise<never>(() => {}), executeCommand: async () => ({ requestId: "noop", command: "compact", source: "builtin", status: "ok" }) });
    else if (current === "error") store.setCommandTransport({ commandCatalog: async () => { throw new Error("命令目录读取失败（示例错误）"); }, executeCommand: async () => ({ requestId: "noop", command: "compact", source: "builtin", status: "ok" }) });
    else store.setCommandTransport({ commandCatalog: async () => ({ commands: current === "empty" ? [] : [{ name: "compact", source: "builtin", summary: "压缩当前会话上下文", argsSchema: { type: "object" }, danger: "write", idempotent: true, targets: ["web", "native", "tui"], requiredPermissions: [], available: true }], truncated: false, generation: 1 }), executeCommand: async () => ({ requestId: "noop", command: "compact", source: "builtin", status: "ok" }) });
    paletteOpen.set(props.variant !== "results");
    void store.loadCommands({ force: true });
  });
  return (
    <View testID="preview-page-palette" accessibilityLabel={`CommandPalette 预览 · ${state()}`} style={frame()}>
      <ProdCommandPalette />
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
  usePreviewState(state, async (current) => {
    if (current === "permission-denied") await applyFixturePermissions(["session.share", "bot.manage"]);
    if (current === "empty") await applyFixturePermissions(["account.read", "permission.read"]);
    openSessionShare(fixtureBotId("support"), "客服一号");
    if (current === "empty") shares.shares.set([]);
    if (current === "error") shares.error.set({ status: 500, message: "共享列表读取失败（示例错误）" });
  });
  return (
    <View testID="preview-page-share" accessibilityLabel={`ShareDialog 预览 · ${state()}`} style={frame()}>
      <ProdShareDialog />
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
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["sandbox.read", "sandbox.manage"] : []);
    const respond = (status: number, body: unknown): Response => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
    setSandboxFetch(async (input) => {
      const path = String(input).split("?")[0];
      if (current === "loading") return new Promise<Response>(() => {});
      if (current === "error") return respond(500, { error: "sandbox store unavailable" });
      if (current === "permission-denied") return respond(403, { error: "forbidden", code: "forbidden", requiredKey: "sandbox.read" });
      if (current === "empty") return respond(200, { sandboxes: [] });
      return respond(200, { sandboxes: [{ sandboxId: "device://local", deviceId: "local", parentAddress: "", ownerBotId: "owner", access: "read,write,delete", allowPaths: [], denyPaths: [], allowCommands: [], denyCommands: [], createdAt: "", updatedAt: "" }, { sandboxId: "sandbox://local/support", deviceId: "local", parentAddress: "device://local", ownerBotId: "owner", access: "read,write", allowPaths: [], denyPaths: [], allowCommands: [], denyCommands: [], createdAt: "", updatedAt: "" }] });
    });
  });
  return (
    <View testID="preview-page-sandboxes" accessibilityLabel={`SandboxesSection 预览 · ${state()}`} style={frame()}>
      <View style={{ padding: space.lg }}><ProdSandboxesSection /></View>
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

/** ChatViewEmbed: the real KeelHarnessChatView over the fixture session. */
export function ChatViewEmbed(props: { state?: string; readOnly?: boolean }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    if (current === "empty") { store.activeId.set("demo-empty"); return; }
    if (current === "loading") { store.sessionsLoading.set(true); return; }
    store.activeId.set(APP_PREVIEW_SESSION_ID);
  });
  return (
    <View testID="preview-page-chat-embed" accessibilityLabel={`ChatViewEmbed 预览 · ${state()}`} style={frame()}>
      <KeelHarnessChatView sessionId={state() === "empty" ? "demo-empty" : APP_PREVIEW_SESSION_ID} layout="wide" readOnly={props.readOnly === true || state() === "disabled"} />
    </View>
  );
}

/** WorkspacePage: the real WorkspaceColumns (WorkNavigation + Conversation +
 * optional SessionStatusPane) over the fixture store. */
export function WorkspacePage(props: { state?: string }) {
  bootAppFixture();
  const state = () => props.state ?? "default";
  usePreviewState(state, async (current) => {
    await applyFixturePermissions(current === "permission-denied" ? ["session.read", "project.read", "project.manage", "session.pin"] : []);
    store.openChapter("workspace");
    if (current === "loading") { store.sessionsLoading.set(true); store.conversation.set(null); return; }
    if (current === "empty") { store.sessions.set([]); store.activeId.set(null); store.conversation.set(null); return; }
    if (current === "error") { store.sessionsError.set("无法连接 Keel 服务：示例网络错误。"); store.turnError.set({ sessionId: APP_PREVIEW_SESSION_ID, turnId: "t_1", text: "模型连接超时（示例错误）", retryable: true }); return; }
    store.activeId.set(APP_PREVIEW_SESSION_ID);
    void store.openSession(APP_PREVIEW_SESSION_ID);
  });
  return (
    <View testID="preview-page-workspace" accessibilityLabel={`WorkspacePage 预览 · ${state()}`} style={frame()}>
      <WorkspaceColumns
        testID="workspace-content"
        sidebar={<WorkNavigation onSelect={(id) => void store.openSession(id)} activeId={store.activeId()} wide />}
        main={<Conversation wide />}
        sidePane={<ProdSessionStatusPane />}
        sidePaneOpen
        onSidePaneOpenChange={() => {}}
      />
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
