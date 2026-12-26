// #228 Phase 3 · 2026-12-14：一份 Session 数据、Bots/Projects/Sessions 三种视图；Pin 与项目由服务端投影。
import { LayoutAnimation, Storage, signal } from "nsh";
import type { SessionSummary } from "./contract";
import { KeelApiError, errorMessageOf } from "./http";
import { store } from "./store";
import type { IdentityApi } from "./identity-api";
import { can } from "./permissions";
import type { CreateProjectInput, PinSnapshot, ProjectDetail, ProjectLogoDraft, WorkApi, WorkProject } from "./work-contract";
import type { BotView, TeamBotView } from "./identity";


export type WorkMode = "bots" | "projects" | "sessions";
const MODE_KEY = "keel.work-navigation.mode.v1";
const modes = new Set<WorkMode>(["bots", "projects", "sessions"]);
const configurePinMotion = (): void => LayoutAnimation.configureNext({
  duration: 220,
  create: { type: "linear", property: "opacity" },
  update: { type: "easeInEaseOut" },
  delete: { type: "linear", property: "opacity" },
});

function apiWithWorkSurface(api: IdentityApi | null): (IdentityApi & WorkApi) | null {
  if (!api) return null;
  const methods: Array<keyof WorkApi> = [
    "listProjects", "getProjectDetail", "createProject", "addProjectMember", "removeProjectMember",
    "listSessionPins", "pinSession", "unpinSession", "reorderSessionPins",
  ];
  return methods.every((method) => typeof api[method] === "function") ? api as IdentityApi & WorkApi : null;
}

export function sessionsNewestFirst(rows: SessionSummary[]): SessionSummary[] {
  return [...rows].sort((a, b) => (b.updatedAt ?? b.lastMessageAt ?? "").localeCompare(a.updatedAt ?? a.lastMessageAt ?? ""));
}

export function visibleWorkSessions(rows: SessionSummary[]): SessionSummary[] {
  return rows.filter((row) => row.sharedWithMe !== true);
}

export function visibleSharedSessions(rows: SessionSummary[]): SessionSummary[] {
  return rows.filter((row) => row.sharedWithMe === true);
}

/** One employee row inside a first-level section: the Bot (the identity fact)
 * plus the Sessions that belong to it.
 *
 * The roster comes from the Bot index, never from `SessionSummary[].bot`: a
 * zero-session employee is still an employee.
 */
export interface RosterGroup {
  bot: BotView;
  sessions: SessionSummary[];
}

/** One first-level section of Work's roster: the unteamed employees, one team
 * and its roster, or the flat fallback when `team_bot.read` is unavailable.
 *
 * Ordering is deterministic and view-independent (Owner 2026-12-26): the
 * unteamed/flat section comes first, then teams by name; inside a section Bots
 * are by name. Selection and expansion are view state, so opening a Bot or a
 * Session MUST NOT reorder anything; Sessions keep `updated_at` desc.
 */
export interface RosterSection {
  kind: "unassigned" | "team" | "flat";
  /** Stable section id: `unassigned` / `flat` / the TeamBot id. */
  id: string;
  team: TeamBotView | null;
  groups: RosterGroup[];
}

export interface RosterOptions {
  query?: string;
  /** False (missing `team_bot.read`, a failed team read or no team transport)
   * renders one flat section. A team name is never invented. */
  teamsReadable?: boolean;
  titleOf?: (bot: BotView) => string;
}

const sessionTime = (row: SessionSummary): string => row.updatedAt ?? row.lastMessageAt ?? "";
/** The roster's two name sorts (team, then Bot) use the host-independent
 * code-unit comparator below, so web and TUI render the same order for every
 * name (CJK included). Id tie-breaks keep a duplicate name from depending on
 * input order. */
const byName = (a: { name: string; id: string }, b: { name: string; id: string }): number =>
  cmpText(a.name, b.name) || cmpText(a.id, b.id);
const teamKey = (team: TeamBotView): string => team.teamBotId;

/** Host-independent text order: UTF-16 code-unit comparison.
 *
 * `localeCompare(..., "zh-CN")` differs between hosts: web/ICU and the NSH
 * engine do not agree on CJK (e.g. 客服团队 vs 内容运营), which made the first
 * level order differ between web and TUI. Code-unit order is the same
 * everywhere and is the roster's documented comparator. */
export const cmpText = (a: string, b: string): number => (a < b ? -1 : a > b ? 1 : 0);

/** Group the Bot index into unteamed → teams → Bots → Sessions.
 *
 * A Bot may sit in several teams. The deterministic rule is **the first team
 * by name (UTF-16 code-unit order, id tie-break)**: one employee appears once,
 * under one team, whatever order the server returned. An active team whose
 * remaining roster is empty renders no section. Archived teams do not group; a
 * Bot whose only teams are archived counts as unteamed. Archived employees
 * never enter the roster (Owner 2026-12-19).
 */
export function rosterSections(
  bots: BotView[],
  sessions: SessionSummary[],
  teams: TeamBotView[] = [],
  options: RosterOptions = {},
): RosterSection[] {
  const needle = (options.query ?? "").trim().toLowerCase();
  const teamsReadable = options.teamsReadable !== false;
  const activeTeams = teamsReadable ? teams.filter((team) => team.archived !== true) : [];
  const teamOf = new Map<string, TeamBotView>();
  for (const team of [...activeTeams].sort((a, b) => byName({ name: a.name, id: teamKey(a) }, { name: b.name, id: teamKey(b) }))) {
    for (const seat of team.roster) {
      if (!teamOf.has(seat.botId)) teamOf.set(seat.botId, team);
    }
  }
  const grouped = new Map<string, RosterGroup[]>();
  for (const bot of bots) {
    // Owner decision (2026-12-19): archived employees do not enter the roster
    // at all — no toggle, no count, no row.
    if (bot.archived) continue;
    const rows = sessions
      .filter((row) => row.bot?.id === bot.botId && row.sharedWithMe !== true)
      .sort((a, b) => cmpText(sessionTime(b), sessionTime(a)));
    if (needle) {
      const haystack = `${bot.name} ${rows[0]?.bot?.title ?? ""} ${options.titleOf?.(bot) ?? ""} ${bot.profileId ?? ""}`.toLowerCase();
      if (!haystack.includes(needle)) continue;
    }
    const team = teamsReadable ? teamOf.get(bot.botId) : undefined;
    const key = teamsReadable ? (team ? teamKey(team) : "unassigned") : "flat";
    const bucket = grouped.get(key) ?? [];
    bucket.push({ bot, sessions: rows });
    grouped.set(key, bucket);
  }
  const sortGroups = (groups: RosterGroup[]): RosterGroup[] =>
    groups.sort((a, b) => byName({ name: a.bot.name, id: a.bot.botId }, { name: b.bot.name, id: b.bot.botId }));
  const sections: RosterSection[] = [];
  // The unteamed/flat section is always first: an employee without a team is
  // still a first-level row, never nested under an invented team.
  for (const key of ["flat", "unassigned"] as const) {
    const groups = grouped.get(key);
    if (groups) sections.push({ kind: key, id: key, team: null, groups: sortGroups(groups) });
  }
  sections.push(
    ...activeTeams
      .map((team) => ({ team, groups: grouped.get(teamKey(team)) ?? [] }))
      .filter((entry) => entry.groups.length > 0)
      .sort((a, b) => byName({ name: a.team.name, id: teamKey(a.team) }, { name: b.team.name, id: teamKey(b.team) }))
      .map((entry): RosterSection => ({
        kind: "team",
        id: teamKey(entry.team),
        team: entry.team,
        groups: sortGroups(entry.groups),
      })),
  );
  return sections;
}

export function projectLatestSession(rows: SessionSummary[]): Map<string, SessionSummary> {
  const latest = new Map<string, SessionSummary>();
  for (const row of rows) {
    for (const chip of row.projectChips ?? []) {
      const prior = latest.get(chip.projectId);
      if (!prior || (row.createdAt ?? "").localeCompare(prior.createdAt ?? "") > 0) latest.set(chip.projectId, row);
    }
  }
  return latest;
}

class WorkNavigationStore {
  readonly mode = signal<WorkMode>("bots");
  readonly projects = signal<WorkProject[]>([]);
  readonly projectDetails = signal<Record<string, ProjectDetail>>({});
  readonly pins = signal<PinSnapshot>({ pins: [], sortVersion: 0 });
  readonly loading = signal(true);
  readonly refreshing = signal(false);
  readonly projectsError = signal<string | null>(null);
  readonly pinsError = signal<string | null>(null);
  readonly apiAvailable = signal(false);
  /** The projects read is available on its own: the Board Project filter needs
   * only `listProjects` + `getProjectDetail` (change
   * keel-project-board-embedding), not the pin surface. */
  readonly projectsAvailable = signal(false);
  /** The first Project-list attempt finished (success, a read error, or no
   * Project API). It separates "still reading" from "this transport cannot
   * list Projects", so a surface does not show an error while the read is in
   * flight. */
  readonly projectsResolved = signal(false);
  readonly expandedProjects = signal<string[]>([]);
  readonly selectedProjectId = signal<string | null>(null);
  readonly selectedSessionId = signal<string | null>(null);
  /** The screen's account-scoped draft: the search box and the New Project
   * sheet. They live here so the registered session teardown clears them with
   * the rest of the account's rows, tokens and drafts; a logout must not leave
   * the previous account's query text, member choices or source session for the
   * next one. */
  readonly searchText = signal("");
  readonly createOpen = signal(false);
  readonly sourceSessionId = signal<string | null>(null);
  readonly projectName = signal("");
  readonly projectDescription = signal("");
  readonly projectLogoText = signal("");
  readonly projectLogoFontSize = signal("15");
  readonly projectLogoPattern = signal<ProjectLogoDraft["pattern"]>("none");
  readonly projectLogoStart = signal("");
  readonly projectLogoEnd = signal("");
  readonly projectLogoAngle = signal("135");
  readonly projectLogoShape = signal<ProjectLogoDraft["shape"]>("rounded");
  readonly memberIds = signal<string[]>([]);
  readonly createError = signal<string | null>(null);
  private apiOverride: WorkApi | null = null;
  private loaded = false;
  private loadingTask: Promise<void> | null = null;
  private refreshTrailing = false;
  private generation = 0;
  private preferenceRestored = false;
  private authority = "";
  private projectsLoaded = false;
  private projectsTask: Promise<void> | null = null;

  private scope(): string {
    return `${store.currentSessionEpoch()}:${store.currentTransportGeneration()}:${can("session.read")}:${can("project.read")}:${can("session.pin")}`;
  }

  private live(scope: string, api: WorkApi): boolean {
    return scope === this.scope() && api === this.api();
  }

  private liveProjects(scope: string, api: object): boolean {
    return scope === this.scope() && api === this.projectsApi();
  }

  /** 登出/切换账号后丢弃账号级数据；本机视图偏好仍保留。 */
  clearSession(): void {
    this.generation += 1;
    this.loaded = false;
    this.loadingTask = null;
    this.refreshTrailing = false;
    this.authority = "";
    this.projects.set([]);
    this.projectDetails.set({});
    this.projectsLoaded = false;
    this.projectsTask = null;
    this.pins.set({ pins: [], sortVersion: 0 });
    this.expandedProjects.set([]);
    this.selectedProjectId.set(null);
    this.selectedSessionId.set(null);
    this.projectsError.set(null);
    this.pinsError.set(null);
    this.apiAvailable.set(false);
    this.projectsAvailable.set(false);
    this.projectsResolved.set(false);
    this.loading.set(false);
    this.refreshing.set(false);
  }

  /** Drop the Work screen's account-scoped UI state (search text and the New
   * Project draft). Registered as its own session clearer, NOT called from
   * `clearSession()`: that method also runs when the same account's permission
   * scope changes (a whoami refresh or a transport replacement), and a draft
   * the reader is editing must survive those. A logout/account switch runs the
   * session clearers, so this state still cannot cross accounts. */
  clearAccountUi(): void {
    this.searchText.set("");
    this.createOpen.set(false);
    this.sourceSessionId.set(null);
    this.projectName.set("");
    this.projectDescription.set("");
    this.projectLogoText.set("");
    this.projectLogoFontSize.set("15");
    this.projectLogoPattern.set("none");
    this.projectLogoStart.set("");
    this.projectLogoEnd.set("");
    this.projectLogoAngle.set("135");
    this.projectLogoShape.set("rounded");
    this.memberIds.set([]);
    this.createError.set(null);
  }

  private api(): WorkApi | null {
    if (this.apiOverride) return this.apiOverride;
    return apiWithWorkSurface(store.identityApi());
  }

  /** The Project-only read surface: list + detail. The Board Project filter
   * must not depend on the pin methods, which ship separately in an older
   * transport. */
  private projectsApi(): Pick<WorkApi, "listProjects" | "getProjectDetail"> | null {
    if (this.apiOverride) return this.apiOverride;
    const api = store.identityApi() as Partial<WorkApi> | null;
    if (!api || typeof api.listProjects !== "function" || typeof api.getProjectDetail !== "function") return null;
    return api as Pick<WorkApi, "listProjects" | "getProjectDetail">;
  }

  /** Load Projects + details for a surface outside the Work screen (the Board
   * Project filter). Idempotent; a concurrent Work refresh may also read, and
   * both writers use the same signals. */
  async ensureProjects(): Promise<void> {
    if (!can("project.read")) {
      this.projects.set([]);
      this.projectDetails.set({});
      this.projectsAvailable.set(false);
      this.projectsResolved.set(false);
      this.projectsLoaded = false;
      return;
    }
    const api = this.projectsApi();
    if (!api) {
      this.projectsAvailable.set(false);
      this.projectsResolved.set(true);
      return;
    }
    this.projectsAvailable.set(true);
    if (this.projectsLoaded) {
      this.projectsResolved.set(true);
      return;
    }
    if (this.projectsTask) {
      await this.projectsTask;
      return;
    }
    const scope = this.scope();
    const live = () => this.liveProjects(scope, api);
    this.projectsResolved.set(false);
    this.projectsTask = (async () => {
      try {
        const projects = await api.listProjects();
        if (!live()) return;
        const entries = await Promise.all(projects.map(async (project) => [project.projectId, await api.getProjectDetail(project.projectId)] as const));
        if (!live()) return;
        this.projects.set(projects);
        this.projectDetails.set(Object.fromEntries(entries));
        this.projectsError.set(null);
        this.projectsLoaded = true;
        this.projectsResolved.set(true);
      } catch (error) {
        if (live()) {
          // A failed read must not leave the previous answer on screen as if it
          // were current: the Projects surface's error face is the authority,
          // and a later retry re-reads from scratch.
          this.projects.set([]);
          this.projectDetails.set({});
          this.projectsLoaded = false;
          this.projectsError.set(errorMessageOf(error));
          this.projectsResolved.set(true);
        }
      } finally {
        // This task is the module's only one: a concurrent caller awaited it
        // instead of starting a second read.
        this.projectsTask = null;
      }
    })();
    await this.projectsTask;
  }

  async restorePreference(): Promise<void> {
    if (this.preferenceRestored) return;
    this.preferenceRestored = true;
    try {
      const saved = await Storage.getItem(MODE_KEY);
      if (saved && modes.has(saved as WorkMode)) this.mode.set(saved as WorkMode);
    } catch {
      // Local preference storage may be unavailable; Bots is the stable default.
    }
  }

  selectMode(mode: WorkMode): void {
    this.mode.set(mode);
    void Storage.setItem(MODE_KEY, mode).catch(() => {});
  }

  navigateToProject(projectId: string, sessionId: string): void {
    this.focusProject(projectId);
    this.selectedSessionId.set(sessionId);
  }

  /** Open Projects mode on one Project (the Board filter's `返回项目` link).
   * No session is selected: the destination is the Project, not a row. */
  focusProject(projectId: string): void {
    this.selectedProjectId.set(projectId);
    this.selectedSessionId.set(null);
    this.expandedProjects.set([...new Set([...this.expandedProjects(), projectId])]);
    this.selectMode("projects");
  }

  toggleProject(projectId: string): void {
    const open = new Set(this.expandedProjects());
    if (open.has(projectId)) open.delete(projectId);
    else open.add(projectId);
    this.expandedProjects.set([...open]);
  }

  isPinned(sessionId: string): boolean {
    return this.pins().pins.some((pin) => pin.sessionId === sessionId);
  }

  async ensureLoaded(): Promise<void> {
    const scope = this.scope();
    await this.restorePreference();
    if (scope !== this.authority) {
      this.clearSession();
      this.authority = scope;
    }
    if (!can("session.read")) {
      this.loading.set(false);
      return;
    }
    if (!this.api()) {
      this.apiAvailable.set(false);
      this.loading.set(false);
      return;
    }
    if (this.loaded) return;
    await this.refresh(true);
  }

  async refreshForEvent(): Promise<void> {
    if (!this.loaded) return;
    await this.refresh(true);
  }

  async refresh(fromEvent = false): Promise<void> {
    const api = this.api();
    if (!api) {
      this.apiAvailable.set(false);
      return;
    }
    if (this.loadingTask) {
      if (fromEvent) {
        this.refreshTrailing = true;
        await this.loadingTask;
        if (this.refreshTrailing) {
          this.refreshTrailing = false;
          await this.refresh(true);
        }
      }
      return;
    }
    const token = ++this.generation;
    const scope = this.scope();
    const live = () => token === this.generation && this.live(scope, api);
    this.apiAvailable.set(true);
    this.loading.set(!this.loaded);
    this.refreshing.set(this.loaded);
    const read = (async () => {
      const readProjects = async () => {
        if (!can("project.read")) {
          this.projects.set([]);
          this.projectDetails.set({});
          this.projectsError.set(null);
          this.projectsLoaded = false;
          this.projectsAvailable.set(false);
          this.projectsResolved.set(false);
          return;
        }
        try {
          const projects = await api.listProjects();
          if (!live()) return;
          const entries = await Promise.all(projects.map(async (project) => [project.projectId, await api.getProjectDetail(project.projectId)] as const));
          if (!live()) return;
          configurePinMotion();
          this.projects.set(projects);
          this.projectDetails.set(Object.fromEntries(entries));
          this.projectsError.set(null);
          this.projectsLoaded = true;
          this.projectsAvailable.set(true);
          this.projectsResolved.set(true);
        } catch (error) {
          if (live()) {
            // Same rule as `ensureProjects`: a refresh that failed leaves no
            // trustworthy rows or details, so the error face replaces them
            // instead of sitting beside stale ones.
            this.projects.set([]);
            this.projectDetails.set({});
            this.projectsLoaded = false;
            this.projectsError.set(errorMessageOf(error));
            this.projectsResolved.set(true);
          }
        }
      };
      const readPins = async () => {
        if (!can("session.pin")) {
          this.pins.set({ pins: [], sortVersion: 0 });
          this.pinsError.set(null);
          return;
        }
        try {
          const pins = await api.listSessionPins();
          if (!live()) return;
          configurePinMotion();
          this.pins.set(pins);
          this.pinsError.set(null);
        } catch (error) {
          if (live()) this.pinsError.set(errorMessageOf(error));
        }
      };
      try {
        await Promise.all([readProjects(), readPins()]);
      } finally {
        if (live()) {
          this.loaded = true;
          this.loading.set(false);
          this.refreshing.set(false);
        }
      }
    })();
    this.loadingTask = read;
    await read;
    if (this.loadingTask === read) this.loadingTask = null;
  }

  async createProject(input: CreateProjectInput): Promise<WorkProject> {
    const api = this.api();
    if (!api || !can("project.manage")) throw new Error("当前账号没有创建项目的权限（project.manage）。");
    const scope = this.scope();
    const project = await api.createProject(input);
    if (!this.live(scope, api)) throw new Error("账号已切换，请在当前账号下重新读取项目。");
    const detail = await api.getProjectDetail(project.projectId);
    if (!this.live(scope, api)) throw new Error("账号已切换，请在当前账号下重新读取项目。");
    this.projects.set([project, ...this.projects().filter((item) => item.projectId !== project.projectId)]);
    this.projectDetails.set({ ...this.projectDetails(), [project.projectId]: detail });
    this.expandedProjects.set([...new Set([...this.expandedProjects(), project.projectId])]);
    this.selectedProjectId.set(project.projectId);
    this.selectMode("projects");
    return project;
  }

  /** 成员与会话关联正交；增删后重读详情，不在客户端改写 sessionIds。 */
  async addProjectMember(projectId: string, botId: string): Promise<boolean> {
    const api = this.api();
    if (!api || !can("project.manage")) throw new Error("当前账号没有管理项目成员的权限（project.manage）。");
    const scope = this.scope();
    await api.addProjectMember(projectId, botId);
    if (!this.live(scope, api)) return false;
    const detail = await api.getProjectDetail(projectId);
    if (!this.live(scope, api)) return false;
    this.projectDetails.set({ ...this.projectDetails(), [projectId]: detail });
    return true;
  }

  async removeProjectMember(projectId: string, botId: string): Promise<boolean> {
    const api = this.api();
    if (!api || !can("project.manage")) throw new Error("当前账号没有管理项目成员的权限（project.manage）。");
    const scope = this.scope();
    await api.removeProjectMember(projectId, botId);
    if (!this.live(scope, api)) return false;
    const detail = await api.getProjectDetail(projectId);
    if (!this.live(scope, api)) return false;
    this.projectDetails.set({ ...this.projectDetails(), [projectId]: detail });
    return true;
  }

  /** Re-read the account's Pin snapshot. The error is recorded here rather than
   * thrown: it is the retry path of the surface's own error note (and the 409
   * recovery below calls it), so a second failure must update `pinsError`
   * instead of rejecting into a `void` caller that cannot show it. */
  async refreshPinsOnly(animate = false): Promise<void> {
    const api = this.api();
    if (!api || !can("session.pin")) return;
    const scope = this.scope();
    try {
      const snapshot = await api.listSessionPins();
      if (!this.live(scope, api)) return;
      if (animate) configurePinMotion();
      this.pins.set(snapshot);
      this.pinsError.set(null);
    } catch (error) {
      // The retry path of the surface's own error note: a second failure must
      // update `pinsError` instead of rejecting into a `void` caller.
      if (this.live(scope, api)) this.pinsError.set(errorMessageOf(error));
    }
  }

  async pinTo(sessionId: string, position: "top" | "bottom"): Promise<void> {
    const api = this.api();
    if (!api || !can("session.pin")) throw new Error("当前账号没有置顶权限（session.pin）。");
    const scope = this.scope();
    try {
      const current = this.pins();
      const alreadyPinned = current.pins.some((pin) => pin.sessionId === sessionId);
      if (!alreadyPinned) await api.pinSession(sessionId);
      if (!this.live(scope, api)) return;
      const latest = await api.listSessionPins();
      if (!this.live(scope, api)) return;
      const ids = latest.pins.map((pin) => pin.sessionId).filter((id) => id !== sessionId);
      if (position === "top") ids.unshift(sessionId);
      else ids.push(sessionId);
      const ordered = await api.reorderSessionPins(ids, latest.sortVersion);
      if (!this.live(scope, api)) return;
      configurePinMotion();
      this.pins.set(ordered);
      this.pinsError.set(null);
    } catch (error) {
      if (!this.live(scope, api)) return;
      if (error instanceof KeelApiError && error.status === 409) {
        await this.refreshPinsOnly();
        if (!this.live(scope, api)) return;
        store.flash({ tone: "warn", text: "置顶顺序已被另一台设备更新；已刷新为最新顺序" });
        return;
      }
      throw error;
    }
  }

  async unpin(sessionId: string): Promise<void> {
    const api = this.api();
    if (!api || !can("session.pin")) throw new Error("当前账号没有取消置顶的权限（session.pin）。");
    const scope = this.scope();
    await api.unpinSession(sessionId);
    if (this.live(scope, api)) await this.refreshPinsOnly(true);
  }

  /** Test seam for a local API contract without a live service. */
  setApiForTest(api: WorkApi | null): void {
    this.apiOverride = api;
    this.loaded = false;
    this.loadingTask = null;
    this.projects.set([]);
    this.projectDetails.set({});
    this.pins.set({ pins: [], sortVersion: 0 });
    this.projectsError.set(null);
    this.pinsError.set(null);
    this.apiAvailable.set(api !== null);
    this.loading.set(false);
  }

  resetForTest(): void {
    this.apiOverride = null;
    this.loaded = false;
    this.loadingTask = null;
    this.projects.set([]);
    this.projectDetails.set({});
    this.pins.set({ pins: [], sortVersion: 0 });
    this.expandedProjects.set([]);
    this.selectedProjectId.set(null);
    this.selectedSessionId.set(null);
    this.projectsError.set(null);
    this.pinsError.set(null);
    this.apiAvailable.set(false);
    this.clearAccountUi();
  }
}

export const workNavigation = new WorkNavigationStore();
store.registerSessionClearer(() => workNavigation.clearSession());
store.registerSessionClearer(() => workNavigation.clearAccountUi());
