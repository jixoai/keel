// The app root: the route picks the shell, the kit draws it.
//
//   workspace  the three columns — the session list (sidebar), the conversation
//              (main) and the status pane (right) — `WorkspaceShell`
//   settings   the standalone settings page
//   plugins    the plugin page (its own entry; a placeholder stands in here)
//   kit        the kit gallery — a developer route (the store maps `/kit` while
//              developing, and nothing in the product links to it)
//
// The h-12 header row, the sidebar panel, the right pane, the collapsed strip,
// the ≤767 single column and every threshold between them are the kit's blocks
// (change keel-ui-kit); this file fills the slots and holds only the state the
// shell takes from its owner: which screen the single column shows, whether the
// right pane is open, and the notices. Overlays come from the kit as well —
// `ToastViewport` for the store's notices, `AlertDialog` for the delete
// confirmation, the session model picker's own `Dialog`, and the global
// command palette (`CommandPalette`: Mod+K over every route).
//
// The workspace's right pane is its own screen
// (`src/screens/session-status-pane.tsx`) — the open session's running facts.
// The settings page and the global appearance control can switch the semantic
// scheme at runtime; the packaged launch remains dark until the maintainer
// chooses a different product default.
//
// NSH components run once: every reactive read lives in the vnode getters (JSX
// or an `<If>`), never in a body-level `if` or a local.
import { effect, mount, platform, signal, Storage, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Scrollbar } from "nsh/base";
import { Head } from "nsh/web";

import type { SessionSummary } from "./src/data/contract";
import { setClientCapabilities } from "./src/data/capabilities";
import { store, type Notice, type Route } from "./src/data/store";
import { installDesktopShell } from "./src/desktop/shell";
import { KitGallery } from "./kit/KitGallery";
import { BooksChapterRoute } from "./src/screens/books/chapters";
import { identityAccess } from "./src/data/identity-access";
import { identityStream } from "./src/data/identity-stream";
import { botAccess } from "./src/data/bots";
import { BotDialogs, EmployeeDetailPanel, resetBotsUi } from "./src/screens/books/bots";
import { resetTeamsUi } from "./src/screens/books/teams";
import { resetRunUi } from "./src/screens/books/run";
import { taskPanelAccess } from "./src/data/tasks";
import { boardStore } from "./src/data/board";
import { CommandPalette } from "./src/screens/command-palette";
import { deleteRequest } from "./src/screens/delete-dialog";
import { KeelHarnessChatView } from "./src/embed/chat-view";
import type { ChatViewNavigationIntent } from "./src/embed/contract";
import { AuthGate } from "./src/screens/auth-gate";
import { SessionModelChip, SessionModelFacts, SessionModelPicker } from "./src/screens/model-picker";
import { PluginsScreen } from "./src/screens/plugins";
import { WorkNavigation } from "./src/screens/work-navigation";
import { WorkDraftPanel } from "./src/screens/work-draft-panel";
import { workDraft } from "./src/data/work-draft";
import { SessionStatusPane } from "./src/screens/session-status-pane";
import {
  activeSettingsGroup,
  activeSettingsSection,
  openSettingsGroup,
  SettingsScreen,
} from "./src/screens/settings";
import { settingsSecondaryNav } from "./src/screens/settings-secondary-nav";
import {
  primaryNavCollapsedNow,
  primaryNavPreferenceRestored,
  restorePrimaryNavCollapsed,
} from "./src/screens/books/nav-state";
import { mobilePrimaryMax, navigatePrimaryNav, primaryNavItems } from "./src/screens/books/nav-model";
import { AppHeaderMeta, appRouteTitle, shellLabels } from "./src/screens/app-chrome";
import { ShareDialog } from "./src/screens/share-dialog";
import { FreezeDialog } from "./src/screens/session-freeze";
import { SystemBarOverlays } from "./src/screens/system-bar";
import { restoreSoundPreferences } from "./src/data/sound";
import { canShareResource, openSessionShare } from "./src/data/shares";
import { can, canAny } from "./src/data/permissions";
import { applyPluginInventory, installPluginRuntime } from "./src/plugins";
import { applyAppearance, restoreAppearance } from "./src/ui/appearance";
import { documentLang, restoreLocale, syncDocumentLang } from "./src/ui/locale";
import { type IconName } from "./src/ui/icons";
import { KeelMark } from "./src/ui/keel-brand";
import { NativeShell } from "./src/ui/solid-glass";
import {
  AlertDialog,
  Badge,
  Button,
  alpha,
  box,
  color,
  column,
  radius,
  IconButton,
  space,
  ToastViewport,
  type BadgeVariant,
  type ToastItem,
  type ToastTone,
  typeScale,
  weight,
  touchTargetStyle,
  PANE_BREAKPOINT_DESKTOP_PX,
  WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX,
  WorkspaceShell,
} from "./src/ui/kit";
import { conversationState, runStateText, runStateTone, type RunTone } from "./src/ui/run-state";
import { sessionTitle } from "./src/ui/session-title";

// This build's own capability facts (not the deployment's): the terminal host
// has no WebView, so it supports none of the app surface even when the server
// does. The app's tool result then stays text (the spec's TUI rule). The five
// sub-capabilities are registered separately because `can()` requires both
// halves; the deployment half of tools/resources/message/links is derived from
// its `mcp.apps` bit (see capabilities.ts).
const appSurface = platform.idiom !== "terminal";
setClientCapabilities({
  "mcp.apps": appSurface,
  "mcp.apps.tools": appSurface,
  "mcp.apps.resources": appSurface,
  "mcp.apps.message": appSurface,
  "mcp.apps.links": appSurface,
  "mcp.apps.context": appSurface,
  // The task board (issue #146). This client renders the queue and its sheets
  // on every host; the deployment half comes from /v1/capabilities, so an
  // explicit [modules.board] enabled = false or tenant board.enabled = false
  // hides the rail entry instead of opening a dead page.
  "board": true,
  // This client renders the run surface's task panel; the deployment half is
  // still a separate fact (`can("task.panel")`), so a server that never wired
  // the projection stays off.
  "task.panel": true,
  // The W12 session reads: the list can render server-backed search/export and
  // the status pane can render deliverables on every host. The deployment half
  // is still a separate fact (`GET /v1/capabilities`), so an older server that
  // does not wire the reads keeps them off even though this client can draw
  // them.
  "session.search": true,
  "session.export": true,
  "session.deliverables": true,
  // Settings › Storage. This client renders the topology page; the deployment
  // half (`GET /v1/capabilities`) is still a separate fact, and the page also
  // treats the storage routes' own 403 as the per-caller read-only truth (the
  // backend's `storage.manage` bit is wired per deployment today).
  "storage.manage": true,
  // The topology tail (`GET /v1/storage/events`): this client reads it through
  // the fetch stream, so the deployment half (`storage.events`) is what
  // decides; a deployment that reports it off keeps the page's poll.
  "storage.events": true,
  // The decision push and the server-owned countdown (issue #299). This client
  // can follow `GET /v1/sessions/{id}/decisions/stream` and write the deadline
  // route on every host; the deployment half
  // (`decisions.stream`/`decisions.deadline` in `/v1/capabilities`) decides.
  // A deployment that reports them off keeps the journal poll and hides the
  // countdown control.
  "decisions.stream": true,
  "decisions.deadline": true,
  // Batch clarify (one decision, many questions) and the skip primitive
  // (change keel-decision-batch-skip). The deployment half is
  // `decision.batchClarify` / `decision.skip` in `/v1/capabilities`.
  "decision.batchClarify": true,
  "decision.skip": true,
});

// The plugin UI runtime's base slots (keel.ui's declarations). Installed once,
// before the first render, so a plugin contribution scanned at boot always
// finds the slot it targets.
installPluginRuntime();

// Desktop-only wake-up and keel:// links; a no-op on the web and in a terminal.
installDesktopShell({
  openLink: (link) => {
    if (link.kind === "settings") {
      store.openSettings();
      return;
    }
    void store.openSession(link.sessionId).then(
      () => {
        if (link.kind === "decision") {
          store.flash({ tone: "info", text: t("workspace.link.opened") });
        }
      },
      () => store.flash({ tone: "warn", text: t("workspace.link.notFound") }),
    );
  },
  invalidLink: (raw) => store.flash({ tone: "warn", text: t("workspace.link.invalid", { raw: raw.slice(0, 120) }) }),
});

/** The plugin inventory is one read per boot: the top band, the sidebar and
 * the settings sections come from it, so waiting for the plugin page would
 * leave the shell without its contributions. */
let pluginsRequested = false;

// ---- the route ------------------------------------------------------------

/** The top-level route. `store.route` gained the books chapters in
 * keel-bot-identity-access (A4.4a); this file only reads it, so the two cannot
 * drift. */
const appRoute = (): Route => store.route();

// ---- the single column (≤767) ---------------------------------------------

/** The kit's own breakpoint, read only to know which screen the single column
 * shows: the shell decides the layout itself. */
const singleColumn = () => windowSize().width <= WORKSPACE_SHELL_SINGLE_COLUMN_MAX_PX;

/** Which screen the single column shows: the session list or the conversation.
 * A wide layout shows both at once and never reads it. Module-level, so leaving
 * to the settings page and coming back lands where the reader was. */
const screen = signal<"list" | "chat">("list");

const selectSession = (sessionId: string) => {
  // A session lives on the conversation face: `store.openSession` itself
  // clears the draft/detail faces (including the same-active-session case).
  void store.openSession(sessionId);
  // Set unconditionally: in the wide layout nothing reads it, but shrinking the
  // window to the single-column breakpoint must land on the session the reader
  // was in, not back on the list.
  screen.set("chat");
};

/** Back to the list; the conversation stays open (the list still marks it). */
const showSessionList = () => screen.set("list");

/** The open session's row — what the header's title comes from. */
const activeRow = (): SessionSummary | undefined => {
  const id = store.activeId();
  return id ? store.sessions().find((row) => row.sessionId === id) : undefined;
};

/** The header's title: the open session's (one source with the list), or the
 * route's own title while no session is open. */
const headerTitle = () => {
  const row = activeRow();
  return row ? sessionTitle(row) : appRouteTitle();
};

/** The NativeShell toolbar title: the workspace names the face that owns the
 * main column (draft, employee detail or the open session); the other routes
 * name their location. A draft/detail must not keep the previous session title
 * (B-axis P2): `workspaceHeaderVisible()` already hides that session's own
 * header, so the shell title has to follow the same face switch.
 *
 * The Bot name reads only while `bot.read` holds: a revoked key must not keep
 * a stale Bot name in the shell. Without the key or an unloaded row the
 * neutral「Bot」fallback is used (never「未命名会话」for an employee detail). */
const workspaceBotName = (id: string): string => {
  if (!can("bot.read")) return "Bot";
  return botAccess.bots().find((row) => row.botId === id)?.name ??
    (botAccess.botDetailId() === id ? botAccess.botDetail()?.name : undefined) ??
    "Bot";
};

const shellTitle = () => {
  if (appRoute() !== "workspace") return appRouteTitle();
  if (draftOpen()) return t("work.draft.title", { name: workspaceBotName(workDraft.botId() ?? "") });
  if (employeeOpen()) return workspaceBotName(store.routeObjectId() ?? "");
  return headerTitle();
};

/** The NativeShell toolbar subtitle: the workspace's location only on the
 * conversation face; draft/employee own their headers and get no stale second
 * line. The other routes have no second line in S2-A. */
const shellSubtitle = () =>
  appRoute() === "workspace" && conversationFace() && !!store.activeId()
    ? t("shell.breadcrumb.workspace")
    : "";

/** The run state's badge family: the shared vocabulary's tone, in the kit's
 * variants. */
const stateBadge: Record<RunTone, BadgeVariant> = {
  neutral: "secondary",
  brand: "info",
  warning: "warning",
  danger: "destructive",
};

// ---- the right pane --------------------------------------------------------

/** The key the pane's own choice is kept under. */
const SIDE_PANE_STORAGE_KEY = "keel:workspace-shell:side-pane-open";

/** The pane starts CLOSED — the reference's rule for the right shared panel
 * (`useAppPanels.ts:200-208`: it must not eat the conversation's room before
 * the reader asks for it) — and only the stored choice or the header's toggle
 * opens it. So a 1280 window gives the conversation the whole pane width the
 * kit's column geometry is keyed on (1280 − 264 = 1016 → the 896/48 band). */
const sidePaneOpen = signal(false);

/** Can the shell hold the right extension rail? The named 1024 breakpoint is
 * the gate (issue #147): at ≤1024 the rail is not a column, so the header's
 * toggle is not either. From 1025 the chapter rail is the compact 60px form
 * (the wide labelled rail starts at 1280), so the four floors fit and the
 * rail's own room keeps the conversation at its 320px. The shell's
 * auto-collapse policy still closes the rail on the way down. */
const sidePaneFits = () => !singleColumn() && windowSize().width > PANE_BREAKPOINT_DESKTOP_PX;

/** The pane's effective state: the reader's choice, only while it fits. */
const paneOpen = () => sidePaneOpen() && sidePaneFits();
/** The stored choice, once the host answered (`undefined` while it reads). */
let storedSidePane: string | null | undefined = undefined;
/** Someone decided: the user's toggle, or the shell's auto-collapse policy. */
let sidePaneTouched = false;
/** The stored choice was read (once per launch). */
let sidePaneRestored = false;
/** The stored appearance was applied. */
let appearanceApplied = false;
/** The stored sound preference and the host's sound answer were read. */
let soundRestored = false;

/** The header's toggle: the user's choice, kept for the next launch. */
const chooseSidePane = (open: boolean) => {
  sidePaneTouched = true;
  sidePaneOpen.set(open);
  void Storage.setItem(SIDE_PANE_STORAGE_KEY, open ? "1" : "0").catch(() => {
    /* a host without storage just forgets the choice */
  });
};

/** Boot: the stored choice (it is the user's) over the width's own default. */
const restoreSidePane = async () => {
  try {
    storedSidePane = await Storage.getItem(SIDE_PANE_STORAGE_KEY);
  } catch {
    /* no storage: the width's own answer stands */
  }
  if (sidePaneTouched) return;
  if (storedSidePane === "1" || storedSidePane === "0") sidePaneOpen.set(storedSidePane === "1");
};

// ---- the workspace header --------------------------------------------------

/** An action of the h-12 row. A terminal draws no icon: an icon-only button is
 * a view with no characters there — the TUI host neither shows it nor lets a
 * test address it — so a terminal gets the same action as a short text button,
 * the way the kit's own sidebar strip carries a glyph instead of its drawn
 * grip. One accessibility label either way. */
function HeaderAction(props: {
  icon: IconName;
  label: string;
  text: string;
  onPress: () => void;
  selected?: boolean;
  testID?: string;
}) {
  const touch = () => singleColumn() && platform.idiom !== "terminal";
  return (
    <If
      when={platform.idiom === "terminal"}
      else={
        <IconButton
          testID={props.testID}
          icon={props.icon}
          label={props.label}
          selected={props.selected}
          style={touch() ? touchTargetStyle(true) : undefined}
          onPress={props.onPress}
        />
      }
    >
      <Button
        testID={props.testID}
        variant="ghost"
        size="sm"
        label={props.text}
        accessibilityLabel={props.label}
        selected={props.selected}
        onPress={props.onPress}
      />
    </If>
  );
}

/** The narrow screen's back entry, moved to NativeShell's `toolbarLeading`
 * slot in single-column mode (S2-A). */
function WorkspaceBackAction() {
  return (
    <HeaderAction
      testID="workspace-header-back"
      icon="chevron-left"
      text={t("workspace.back")}
      label={t("workspace.backA11y")}
      onPress={showSessionList}
    />
  );
}

/** The minimal critical workspace actions, moved to NativeShell's
 * `headerActions` slot (S2-A): the session model chip, owner-only sharing and
 * the right-pane toggle only when it fits (>1024). NativeShell's built-in 31pt
 * appearance circle counts against the 390 budget; no global actions live
 * here (they are in headerMeta so the phone More sheet keeps them). */
function WorkspaceHeaderActions() {
  return (
    <View
      testID="workspace-header-actions"
      style={{ flexShrink: 0, flexDirection: "row", alignItems: "center", gap: space.xs }}
    >
      <If when={!!store.activeId() && !paneOpen()}>
        <If when={singleColumn() && platform.idiom !== "terminal"} else={<SessionModelChip />}>
          <SessionModelChip iconOnly />
        </If>
      </If>
      <If when={!!store.activeId() && canShareResource("session", activeRow()?.ownerAccountId)}>
        <HeaderAction
          testID="workspace-header-share"
          icon="users"
          text={t("workspace.share")}
          label={t("workspace.shareA11y")}
          onPress={() => {
            const row = activeRow();
            if (row) openSessionShare(row.sessionId, sessionTitle(row));
          }}
        />
      </If>
      <If when={sidePaneFits()}>
        <HeaderAction
          testID="workspace-header-side-pane"
          icon="panel"
          text={paneOpen() ? t("workspace.sidePane.hide") : t("workspace.sidePane.show")}
          label={paneOpen() ? t("workspace.sidePane.hideA11y") : t("workspace.sidePane.showA11y")}
          selected={paneOpen()}
          onPress={() => chooseSidePane(!paneOpen())}
        />
      </If>
    </View>
  );
}

/** What WorkspaceShell's content header still holds in S2-A: the session's
 * title, its model facts and its state word. The back entry and the critical
 * actions live in NativeShell's slots; S2-C removes WorkspaceShell's chrome
 * and moves the remaining header facts into the shell slots. */
function WorkspaceHeader() {
  return (
    <View
      testID="workspace-header-content"
      style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "center", gap: space.md }}
    >
      {/* The title's own column: a terminal lays a flexible text out at no
          width at all, so the flex belongs to this box, never to the Text.
          `minWidth` is the identity's floor: the title is the screen's name,
          so it keeps at least this much and the row's other occupants give way
          instead of the title collapsing into "…". */}
      <View style={{ flex: 1, minWidth: column.label, flexDirection: "column", gap: space.xxs }}>
        <Text
          testID="workspace-header-title"
          style={{
            numberOfLines: 1,
            textOverflow: "ellipsis",
            fontSize: typeScale.base,
            fontWeight: weight.semibold,
            color: color.foreground,
          }}
        >
          {headerTitle()}
        </Text>
        {/* The running model at the single column, where the chip is
            icon-only: one quiet line under the title, so the header's
            horizontal room is spent on the controls, not on more pills. At the
            wide column the chip itself carries the same fact. */}
        <SessionModelFacts compact={singleColumn()} />
      </View>
      {/* The state word is the row's first concession: at the single column it
          goes (the run state still rides the pane and each row), so the title
          and the model control keep their room. */}
      {/* With the right status pane open the conversation column drops to
          its 320px floor: the pane already carries the run state and model,
          so those two facts step aside and the pane toggle stays reachable. */}
      <If when={!!store.activeId() && !singleColumn() && !paneOpen()}>
        <Badge
          testID="workspace-header-state"
          variant={stateBadge[runStateTone[conversationState(store.conversation())]]}
          label={runStateText(conversationState(store.conversation()))}
        />
      </If>
    </View>
  );
}

// ---- the workspace ---------------------------------------------------------

/** The Keel host's navigation sink for the embeddable chat view. The component
 * never routes by itself; this is the one place the app maps its intents to
 * the workspace's own chapters. A downstream host passes its own sink (or
 * none, which makes every navigation entry a no-op). */
const keelChatNavigate = (intent: ChatViewNavigationIntent) => {
  switch (intent.kind) {
    case "session":
      store.openChapter("workspace");
      selectSession(intent.sessionId);
      break;
    case "settings":
      store.openSettings();
      break;
    case "plugin":
      store.openPlugins();
      break;
    case "board":
      store.openBoard("queue", intent.taskId ?? null);
      break;
    case "bot":
      if (intent.botId) store.openBot(intent.botId);
      else store.openRoster();
      break;
    case "team":
      if (intent.teamId) store.openTeam(intent.teamId);
      else store.openChapter("teams");
      break;
    case "account":
      store.openChapter("identity");
      break;
  }
};

/** The workspace: the kit's shell with its slots filled. S2-A mounts it as
 * content inside NativeShell's `contentMode="fill"` column; S2-C removes the
 * WorkspaceShell/Sidebar chrome and moves the remaining header facts into
 * NativeShell slots. The shell stays the
 * shell: NSH 0.9.0 lays a generic group directly above the conversation
 * viewport an order of magnitude slower, so the container never wraps the
 * conversation itself. On a single column the sidebar slot stays empty on
 * purpose — a drawer only the shell can close would fight the app's own two
 * screens — and the main column shows the list or the conversation by
 * `screen`. */
/** Work's panel modes: the employee detail (`/bots/<id>`) and a Bot's draft.
 * The conversation is the default. */
const employeeOpen = (): boolean => appRoute() === "workspace" && store.routeObjectId() !== null;
const draftOpen = (): boolean => appRoute() === "workspace" && workDraft.botId() !== null;
const listVisible = () => singleColumn() && screen() === "list";
const conversationFace = () => !draftOpen() && !employeeOpen();

/** Whether the workspace conversation header (and its shell slots) is shown.
 * Mirrors the condition the old h-12 row used: a list screen heads nothing,
 * the draft/employee detail bring their own headers, no open session or a
 * revoked session.read leaves the content permission face alone. */
const workspaceHeaderVisible = (): boolean =>
  appRoute() === "workspace" &&
  !(
    (listVisible() && conversationFace()) ||
    !can("session.read") ||
    !store.activeId() ||
    !conversationFace()
  );

function Workspace() {
  // Every employee-detail entry (records, settings, a link, the roster) must
  // win over a draft left open; the two main-pane faces are mutually exclusive.
  effect(() => {
    if (employeeOpen() && workDraft.botId() !== null) workDraft.close();
  });
  return (
    <WorkspaceShell
      testID="workspace-shell"
      header={
        // A list screen heads nothing; the draft and the employee detail bring
        // their own headers. The conversation keeps the shell's h-12 row.
        workspaceHeaderVisible() ? <WorkspaceHeader /> : undefined
      }
      sidebar={
        singleColumn() ? undefined : <WorkNavigation onSelect={selectSession} activeId={store.activeId()} wide />
      }
      main={
        // The roster, the draft and the employee detail read `bot.read`, not
        // `session.read`: only the conversation (and the detail's Sessions
        // tab) needs session.read. A revoked session.read therefore still
        // leaves the roster and detail reachable, with its own permission face.
        draftOpen() ? (
          <WorkDraftPanel botId={workDraft.botId() ?? ""} onOpenSession={selectSession} />
        ) : employeeOpen() ? (
          <EmployeeDetailPanel
            botId={store.routeObjectId() ?? ""}
            onClose={() => store.closeBot()}
            onOpenSession={selectSession}
          />
        ) : !can("session.read") ? (
          singleColumn() ? (
            <WorkNavigation onSelect={selectSession} activeId={store.activeId()} wide={false} />
          ) : (
            <View testID="workspace-session-permission" style={{ flex: 1, minWidth: 0, alignItems: "center", justifyContent: "center", padding: space["2xl"] }}>
              <Text style={{ fontSize: typeScale.base, color: color.mutedForeground, textAlign: "center" }}>
                {t("work.column.permissionDescription")}
              </Text>
            </View>
          )
        ) : listVisible() ? (
          <WorkNavigation onSelect={selectSession} activeId={store.activeId()} wide={false} />
        ) : (
          // The same component a downstream host compiles: the app's shell
          // supplies the layout word and its own navigation sink; all opt-in
          // surfaces stay off, so the workspace looks and behaves as before.
          <KeelHarnessChatView layout={singleColumn() ? "compact" : "wide"} onNavigate={keelChatNavigate} />
        )
      }
      sidePane={
        // The pane's own screen (`src/screens/session-status-pane.tsx`): the
        // open session's model, usage, tool calls and plugins. Mounted only
        // while open, so its plugin read is not a boot-time request. The pane
        // reads the open session, so it follows the same permission gate as the
        // main column: a revoked session.read must not leave its facts mounted.
        <If when={paneOpen() && can("session.read")}>
          <SessionStatusPane />
        </If>
      }
      sidePaneOpen={paneOpen()}
      onSidePaneOpenChange={(open) => {
        // The shell reports its own moves too (the auto-collapse after a
        // resize): the flag follows them, the stored choice does not.
        sidePaneTouched = true;
        sidePaneOpen.set(open);
      }}
    />
  );
}

// ---- the other routes ------------------------------------------------------

/** `/settings`, `/plugins`, `/kit` and the books chapters — the workspace's
 * else. The books chapters share the 账簿 shell (chapter band + paper); the
 * workspace keeps its own three-column shell inside the same band, so the chat
 * surface is untouched and the navigation is one structure across chapters. */
function Routed() {
  return (
    <If when={appRoute() === "workspace"} else={<NotWorkspace />}>
      <Workspace />
    </If>
  );
}

function NotWorkspace() {
  return (
    <If when={appRoute() === "settings"} else={<NotSettings />}>
      <SettingsScreen />
    </If>
  );
}

function NotSettings() {
  return (
    <If when={appRoute() === "plugins"} else={<BooksRoute />}>
      <PluginsRoute />
    </If>
  );
}

/** The books chapters (员工 / 团队 / 身份 / 记录) as content inside the shell. */
function BooksRoute() {
  return <BooksChapterRoute />;
}

/** The plugin route: the plugin page's own screen (`src/screens/plugins.tsx`),
 * the same one the settings page's 「打开插件页」 sets the route to. */
function PluginsRoute() {
  return <PluginsScreen />;
}

// ---- overlays --------------------------------------------------------------

/** The store's notices, drawn by the kit's viewport (the stack's placement is
 * the kit's own; nothing here offsets a toast). The store keeps one notice at a
 * time, so a toast goes when its notice does — the store's six-second timer or
 * a dismissal. */
const toasts = signal<ToastItem[]>([]);
let toastSeq = 0;
let lastNotice: Notice | null = null;

const noticeTone = (tone: Notice["tone"]): ToastTone =>
  tone === "warn" ? "warning" : tone === "info" ? "default" : tone;

function NoticeToasts() {
  effect(() => {
    const notice = store.notice();
    if (notice === lastNotice) return;
    const previous = lastNotice;
    lastNotice = notice;
    if (notice) {
      const id = `notice-${++toastSeq}`;
      toasts.update((list) => [...list, { id, title: notice.text, tone: noticeTone(notice.tone) }]);
    } else if (previous) {
      toasts.set([]);
    }
  });
  return (
    <ToastViewport
      testID="app-toasts"
      toasts={toasts()}
      onDismiss={(id) => {
        toasts.update((list) => list.filter((item) => item.id !== id));
        store.dismissNotice();
      }}
    />
  );
}

/** The one destructive confirmation, at the root: the kit's AlertDialog over
 * the request a list row raises, so it covers the sidebar and the conversation
 * both and never pushes the list around. */
function DeleteConfirm() {
  const confirmText = () => {
    const item = deleteRequest();
    return item ? t("workspace.delete.description", { title: item.title }) : "";
  };
  return (
    <AlertDialog
      testID="delete-session-dialog"
      open={!!deleteRequest()}
      title={t("workspace.delete.title")}
      description={confirmText()}
      confirmLabel={t("workspace.delete.confirm")}
      cancelLabel={t("workspace.delete.cancel")}
      destructive
      onConfirm={() => {
        const item = deleteRequest();
        deleteRequest.set(null);
        if (item) void store.deleteSession(item.sessionId);
      }}
      onCancel={() => deleteRequest.set(null)}
    />
  );
}

/** One authenticated NativeShell around every product route (S2-A).
 *
 * `/kit` never reaches this component: `ReadyRoute` renders `KitGallery`
 * directly, so there is no double shell. The shell mounts only after the async
 * `keel:shell:primary-nav-collapsed` read settled, because NativeShell
 * snapshots `defaultCollapsed` once in its body; the stored `"1"` must be in
 * place before its first render. All wrapped routes use `contentMode="fill"`:
 * the pages own their bounded height and internal scrolling. On `/settings`
 * the shell's secondary column is the settings groups (S2-B); the page owns
 * the section tabs and the content. The phone layout (≤767, forceMobile) hides
 * that column, so the same groups stay reachable in the content home. */
function ProductShell() {
  return (
    <If
      when={primaryNavPreferenceRestored()}
      else={<View testID="shell-restoring" style={{ flex: 1, minHeight: 0, backgroundColor: color.background }} />}
    >
      <NativeShell
        items={primaryNavItems()}
        activeId={store.route()}
        onNavigate={navigatePrimaryNav}
        brand={{ name: "Keel", logo: <KeelMark size={24} /> }}
        title={shellTitle()}
        subtitle={shellSubtitle()}
        headerMeta={<AppHeaderMeta />}
        headerActions={workspaceHeaderVisible() ? <WorkspaceHeaderActions /> : undefined}
        toolbarLeading={singleColumn() && workspaceHeaderVisible() ? <WorkspaceBackAction /> : undefined}
        labels={shellLabels()}
        contentMode="fill"
        secondaryNav={
          appRoute() === "settings"
            ? settingsSecondaryNav(activeSettingsSection(), activeSettingsGroup(), openSettingsGroup)
            : undefined
        }
        // The window is opaque (`nsh.json` has no `transparent`): sg's
        // INTEGRATION §5 says an opaque window draws no system material and a
        // consumer without blur "must" opt into the fallback explicitly.
        // Without this prop macOS/Windows/iOS take the transparent-root
        // nativeGlass path and the sidebar has only the OS window background
        // (no token fill); `false` selects sg's opaque token fill + fallback
        // exactly as the app-shell/client-shell specs describe. Web/Linux/
        // Android/TUI already resolve this fallback by default.
        nativeGlass={false}
        mobileNav={true}
        mobileNavMax={mobilePrimaryMax(primaryNavItems().length)}
        forceMobile={singleColumn() ? true : undefined}
        defaultCollapsed={primaryNavCollapsedNow()}
        appearanceToggle={true}
        onAppearanceChange={applyAppearance}
      >
        <Routed />
      </NativeShell>
    </If>
  );
}

/** The authenticated route switch: `/kit` renders KitGallery directly outside
 * NativeShell (S2-D: KitGallery owns the sg AppShell); everything else is one
 * NativeShell. */
function ReadyRoute() {
  return (
    <If when={appRoute() === "kit"} else={<ProductShell />}>
      <KitGallery onExit={() => store.openChapter("workspace")} />
    </If>
  );
}

// The auth gate is an If, not an early return: a component body in NSH runs once
// and its reactive reads live in the vnode getters, so a body-level `if` would
// freeze the decision made before the async probe finished.
export function App() {
  // A session change drops the identity chapter's reads: the next account must
  // not see the previous one's accounts, groups or records from memory.
  let authWas = store.auth();
  effect(() => {
    const auth = store.auth();
    if (auth === authWas) return;
    authWas = auth;
    identityAccess.clearSession();
    botAccess.clearSession();
    resetBotsUi();
    resetTeamsUi();
    resetRunUi();
    // The panel is session-scoped and can hold another account's tree; drop it
    // with the other identity reads.
    taskPanelAccess.reset();
    // The board is tenant-scoped: the next account must not see the previous
    // one's tasks, threads, tokens or sync state.
    boardStore.reset();
  });
  // The identity change stream and Bot/team access are shell-level reads: they
  // used to ride the deleted BooksChrome wrapper, so the app root owns them
  // now (S2-A).
  effect(() => {
    identityStream.sync(store.auth());
    if (canAny(["bot.read", "bot.manage"])) botAccess.ensureBots();
    if (canAny(["team_bot.read", "team_bot.manage"])) botAccess.ensureTeams();
  });
  // The Work screen's Project Board section (change
  // keel-project-board-embedding) may open the board read/stream; leaving the
  // workspace or the Board route drops it. Route switches mount/unmount the
  // screens through `<If>`, so this root effect is the one lifecycle hook that
  // always runs. Board state never crosses routes on its own: the Board page
  // re-parses its URL filter on mount.
  effect(() => {
    const route = store.route();
    if (route === "workspace" || route === "board") return;
    boardStore.reset();
  });
  // One scrollbar language for the whole app: a quiet, token-coloured thumb
  // instead of the platform's light indicator on the dark surface.
  let scrollbarThemed = false;
  effect(() => {
    if (scrollbarThemed) return;
    scrollbarThemed = true;
    Scrollbar.setTheme({
      mode: "hover",
      minThumbLength: 40,
      vertical: {
        style: { width: box.scrollbar, backgroundColor: "transparent" },
        thumbStyle: { borderRadius: radius.pill, backgroundColor: alpha(color.foreground, 0.22) },
      },
      horizontal: {
        style: { height: box.scrollbar, backgroundColor: "transparent" },
        thumbStyle: { borderRadius: radius.pill, backgroundColor: alpha(color.foreground, 0.22) },
      },
    });
  });
  // Boot: the appearance the last session chose (the settings page's 外观
  // section writes it through the same source) …
  effect(() => {
    if (appearanceApplied) return;
    appearanceApplied = true;
    void restoreAppearance();
  });
  // … the interface language (system by default; the settings page writes the
  // same preference). Restoring it before the first product render keeps the
  // initial paint in the remembered language.
  let localeApplied = false;
  effect(() => {
    if (localeApplied) return;
    localeApplied = true;
    void restoreLocale();
  });
  // The page's `<html lang>` follows the language in force (screen readers and
  // font shaping): the settings page's change and a system-language change
  // while `system` is chosen both land here. A native host and a terminal have
  // no page, so `syncDocumentLang` is a no-op there.
  effect(() => {
    syncDocumentLang();
  });
  // … and the primary navigation's collapsed state BEFORE NativeShell's first
  // mount (it snapshots `defaultCollapsed` once; the stored "1" must win).
  let primaryNavRestoreRequested = false;
  effect(() => {
    if (primaryNavRestoreRequested) return;
    primaryNavRestoreRequested = true;
    void restorePrimaryNavCollapsed();
  });
  // … the sound preference (the same one the sound dialog writes)
  // and whether this host plays a sound at all.
  effect(() => {
    if (soundRestored) return;
    soundRestored = true;
    void restoreSoundPreferences();
  });
  // … and the right pane: only the stored choice reopens it — no width-driven
  // default (the reference keeps the shared right panel closed until the reader
  // opens it; the kit's own policy then closes it again if the conversation
  // would fall under its 480px floor).
  effect(() => {
    if (sidePaneRestored) return;
    sidePaneRestored = true;
    void restoreSidePane();
  });
  // The plugin inventory: one read once the session is authenticated. Every
  // slot host reads the registry, so a contribution appears at boot without
  // visiting the plugin page first.
  effect(() => {
    if (store.auth() !== "ok") {
      // A logout resets the lazy boot read: the next account gets its own
      // tenant-filtered inventory.
      pluginsRequested = false;
      return;
    }
    if (pluginsRequested) return;
    pluginsRequested = true;
    void store.loadPlugins();
  });
  // Sync what the server says is installed and enabled into the slot registry.
  // The view object is replaced on every read, so identity is enough to skip a
  // sync that changed nothing.
  let lastPluginView: unknown = undefined;
  effect(() => {
    const view = store.plugins();
    if (view === lastPluginView) return;
    lastPluginView = view;
    applyPluginInventory(view);
  });
  return (
    <View style={{ flex: 1 }}>
      {/* The page's language (issue #506): `nsh/web`'s Head is the web page's
          `<html lang>` (the runtime owns that attribute and rewrites it from
          the mounted head), so the language the app shows reaches screen
          readers and font shaping. Native hosts and a terminal have no page
          and ignore it. */}
      <Head lang={documentLang()} />
      {/* The auth gate is the app's outer wall: only an authenticated session
          renders the product. Web keeps the login gate (`required`,
          `bootstrap`, `must-change`, `unknown`); the native shell renders its
          local-administrator entry/retry face instead, never a credential
          form or logout (issue #189). It renders OUTSIDE NativeShell, as a
          full-surface root face: no items, sidebar, toolbar, phone nav or
          plugin top-band until `auth === "ok"` (S2-A). */}
      <If when={store.auth() !== "ok"} else={<ReadyRoute />}>
        <AuthGate />
      </If>
      <NoticeToasts />
      <DeleteConfirm />
      <ShareDialog />
      {/* The Bot overlays (create / try / ledger / keys / archive / rebind) are
          root-level: the create dialog is opened from Work's roster, whose
          detail panel is not mounted. */}
      <BotDialogs />
      <FreezeDialog />
      <SessionModelPicker />
      {/* The two global overlays: the notification panel (待审批 + recent
          in-app notices) and the sound settings dialog. Root siblings so they
          are not clipped by the shell's toolbar row. */}
      <SystemBarOverlays
        onOpenSession={(sessionId) => {
          store.closeSettings();
          selectSession(sessionId);
        }}
      />
      {/* The global palette: mounted at the root so Mod+K opens it over every
          route, and a choice can leave the settings/plugin page for the
          workspace. It opens a session through the same `selectSession` the
          sidebar uses, so the ≤767 single column follows the choice into the
          conversation. */}
      <CommandPalette onOpenSession={selectSession} />
    </View>
  );
}

// A harness may import this module and mount App itself (the TUI evidence
// entry needs to set the launch query before the store boots). The product
// entry still mounts here; the flag is set only by such a harness.
if ((globalThis as { __KEEL_APP_EMBEDDED__?: boolean }).__KEEL_APP_EMBEDDED__ !== true) mount(App);
