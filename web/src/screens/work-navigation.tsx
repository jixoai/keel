// #228 Phase 3 · 2026-12-14：一份 Session 索引，三种工作投影；项目与 Pin 仅读写既有服务端契约。
import { Clipboard, cleanup, effect, LayoutAnimation, platform, reduceMotion, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { tCount } from "../ui/locale";
import type { SessionSummary } from "../data/contract";
import { cachedFileWebTicket, prefetchFileTickets } from "../data/attachments";
import { iconBlobUrl, requiresFileTicket } from "../data/blob-image";
import type { BotAvatar } from "../data/identity";
import { botAccess } from "../data/bots";
import { can as featureCan } from "../data/capabilities";
import { boardStateLabel, boardStore, defaultBoardQuery, boardSearchOf } from "../data/board";
import { can } from "../data/permissions";
import { projectBoardActorIds, projectBoardWorkOf } from "../data/project-board";
import { exportAvailable, exportSummary, searchAvailable, sessionQueryAccess } from "../data/session-query";
import { store } from "../data/store";
import { formatTime, plainPreview } from "../data/wire";
import {
  projectLatestSession,
  rosterSections,
  sessionsNewestFirst,
  visibleSharedSessions,
  visibleWorkSessions,
  workNavigation,
  type RosterGroup,
  type RosterSection,
  type WorkMode,
} from "../data/work-navigation";
import { workDraft } from "../data/work-draft";
import { canCreateBotIdentity } from "../data/identity-access";
import { openBotCreateDialog } from "./books/bots";
import type { ProjectLogoDraft, ProjectLogoRef, WorkBot, WorkProject } from "../data/work-contract";
import type { IconRecipe } from "../data/icon-image";
import { iconImageSaveAvailable } from "../data/icon-image";
import { uploadIconRecipe } from "../data/icon-save";
import { StoredIcon, storedIconImagesEnabled } from "../ui/stored-icon";
import { IconPreview } from "../ui/icon-preview";
import { sessionTitle } from "../ui/session-title";
import { Avatar,
  Badge,
  box,
  Button,
  Checkbox,
  color,
  ContextMenu,
  type MenuAction,
  corners,
  Empty,
  font,
  Input,
  radius,
  ScrollArea,
  Sheet,
  Skeleton,
  space,
  Tabs,
  Textarea,
  touchTarget,
  touchTargetStyle,
  typeScale,
  weight,
  rowHeight,
  IconButton,
  touchHeightProp,
  workshop,
  WORKSPACE_SHELL_HEADER_HEIGHT_PX, overlayHeight } from "../ui/kit";
import { Icon } from "../ui/icons";
import { canDeleteSession, requestDelete } from "./delete-dialog";
import { isMobile, StateNote, touchStyle } from "./books/common";
import { BotMark } from "./books/bot-mark";
import { canFreezeSession, openSessionFreeze } from "./session-freeze";
import { ProjectSandboxesSection, SandboxGrantSheets, openBotSandboxes, openSessionSandboxes } from "./sandbox-grants";
import { queueDetailText, runStateText, sessionState } from "../ui/run-state";
import { PluginSidebarSlot } from "../plugins/slots";
import { createWeightController } from "../weights/runtime";
import { machine as workNavigationMachine, workNavigationStateOf, type WorkNavigationFacts, type WorkNavigationState } from "../weights/workspace-nav/work-navigation.machine";
import { machine as workModeMachine, type WorkModeState } from "../weights/workspace-nav/work-mode.machine";
import { machine as rosterMachine, rosterStateOf, type RosterState } from "../weights/workspace-nav/roster.machine";
import { machine as rosterEntryMachine, rosterEntryStateOf } from "../weights/workspace-nav/roster-entry.machine";
import { machine as projectCreateMachine, projectCreateStateOf, type ProjectCreateState } from "../weights/workspace-nav/project-create.machine";
import { machine as rowInteractionMachine, rowInteractionFactsAfter, rowInteractionStateOf, type RowInteractionState } from "../weights/workspace-nav/row-interaction.machine";
import { machine as projectBotGroupMachine, projectBotGroupStateOf } from "../weights/workspace-nav/project-bot-group.machine";
import type { WeightPort } from "../weights/types";
import {
  ROSTER_PAGE,
  expandRoster as expandRosterView,
  loadMoreRoster as loadMoreRosterView,
  projectCreateSubmitting,
  rosterExpandedBotId,
  rosterLimitOf as rosterLimitInView,
  teamsSlowFlag,
  toggleRosterExpanded,
  workSandboxProjectId,
  rowInteractionFactOf,
  rowHoverEnter,
  rowHoverLeave,
  rowFocusIn,
  rowFocusOut,
  rowMenuOpen,
  rowMenuClose,
  projectGroupFactOf,
  toggleProjectGroupFact,
  syncProjectGroupLocated,
} from "../data/work-navigation-view";

// Account-scoped search text and New Project draft live on the store so its
// registered session teardown clears them on logout/account switch.
const {
  searchText,
  createOpen,
  sourceSessionId,
  projectName,
  projectDescription,
  projectLogoText,
  projectLogoFontSize,
  projectLogoPattern,
  projectLogoStart,
  projectLogoEnd,
  projectLogoAngle,
  projectLogoShape,
  memberIds,
  createError,
} = workNavigation;
/** The New Project sheet's submitting flag + the Project whose Sandbox sheet is
 * open: both are Weight-machine backed (ProjectCreateMachine's `submitting`
 * state; WorkNavigationMachine's `sandbox-open`). */
const creating = () => projectCreateSubmitting();
const projectSandboxTarget = (): WorkProject | null => {
  const id = workSandboxProjectId();
  return id ? workNavigation.projects().find((project) => project.projectId === id) ?? null : null;
};

// ---- machine controllers (#717, Keel-Weight) -------------------------------
const workNavPort: WeightPort = {
  "persist-mode": (effect) => workNavigation.selectMode(String(effect.detail ?? "bots") as WorkMode),
  "clear-selection": () => workNavigation.selectedSessionId.set(null),
  "ensure-data": (effect) => {
    const mode = String(effect.detail ?? "");
    void workNavigation.refresh();
    if (mode === "sessions") void store.refreshSessions();
  },
  "set-query": (effect) => workNavigation.searchText.set(String(effect.detail ?? "")),
  search: (effect) => {
    const text = String(effect.detail ?? "");
    if (text.length >= 2) void sessionQueryAccess.search(text);
  },
  "clear-search": () => sessionQueryAccess.clear(),
  "open-sandbox": (effect) => workSandboxProjectId.set(String(effect.detail ?? "")),
  "close-sandbox": () => workSandboxProjectId.set(null),
  "sync-active": () => {},
};
const workNavController = createWeightController<WorkNavigationState, Parameters<typeof workNavigationMachine.transition>[1]>(workNavigationMachine, workNavPort);
const modeController = createWeightController<WorkModeState, Parameters<typeof workModeMachine.transition>[1]>(workModeMachine);
const rosterController = createWeightController<RosterState, Parameters<typeof rosterMachine.transition>[1]>(rosterMachine);
const rosterEntryController = createWeightController<"collapsed" | "permission" | "loading" | "error" | "empty" | "ready", Parameters<typeof rosterEntryMachine.transition>[1]>(rosterEntryMachine);
const projectCreateController = createWeightController<ProjectCreateState, Parameters<typeof projectCreateMachine.transition>[1]>(projectCreateMachine);

const botTitle = (row: SessionSummary): string => row.bot?.name || t("work.row.unassignedBot");
const preview = (row: SessionSummary): string => plainPreview(row.lastMessage) || t("work.row.noMessages");
const sessionStateBadge = (row: SessionSummary): { label: string; variant: "info" | "warning" | "destructive" } | null => {
  if (row.pendingDecision === true || store.waiting(row.sessionId)) return { label: runStateText("waiting"), variant: "warning" };
  const state = sessionState(row.runStatus);
  if (state === "ready" || state === "stopped") return null;
  return {
    label: state === "queued" ? queueDetailText(row.queue) : runStateText(state),
    variant: state === "failed" ? "destructive" : state === "queued" || state === "running" ? "info" : "warning",
  };
};
const relativeTime = (value?: string): string => {
  if (!value) return "";
  const time = Date.parse(value);
  if (!Number.isFinite(time) || time <= 0) return "";
  const delta = Date.now() - time;
  if (delta < 60_000) return t("work.time.justNow");
  if (delta < 3_600_000) return t("work.time.minutesAgo", { count: Math.floor(delta / 60_000) });
  if (delta < 86_400_000) return t("work.time.hoursAgo", { count: Math.floor(delta / 3_600_000) });
  if (delta < 604_800_000) return t("work.time.daysAgo", { count: Math.floor(delta / 86_400_000) });
  return formatTime(value);
};

// The roster's view state: one expanded employee (the group below its row),
// and how many of that employee's Sessions the group shows. First 5, then +5.
// Expanded id + paging live in the view seam (`data/work-navigation-view.ts`),
// the roster phase is the RosterMachine's, the expanded group face is the
// RosterEntryMachine's.
/** A team-index read that has not settled within this window degrades the
 * roster to the flat list with its reason instead of keeping skeletons up
 * forever; a late answer still regroups the next render. */
const TEAMS_PENDING_GRACE_MS = 4000;
const teamsSlow = () => teamsSlowFlag();
const rosterExpanded = () => rosterExpandedBotId();
const rosterLimitOf = (botId: string): number => rosterLimitInView(botId);
const toggleRoster = (botId: string): void => {
  toggleRosterExpanded(botId);
  rosterController.dispatch({ type: "toggle", botId });
};
const loadMoreRoster = (botId: string): void => {
  loadMoreRosterView(botId);
  rosterController.dispatch({ type: "load-more", botId });
};
const openDraft = (botId: string, archived: boolean): void => {
  // An archived employee never gets a draft page, and neither does a decision
  // model: both lead to the read-only detail instead (IA §2.2 / spec). A
  // caller missing session.write still reaches the draft's permission face.
  const bot = botAccess.bots().find((row) => row.botId === botId);
  if (archived || bot?.modelKind === "decision") {
    store.openBot(botId);
    return;
  }
  expandRosterView(botId);
  rosterController.dispatch({ type: "expand", botId });
  workDraft.open(botId);
};
const rosterTitleOf = (group: RosterGroup): string => {
  const title = group.sessions[0]?.bot?.title || botAccess.roleOf(botAccess.profileOf(group.bot))?.name || "";
  return title && title !== group.bot.name ? title : t("work.roster.subtitleFallback");
};
const rosterStateDot = (row: SessionSummary): string => {
  if (row.pendingDecision === true || store.waiting(row.sessionId)) return color.warning;
  const state = sessionState(row.runStatus);
  if (state === "failed") return color.danger;
  if (state === "running" || state === "queued") return color.success;
  return "transparent";
};

/** A loading row with the same skeleton as a real session row: Bot mark,
 * title, preview and the right-aligned time column. The shape is the promise;
 * the snapshot then lands without re-flowing the list. */
function WorkRowSkeleton() {
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        minHeight: rowHeight.sessionTall,
        paddingRight: space.sm,
        paddingVertical: space.xs,
      }}
    >
      <Skeleton width={box.selectionRail} height={rowHeight.sessionTall - space.md} radius={radius.pill} />
      <Skeleton width={box.avatar} height={box.avatar} radius={radius.pill} />
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Skeleton width="58%" height={14} />
        <Skeleton width="82%" height={10} />
      </View>
      <Skeleton width={44} height={10} />
    </View>
  );
}
const setBotMember = (id: string, checked: boolean): void => {
  const next = new Set(memberIds());
  if (checked) next.add(id);
  else next.delete(id);
  memberIds.set([...next]);
};

/** The stored-icon file ids the work lists draw: session Bot avatars, session
 * project-chip marks, project marks and project-member Bot headers.
 *
 * Scope (issue #329): these work-list rows only. The Bots/Teams rows
 * (`books/bots.tsx`, `books/teams.tsx`) still mount StoredIcon without a list
 * prefetch; they keep the shared ticket cache and the async mint, and can take
 * one late render. Fixing them is coordinated with #327 (bots.tsx palette). */
function storedIconFileIds(
  sessions: SessionSummary[],
  projects: WorkProject[],
  details: Record<string, { members: Array<{ bot?: { avatar?: BotAvatar } }> }>,
): string[] {
  const ids = new Set<string>();
  const addAvatar = (avatar?: BotAvatar) => {
    if (avatar?.kind === "image" && avatar.fileId) ids.add(avatar.fileId);
  };
  const addLogo = (logo?: ProjectLogoRef | null) => {
    if (logo?.fileId) ids.add(logo.fileId);
  };
  for (const row of sessions) {
    addAvatar(row.bot?.avatar);
    for (const chip of row.projectChips ?? []) addLogo(chip.logo as ProjectLogoRef | undefined);
  }
  for (const project of projects) addLogo(project.logo);
  for (const detail of Object.values(details)) {
    for (const member of detail.members) addAvatar(member.bot?.avatar);
  }
  return [...ids];
}

/** Whether this host still has to mint a ticket before the icon can mount.
 * A fixture/data URL is local; a host that draws no image bytes (the terminal)
 * needs none. */
function storedIconNeedsTicket(fileId: string): boolean {
  if (!storedIconImagesEnabled()) return false;
  const url = iconBlobUrl(fileId);
  return requiresFileTicket(url) && cachedFileWebTicket(fileId) === "";
}

/** A persisted project mark: the stored image, or the letter fallback when the
 * project has no image yet (including a legacy recipe row, which is not read as
 * a recipe any more). */
function ProjectLogo(props: { name: string; logo?: ProjectLogoRef; size?: number }) {
  const size = props.size ?? 36;
  const letter = () => props.name.slice(0, 1) || "项";
  return (
    <StoredIcon
      testID="project-stored-logo"
      fileId={props.logo?.fileId}
      size={size}
      shape="rounded"
      accessibilityLabel={`${props.name} 项目标志`}
      fallback={(
        <View
          testID="project-logo-fallback"
          accessibilityLabel={`${props.name} 项目标志`}
          style={{ width: size, height: size, flexShrink: 0, alignItems: "center", justifyContent: "center", borderRadius: radius.md, ...corners(), backgroundColor: color.brandMuted }}
        >
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{letter()}</Text>
        </View>
      )}
    />
  );
}

/** The New Project sheet's local preview of the draft. It goes through the
 * same renderer as the saved image, so text/fontSize/pattern/gradient/shape
 * all preview exactly as they will be stored. */
function ProjectLogoDraftPreview(props: { name: string; draft: () => ProjectLogoDraft; size?: number }) {
  const size = props.size ?? 48;
  const currentDraft = () => props.draft();
  return (
    <IconPreview
      testID="project-logo-preview"
      imageTestID="project-logo-preview-image"
      accessibilityLabel={`${props.name} 项目标志预览`}
      recipe={() => ({ ...currentDraft(), displaySize: 48 })}
      size={size}
      shape={currentDraft().shape ?? "rounded"}
      fallback={(
        <View
          style={{ width: "100%", height: "100%", alignItems: "center", justifyContent: "center", backgroundColor: color.brandMuted }}
        >
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
            {currentDraft().text || props.name.slice(0, 1) || "项"}
          </Text>
        </View>
      )}
    />
  );
}

function ProjectChip(props: { projectId: string; name: string; logo?: ProjectLogoRef; onPress: () => void }) {
  return (
    <Button
      testID={`project-chip-${props.projectId}`}
      variant="ghost"
      size="sm"
      accessibilityLabel={t("work.project.openA11y", { name: props.name })}
      style={{ minHeight: isMobile() || !platform.desktop ? touchTarget : rowHeight.compact, paddingHorizontal: isMobile() || !platform.desktop ? space.md : space.xs, flexDirection: "row", alignItems: "center", gap: space.xs }}
      onPress={props.onPress}
    >
      <ProjectLogo name={props.name} logo={props.logo} size={20} />
      <View style={{ width: 0, height: box.avatar, flexShrink: 0 }} />
      <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{props.name}</Text>
    </Button>
  );
}

function SessionWorkRow(props: {
  row: SessionSummary;
  activeId: string | null;
  onSelect: () => void;
  onCreateFromSession: () => void;
  compact?: boolean;
  showBot?: boolean;
  located?: boolean;
}) {
  const pinned = workNavigation.isPinned(props.row.sessionId);
  // Hover / focus / menu facts live in the view seam; the RowInteractionMachine
  // derives the row's visible interaction phase (menu-open > focus > hover).
  const rowKey = `session:${props.row.sessionId}`;
  const rowFacts = () => rowInteractionFactOf(rowKey);
  const rowController = createWeightController<RowInteractionState, Parameters<typeof rowInteractionMachine.transition>[1]>(rowInteractionMachine);
  const menuOpen = () => rowFacts().menuOpen;
  const setMenuOpen = (open: boolean) => {
    if (open) rowMenuOpen(rowKey);
    else rowMenuClose(rowKey);
  };
  // Desktop rows keep secondary actions out of the scan path: the trailing
  // menu appears while the pointer or keyboard focus is on the row (or the
  // row is the open one). Touch layouts have no hover, so they keep it
  // visible; the control stays mounted either way (tests and Tab reach it).
  const hovered = () => rowFacts().hovered;
  const focused = () => rowFacts().focused;
  const touchLayout = () => isMobile() || !platform.desktop || platform.idiom === "terminal";
  const menuVisible = () =>
    touchLayout() ||
    hovered() ||
    focused() ||
    props.activeId === props.row.sessionId ||
    props.located === true;
  const chips = () => props.row.projectChips ?? [];
  const openExport = async () => {
    try {
      const { view, jsonl } = await sessionQueryAccess.exportSession(props.row.sessionId);
      if (jsonl) await Clipboard.writeText(jsonl);
      store.flash({ tone: view.messages?.length ? "success" : "info", text: exportSummary(view) });
    } catch (error) {
      store.flash({ tone: "danger", text: t("work.row.exportFailure", { message: error instanceof Error ? error.message : String(error) }) });
    }
  };
  const pin = async (position: "top" | "bottom") => {
    try {
      await workNavigation.pinTo(props.row.sessionId, position);
    } catch (error) {
      store.flash({ tone: "danger", text: t("work.row.pinFailure", { message: error instanceof Error ? error.message : String(error) }) });
    }
  };
  const unpin = async () => {
    try {
      await workNavigation.unpin(props.row.sessionId);
    } catch (error) {
      store.flash({ tone: "danger", text: t("work.row.unpinFailure", { message: error instanceof Error ? error.message : String(error) }) });
    }
  };
  const row = (
    <View
      testID={`session-row-${props.row.sessionId}`}
      role="button"
      focusable
      onPress={props.onSelect}
      onMouseEnter={() => rowHoverEnter(rowKey)}
      onMouseLeave={() => rowHoverLeave(rowKey)}
      onFocus={() => rowFocusIn(rowKey)}
      onBlur={() => rowFocusOut(rowKey)}
      accessibilityLabel={t("work.row.openA11y", { title: sessionTitle(props.row) })}
      accessibilityState={{ selected: props.activeId === props.row.sessionId || props.located === true }}
      selectedStyle={{ backgroundColor: color.selected }}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        minHeight: props.compact ? rowHeight.session : rowHeight.sessionTall,
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        paddingRight: space.sm,
        paddingVertical: space.xs,
        borderRadius: radius.md,
        ...corners(),
        backgroundColor: props.located ? color.selected : undefined,
        borderWidth: props.located ? 1 : 0,
        borderColor: props.located ? color.primary : undefined,
      }}
    >
      <View
        testID={`session-row-rail-${props.row.sessionId}`}
        accessibilityElementsHidden
        style={{
          width: box.selectionRail,
          flexShrink: 0,
          alignSelf: "stretch",
          marginVertical: space.xxs,
          borderRadius: radius.pill,
          backgroundColor: props.activeId === props.row.sessionId ? color.brand : "transparent",
        }}
      />
      {props.showBot ? <BotMark avatar={props.row.bot?.avatar} name={botTitle(props.row)} size={box.avatar} /> : null}
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ flex: 1, minWidth: space["4xl"], fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {sessionTitle(props.row)}
          </Text>
          {props.row.frozen ? <Badge variant="secondary" icon="lock" label={t("work.row.frozen")} /> : null}
          {sessionStateBadge(props.row) ? <Badge variant={sessionStateBadge(props.row)!.variant} label={sessionStateBadge(props.row)!.label} /> : null}
          {props.row.sharedWithMe ? <Badge variant="secondary" label={t("work.row.shared")} /> : null}
          {props.located ? <Badge testID={`session-row-located-${props.row.sessionId}`} variant="info" label={t("work.row.located")} /> : null}
        </View>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.caption, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {preview(props.row)}
          </Text>
          <Text style={{ flexShrink: 0, fontSize: typeScale.xs, color: color.shellMaterialMuted, fontVariant: ["tabular-nums"] }}>
            {relativeTime(props.row.updatedAt ?? props.row.lastMessageAt)}
          </Text>
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: space.xxs }}>
          <Each of={chips()} key={(chip) => chip.projectId}>
            {(chip) => (
              <ProjectChip
                projectId={chip().projectId}
                name={chip().name}
                logo={(chip().logo ?? {}) as ProjectLogoRef}
                onPress={() => {
                  workNavigation.navigateToProject(chip().projectId, props.row.sessionId);
                }}
              />
            )}
          </Each>
          {props.row.sharedWithMe && props.row.ownerDisplayName ? (
            <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
              {t("work.row.sharedBy", { name: props.row.ownerDisplayName })}
            </Text>
          ) : null}
        </View>
      </View>
      <If
        when={platform.idiom === "terminal"}
        else={
          <IconButton
            testID={`session-row-menu-${props.row.sessionId}`}
            icon="dots"
            label={t("work.row.menuA11y", { title: sessionTitle(props.row) })}
            onPress={() => setMenuOpen(true)}
            style={[touchTargetStyle(isMobile()), { opacity: menuVisible() ? 1 : 0 }]}
          />
        }
      >
        <Button
          testID={`session-row-menu-${props.row.sessionId}`}
          variant="ghost"
          size="sm"
          label={t("work.row.menuShort")}
          accessibilityLabel={t("work.row.menuA11y", { title: sessionTitle(props.row) })}
          onPress={() => setMenuOpen(true)}
          style={{ opacity: menuVisible() ? 1 : 0 }}
        />
      </If>
    </View>
  );
  return (
    <ContextMenu
      open={menuOpen()}
      onOpenChange={(open) => setMenuOpen(open)}
      accessibilityLabel={t("work.row.menuA11y", { title: sessionTitle(props.row) })}
      trigger={row}
      items={[
        { id: "session:pin-top", label: t("work.row.pinTop"), icon: "arrow-up", disabled: !can("session.pin") || !workNavigation.apiAvailable(), onSelect: () => void pin("top") },
        { id: "session:pin-bottom", label: t("work.row.pinBottom"), icon: "arrow-down", disabled: !can("session.pin") || !workNavigation.apiAvailable(), onSelect: () => void pin("bottom") },
        ...(pinned
          ? [{ id: "session:unpin", label: t("work.row.unpin"), icon: "minus" as const, disabled: !can("session.pin") || !workNavigation.apiAvailable(), onSelect: () => void unpin() }]
          : []),
        { id: "session:link-project", label: t("work.row.linkNewProject"), icon: "plus", disabled: !can("project.manage") || !workNavigation.apiAvailable(), onSelect: props.onCreateFromSession },
        {
          id: "session:sandboxes",
          label: t("work.row.sandboxes"),
          icon: "terminal",
          disabled: !can("sandbox.read"),
          onSelect: () => openSessionSandboxes(props.row.sessionId, props.row.bot?.id ?? "", sessionTitle(props.row)),
        },
        ...(exportAvailable()
          ? [{ id: "session:export", label: t("work.row.export"), icon: "download" as const, onSelect: () => void openExport() }]
          : []),
        ...(canFreezeSession(props.row)
          ? [
              {
                id: "session:freeze",
                label: props.row.frozen ? t("work.row.unfreeze") : t("work.row.freeze"),
                icon: "lock" as const,
                onSelect: () => openSessionFreeze(props.row),
              },
            ]
          : []),
        ...(canDeleteSession(props.row)
          ? [
              {
                id: "session:delete",
                label: t("work.row.delete"),
                icon: "trash" as const,
                destructive: true,
                onSelect: () => requestDelete(props.row.sessionId, sessionTitle(props.row)),
              },
            ]
          : []),
      ]}
    />
  );
}
function MessageHits(props: { onSelect: (id: string) => void }) {
  const hits = () => sessionQueryAccess.hits();
  return (
    <View testID="session-message-hits" style={{ flexDirection: "column", gap: space.xs, paddingHorizontal: space.xs }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Text style={{ flex: 1, fontSize: typeScale.sm, color: color.shellMaterialMuted }}>
          {hits().length ? t("work.search.resultsCount", { count: hits().length }) : t("work.search.results")}
        </Text>
        {sessionQueryAccess.loading() ? <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{t("work.search.searching")}</Text> : null}
      </View>
      {sessionQueryAccess.error() ? <Text style={{ fontSize: typeScale.sm, color: color.danger }}>{sessionQueryAccess.error()}</Text> : null}
      {sessionQueryAccess.searched() && !sessionQueryAccess.loading() && hits().length === 0 && !sessionQueryAccess.error() ? <Text style={{ fontSize: typeScale.sm, color: color.shellMaterialMuted }}>{t("work.search.noHits")}</Text> : null}
      <Each of={hits()} key={(hit) => `${hit.sessionId}:${hit.seq}`}>
        {(hit) => (
          <View
            testID={`session-message-hit-${hit().sessionId}-${hit().seq}`}
            role="button"
            focusable
            onPress={() => props.onSelect(hit().sessionId)}
            accessibilityLabel={t("work.search.openA11y", { title: hit().sessionTitle || t("work.row.untitled") })}
            hoverStyle={{ backgroundColor: color.hover }}
            style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.xs, borderBottomWidth: 1, borderBottomColor: color.border }}
          >
            <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>{hit().sessionTitle || t("work.row.untitled")}</Text>
            <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 2 }}>{hit().snippet}</Text>
          </View>
        )}
      </Each>
      {sessionQueryAccess.hasMore() ? <Button testID="session-message-search-more" variant="ghost" size="sm" label={t("work.search.more")} onPress={() => void sessionQueryAccess.more()} /> : null}
    </View>
  );
}

function ProjectCreateSheet() {
  const canRenderIcon = iconImageSaveAvailable();
  const source = () => {
    const id = sourceSessionId();
    return id ? store.sessions().find((row) => row.sessionId === id) ?? null : null;
  };
  const reset = () => {
    projectName.set("");
    projectDescription.set("");
    projectLogoText.set("");
    projectLogoFontSize.set("15");
    projectLogoPattern.set("none");
    projectLogoStart.set("");
    projectLogoEnd.set("");
    projectLogoAngle.set("135");
    projectLogoShape.set("rounded");
    memberIds.set(source()?.bot?.id ? [source()!.bot!.id] : []);
    createError.set(null);
  };
  const close = () => {
    createOpen.set(false);
    sourceSessionId.set(null);
    reset();
  };
  const submit = async () => {
    if (!canRenderIcon) {
      createError.set("当前宿主不支持生成图片图标；请在网页或桌面端创建项目。");
      return;
    }
    const name = projectName().trim();
    if (!name) {
      createError.set("请填写项目名称。");
      return;
    }
    const fontSize = Number(projectLogoFontSize());
    const angle = Number(projectLogoAngle());
    const gradientStart = projectLogoStart().trim();
    const gradientEnd = projectLogoEnd().trim();
    const validColor = (value: string) => /^#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3})?$/.test(value);
    if (!Number.isFinite(fontSize) || fontSize < 8 || fontSize > 48 || !Number.isFinite(angle) || angle < 0 || angle > 360) {
      createError.set("标志字号需为 8–48，渐变角度需为 0–360。");
      return;
    }
    if (!!gradientStart !== !!gradientEnd || (gradientStart && (!validColor(gradientStart) || !validColor(gradientEnd)))) {
      createError.set("请同时填写两个渐变色，并使用 #RGB 或 #RRGGBB 格式。");
      return;
    }
    projectCreateSubmitting.set(true);
    createError.set(null);
    try {
      // The editor keeps the text/emoji + style controls, but the persisted
      // fact is an image (change keel-icon-image-storage). Render and upload
      // first; only the returned fileId is sent with the project.
      const recipe: IconRecipe = {
        text: projectLogoText().trim() || name.slice(0, 1),
        fontSize,
        displaySize: 48,
        pattern: projectLogoPattern(),
        gradientStart: gradientStart || undefined,
        gradientEnd: gradientEnd || undefined,
        gradientAngle: angle,
        shape: projectLogoShape(),
      };
      let logoFileId = "";
      try {
        logoFileId = await uploadIconRecipe(recipe);
      } catch (error) {
        const message = error instanceof Error ? error.message : String(error);
        createError.set(`项目标志图片生成失败：${message}`);
        return;
      }
      // The source is read from the live session list, not from the draft's
      // id: a session that disappeared (deleted, removed from the listing, or
      // an account switch) must not be sent as the new project's link.
      const linkedSession = source();
      const project = await workNavigation.createProject({
        name,
        description: projectDescription().trim(),
        logo: { fileId: logoFileId },
        memberBotIds: memberIds(),
        ...(linkedSession ? { sessionId: linkedSession.sessionId } : {}),
      });
      await store.refreshSessions();
      store.flash({ tone: "success", text: `已创建项目「${project.name}」` });
      close();
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      createError.set(message);
      store.flash({ tone: "danger", text: `创建项目失败：${message}` });
    } finally {
      projectCreateSubmitting.set(false);
    }
  };
  const availableBots = () => botAccess.bots().filter((bot) => !bot.archived);
  const sourceBotMissing = () => !!source()?.bot && !availableBots().some((bot) => bot.botId === source()!.bot!.id);
  return (
    <Sheet
      open={createOpen()}
      side="right"
      onOpenChange={(open) => { if (!open) close(); }}
      title="新建项目"
      description="项目只收纳明确关联的会话；成员由你选择。"
      testID="project-create-sheet"
      footer={(
        <>
          <Button variant="ghost" label="取消" onPress={close} />
          <Button testID="project-create-submit" variant="default" label="创建项目" loading={creating()} disabled={creating() || !canRenderIcon} onPress={() => void submit()} />
        </>
      )}
    >
      <ScrollArea maxHeight={overlayHeight.full}>
        <View style={{ flexDirection: "column", gap: space.lg, paddingBottom: space.lg }}>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>项目名称</Text>
            <Input testID="project-name" value={projectName()} onChange={projectName.set} placeholder="例如：春季上新" accessibilityLabel="项目名称" />
          </View>
          <View style={{ flexDirection: "column", gap: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>项目说明</Text>
            <Textarea testID="project-description" rows={3} value={projectDescription()} onChange={projectDescription.set} placeholder="写下项目目标与边界（可选）" accessibilityLabel="项目说明" />
          </View>
          <View style={{ flexDirection: "column", gap: space.md }}>
            <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>项目标志</Text>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <ProjectLogoDraftPreview
                name={projectName() || "项目"}
                draft={() => ({
                  text: projectLogoText() || projectName().slice(0, 1) || "项",
                  fontSize: Number(projectLogoFontSize()) || typeScale.base,
                  pattern: projectLogoPattern(),
                  gradientStart: projectLogoStart(),
                  gradientEnd: projectLogoEnd(),
                  gradientAngle: Number(projectLogoAngle()) || 135,
                  shape: projectLogoShape(),
                })}
                size={48}
              />
              <View style={{ flex: 1, flexDirection: "column", gap: space.xs }}>
                <Input testID="project-logo-text" value={projectLogoText()} onChange={projectLogoText.set} placeholder="自动取项目首字" accessibilityLabel="标志文字" maxLength={12} />
                <Input testID="project-logo-font-size" value={projectLogoFontSize()} onChange={projectLogoFontSize.set} placeholder="字号 8–48" accessibilityLabel="标志字号" />
              </View>
            </View>
            {!canRenderIcon ? (
              <Text testID="project-logo-unavailable" style={{ fontSize: typeScale.xs, color: color.danger }}>
                当前宿主不支持生成图片图标；请在网页或桌面端创建项目。
              </Text>
            ) : null}
            <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>图案</Text>
            <Tabs
              accessibilityLabel="标志背景图案"
              value={projectLogoPattern() ?? "none"}
              onChange={(id) => projectLogoPattern.set(id as "none" | "lines" | "dots")}
              items={[
                { id: "none", label: "无" },
                { id: "lines", label: "线条" },
                { id: "dots", label: "点阵" },
              ]}
            />
            <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>渐变颜色与方向</Text>
            <View style={{ flexDirection: "row", gap: space.sm, width: "100%", minWidth: 0 }}>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Input testID="project-logo-gradient-start" value={projectLogoStart()} onChange={projectLogoStart.set} placeholder="# 起始色（可选）" accessibilityLabel="渐变起始色" style={{ width: "100%" }} />
              </View>
              <View style={{ flex: 1, minWidth: 0 }}>
                <Input testID="project-logo-gradient-end" value={projectLogoEnd()} onChange={projectLogoEnd.set} placeholder="# 结束色（可选）" accessibilityLabel="渐变结束色" style={{ width: "100%" }} />
              </View>
            </View>
            <Input testID="project-logo-gradient-angle" value={projectLogoAngle()} onChange={projectLogoAngle.set} placeholder="角度 0–360°" accessibilityLabel="渐变角度" />
            <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>标志形状</Text>
            <Tabs
              accessibilityLabel="标志形状"
              value={projectLogoShape() ?? "rounded"}
              onChange={(id) => projectLogoShape.set(id as "rounded" | "circle" | "square")}
              items={[
                { id: "rounded", label: "圆角" },
                { id: "circle", label: "圆形" },
                { id: "square", label: "方形" },
              ]}
            />
          </View>
          <View style={{ flexDirection: "column", gap: space.sm }}>
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
              <Text style={{ flex: 1, fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>成员 Bot</Text>
              <Badge variant="secondary" label={`${memberIds().length} 位`} />
            </View>
            {source() ? <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>来源会话：{sessionTitle(source()!)}。已预选其 Bot，可随时移除。</Text> : null}
            {sourceBotMissing() ? (
              <Checkbox
                testID={`project-member-${source()!.bot!.id}`}
                checked={memberIds().includes(source()!.bot!.id)}
                label={source()!.bot!.name}
                onChange={(checked) => setBotMember(source()!.bot!.id, checked)}
              />
            ) : null}
            <Each of={availableBots()} key={(bot) => bot.botId}>
              {(bot) => (
                <Checkbox
                  testID={`project-member-${bot().botId}`}
                  checked={memberIds().includes(bot().botId)}
                  label={bot().name}
                  onChange={(checked) => setBotMember(bot().botId, checked)}
                />
              )}
            </Each>
            {availableBots().length === 0 && !sourceBotMissing() ? <Text style={{ fontSize: typeScale.sm, color: color.shellMaterialMuted }}>暂时没有可加入的 Bot；空项目仍可创建。</Text> : null}
          </View>
          {createError() ? <Text testID="project-create-error" style={{ fontSize: typeScale.sm, color: color.danger }}>{createError()}</Text> : null}
        </View>
      </ScrollArea>
    </Sheet>
  );
}

function ProjectBotGroup(props: {
  project: WorkProject;
  botId: string;
  botSummary?: WorkBot;
  sessions: SessionSummary[];
  member: boolean;
  activeId: string | null;
  onSelect: (id: string) => void;
  onCreateFromSession: (row: SessionSummary) => void;
  onMemberChange: (member: boolean) => void;
}) {
  const ordered = () => [...props.sessions].sort((a, b) => (b.createdAt ?? "").localeCompare(a.createdAt ?? ""));
  const bot = () => ordered()[0]?.bot ?? props.botSummary;
  // Group facts + row interaction live in the view seam; the
  // ProjectBotGroupMachine derives collapsed / expanded / auto-expanded.
  const groupKey = `project:${props.project.projectId}:${props.botId}`;
  const latest = () => ordered()[0];
  const others = () => ordered().slice(1);
  const locatedSessionId = () => workNavigation.selectedSessionId();
  const hasLocatedOther = () => others().some((row) => row.sessionId === locatedSessionId());
  effect(() => {
    syncProjectGroupLocated(groupKey, hasLocatedOther());
  });
  const groupState = () => projectBotGroupStateOf(projectGroupFactOf(groupKey));
  const showOthers = () => groupState() !== "collapsed";
  const toggleOthers = () => toggleProjectGroupFact(groupKey);
  const menuFacts = () => rowInteractionFactOf(groupKey);
  const menuOpen = () => menuFacts().menuOpen;
  const setMenuOpen = (open: boolean) => {
    if (open) rowMenuOpen(groupKey);
    else rowMenuClose(groupKey);
  };
  const header = (
    <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: rowHeight.session }}>
      {bot() ? <BotMark avatar={bot()!.avatar} name={bot()!.name} size={box.avatar} /> : <BotMark name={props.botId.slice(0, 2)} size={box.avatar} />}
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground }}>{bot()?.name ?? "Bot"}</Text>
        <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{bot()?.title || "Bot"}</Text>
      </View>
      {!props.member ? <Badge variant="outline" label="非项目成员 Bot" /> : null}
      <IconButton testID={`project-bot-menu-${props.project.projectId}-${props.botId}`} icon="dots" label={`Bot 操作 ${bot()?.name ?? "Bot"}`} onPress={() => setMenuOpen(true)} style={touchTargetStyle(isMobile())} />
    </View>
  );
  return (
    <View testID={`project-bot-${props.project.projectId}-${props.botId}`} style={{ flexDirection: "column", gap: space.xs, paddingLeft: space.lg }}>
      <ContextMenu
        open={menuOpen()}
        onOpenChange={(open) => setMenuOpen(open)}
        accessibilityLabel={`项目 Bot 操作 ${bot()?.name ?? "Bot"}`}
        trigger={header}
        items={[
          {
            id: "project-bot:membership",
            label: props.member ? "从项目成员中移除" : "加入项目成员",
            icon: props.member ? "minus" : "plus",
            disabled: !can("project.manage"),
            onSelect: () => props.onMemberChange(!props.member),
          },
          {
            id: "project-bot:sandboxes",
            label: "Sandbox 授权…",
            icon: "shield",
            disabled: !can("sandbox.read"),
            onSelect: () => openBotSandboxes(props.botId, bot()?.name ?? "Bot"),
          },
        ]}
      />
      {latest() ? (
        <SessionWorkRow row={latest()!} activeId={props.activeId} located={locatedSessionId() === latest()!.sessionId} onSelect={() => { workNavigation.selectedSessionId.set(null); props.onSelect(latest()!.sessionId); }} onCreateFromSession={() => props.onCreateFromSession(latest()!)} compact />
      ) : (
        <Text style={{ paddingLeft: space.xl, fontSize: typeScale.sm, color: color.shellMaterialMuted }}>还没有会话</Text>
      )}
      {others().length > 0 ? (
        <>
          <Button
            testID={`project-more-${props.project.projectId}-${props.botId}`}
            variant="ghost"
            size="sm"
            label={showOthers() ? "收起" : `查看其余 ${others().length} 条会话`}
            style={{ alignSelf: "flex-start", marginLeft: space.xl }}
            onPress={toggleOthers}
          />
          {showOthers() ? (
            <Each of={others()} key={(row) => row.sessionId}>
              {(row) => <SessionWorkRow row={row()} activeId={props.activeId} located={locatedSessionId() === row().sessionId} onSelect={() => { workNavigation.selectedSessionId.set(null); props.onSelect(row().sessionId); }} onCreateFromSession={() => props.onCreateFromSession(row())} compact />}
            </Each>
          ) : null}
        </>
      ) : null}
    </View>
  );
}

/** Project × Board read-only embedding (change keel-project-board-embedding).
 *
 * The Project's Board work is derived from existing facts — the Project's Bots
 * (explicit members plus linked-session Bots) and the Board actor whose handle
 * is that Bot ID — then read through the board data layer so the SSE stream is
 * the one live channel. The copy says "project member Bots' Board work": this
 * is not a Project-owned Board and not a second mapping table. */
function ProjectBoardSection(props: { project: WorkProject; botIds: string[] }) {
  const enabled = () => featureCan("board") && can("board.read");
  const actorIds = () => new Set(projectBoardActorIds(boardStore.actors(), props.botIds));
  const work = () => projectBoardWorkOf(boardStore.cache(), boardStore.queueIds(), actorIds());
  const boardReady = () => boardStore.phase() === "ready";
  const phase = ():
    | "hidden"
    | "permission"
    | "loading"
    | "error"
    | "empty"
    | "success" => {
    if (!featureCan("board")) return "hidden";
    if (!can("board.read")) return "permission";
    if (!boardReady()) {
      if (boardStore.phase() === "loading" || boardStore.phase() === "idle") return "loading";
      if (boardStore.phase() === "permission") return "permission";
      return "error";
    }
    if (boardStore.queueError() !== null && boardStore.queueIds().length === 0) return "error";
    if (work().tasks.length === 0) return "empty";
    return "success";
  };
  const boardSearch = () => boardSearchOf({ ...defaultBoardQuery(), state: "all", project: props.project.projectId });
  const openWork = () => store.openBoard("queue", null, boardSearch());
  const openTask = (id: string) => store.openBoard("queue", id, boardSearch());
  const reload = () => boardStore.reset();
  // One board read for the whole Work screen; the first expanded Project opens
  // it, and the Projects projection needs every state (the queue's default
  // "open" would hide completed work). The query is reset when the Board route
  // mounts from its own URL, so this does not leak into the Board page.
  effect(() => {
    if (!enabled()) return;
    if (boardStore.phase() === "idle") {
      void boardStore.open().then(() => {
        if (boardStore.query().state !== "all" || boardStore.query().project) {
          void boardStore.setQuery({ state: "all", project: "" });
        }
      });
      return;
    }
    if (boardStore.phase() === "ready" && (boardStore.query().state !== "all" || boardStore.query().project)) {
      void boardStore.setQuery({ state: "all", project: "" });
    }
  });
  const shown = () => work().tasks.slice(0, 4);
  return (
    <If when={phase() !== "hidden"}>    <View
      testID={`project-board-work-${props.project.projectId}`}
      style={{
        marginLeft: space.lg,
        padding: space.md,
        flexDirection: "column",
        gap: space.sm,
        backgroundColor: color.card,
        borderWidth: 1,
        borderColor: color.border,
        borderRadius: radius.md,
        ...corners(),
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
        <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>
          {t("work.project.board.title")}
        </Text>
        <If when={phase() === "success"}>
          <Badge
            testID={`project-board-count-${props.project.projectId}`}
            variant="secondary"
            label={t("work.project.board.count", { count: work().tasks.length })}
          />
        </If>
      </View>
      <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{t("work.project.board.note")}</Text>
      <If when={phase() === "loading"}>
        <View testID={`project-board-loading-${props.project.projectId}`}>
          <Skeleton lines={2} />
        </View>
      </If>
      <If when={phase() === "permission"}>
        <StateNote
          testID={`project-board-permission-${props.project.projectId}`}
          tone="warning"
          icon="lock"
          text={t("work.project.board.permission")}
        />
      </If>
      <If when={phase() === "error"}>
        <StateNote
          testID={`project-board-error-${props.project.projectId}`}
          tone="danger"
          icon="alert"
          text={t("work.project.board.error")}
        >
          <Button
            testID={`project-board-retry-${props.project.projectId}`}
            variant="outline"
            size="sm"
            icon="refresh"
            label={t("work.project.board.retry")}
            accessibilityLabel={t("work.project.board.retryA11y")}
            onPress={reload}
            style={touchTargetStyle(isMobile())}
          />
        </StateNote>
      </If>
      <If when={phase() === "empty"}>
        <Empty testID={`project-board-empty-${props.project.projectId}`} accessibilityLabel={t("work.project.board.emptyTitle")} icon="inbox" title={t("work.project.board.emptyTitle")} description={t("work.project.board.emptyBody")} action={<><View style={{ flexDirection: "row", flexWrap: "wrap", gap: space.sm }}>
              <If when={boardStore.hasMore()}>
                <Button
                  testID={`project-board-load-more-empty-${props.project.projectId}`}
                  variant="outline"
                  size="sm"
                  icon="refresh"
                  label={boardStore.queueMore() ? t("work.project.board.loadingMore") : t("work.project.board.loadMore")}
                  loading={boardStore.queueMore()}
                  accessibilityLabel={t("work.project.board.loadMoreA11y")}
                  onPress={() => void boardStore.loadMore()}
                  style={touchTargetStyle(isMobile())}
                />
              </If>
              <Button
                testID={`project-board-open-empty-${props.project.projectId}`}
                variant="ghost"
                size="sm"
                icon="layers"
                label={t("work.project.board.open")}
                onPress={openWork}
                style={touchTargetStyle(isMobile())}
              />
            </View></>} />
      </If>
      <If when={phase() === "success"}>
        <View testID={`project-board-channels-${props.project.projectId}`} style={{ flexDirection: "row", flexWrap: "wrap", gap: space.xs }}>
          <Each of={work().channels} key={(channel) => channel.path}>
            {(channel) => (
              <Badge
                testID={`project-board-channel-${props.project.projectId}-${channel().path}`}
                variant="outline"
                icon="layers"
                label={`${boardStore.channelLabel(channel().path)} · ${channel().tasks.length}`}
              />
            )}
          </Each>
        </View>
        <View style={{ flexDirection: "column", gap: space.xxs }}>
          <Each of={shown()} key={(row) => `board-${row.id}`}>
            {(row) => (
              <View
                testID={`project-board-task-${props.project.projectId}-${row().id}`}
                style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap", minHeight: rowHeight.compact }}
              >
                <Button
                  testID={`project-board-open-task-${props.project.projectId}-${row().id}`}
                  variant="ghost"
                  size="sm"
                  label={`#${row().id} ${row().title || t("work.project.board.untitled")}`}
                  accessibilityLabel={t("work.project.board.openTask", { id: row().id })}
                  onPress={() => openTask(row().id)}
                  style={{ flex: 1, minWidth: 0, justifyContent: "flex-start" }}
                />
                <Badge variant="secondary" label={boardStateLabel(row().state)} />
                <If when={row().replies > 0}>
                  <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
                    {t("work.project.board.replies", { count: row().replies })}
                  </Text>
                </If>
              </View>
            )}
          </Each>
        </View>
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
          <If when={work().tasks.length > shown().length}>
            <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
              {t("work.project.board.more", { count: work().tasks.length - shown().length })}
            </Text>
          </If>
          <View style={{ flex: 1 }} />
          <If when={boardStore.hasMore()}>
            <Button
              testID={`project-board-load-more-${props.project.projectId}`}
              variant="outline"
              size="sm"
              icon="refresh"
              label={boardStore.queueMore() ? t("work.project.board.loadingMore") : t("work.project.board.loadMore")}
              loading={boardStore.queueMore()}
              accessibilityLabel={t("work.project.board.loadMoreA11y")}
              onPress={() => void boardStore.loadMore()}
              style={touchTargetStyle(isMobile())}
            />
          </If>
          <Button
            testID={`project-board-open-${props.project.projectId}`}
            variant="outline"
            size="sm"
            icon="layers"
            label={t("work.project.board.open")}
            accessibilityLabel={t("work.project.board.openA11y", { name: props.project.name })}
            onPress={openWork}
            style={touchTargetStyle(isMobile())}
          />
        </View>
      </If>
    </View>
    </If>
  );
}

/** The session list's only layout animation. Reduced motion removes it rather
 * than shortening it: a reorder is information, not feedback, and the new
 * order is already final in the same frame. Exported so the rule is pinned by
 * a test instead of only living in an effect. */
export const sessionListAnimation = (reduced: boolean) =>
  reduced
    ? null
    : {
        duration: 220,
        create: { type: "linear" as const, property: "opacity" as const },
        update: { type: "easeInEaseOut" as const },
        delete: { type: "linear" as const, property: "opacity" as const },
      };

/** One Session inside an expanded employee group: title, last content,
 * relative time and the run-state dot. This is the same projection the
 * Sessions mode reads — no second copy, no second query. */
function RosterSessionRow(props: { row: SessionSummary; activeId: string | null; onSelect: () => void }) {
  return (
    <View
      testID={`roster-session-${props.row.sessionId}`}
      role="button"
      focusable
      onPress={props.onSelect}
      accessibilityLabel={t("work.row.openA11y", { title: sessionTitle(props.row) })}
      accessibilityState={{ selected: props.activeId === props.row.sessionId }}
      hoverStyle={{ backgroundColor: color.hover }}
      style={{
        minHeight: rowHeight.session,
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        paddingVertical: space.xs,
        paddingHorizontal: space.xs,
        borderRadius: radius.sm,
        ...corners(),
      }}
    >
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {sessionTitle(props.row)}
        </Text>
        <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {preview(props.row)}
        </Text>
      </View>
      <Text style={{ flexShrink: 0, fontSize: typeScale.key, color: color.shellMaterialMuted, fontVariant: ["tabular-nums"] }}>
        {relativeTime(props.row.updatedAt ?? props.row.lastMessageAt)}
      </Text>
      <View
        accessibilityElementsHidden
        style={{ width: box.dot, height: box.dot, flexShrink: 0, borderRadius: radius.pill, backgroundColor: rosterStateDot(props.row) }}
      />
    </View>
  );
}

/** The employee row plus, when it is the open one, its Sessions and the three
 * footer actions (详情 · 新会话 · 加载更多). One expansion at a time: the
 * screen's `rosterExpanded` signal holds a single id. */
function RosterEntry(props: {
  group: RosterGroup;
  expanded: boolean;
  activeId: string | null;
  onToggle: () => void;
  onSelect: (sessionId: string) => void;
  onOpenDetail: () => void;
  onNewSession: () => void;
}) {
  const entryKey = `roster:${props.group.bot.botId}`;
  const entryFacts = () => rowInteractionFactOf(entryKey);
  const menuOpen = () => entryFacts().menuOpen;
  const setMenuOpen = (open: boolean) => {
    if (open) rowMenuOpen(entryKey);
    else rowMenuClose(entryKey);
  };
  const bot = () => props.group.bot;
  const rows = () => props.group.sessions;
  // The expanded group's visible face is the RosterEntryMachine's
  // (collapsed / permission / loading / error / empty / ready).
  const entryPhase = () => rosterEntryStateOf({
    expanded: props.expanded,
    canRead: can("session.read"),
    loading: store.sessionsLoading(),
    error: store.sessionsError() !== null,
    count: rows().length,
  });
  const limit = () => rosterLimitOf(bot().botId);
  const shown = () => rows().slice(0, limit());
  const more = () => rows().length > shown().length;
  const canDraft = () => bot().archived !== true && bot().modelKind !== "decision";
  const countText = () => !can("session.read")
    ? t("work.roster.sessionsPermissionShort")
    : store.sessionsLoading() && rows().length === 0
      ? t("work.roster.sessionsLoadingShort")
      : store.sessionsError() !== null && rows().length === 0
        ? t("work.roster.sessionsErrorShort")
        : rows().length
          ? tCount("work.roster.sessionCount", "work.roster.sessionCountOne", rows().length)
          : t("work.roster.noSessions");
  return (
    <View testID={`work-bot-${bot().botId}`} style={{ flexDirection: "column", gap: space.xxs }}>
      <ContextMenu
        open={menuOpen()}
        onOpenChange={(open) => setMenuOpen(open)}
        accessibilityLabel={t("work.bots.menuA11y", { name: bot().name })}
        trigger={(
          <View
            testID={`work-roster-row-${bot().botId}`}
            role="button"
            focusable
            onPress={props.onToggle}
            accessibilityLabel={t("work.roster.rowA11y", { name: bot().name })}
            accessibilityState={{ expanded: props.expanded }}
            hoverStyle={{ backgroundColor: color.hover }}
            style={{
              minHeight: rowHeight.tall,
              flexDirection: "row",
              alignItems: "center",
              gap: space.md,
              paddingHorizontal: space.xs,
              borderTopLeftRadius: props.expanded ? radius.md : radius.sm,
              borderTopRightRadius: props.expanded ? radius.md : radius.sm,
              borderBottomLeftRadius: props.expanded ? 0 : radius.sm,
              borderBottomRightRadius: props.expanded ? 0 : radius.sm,
              ...corners(),
              backgroundColor: props.expanded ? color.selected : undefined,
            }}
          >
            <View
              accessibilityElementsHidden
              style={{
                width: box.selectionRail,
                alignSelf: "stretch",
                marginVertical: space.xs,
                borderRadius: radius.pill,
                backgroundColor: props.expanded ? color.brand : "transparent",
              }}
            />
            <BotMark avatar={bot().avatar} name={bot().name} size={box.avatar} />
            <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
              <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                {bot().name}
              </Text>
              <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>
                {`${rosterTitleOf(props.group)} · ${countText()}`}
              </Text>
            </View>
            <IconButton
              testID={`work-bot-menu-${bot().botId}`}
              icon="dots"
              label={t("work.bots.menuA11y", { name: bot().name })}
              onPress={() => setMenuOpen(true)}
              style={touchTargetStyle(isMobile())}
            />
          </View>
        )}
        items={[
          { id: "work-bot:detail", label: t("work.roster.openDetail"), icon: "bot", onSelect: props.onOpenDetail },
          {
            id: "work-bot:sandboxes",
            label: t("work.bots.sandboxes"),
            icon: "shield",
            disabled: !can("sandbox.read"),
            onSelect: () => openBotSandboxes(bot().botId, bot().name),
          },
        ]}
      />
      <If when={entryPhase() !== "collapsed"}>
        <View
          testID={`work-bot-group-${bot().botId}`}
          style={{
            flexDirection: "column",
            gap: space.xxs,
            paddingHorizontal: space.xs,
            paddingBottom: space.xs,
            borderBottomLeftRadius: radius.md,
            borderBottomRightRadius: radius.md,
            ...corners(),
            backgroundColor: color.selected,
          }}
        >
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.xs, borderTopWidth: 1, borderTopColor: color.border }}>
            <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>
              {t("work.roster.groupTitle", { name: bot().name })}
            </Text>
            <Text style={{ fontSize: typeScale.key, color: color.shellMaterialMuted, fontVariant: ["tabular-nums"] }}>{can("session.read") && !store.sessionsLoading() && store.sessionsError() === null ? rows().length : ""}</Text>
          </View>
          {entryPhase() === "permission" ? (
            <Text testID={`work-bot-group-permission-${bot().botId}`} style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, paddingVertical: space.xs }}>
              {t("work.roster.sessionsPermission")}
            </Text>
          ) : entryPhase() === "loading" ? (
            <View testID={`work-bot-group-loading-${bot().botId}`} style={{ flexDirection: "column", gap: space.xs, paddingVertical: space.sm }}>
              <Skeleton width={120} height={10} />
              <Skeleton width={180} height={10} />
            </View>
          ) : entryPhase() === "error" ? (
            <View testID={`work-bot-group-error-${bot().botId}`} style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.xs }}>
              <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.danger }}>{store.sessionsError() ?? ""}</Text>
              <Button testID={`work-bot-group-retry-${bot().botId}`} variant="ghost" size="sm" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={() => void store.refreshSessions()} />
            </View>
          ) : entryPhase() === "empty" ? (
            <View testID={`work-bot-group-empty-${bot().botId}`} style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.sm }}>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("work.roster.noSessions")}</Text>
              <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{t("work.roster.noSessionsHint")}</Text>
            </View>
          ) : (
            <Each of={shown()} key={(row) => row.sessionId}>
              {(row) => (
                <RosterSessionRow
                  row={row()}
                  activeId={props.activeId}
                  onSelect={() => props.onSelect(row().sessionId)}
                />
              )}
            </Each>
          )}
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap", paddingTop: space.xs, borderTopWidth: 1, borderTopColor: color.border }}>
            <Button
              testID={`work-bot-open-detail-${bot().botId}`}
              variant="ghost"
              size="sm"
              icon="bot"
              label={t("work.roster.detail")}
              accessibilityLabel={t("work.roster.openDetail")}
              onPress={props.onOpenDetail}
              style={touchStyle()}
            />
            <Button
              testID={`work-bot-new-session-${bot().botId}`}
              variant="ghost"
              size="sm"
              icon="plus"
              label={t("work.roster.newSession")}
              accessibilityLabel={t("work.roster.newSessionA11y", { name: bot().name })}
              disabled={!canDraft()}
              onPress={props.onNewSession}
              style={touchStyle()}
            />
            <Button
              testID={`work-bot-load-more-${bot().botId}`}
              variant="ghost"
              size="sm"
              icon="chevron-down"
              label={t("work.roster.loadMore")}
              accessibilityLabel={t("work.roster.loadMore")}
              disabled={!more()}
              onPress={() => loadMoreRoster(bot().botId)}
              style={touchStyle()}
            />
          </View>
        </View>
      </If>
    </View>
  );
}

export function WorkNavigation(props: { onSelect: (id: string) => void; activeId: string | null; wide: boolean }) {
  // An entry that means the employee roster (`/bots`, Work's chapter, a Bot
  // address) must show the roster even when Projects was the last mode.
  effect(() => {
    if (store.consumeWorkspaceRoster()) workNavigation.selectMode("bots");
  });
  let sessionOrder = "";
  effect(() => {
    const next = store.sessions().map((row) => `${row.sessionId}:${row.updatedAt ?? row.lastMessageAt ?? ""}`).join("|");
    if (sessionOrder && next !== sessionOrder) {
      const animation = sessionListAnimation(reduceMotion());
      if (animation) LayoutAnimation.configureNext(animation);
    }
    sessionOrder = next;
  });
  effect(() => {
    void workNavigation.ensureLoaded();
    // The tab owns its own reads: a deep link to `/` with a cold index must not
    // render an empty roster while the read is in flight, and the team level
    // needs its index beside the employee index (slice 1a, Owner 2026-12-26).
    if (store.auth() !== "ok") return;
    if (can("bot.read")) void botAccess.ensureBots();
    if (can("team_bot.read")) void botAccess.ensureTeams();
  });
  effect(() => {
    const text = searchText().trim();
    if (workNavigation.mode() !== "sessions" || !searchAvailable() || text.length < 2) {
      sessionQueryAccess.clear();
      return;
    }
    const timer = setTimeout(() => void sessionQueryAccess.search(text), 250);
    cleanup(() => clearTimeout(timer));
  });
  /** Best-effort warm-up for the live icons the work list draws. Rows stay
   * mounted and interactive: StoredIcon's per-row fallback is the honest state
   * while a ticket is in flight, and a resolved ticket lets that icon mount its
   * image on the next frame. The prefetch must never hide or remount the list
   * (a list skeleton swallowed a press on the approval fixture flow). */
  const iconFileIds = () => {
    const projectsMode = workNavigation.mode() === "projects";
    return storedIconFileIds(
      store.sessions(),
      projectsMode ? workNavigation.projects() : [],
      projectsMode ? workNavigation.projectDetails() : {},
    );
  };
  const ticketUnavailable = new Set<string>();
  effect(() => {
    const ids = iconFileIds().filter((fileId) => !ticketUnavailable.has(fileId) && storedIconNeedsTicket(fileId));
    if (ids.length === 0) return;
    void prefetchFileTickets(ids, (audience) => store.webTicket(audience)).then(() => {
      for (const fileId of ids) if (!cachedFileWebTicket(fileId)) ticketUnavailable.add(fileId);
    });
  });

  const allRows = () => sessionsNewestFirst(store.sessions());
  const normalRows = () => visibleWorkSessions(allRows());
  const sessionsRows = () => sessionsNewestFirst([...normalRows(), ...visibleSharedSessions(allRows())]);
  const search = () => searchText().trim().toLowerCase();
  const filterRows = (rows: SessionSummary[]) => !search() ? rows : rows.filter((row) => `${sessionTitle(row)} ${preview(row)} ${row.bot?.name ?? ""}`.toLowerCase().includes(search()));
  const filtered = () => filterRows(normalRows());
  const isLoading = () => workNavigation.loading() || store.sessionsLoading();
  // The roster reads the Bot index only: a session read that is pending (or
  // refused with session.read) must not turn the employee rows into skeletons.
  // The team index is part of the first level when `team_bot.read` holds, so a
  // pending team read waits a bounded grace window (below) instead of
  // rendering every Bot as unteamed and mislabeling the level.
  const teamsReadable = () => can("team_bot.read");
  const teamsFailed = () => botAccess.teamsError() !== null;
  const teamsPending = () => teamsReadable() && !teamsFailed() && !teamsSlow() && botAccess.teamsLoading() && botAccess.teams().length === 0;
  const teamsUsable = () => teamsReadable() && !teamsFailed() && !teamsSlow();
  const rosterLoading = () => (botAccess.botsLoading() && botAccess.bots().length === 0)
    || (teamsPending() && botAccess.bots().length > 0);
  const activeBots = () => botAccess.bots().filter((bot) => !bot.archived);
  const rosterSectionsOf = (): RosterSection[] => teamsPending() ? [] : rosterSections(
    botAccess.bots(),
    normalRows(),
    botAccess.teams(),
    {
      query: searchText(),
      teamsReadable: teamsUsable(),
      titleOf: (bot) => botAccess.roleOf(botAccess.profileOf(bot))?.name ?? "",
    },
  );
  const roster = () => rosterSectionsOf().flatMap((section) => section.groups);
  // A team index that never answers must not hold the roster in skeletons
  // forever: after a short grace window the roster falls back to the flat list
  // with the reason (the team read can still settle later and regroup).
  effect(() => {
    if (!(teamsReadable() && !teamsFailed() && botAccess.teamsLoading() && botAccess.teams().length === 0)) {
      teamsSlowFlag.set(false);
      return;
    }
    const timer = setTimeout(() => teamsSlowFlag.set(true), TEAMS_PENDING_GRACE_MS);
    cleanup(() => clearTimeout(timer));
  });
  const modeCount = (mode: WorkMode): number => {
    if (mode === "bots") return activeBots().length;
    if (mode === "projects") return workNavigation.projects().length;
    return normalRows().length;
  };
  const modeLabel = (mode: WorkMode): string => {
    const unknown =
      mode === "bots"
        ? botModeLoading() || botModeError() || botModePermission()
        : mode === "projects"
          ? !workNavigation.projectsResolved() || workNavigation.projectsError() !== null
          : isLoading() || store.sessionsError() !== null;
    if (unknown) {
      return mode === "bots"
        ? t("work.column.mode.bots")
        : mode === "projects"
          ? t("work.column.mode.projects")
          : t("work.column.mode.sessions");
    }
    return `${mode === "bots" ? t("work.column.mode.bots") : mode === "projects" ? t("work.column.mode.projects") : t("work.column.mode.sessions")} ${modeCount(mode)}`;
  };
  const botModeLoading = () => workNavigation.mode() === "bots" && rosterLoading() && roster().length === 0;
  // The roster only waits on the Bot index; a pending (or denied) session
  // projection must not hide the employee rows.
  const listLoading = () => (workNavigation.mode() === "bots" ? botModeLoading() : isLoading());
  const botModeError = () => workNavigation.mode() === "bots" && botAccess.botsError() !== null && botAccess.bots().length === 0;
  const botModePermission = () => workNavigation.mode() === "bots" && !can("bot.read");
  const botModeEmpty = () => workNavigation.mode() === "bots" && !botModePermission() && !botModeError() && !rosterLoading() && roster().length === 0;
  const pinnedRows = () => {
    const byId = new Map(allRows().map((row) => [row.sessionId, row]));
    return workNavigation.pins().pins.map((pin) => byId.get(pin.sessionId)).filter((row): row is SessionSummary => !!row)
      .filter((row) => workNavigation.mode() === "sessions" || row.sharedWithMe !== true);
  };
  const visiblePinned = () => filterRows(pinnedRows());
  const startCreate = (row?: SessionSummary) => {
    sourceSessionId.set(row?.sessionId ?? null);
    projectName.set("");
    projectDescription.set("");
    projectLogoText.set("");
    projectLogoFontSize.set("15");
    projectLogoPattern.set("none");
    projectLogoStart.set("");
    projectLogoEnd.set("");
    projectLogoAngle.set("135");
    projectLogoShape.set("rounded");
    memberIds.set(row?.bot?.id ? [row.bot.id] : []);
    createError.set(null);
    if (can("bot.read") && botAccess.bots().length === 0) void botAccess.loadBots();
    createOpen.set(true);
    projectCreateController.dispatch({ type: "open", sourceSessionId: row?.sessionId ?? null, sourceBotId: row?.bot?.id ?? null });
  };
  const retry = () => void Promise.all([workNavigation.refresh(), store.refreshSessions()]);
  const selectTab = (mode: WorkMode) => {
    if (mode !== workNavigation.mode()) workNavigation.selectedSessionId.set(null);
    modeController.dispatch({ type: "select", mode: mode as WorkModeState });
    workNavigation.selectMode(mode);
  };
  const projects = () => workNavigation.projects();
  const details = () => workNavigation.projectDetails();
  const sessionsForProjectBot = (project: WorkProject, botId: string) => {
    const ids = new Set(details()[project.projectId]?.sessionIds ?? []);
    return filtered().filter((row) => ids.has(row.sessionId) && row.bot?.id === botId);
  };
  const projectBotIds = (project: WorkProject): string[] => {
    const detail = details()[project.projectId];
    const ids = new Set(detail?.members.map((member) => member.botId) ?? []);
    for (const id of detail?.sessionIds ?? []) {
      const row = allRows().find((item) => item.sessionId === id);
      if (row?.bot?.id && row.sharedWithMe !== true) ids.add(row.bot.id);
    }
    return [...ids];
  };
  const projectLast = () => projectLatestSession(normalRows());
  const changeMember = async (project: WorkProject, botId: string, member: boolean) => {
    try {
      const applied = member
        ? await workNavigation.addProjectMember(project.projectId, botId)
        : await workNavigation.removeProjectMember(project.projectId, botId);
      if (!applied) return;
      store.flash({ tone: "success", text: member ? "已加入项目成员；现有会话未改变。" : "已移出项目成员；项目内会话仍保留。" });
    } catch (error) {
      store.flash({ tone: "danger", text: `项目成员更新失败：${error instanceof Error ? error.message : String(error)}` });
    }
  };

  // ---- machine projections (#717, Keel-Weight) ------------------------------
  // The WorkNavigationMachine derives the column's visible phase; mode tabs
  // sync into WorkModeMachine; the roster phase syncs into RosterMachine; the
  // New Project sheet's phase syncs into ProjectCreateMachine.
  const navigationPhase = () => workNavigationStateOf({
    allowed: workNavigation.mode() === "bots" ? can("bot.read") : workNavigation.mode() === "projects" ? can("project.read") : can("session.read"),
    unavailable: workNavigation.mode() === "projects" && !workNavigation.apiAvailable(),
    error: workNavigation.mode() === "bots" ? botModeError() : workNavigation.mode() === "projects" ? workNavigation.projectsError() !== null : store.sessionsError() !== null,
    loading: workNavigation.mode() === "bots" ? botModeLoading() : workNavigation.mode() === "projects" ? !workNavigation.projectsResolved() || workNavigation.loading() : isLoading(),
    count: workNavigation.mode() === "bots" ? roster().length : workNavigation.mode() === "projects" ? workNavigation.projects().length : normalRows().length,
  });
  const rosterPhase = () => rosterStateOf({
    canRead: can("bot.read"),
    error: botModeError(),
    loading: botModeLoading(),
    count: roster().length,
    teamsReadable: teamsReadable(),
    teamsFailed: teamsFailed(),
    teamsSlow: teamsSlow(),
  });
  const projectCreatePhase = () => projectCreateStateOf({
    open: createOpen(),
    submitting: creating(),
    error: createError() !== null,
    iconAvailable: iconImageSaveAvailable(),
  });
  effect(() => {
    untracked(() => modeController.dispatch({ type: "sync", mode: workNavigation.mode() as WorkModeState }));
  });
  effect(() => {
    untracked(() => workNavController.dispatch({ type: "facts", facts: {
      allowed: workNavigation.mode() === "bots" ? can("bot.read") : workNavigation.mode() === "projects" ? can("project.read") : can("session.read"),
      unavailable: workNavigation.mode() === "projects" && !workNavigation.apiAvailable(),
      error: workNavigation.mode() === "bots" ? botModeError() : workNavigation.mode() === "projects" ? workNavigation.projectsError() !== null : store.sessionsError() !== null,
      loading: workNavigation.mode() === "bots" ? botModeLoading() : workNavigation.mode() === "projects" ? !workNavigation.projectsResolved() || workNavigation.loading() : isLoading(),
      count: workNavigation.mode() === "bots" ? roster().length : workNavigation.mode() === "projects" ? workNavigation.projects().length : normalRows().length,
    } }));
  });
  effect(() => {
    untracked(() => rosterController.dispatch({ type: "facts", facts: {
      canRead: can("bot.read"),
      error: botModeError(),
      loading: botModeLoading(),
      count: roster().length,
      teamsReadable: teamsReadable(),
      teamsFailed: teamsFailed(),
      teamsSlow: teamsSlow(),
    } }));
  });
  effect(() => {
    untracked(() => projectCreateController.dispatch({ type: "facts", facts: {
      open: createOpen(),
      submitting: creating(),
      error: createError() !== null,
      iconAvailable: iconImageSaveAvailable(),
    } }));
  });

  return (
    <View testID="work-navigation" style={{ flexDirection: "column", flex: 1, minWidth: 0 }}>
      <View style={{ height: WORKSPACE_SHELL_HEADER_HEIGHT_PX, flexShrink: 0, flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: isMobile() ? workshop.mobileGutter : space.xl, borderBottomWidth: 1, borderColor: color.sidebarBorder }}>
        <Text style={{ flexShrink: 0, fontSize: typeScale.prose, fontWeight: weight.semibold, color: color.sidebarForeground, numberOfLines: 1 }}>
          {t("work.column.title")}
        </Text>
        <Text testID="work-roster-count" style={{ flexShrink: 0, fontSize: typeScale.xs, color: color.shellMaterialMuted, fontVariant: ["tabular-nums"] }}>
          {botModeLoading() || botModeError() || botModePermission() ? "" : activeBots().length}
        </Text>
        <View style={{ flex: 1, minWidth: 0 }} />
        {workNavigation.mode() === "bots" && !botModeLoading() && !botModeError() && !botModePermission() ? (
          <Text testID="work-roster-sort" style={{ flexShrink: 0, fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 1 }}>
            {t("work.roster.sortStable")}
          </Text>
        ) : null}
        {canCreateBotIdentity() && can("bot.read") && roster().length > 0 ? <Button testID="work-new-bot" variant="ghost" size="sm" icon="plus" label={t("work.roster.newEmployee")} accessibilityLabel={t("work.roster.newEmployee")} style={touchTargetStyle(isMobile())} onPress={() => openBotCreateDialog()} /> : null}
        {workNavigation.mode() === "projects" && can("project.manage") && workNavigation.apiAvailable() ? <Button testID="work-new-project" variant="ghost" size="sm" icon="layers" label={t("work.column.newProject")} accessibilityLabel={t("work.column.newProject")} style={touchTargetStyle(isMobile())} onPress={() => startCreate()} /> : null}
      </View>
      <View style={{ paddingHorizontal: isMobile() ? workshop.mobileGutter : space.md, paddingTop: space.md, paddingBottom: space.xs }}>
        <Tabs
          testID="work-mode-tabs"
          accessibilityLabel={t("work.column.modeTabsA11y")}
          value={workNavigation.mode()}
          onChange={(id) => selectTab(id as "bots" | "projects" | "sessions")}
          items={[
            { id: "bots", label: modeLabel("bots"), testID: "work-mode-bots" },
            { id: "projects", label: modeLabel("projects"), testID: "work-mode-projects" },
            { id: "sessions", label: modeLabel("sessions"), testID: "work-mode-sessions" },
          ]}
        />
      </View>
      <View style={{ paddingHorizontal: isMobile() ? workshop.mobileGutter : space.md, paddingBottom: space.sm }}>
        <Input
          testID="session-search"
          value={searchText()}
          onChange={searchText.set}
          placeholder={workNavigation.mode() === "bots" ? t("work.roster.searchPlaceholder") : t("work.column.searchPlaceholder")}
          accessibilityLabel={workNavigation.mode() === "bots" ? t("work.roster.searchA11y") : t("work.column.searchA11y")}
          icon="search"
          size="md"
          style={{ alignSelf: "stretch" }}
        />
      </View>
      <ScrollArea testID="work-navigation-scroll" accessibilityLabel={t("work.column.listA11y")} style={{ flex: 1, minHeight: 0 }}>
        {navigationPhase() === "loading" ? <View testID="work-navigation-loading" accessibilityLabel={t("work.column.loadingA11y")} style={{ paddingHorizontal: isMobile() ? workshop.mobileGutter : space.md, paddingVertical: space.md, flexDirection: "column", gap: space.md }}><View style={{ paddingHorizontal: space.xs, paddingVertical: space.xxs }}><Skeleton width={72} height={10} /></View><WorkRowSkeleton /><WorkRowSkeleton /><WorkRowSkeleton /></View> : null}
        {workNavigation.mode() === "sessions" && navigationPhase() === "error" ? (
          <Empty testID="work-load-error" accessibilityLabel={t("work.column.loadErrorTitle")} icon="alert" title={t("work.column.loadErrorTitle")} description={store.sessionsError() ?? ""} action={<Button variant="outline" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={retry} />} />
        ) : null}
        {navigationPhase() === "denied" && workNavigation.mode() === "sessions" ? (
          <Empty testID="work-permission" accessibilityLabel={t("work.column.permissionTitle")} icon="lock" title={t("work.column.permissionTitle")} description={t("work.column.permissionDescription")} children={<Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}>session.read</Text>} />
        ) : null}
        {navigationPhase() !== "loading" && (workNavigation.mode() !== "sessions" || (store.sessionsError() === null && can("session.read"))) ? (
          <View style={{ flexDirection: "column", gap: space.md, paddingHorizontal: isMobile() ? workshop.mobileGutter : space.md, paddingTop: space.xs, paddingBottom: space.xl }}>
            {store.sessionsError() !== null && can("session.read") ? (
              <StateNote testID="work-sessions-error" tone="danger" icon="alert" text={t("work.column.loadErrorTitle")}>
                <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{store.sessionsError() ?? ""}</Text>
                <Button testID="work-sessions-error-retry" variant="outline" size="sm" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={() => void store.refreshSessions()} />
              </StateNote>
            ) : null}
            {/* The Pin projection is a separate read from the session list; its
                failure must be visible instead of silently leaving the last
                order in force. The rows stay (a server write still re-orders
                them), but the reader is told the read failed. */}
            {workNavigation.pinsError() ? (
              <StateNote testID="work-pins-error" tone="warning" icon="alert" text={t("work.pins.error", { message: workNavigation.pinsError() ?? "" })}>
                <Button testID="work-pins-retry" variant="outline" size="sm" icon="refresh" label={t("work.pins.retry")} accessibilityLabel={t("work.pins.retryA11y")} onPress={() => void workNavigation.refreshPinsOnly()} />
              </StateNote>
            ) : null}
            {visiblePinned().length > 0 ? (
              <View testID="work-pinned" style={{ flexDirection: "column", gap: space.xs }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.xs }}>
                  <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.shellMaterialMuted }}>{t("work.column.pinned")}</Text>
                  <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{visiblePinned().length}</Text>
                </View>
                <Each of={visiblePinned()} key={(row) => `pin-${row.sessionId}`}>
                  {(row) => <SessionWorkRow row={row()} activeId={props.activeId} onSelect={() => props.onSelect(row().sessionId)} onCreateFromSession={() => startCreate(row())} showBot />}
                </Each>
              </View>
            ) : null}
            {workNavigation.mode() === "sessions" ? (
              <View testID="session-list" style={{ flexDirection: "column", gap: space.xs }}>
                {searchAvailable() && search().length >= 2 ? <MessageHits onSelect={props.onSelect} /> : null}
                {filterRows(sessionsRows().filter((row) => !workNavigation.isPinned(row.sessionId))).length === 0 && visiblePinned().length === 0 ? (
                  <Empty testID="work-sessions-empty" accessibilityLabel={search() ? t("work.column.emptySearchTitle") : t("work.column.emptyTitle")} icon="message" title={search() ? t("work.column.emptySearchTitle") : t("work.column.emptyTitle")} description={search() ? t("work.column.emptySearchDescription") : t("work.column.emptyDescription")} action={search() ? <Button variant="ghost" label={t("work.column.clearSearch")} onPress={() => searchText.set("")} /> : null} />
                ) : (
                  <Each of={filterRows(sessionsRows().filter((row) => !workNavigation.isPinned(row.sessionId)))} key={(row) => row.sessionId}>
                    {(row) => <SessionWorkRow row={row()} activeId={props.activeId} onSelect={() => props.onSelect(row().sessionId)} onCreateFromSession={() => startCreate(row())} showBot />}
                  </Each>
                )}
              </View>
            ) : null}
            {workNavigation.mode() === "bots" ? (
              <View testID="work-bots-list" style={{ flexDirection: "column", gap: space.xxs }}>
                {rosterPhase() === "denied" ? (
                  <Empty testID="work-roster-permission" accessibilityLabel={t("work.roster.permissionTitle")} icon="lock" title={t("work.roster.permissionTitle")} description={t("work.roster.permissionDescription")} />
                ) : null}
                {rosterPhase() === "error" ? (
                  <Empty testID="work-roster-error" accessibilityLabel={t("work.roster.errorTitle")} icon="alert" title={t("work.roster.errorTitle")} description={`${botAccess.botsError()?.message ?? ""}${botAccess.botsError()?.requestId ? ` · ${t("work.roster.errorRequest", { id: botAccess.botsError()?.requestId ?? "" })}` : ""}`} action={<><Button testID="work-roster-retry" variant="outline" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={() => void botAccess.loadBots()} /></>} />
                ) : null}
                {rosterPhase() === "empty" ? (
                  <Empty testID="work-roster-empty" accessibilityLabel={t("work.roster.emptyTitle")} icon="bot" title={search() ? t("work.column.emptySearchTitle") : t("work.roster.emptyTitle")} description={search() ? t("work.roster.emptySearchHint") : t("work.roster.emptyBody")} action={<>{!search() && canCreateBotIdentity() ? (
                        <Button testID="work-roster-empty-create" icon="plus" label={t("work.roster.newEmployee")} onPress={() => openBotCreateDialog()} />
                      ) : null}</>} />
                ) : null}
                {botAccess.botsError() !== null && roster().length > 0 ? (
                  <View
                    testID="work-roster-error-banner"
                    style={{ flexDirection: "row", alignItems: "center", gap: space.sm, padding: space.sm, borderRadius: radius.md, ...corners(), backgroundColor: color.card, borderWidth: 1, borderColor: color.danger }}
                  >
                    <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.danger, numberOfLines: 2 }}>
                      {`${botAccess.botsError()?.message ?? ""}${botAccess.botsError()?.requestId ? ` · ${t("work.roster.errorRequest", { id: botAccess.botsError()?.requestId ?? "" })}` : ""}`}
                    </Text>
                    <Button testID="work-roster-error-banner-retry" variant="ghost" size="sm" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={() => void botAccess.loadBots()} />
                  </View>
                ) : null}
                {!botModePermission() && !botModeError() && roster().length > 0 && !teamsUsable() ? (
                  <Text
                    testID={!teamsReadable() ? "work-roster-teams-permission" : teamsFailed() ? "work-roster-teams-error" : "work-roster-teams-slow"}
                    style={{ paddingHorizontal: space.xs, fontSize: typeScale.xs, color: color.shellMaterialMuted }}
                  >
                    {!teamsReadable() ? t("work.roster.teamsPermission") : teamsFailed() ? t("work.roster.teamsError") : t("work.roster.teamsSlow")}
                  </Text>
                ) : null}
                {/* The team index pages at 100 by default: a truncated list must
                    say so (a Bot of an unloaded team would silently look
                    unteamed) and offer the next page instead of inventing one. */}
                {!botModePermission() && !botModeError() && roster().length > 0 && teamsUsable() && botAccess.teamsHasMore() ? (
                  <View testID="work-roster-teams-more" style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.xs }}>
                    <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
                      {t("work.roster.teamsMoreHint")}
                    </Text>
                    <Button
                      testID="work-roster-load-more-teams"
                      variant="ghost"
                      size="sm"
                      icon="refresh"
                      label={t("work.roster.teamsMore")}
                      loading={botAccess.teamsLoading()}
                      disabled={botAccess.teamsLoading()}
                      onPress={() => void botAccess.loadMoreTeams()}
                      style={touchStyle()}
                    />
                  </View>
                ) : null}
                {!botModePermission() ? <Each of={rosterSectionsOf()} key={(section) => section.id}>
                  {(sectionRef) => {
                    const section = () => sectionRef();
                    const team = () => section().team;
                    const heading = () => section().kind === "team"
                      ? team()?.name ?? ""
                      : section().kind === "unassigned"
                        ? t("work.roster.unassigned")
                        : t("work.roster.flat");
                    return (
                      <View
                        testID={section().kind === "team" ? `work-team-${section().id}` : section().kind === "unassigned" ? "work-roster-unassigned" : "work-roster-flat"}
                        accessibilityLabel={t("work.roster.teamSectionA11y", { name: heading() })}
                        style={{ flexDirection: "column", gap: space.xxs, paddingBottom: space.xs }}
                      >
                        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingHorizontal: space.xs, paddingTop: space.sm }}>
                          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>
                            {heading()}
                          </Text>
                          <Badge variant="secondary" label={tCount("work.roster.teamCount", "work.roster.teamCountOne", section().groups.length)} />
                        </View>
                        <If when={section().kind === "team" && (team()?.mission ?? "") !== ""}>
                          <Text style={{ paddingHorizontal: space.xs, fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>
                            {team()?.mission ?? ""}
                          </Text>
                        </If>
                        <Each of={section().groups} key={(group) => group.bot.botId}>
                          {(group) => (
                            <RosterEntry
                              group={group()}
                              expanded={rosterExpanded() === group().bot.botId}
                              activeId={props.activeId}
                              onToggle={() => toggleRoster(group().bot.botId)}
                              onSelect={(sessionId) => props.onSelect(sessionId)}
                              onOpenDetail={() => { workDraft.close(); store.openBot(group().bot.botId); }}
                              onNewSession={() => openDraft(group().bot.botId, group().bot.archived)}
                            />
                          )}
                        </Each>
                      </View>
                    );
                  }}
                </Each> : null}
              </View>
            ) : null}
            {workNavigation.mode() === "projects" ? (
              <View testID="work-projects-list" style={{ flexDirection: "column", gap: space.sm }}>
                {!can("project.read") ? <Empty testID="projects-permission" accessibilityLabel={t("work.projects.permissionTitle")} icon="lock" title={t("work.projects.permissionTitle")} description={t("work.projects.permissionDescription")} /> : null}
                {can("project.read") && !workNavigation.apiAvailable() ? <Empty testID="projects-unavailable" accessibilityLabel={t("work.projects.unavailableTitle")} icon="layers" title={t("work.projects.unavailableTitle")} description={t("work.projects.unavailableDescription")} /> : null}
                {can("project.read") && workNavigation.apiAvailable() && workNavigation.projectsError() ? <Empty testID="projects-error" accessibilityLabel={t("work.projects.errorTitle")} icon="alert" title={t("work.projects.errorTitle")} description={workNavigation.projectsError() ?? ""} action={<Button testID="projects-retry" variant="outline" icon="refresh" label={t("work.projects.retry")} onPress={() => void workNavigation.refresh()} />} /> : null}
                {can("project.read") && workNavigation.apiAvailable() && !workNavigation.projectsError() && projects().length === 0 ? <Empty testID="projects-empty" accessibilityLabel={t("work.projects.emptyTitle")} icon="layers" title={t("work.projects.emptyTitle")} description={t("work.projects.emptyDescription")} action={can("project.manage") ? <Button icon="plus" label={t("work.column.newProject")} onPress={() => startCreate()} /> : null} /> : null}
                {can("project.read") && workNavigation.apiAvailable() && !workNavigation.projectsError() ? (
                  <Each of={projects()} key={(project) => project.projectId}>
                    {(projectRef) => {
                      const project = () => projectRef();
                      const botIds = () => projectBotIds(project());
                      const newest = () => projectLast().get(project().projectId);
                      const highlighted = () => workNavigation.selectedProjectId() === project().projectId;
                      const members = () => details()[project().projectId]?.members ?? [];
                      const projectKey = `project-row:${project().projectId}`;
                      const projectMenuFacts = () => rowInteractionFactOf(projectKey);
                      const projectMenuOpen = () => projectMenuFacts().menuOpen;
                      const setProjectMenuOpen = (open: boolean) => {
                        if (open) rowMenuOpen(projectKey);
                        else rowMenuClose(projectKey);
                      };
                      return (
                        <View testID={`work-project-${project().projectId}`} style={{ flexDirection: "column", gap: space.sm, paddingBottom: space.sm }}>
                          <ContextMenu
                            open={projectMenuOpen()}
                            onOpenChange={(open) => setProjectMenuOpen(open)}
                            accessibilityLabel={`项目操作 ${project().name}`}
                            trigger={(
                              <View style={{ flexDirection: "row", alignItems: "center", gap: space.xxs }}>
                                <Button
                                  testID={`work-project-toggle-${project().projectId}`}
                                  variant="ghost"
                                  accessibilityLabel={`展开项目 ${project().name}`}
                                  style={{ flex: 1, minHeight: rowHeight.sessionTall, flexDirection: "row", alignItems: "center", justifyContent: "flex-start", gap: space.md, paddingHorizontal: space.sm, backgroundColor: highlighted() ? color.selected : undefined }}
                                  onPress={() => workNavigation.toggleProject(project().projectId)}
                                >
                                  <ProjectLogo name={project().name} logo={project().logo} />
                                  <View style={{ flex: 1, minWidth: 0, flexDirection: "column", alignItems: "flex-start", gap: space.xxs }}>
                                    <Text style={{ fontSize: typeScale.base, fontWeight: weight.semibold, color: color.foreground }}>{project().name}</Text>
                                    <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, numberOfLines: 1, textOverflow: "ellipsis" }}>{newest() ? `${botTitle(newest()!)} · ${preview(newest()!)}` : project().description || "还没有会话"}</Text>
                                  </View>
                                  <Badge variant="secondary" label={`${botIds().length} Bot`} />
                                </Button>
                                <IconButton testID={`work-project-menu-${project().projectId}`} icon="dots" label={`项目操作 ${project().name}`} onPress={() => setProjectMenuOpen(true)} style={touchTargetStyle(isMobile())} />
                              </View>
                            )}
                            items={[
                              {
                                id: "project:toggle",
                                label: workNavigation.expandedProjects().includes(project().projectId) ? "收起项目" : "展开项目",
                                icon: "layers",
                                onSelect: () => workNavigation.toggleProject(project().projectId),
                              },
                              {
                                id: "project:sandboxes",
                                label: "Sandbox 授权…",
                                icon: "shield",
                                disabled: !can("project.read"),
                                onSelect: () => workSandboxProjectId.set(project().projectId),
                              },
                            ]}
                          />
                          {workNavigation.expandedProjects().includes(project().projectId) ? (
                            <View testID={`work-project-expanded-${project().projectId}`} style={{ flexDirection: "column", gap: space.md }}>
                              {can("project.manage") && botAccess.bots().some((bot) => !bot.archived && !botIds().includes(bot.botId)) ? (
                                <ContextMenu
                                  testID={`project-add-member-menu-${project().projectId}`}
                                  accessibilityLabel={`添加 Bot 到项目 ${project().name}`}
                                  trigger={<Button testID={`project-add-member-${project().projectId}`} variant="ghost" size="sm" icon="plus" label="添加成员 Bot" style={{ alignSelf: "flex-start", marginLeft: space.lg }} />}
                                  items={botAccess
                                    .bots()
                                    .filter((bot) => !bot.archived && !botIds().includes(bot.botId))
                                    .map((bot) => ({
                                      id: `project-bot:add:${bot.botId}`,
                                      label: bot.name,
                                      icon: "plus" as const,
                                      onSelect: () => void changeMember(project(), bot.botId, true),
                                    }))}
                                />
                              ) : null}
                              <Each of={botIds()} key={(botId) => botId}>
                                {(botIdRef) => {
                                  const botId = () => botIdRef();
                                  const member = () => members().find((item) => item.botId === botId());
                                  return <ProjectBotGroup project={project()} botId={botId()} botSummary={member()?.bot} sessions={sessionsForProjectBot(project(), botId())} member={!!member()} activeId={props.activeId} onSelect={(id) => props.onSelect(id)} onCreateFromSession={(row) => startCreate(row)} onMemberChange={(next) => void changeMember(project(), botId(), next)} />;
                                }}
                              </Each>
                              {botIds().length === 0 ? <Text style={{ paddingLeft: space.xl, fontSize: typeScale.sm, color: color.shellMaterialMuted }}>项目还没有成员或会话。</Text> : null}
                              <ProjectBoardSection project={project()} botIds={botIds()} />
                            </View>
                          ) : null}
                        </View>
                      );
                    }}
                  </Each>
                ) : null}
              </View>
            ) : null}
          </View>
        ) : null}
      </ScrollArea>
      <PluginSidebarSlot />
      <ProjectCreateSheet />
      <SandboxGrantSheets />
      <Sheet
        open={projectSandboxTarget() !== null}
        side={isMobile() ? "bottom" : "right"}
        fullscreen={isMobile()}
        title={projectSandboxTarget()?.name ?? t("sandbox.project.sheetTitle")}
        description={t("sandbox.project.sheetDescription")}
        onOpenChange={(open) => {
          if (!open) workSandboxProjectId.set(null);
        }}
        testID="project-sandboxes-sheet"
      >
        <If when={projectSandboxTarget() !== null}>
          <ProjectSandboxesSection projectId={projectSandboxTarget()?.projectId ?? ""} />
        </If>
      </Sheet>
    </View>
  );
}
