// Workspace-navigation domain view seam (issue #717, Keel-Weight).
//
// The domain's Weight machines own the enumerable UI phases (see
// `web/src/weights/workspace-nav/*.machine.ts`). A few measured/ephemeral view
// values cannot live in a string state id: measured pane widths, the picked
// roster employee id and its session page limit, the legacy SessionList
// search text and source filter, the in-flight flag of the New Project sheet,
// and the project whose Sandbox sheet is open. They live here as module-level
// signals so a Weight/screen component holds no local `signal` of its own and
// state survives a refresh (see docs/UI-COMPOSITION.md).
import { signal } from "nsh";

/** Sessions shown per expanded employee before 加载更多 (+5 each press). */
export const ROSTER_PAGE = 5;

/** The bounded teams-pending grace flag (set by the roster timer). */
export const teamsSlowFlag = signal(false);

/** The Project whose Sandbox sheet is open (id, null = closed). */
export const workSandboxProjectId = signal<string | null>(null);

/** The one expanded employee in the roster (null = none). */
export const rosterExpandedBotId = signal<string | null>(null);
/** Per-employee Session page limits. */
export const rosterLimits = signal<Record<string, number>>({});
export const rosterLimitOf = (botId: string): number => rosterLimits()[botId] ?? ROSTER_PAGE;
export const toggleRosterExpanded = (botId: string): void => {
  const next = rosterExpandedBotId() === botId ? null : botId;
  rosterExpandedBotId.set(next);
  if (next) rosterLimits.update((map) => ({ ...map, [next]: map[next] ?? ROSTER_PAGE }));
};
export const expandRoster = (botId: string): void => {
  rosterExpandedBotId.set(botId);
  rosterLimits.update((map) => ({ ...map, [botId]: map[botId] ?? ROSTER_PAGE }));
};
export const loadMoreRoster = (botId: string): void => {
  rosterLimits.update((map) => ({ ...map, [botId]: (map[botId] ?? ROSTER_PAGE) + ROSTER_PAGE }));
};

/** The legacy standalone SessionList's search box, source filter and refresh flag. */
export const sessionListQuery = signal("");
export const sessionListSource = signal<"all" | "mine" | "shared">("all");
export const sessionListRefreshing = signal(false);

/** The draft page's abandon-confirm dialog flag (WorkDraftPanelMachine's
 * `abandon-confirm` state is derived from it). */
export const draftAbandonOpen = signal(false);

/** The New Project sheet's in-flight flag (the store keeps open/error/source). */
export const projectCreateSubmitting = signal(false);

/** Per-row hover / focus / menu facts keyed by row key (SessionWorkRow,
 * RosterEntry, project header rows). The RowInteractionMachine derives the
 * row's phase from these facts; the state lives here so a screen holds no
 * local `signal` of its own. */
export interface RowInteractionFact { hovered: boolean; focused: boolean; menuOpen: boolean }
export const rowInteractionFacts = signal<Record<string, RowInteractionFact>>({});
export const rowInteractionFactOf = (key: string): RowInteractionFact => rowInteractionFacts()[key] ?? { hovered: false, focused: false, menuOpen: false };
const setRowInteractionFact = (key: string, patch: Partial<RowInteractionFact>): void => {
  const current = rowInteractionFactOf(key);
  rowInteractionFacts.update((map) => ({ ...map, [key]: { ...current, ...patch } }));
};
export const rowHoverEnter = (key: string): void => setRowInteractionFact(key, { hovered: true });
export const rowHoverLeave = (key: string): void => setRowInteractionFact(key, { hovered: false });
export const rowFocusIn = (key: string): void => setRowInteractionFact(key, { focused: true });
export const rowFocusOut = (key: string): void => setRowInteractionFact(key, { focused: false });
export const rowMenuOpen = (key: string): void => setRowInteractionFact(key, { menuOpen: true });
export const rowMenuClose = (key: string): void => setRowInteractionFact(key, { menuOpen: false });

/** Per Project × Bot group facts (expanded / manuallyCollapsed / located) for
 * the ProjectBotGroupMachine. */
export interface ProjectGroupFact { expanded: boolean; manuallyCollapsed: boolean; located: boolean }
export const projectGroupFacts = signal<Record<string, ProjectGroupFact>>({});
export const projectGroupFactOf = (key: string): ProjectGroupFact => projectGroupFacts()[key] ?? { expanded: false, manuallyCollapsed: false, located: false };
export const toggleProjectGroupFact = (key: string): void => {
  const current = projectGroupFactOf(key);
  const showing = current.expanded || (!current.manuallyCollapsed && current.located);
  projectGroupFacts.update((map) => ({
    ...map,
    [key]: showing
      ? { ...current, expanded: false, manuallyCollapsed: true }
      : { ...current, expanded: true, manuallyCollapsed: false },
  }));
};
export const syncProjectGroupLocated = (key: string, located: boolean): void => {
  const current = projectGroupFactOf(key);
  if (current.located === located) return;
  projectGroupFacts.update((map) => ({
    ...map,
    [key]: { ...current, located, manuallyCollapsed: located ? false : current.manuallyCollapsed },
  }));
};

/** Measured workspace content widths (0 = not laid out yet). */
export const workspaceShellWidthPx = signal(0);
export const workspaceSidebarWidthPx = signal(296);
export const workspaceSidePaneWidthPx = signal(0);
export const workspaceSidePaneWidthRestored = signal(false);
