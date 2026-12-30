// Workspace-nav domain preview facts (issue #717, keel-ui-composition).
//
// One facts table per Weight machine: a fixture sets the input facts for a
// declared state and the Weight derives the state through its pure resolver /
// machine. No harness passes a state value into a component; the derivation
// stays the production path.
import type { WorkNavigationFacts, WorkNavigationState } from "./work-navigation.machine";
import type { RosterFacts, RosterState } from "./roster.machine";
import type { RosterEntryFacts, RosterEntryState } from "./roster-entry.machine";
import type { ProjectCreateFacts, ProjectCreateState } from "./project-create.machine";
import type { SessionListFacts, SessionListState } from "./session-list.machine";
import type { StatusPaneFacts, StatusPaneState } from "./session-status-pane.machine";
import type { RowInteractionFacts, RowInteractionState } from "./row-interaction.machine";
import type { ProjectBotGroupFacts, ProjectBotGroupState } from "./project-bot-group.machine";
import type { WorkDraftPanelFacts, WorkDraftPanelState } from "./work-draft-panel.machine";
import type { WorkModeState } from "./work-mode.machine";
import type { SessionSourceState } from "./session-source.machine";
import type { WorkspaceColumnsState } from "./workspace-columns.machine";
import type { AppShellFacts, AppShellState } from "./app-shell.machine";
import type { SingleScreenFacts, SingleScreenState } from "./single-screen.machine";
import type { SidePaneFacts, SidePaneState } from "./side-pane.machine";
import type { ToastsFacts, ToastsState } from "./toasts.machine";
import type { WorkspaceWidthsFacts, WorkspaceWidthsState } from "./workspace-widths.machine";

const NO = false;

export const WORK_NAVIGATION_FACTS: Record<WorkNavigationState, WorkNavigationFacts> = {
  denied: { allowed: NO, unavailable: NO, error: NO, loading: NO, count: 0 },
  loading: { allowed: true, unavailable: NO, error: NO, loading: true, count: 0 },
  unavailable: { allowed: true, unavailable: true, error: NO, loading: NO, count: 0 },
  error: { allowed: true, unavailable: NO, error: true, loading: NO, count: 0 },
  empty: { allowed: true, unavailable: NO, error: NO, loading: NO, count: 0 },
  ready: { allowed: true, unavailable: NO, error: NO, loading: NO, count: 3 },
};

export const ROSTER_FACTS: Record<RosterState, RosterFacts> = {
  denied: { canRead: NO, error: NO, loading: NO, count: 0, teamsReadable: true, teamsFailed: NO, teamsSlow: NO },
  error: { canRead: true, error: true, loading: NO, count: 0, teamsReadable: true, teamsFailed: NO, teamsSlow: NO },
  loading: { canRead: true, error: NO, loading: true, count: 0, teamsReadable: true, teamsFailed: NO, teamsSlow: NO },
  "teams-unreadable": { canRead: true, error: NO, loading: NO, count: 3, teamsReadable: NO, teamsFailed: NO, teamsSlow: NO },
  "teams-failed": { canRead: true, error: NO, loading: NO, count: 3, teamsReadable: true, teamsFailed: true, teamsSlow: NO },
  "teams-slow": { canRead: true, error: NO, loading: NO, count: 3, teamsReadable: true, teamsFailed: NO, teamsSlow: true },
  empty: { canRead: true, error: NO, loading: NO, count: 0, teamsReadable: true, teamsFailed: NO, teamsSlow: NO },
  ready: { canRead: true, error: NO, loading: NO, count: 3, teamsReadable: true, teamsFailed: NO, teamsSlow: NO },
};

export const ROSTER_ENTRY_FACTS: Record<RosterEntryState, RosterEntryFacts> = {
  collapsed: { expanded: NO, canRead: true, loading: NO, error: NO, count: 2 },
  permission: { expanded: true, canRead: NO, loading: NO, error: NO, count: 2 },
  loading: { expanded: true, canRead: true, loading: true, error: NO, count: 0 },
  error: { expanded: true, canRead: true, loading: NO, error: true, count: 0 },
  empty: { expanded: true, canRead: true, loading: NO, error: NO, count: 0 },
  ready: { expanded: true, canRead: true, loading: NO, error: NO, count: 2 },
};

export const WORK_MODE_FACTS: Record<WorkModeState, { readonly mode: WorkModeState }> = {
  bots: { mode: "bots" },
  projects: { mode: "projects" },
  sessions: { mode: "sessions" },
};

export const PROJECT_CREATE_FACTS: Record<ProjectCreateState, ProjectCreateFacts> = {
  closed: { open: NO, submitting: NO, error: NO, iconAvailable: true },
  open: { open: true, submitting: NO, error: NO, iconAvailable: true },
  submitting: { open: true, submitting: true, error: NO, iconAvailable: true },
  error: { open: true, submitting: NO, error: true, iconAvailable: true },
  "icon-unavailable": { open: true, submitting: NO, error: NO, iconAvailable: NO },
};

export const WORK_DRAFT_PANEL_FACTS: Record<WorkDraftPanelState, WorkDraftPanelFacts> = {
  closed: { botId: null, submitting: NO, error: NO, createdSessionId: null, denyReason: null, abandonOpen: NO },
  open: { botId: "b1", submitting: NO, error: NO, createdSessionId: null, denyReason: null, abandonOpen: NO },
  submitting: { botId: "b1", submitting: true, error: NO, createdSessionId: null, denyReason: null, abandonOpen: NO },
  error: { botId: "b1", submitting: NO, error: true, createdSessionId: null, denyReason: null, abandonOpen: NO },
  "created-retry": { botId: "b1", submitting: NO, error: true, createdSessionId: "s1", denyReason: null, abandonOpen: NO },
  denied: { botId: "b1", submitting: NO, error: NO, createdSessionId: null, denyReason: "permission", abandonOpen: NO },
  "abandon-confirm": { botId: "b1", submitting: NO, error: NO, createdSessionId: "s1", denyReason: null, abandonOpen: true },
};

export const SESSION_LIST_FACTS: Record<SessionListState, SessionListFacts> = {
  loading: { loading: true, error: NO, denied: NO, count: 0, query: "", refreshing: NO },
  ready: { loading: NO, error: NO, denied: NO, count: 2, query: "", refreshing: NO },
  empty: { loading: NO, error: NO, denied: NO, count: 0, query: "", refreshing: NO },
  "search-empty": { loading: NO, error: NO, denied: NO, count: 0, query: "release", refreshing: NO },
  error: { loading: NO, error: true, denied: NO, count: 0, query: "", refreshing: NO },
  denied: { loading: NO, error: true, denied: true, count: 0, query: "", refreshing: NO },
  refreshing: { loading: NO, error: NO, denied: NO, count: 2, query: "", refreshing: true },
};

export const STATUS_PANE_FACTS: Record<StatusPaneState, StatusPaneFacts> = {
  empty: { activeSessionId: null, pluginsPhase: "idle", deliverablesPhase: "unavailable", previewOpen: NO },
  ready: { activeSessionId: "s1", pluginsPhase: "ready", deliverablesPhase: "ready", previewOpen: NO },
  "plugins-loading": { activeSessionId: "s1", pluginsPhase: "loading", deliverablesPhase: "unavailable", previewOpen: NO },
  "plugins-denied": { activeSessionId: "s1", pluginsPhase: "denied", deliverablesPhase: "unavailable", previewOpen: NO },
  "plugins-error": { activeSessionId: "s1", pluginsPhase: "error", deliverablesPhase: "unavailable", previewOpen: NO },
  "deliverables-loading": { activeSessionId: "s1", pluginsPhase: "ready", deliverablesPhase: "loading", previewOpen: NO },
  "deliverables-denied": { activeSessionId: "s1", pluginsPhase: "ready", deliverablesPhase: "denied", previewOpen: NO },
  "deliverables-error": { activeSessionId: "s1", pluginsPhase: "ready", deliverablesPhase: "error", previewOpen: NO },
  "deliverables-empty": { activeSessionId: "s1", pluginsPhase: "ready", deliverablesPhase: "empty", previewOpen: NO },
  "preview-open": { activeSessionId: "s1", pluginsPhase: "ready", deliverablesPhase: "ready", previewOpen: true },
};

export const ROW_INTERACTION_FACTS: Record<RowInteractionState, RowInteractionFacts> = {
  rest: { hovered: NO, focused: NO, menuOpen: NO },
  hover: { hovered: true, focused: NO, menuOpen: NO },
  focus: { hovered: NO, focused: true, menuOpen: NO },
  "menu-open": { hovered: true, focused: NO, menuOpen: true },
};

export const SESSION_SOURCE_FACTS: Record<SessionSourceState, { readonly source: SessionSourceState }> = {
  all: { source: "all" },
  mine: { source: "mine" },
  shared: { source: "shared" },
};

export const WORKSPACE_COLUMNS_FACTS: Record<WorkspaceColumnsState, { readonly singleColumn: boolean; readonly sidePaneOpen: boolean; readonly cardFits: boolean }> = {
  "single-column": { singleColumn: true, sidePaneOpen: false, cardFits: false },
  split: { singleColumn: false, sidePaneOpen: false, cardFits: false },
  "split-with-side-pane": { singleColumn: false, sidePaneOpen: true, cardFits: true },
};

export const PROJECT_BOT_GROUP_FACTS: Record<ProjectBotGroupState, ProjectBotGroupFacts> = {
  collapsed: { expanded: NO, manuallyCollapsed: NO, located: NO },
  expanded: { expanded: true, manuallyCollapsed: NO, located: NO },
  "auto-expanded": { expanded: NO, manuallyCollapsed: NO, located: true },
};

export const APP_SHELL_FACTS: Record<AppShellState, AppShellFacts> = {
  wide: { singleColumn: NO, screen: "list", sidePaneOpen: NO, sidePaneFits: NO },
  "single-list": { singleColumn: true, screen: "list", sidePaneOpen: NO, sidePaneFits: NO },
  "single-chat": { singleColumn: true, screen: "chat", sidePaneOpen: NO, sidePaneFits: NO },
  "wide-side-pane": { singleColumn: NO, screen: "list", sidePaneOpen: true, sidePaneFits: true },
};

export const SINGLE_SCREEN_FACTS: Record<SingleScreenState, SingleScreenFacts> = {
  list: { screen: "list" },
  chat: { screen: "chat" },
};

export const SIDE_PANE_FACTS: Record<SidePaneState, SidePaneFacts> = {
  closed: { open: NO },
  open: { open: true },
};

export const TOASTS_FACTS: Record<ToastsState, ToastsFacts> = {
  empty: { count: 0 },
  items: { count: 2 },
};

export const WORKSPACE_WIDTHS_FACTS: Record<WorkspaceWidthsState, WorkspaceWidthsFacts> = {
  unmeasured: { shellMeasured: NO, widthsRestored: NO },
  measuring: { shellMeasured: true, widthsRestored: NO },
  restored: { shellMeasured: true, widthsRestored: true },
};
