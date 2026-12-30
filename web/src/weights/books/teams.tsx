// The 03 团队 chapter — change keel-bot-identity-access, A4.4b.
//
// A TeamBot is a mission plus a roster of Bot references. It owns no session and
// grants no permission: every seat runs with its own account's scope. The page
// makes that sentence permanent, shows each seat's invocability, and puts the
// one start entry behind the three preflight checks.
//
// The run list is honest about its boundary: the server has no team-run list
// route yet, so only the starts this browser saw are listed. A start receipt is
// a real session id; history beyond it is named as a gap, never filled with a
// sample row.
import { effect, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { tCount } from "../../ui/locale";
import {
  AlertDialog,
  Badge,
  Button,
  Checkbox,
  Combobox,
  Dialog,
  DropdownMenu,
  type MenuAction,
  Field,
  Input,
  ScrollArea,
  Segmented,
  Select,
  Sheet,
  Table,
  TableBodyRow,
  TableHeaderRow,
  Td,
  Textarea,
  Th,
  color,
  font,
  lineHeight,
  radius,
  rowHeight,
  space,
  typeScale,
  weight,
  bandHeight,
  column,
  corners,
  overlayHeight,
  overlay,
  Tooltip,
} from "../../ui/kit";
import { pageSurface } from "./page-surface";
import { Icon } from "../../ui/icons";
import { store } from "../../data/store";
import { can } from "../../data/permissions";
import { botAccess, type PreflightRow, type StartedRun } from "../../data/bots";
import { canShareResource, openTeamBotShare, sharedBadgeOf } from "../../data/shares";
import { capabilityLabel } from "../../data/permission-catalog";
import type { BotView, RosterEntry, TeamBotView } from "../../data/identity";
import { identityAccess } from "../../data/identity-access";
import {
  BandHead,
  BookAvatar,
  FactLine,
  Kicker,
  ObjectSpine,
  PageEmpty,
  PageError,
  PageLoading,
  PagePermission,
  PageUnavailable,
  PaperBody,
  PressRow,
  SheetHead,
  StateNote,
  copyText,
  formatWhen,
  isMobile,
  isNarrow,
  touchStyle, BOOK_PAPER_MAX_WIDTH_PX,
} from "./common";
import { BackToIndex } from "./shell";
import { BotMark } from "./bot-mark";
import { teamsStateOf } from "./teams.machine";
import { machine as teamSectionMachine } from "./teams-section.machine";
import { createCell, createSelection, createSheet } from "./runtime";

// ---- labels ---------------------------------------------------------------

const MODEL_KIND_KEY: Record<string, string> = {
  text: "identity.modelKind.text",
  image: "identity.modelKind.image",
  decision: "identity.modelKind.decision",
  realtime: "identity.modelKind.realtime",
};

const modelKindLabel = (kind: string | undefined): string => {
  if (!kind) return t("identity.modelKind.unset");
  const key = MODEL_KIND_KEY[kind];
  return key ? t(key as Parameters<typeof t>[0]) : kind;
};

const captainSeat = (roster: RosterEntry[]): RosterEntry | undefined => roster.find((seat) => seat.role === "captain");

/** The one track list both the loaded Teams table and its loading skeleton
 * use; the skeleton renders a real <Table columns={TEAMS_COLUMNS}>. */
export const TEAMS_COLUMNS = "minmax(0, 1fr) 130px minmax(0, 1.6fr) 64px 140px";

const accountLabelOf = (bot: BotView | undefined): string =>
  bot ? botAccess.accountNameOf(bot.accountId) || t("identity.bots.accountNameUnread") : t("teams.accountNotVisible");

const invocationOf = (bot: BotView | undefined): { label: string; variant: "success" | "destructive" | "secondary"; invokable: boolean } => {
  if (!bot) return { label: t("teams.invocation.denied"), variant: "destructive", invokable: false };
  if (bot.archived) return { label: t("identity.bots.status.archived"), variant: "secondary", invokable: false };
  if (!can("bot.invoke")) return { label: t("teams.invocation.denied"), variant: "destructive", invokable: false };
  return { label: t("teams.invocation.allowed"), variant: "success", invokable: true };
};

// ---- the page state -------------------------------------------------------

export type TeamSection = "mission" | "roster" | "runs" | "records";

const TEAM_SECTIONS: Array<{ id: TeamSection; num: string; labelKey: string }> = [
  { id: "mission", num: "01", labelKey: "teams.section.mission" },
  { id: "roster", num: "02", labelKey: "teams.section.roster" },
  { id: "runs", num: "03", labelKey: "teams.section.runs" },
  { id: "records", num: "04", labelKey: "teams.section.records" },
];

const teamSection = createSelection(teamSectionMachine);
const teamLedgerOpen = createSheet();
const teamConfirmHigh = createCell<Record<string, boolean>>({});
const teamArchiveOpen = createSheet();
const teamStartOpen = createSheet();
const teamAddMemberOpen = createSheet();
const teamMemberQuery = createCell("");
const teamCaptainOpen = createSheet();
const teamCaptainChoice = createCell("");
const teamCreateOpen = createSheet();
const teamCreateName = createCell("");
const teamCreateMission = createCell("");
const teamCreateCaptain = createCell("");
/** Overlays that report the shared error in their own body; the page note
 * yields so one failure never renders twice. The archive confirmation is a
 * bare AlertDialog that stays open on failure, so the page note stays too. */
const teamActionErrorSurfaceOpen = () => teamCreateOpen();
const teamSaveErrorSurfaceOpen = () => teamLedgerOpen();
const lastTeamId = createCell<string | null>(null);

const sectionLabel = (section: TeamSection): string => {
  const item = TEAM_SECTIONS.find((entry) => entry.id === section);
  return item ? t(item.labelKey as Parameters<typeof t>[0]) : t("teams.section.roster");
};
const sectionNum = (section: TeamSection): string => TEAM_SECTIONS.find((item) => item.id === section)?.num ?? "02";

/** The run page's spine sections point back at the team page; this setter lets
 * it land on the section the reader asked for instead of a default tab. */
export const showTeamSection = (section: TeamSection): void => {
  teamSection.set(section);
};

/** Drop the reader's transient team UI when the session changes. */
export function resetTeamsUi(): void {
  teamSection.set("roster");
  teamLedgerOpen.set(false);
  teamConfirmHigh.set({});
  teamArchiveOpen.set(false);
  teamStartOpen.set(false);
  teamAddMemberOpen.set(false);
  teamMemberQuery.set("");
  teamCaptainOpen.set(false);
  teamCaptainChoice.set("");
  teamCreateOpen.set(false);
  teamCreateName.set("");
  teamCreateMission.set("");
  teamCreateCaptain.set("");
  lastTeamId.set(null);
}

// ---- the chapter ----------------------------------------------------------

export function TeamsChapter() {
  const objectId = () => store.routeObjectId();
  return (
    <View testID="teams-chapter" style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
      <If when={objectId() !== null} else={<TeamsIndex />}>
        <TeamPage teamId={objectId() ?? ""} />
      </If>
      <TeamDialogs />
    </View>
  );
}

// ---- the index ------------------------------------------------------------

export function TeamsIndex() {
  const visible = () => botAccess.visibleTeams();
  const loading = () => botAccess.teamsLoading() && botAccess.teams().length === 0;
  const failed = () => botAccess.teamsError() !== null;
  const error = () => botAccess.teamsError();
  // The index face is derived by the pure TeamsPageMachine (#717).
  const indexState = () =>
    teamsStateOf({
      allowed: true,
      loading: loading(),
      error: error()?.status === 403 ? "forbidden" : failed() ? "other" : "none",
      total: botAccess.teams().length,
      visible: visible().length,
    });
  const active = () => botAccess.teams().filter((team) => !team.archived).length;
  const todo = () => botAccess.todoItems().length;
  const emptyList = () => !loading() && !failed() && botAccess.teams().length === 0;
  // A failed or still-loading first read has no count: showing “0 teams” there
  // states a fact the client does not have.
  const countsKnown = () => !(botAccess.teams().length === 0 && (loading() || failed()));
  return (
    <ScrollArea testID="teams-index" accessibilityLabel={t("teams.indexLabel")} style={{ flex: 1, minHeight: 0 }}>
      <PaperBody testID="teams-paper">
        <SheetHead
          testID="teams-head"
          kicker={{ icon: "users", text: t("teams.kicker") }}
          title={t("teams.title")}
          badges={
            <>
              <If when={countsKnown()}>
                <Badge variant="secondary" label={tCount("teams.count", "teams.countOne", botAccess.teams().length)} />
                <Badge variant="secondary" label={tCount("teams.pendingCount", "teams.pendingCountOne", active())} />
              </If>
              <If when={countsKnown() && todo() > 0}>
                <Badge variant="warning" icon="alert" label={tCount("teams.todoCount", "teams.todoCountOne", todo())} />
              </If>
            </>
          }
          description={t("teams.description")}
          actions={
            // The empty state carries the one create action; the header's
            // duplicate is only for a list that has rows to act on.
            <If when={!emptyList() && can("team_bot.manage")}>
              <Button
                testID="teams-create"
                size="field"
                icon="plus"
                label={t("teams.create")}
                accessibilityLabel={t("teams.create")}
                onPress={() => {
                  teamCreateName.set("");
                  teamCreateMission.set("");
                  teamCreateCaptain.set("");
                  teamCreateOpen.set(true);
                }}
                style={touchStyle()}
              />
            </If>
          }
        />
        <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap", alignItems: "center" }}>
          <Input
            testID="teams-search"
            value={botAccess.teamsQuery()}
            onChange={(value) => botAccess.teamsQuery.set(value)}
            placeholder={t("teams.searchPlaceholder")}
            accessibilityLabel={t("teams.searchLabel")}
            size="field"
            style={{ width: isMobile() ? "100%" : column.index }}
          />
          <Select
            testID="teams-status-filter"
            size="field"
            items={[
              { value: "all", title: t("teams.filter.all") },
              { value: "active", title: t("teams.filter.active") },
              { value: "archived", title: t("identity.bots.status.archived") },
            ]}
            value={botAccess.teamsStatus()}
            onChange={(value) => botAccess.teamsStatus.set((value ?? "all") as "all" | "active" | "archived")}
            accessibilityLabel={t("teams.filter.statusLabel")}
            style={{ width: isMobile() ? "100%" : column.scopeWide }}
          />
        </View>

        <If when={indexState() === "loading"}>
          <PageLoading rows={6} columns={TEAMS_COLUMNS} cells={5} aligns={["start", "start", "start", "end", "start"]} cardLines={[2, 1, 2, 1]} testID="teams-index-loading" />
        </If>
        <If when={indexState() === "error" || indexState() === "permission"}>
          <If when={indexState() === "permission"} else={<PageError
            title={t("teams.error.title")}
            message={error()?.unavailable ? t("teams.error.unavailable") : (error()?.status ?? 0) >= 500 ? t("common.serviceUnavailable") : error()?.message ?? ""}
            requestId={error()?.requestId}
            onRetry={() => void botAccess.loadTeams()}
            retrying={botAccess.teamsLoading()}
            testID="teams-index-error"
          />}>
            <PagePermission
              capability={capabilityLabel(error()?.requiredKey ?? "team_bot.read")}
              capabilityKey={error()?.requiredKey ?? "team_bot.read"}
            />
          </If>
        </If>
        <If when={indexState() === "empty"}>
          <PageEmpty
            testID="teams-index-empty"
            icon="users"
            title={t("teams.empty.title")}
            description={t("teams.empty.body")}
            primaryLabel={can("team_bot.manage") ? t("teams.create") : undefined}
            primaryTestID="teams-empty-create"
            onPrimary={() => {
              teamCreateName.set("");
              teamCreateMission.set("");
              teamCreateCaptain.set("");
              teamCreateOpen.set(true);
            }}
            secondaryLabel={t("teams.empty.secondary")}
            onSecondary={() => store.openRoster()}
          />
        </If>
        <If when={indexState() === "nomatch"}>
          <PageEmpty
            icon="search"
            title={t("teams.noMatch.title")}
            description={t("teams.noMatch.body")}
            primaryLabel={t("teams.noMatch.clear")}
            onPrimary={() => {
              botAccess.teamsQuery.set("");
              botAccess.teamsStatus.set("all");
            }}
          />
        </If>
        <If when={indexState() === "success"}>
          <If when={isNarrow()} else={<TeamsTable rows={visible()} />}>
            <TeamsCards rows={visible()} />
          </If>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingTop: space.xs }}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
              {t("teams.shown", { visible: visible().length, total: botAccess.teams().length })}
            </Text>
            <If when={botAccess.teamsHasMore()}>
              <Button
                testID="teams-load-more"
                variant="ghost"
                size="sm"
                label={t("teams.loadMore")}
                accessibilityLabel={t("teams.loadMoreLabel")}
                loading={botAccess.teamsLoading()}
                onPress={() => void botAccess.loadMoreTeams()}
                style={touchStyle()}
              />
            </If>
          </View>
        </If>
      </PaperBody>
    </ScrollArea>
  );
}

function teamStatus(team: TeamBotView): { label: string; variant: "success" | "warning" | "secondary" | "outline" } {
  if (team.archived) return { label: t("identity.bots.status.archived"), variant: "secondary" };
  if (botAccess.botsLoading() && botAccess.bots().length === 0) return { label: t("teams.status.loading"), variant: "outline" };
  if (botAccess.botsError() !== null) return { label: t("teams.status.unknown"), variant: "outline" };
  const seat = captainSeat(team.roster);
  if (!seat || !team.mission.trim()) return { label: t("teams.status.draft"), variant: "outline" };
  const problems = team.roster.filter((entry) => {
    const bot = botAccess.bots().find((candidate) => candidate.botId === entry.botId);
    return !bot || bot.archived || !can("bot.invoke");
  });
  if (problems.length > 0) return { label: t("teams.status.needsAttention"), variant: "warning" };
  return { label: t("teams.status.ready"), variant: "success" };
}

function teamStatusLabel(team: TeamBotView): string {
  return teamStatus(team).label;
}

function teamStatusBadge(team: TeamBotView) {
  const status = teamStatus(team);
  return <Badge variant={status.variant} label={status.label} style={{ alignSelf: "flex-start" }} />;
}

function latestRun(teamId: string): StartedRun | undefined {
  return botAccess.recentRunOf(teamId);
}

function TeamsTable(props: { rows: TeamBotView[] }) {
  return (
    <Table testID="teams-table" bare columns={TEAMS_COLUMNS} accessibilityLabel={t("teams.listLabel")}>
      <TableHeaderRow testID="teams-table-head">
        <Th><View testID="teams-head-cell-0" style={{ width: "100%", }}><Text testID="teams-head-col-0" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.title")}</Text></View></Th>
        <Th><View testID="teams-head-cell-1" style={{ width: "100%", }}><Text testID="teams-head-col-1" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.column.captain")}</Text></View></Th>
        <Th><View testID="teams-head-cell-2" style={{ width: "100%", }}><Text testID="teams-head-col-2" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.section.mission")}</Text></View></Th>
        <Th align="end"><View testID="teams-head-cell-3" style={{ width: "100%", alignItems: "flex-end", }}><Text testID="teams-head-col-3" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.section.roster")}</Text></View></Th>
        <Th><View testID="teams-head-cell-4" style={{ width: "100%", }}><Text testID="teams-head-col-4" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.column.status")}</Text></View></Th>
      </TableHeaderRow>
      <Each of={props.rows} key={(team) => team.teamBotId}>
        {(team) => (
          <TableBodyRow testID={`team-row-${team().teamBotId}`}>
            <Td>
              <PressRow
                accessibilityLabel={t("teams.openA11y", { name: team().name })}
                onPress={() => store.openTeam(team().teamBotId)}
                style={{ borderBottomWidth: 0, marginHorizontal: -space.lg, paddingHorizontal: space.lg, ...touchStyle() }}
              >
                <BookAvatar name={team().name} />
                <View style={{ flexDirection: "column", minWidth: 0 }}>
                  <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                    {team().name}
                  </Text>
                </View>
              </PressRow>
            </Td>
            <Td>
              <Text style={{ fontSize: typeScale.sm, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                {botAccess.botNameOf(captainSeat(team().roster)?.botId ?? "") || t("teams.captain.unset")}
              </Text>
            </Td>
            <Td>
              <View
                testID={`team-mission-cell-${team().teamBotId}`}
                accessibilityLabel={team().mission}
                style={{ minWidth: 0 }}
              >
                <Tooltip content={team().mission}>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2, textOverflow: "ellipsis" }}>
                    {team().mission}
                  </Text>
                </Tooltip>
              </View>
            </Td>
            <Td align="end">
              <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{team().roster.length}</Text>
            </Td>
            <Td>{teamStatusBadge(team())}</Td>
          </TableBodyRow>
        )}
      </Each>
    </Table>
  );
}

function TeamsCards(props: { rows: TeamBotView[] }) {
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <Each of={props.rows} key={(team) => team.teamBotId}>
        {(team) => (
          <PressRow
            testID={`team-card-${team().teamBotId}`}
            accessibilityLabel={t("teams.openA11y", { name: team().name })}
            onPress={() => store.openTeam(team().teamBotId)}
            style={{
              flexDirection: "column",
              alignItems: "stretch",
              gap: space.xs,
              padding: space.md,
              borderRadius: radius.md, ...corners(),
              borderWidth: 1,
              borderColor: color.border,
              borderBottomWidth: 1,
              minHeight: rowHeight.tall,
            }}
          >
            <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
              <BookAvatar name={team().name} />
              <View style={{ flex: 1, minWidth: 0 }}>
                <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                  {team().name}
                </Text>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                  {tCount("teams.captainLine", "teams.captainLineOne", team().roster.length, { captain: botAccess.botNameOf(captainSeat(team().roster)?.botId ?? "") || t("teams.captain.unsetShort") })}
                </Text>
              </View>
              {teamStatusBadge(team())}
            </View>
            <View
              testID={`team-mission-card-${team().teamBotId}`}
              accessibilityLabel={team().mission}
            >
              <Tooltip content={team().mission}>
                <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2, textOverflow: "ellipsis" }}>
                  {team().mission}
                </Text>
              </Tooltip>
            </View>
          </PressRow>
        )}
      </Each>
    </View>
  );
}

// ---- the page -------------------------------------------------------------

export function TeamPage(props: { teamId: string }) {
  const id = () => props.teamId;
  effect(() => {
    const teamId = id();
    if (lastTeamId() !== teamId) {
      lastTeamId.set(teamId);
      teamSection.set("roster");
      teamConfirmHigh.set({});
    }
    if (botAccess.teamDetailId() !== teamId || botAccess.teamDetail() === null) void botAccess.loadTeam(teamId);
  });
  const team = () => botAccess.teamDetail();
  const loading = () => botAccess.teamDetailLoading() && team() === null;
  const failed = () => botAccess.teamDetailError() !== null;
  const error = () => botAccess.teamDetailError();
  const name = () => team()?.name ?? botAccess.teams().find((row) => row.teamBotId === id())?.name ?? t("teams.title");
  const dirty = () => botAccess.teamChanges().length > 0;
  const canManage = () => can("team_bot.manage", { archived: team()?.archived === true });
  const captain = () => captainSeat(team()?.roster ?? []);
  const captainBot = () => botAccess.bots().find((bot) => bot.botId === captain()?.botId);
  return (
    <View testID="team-page" style={{ flex: 1, minHeight: 0, flexDirection: "row" }}>
      <If when={!isNarrow()}>
        <ObjectSpine
          testID="team-spine"
          testIDPrefix="team-section"
          kicker={{ icon: "users", text: t("teams.page.kicker") }}
          title={name()}
          subtitle={team() ? tCount("teams.captainLine", "teams.captainLineOne", team()!.roster.length, { captain: captainBot()?.name ?? t("teams.captain.unset") }) : ""}
          description={team()?.mission || undefined}
          facts={
            team()
              ? [
                  { label: t("teams.column.captain"), value: captainBot()?.name ?? t("teams.captain.unset") },
                  { label: t("teams.section.roster"), value: tCount("teams.memberCount", "teams.memberCountOne", team()!.roster.length) },
                  { label: t("teams.fact.lastRun"), value: latestRun(team()!.teamBotId) ? formatWhen(latestRun(team()!.teamBotId)?.startedAt) : t("teams.value.unrecorded") },
                  { label: t("teams.fact.shared"), value: sharedBadgeOf(team()!.sharedCount) ?? t("teams.value.unshared") },
                  { label: t("teams.column.status"), value: team()!.archived ? t("identity.bots.status.archived") : teamStatusLabel(team()!) },
                ]
              : []
          }
          items={TEAM_SECTIONS.map((item) => ({
            id: item.id,
            num: item.num,
            label: t(item.labelKey as Parameters<typeof t>[0]),
            count: item.id === "roster" ? String(team()?.roster.length ?? 0) : undefined,
          }))}
          section={teamSection()}
          onSection={(next) => {
            teamSection.set(next as TeamSection);
            if (next === "runs") botAccess.loadTeams();
          }}
          actions={
            <>
              <Button
                variant="outline"
                size="sm"
                icon={dirty() ? "check" : "play"}
                label={dirty() ? t("teams.action.register") : t("teams.action.preflight")}
                accessibilityLabel={dirty() ? t("teams.action.register") : t("teams.action.preflight")}
                onPress={() => {
                  if (dirty()) {
                    teamConfirmHigh.set({});
                    teamLedgerOpen.set(true);
                  } else {
                    teamSection.set("roster");
                  }
                }}
                style={{ width: "100%" }}
              />
              <DropdownMenu
                testID="team-more"
                accessibilityLabel={t("teams.action.moreLabel")}
                align="start"
                trigger={<Button variant="ghost" size="sm" icon="dots" label={t("teams.action.more")} accessibilityLabel={t("teams.action.moreLabel")} style={{ width: "100%" }} />}
                items={[
                  { id: "team:share", label: t("teams.action.share"), icon: "users", disabled: !canShareResource("team_bot", team()?.ownerAccountId), onSelect: () => openTeamBotShare(id(), name()) },
                  {
                    id: "team:archive",
                    label: t("teams.action.archive"),
                    icon: "trash",
                    destructive: true,
                    disabled: !canManage() || team()?.archived === true,
                    onSelect: () => teamArchiveOpen.set(true),
                  },
                  {
                    id: "team:copy",
                    label: t("teams.action.copy"),
                    icon: "copy",
                    separatorBefore: true,
                    disabled: true,
                    onSelect: () => {
                      /* copying is a next-version action; disabled with the label */
                    },
                  },
                ]}
              />
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
                {dirty() ? t("teams.dirtyNote") : t("teams.registerNote")}
              </Text>
            </>
          }
        />
      </If>
      <View style={{ flex: 1, minWidth: 0, minHeight: 0, flexDirection: "column" }}>
        <ScrollArea testID="team-page-scroll" accessibilityLabel={t("teams.pageLabel", { name: name() })} style={{ flex: 1, minHeight: 0 }}>
          <View
            style={{
              width: "100%",
              maxWidth: BOOK_PAPER_MAX_WIDTH_PX,
              alignSelf: "center",
              paddingHorizontal: isMobile() ? space.lg : space["2xl"],
              paddingTop: space.lg,
              paddingBottom: space.lg,
              flexDirection: "column",
              gap: space.lg,
            }}
          >
            <If when={isNarrow()}>
              <BackToIndex label={t("teams.title")} onPress={() => store.closeTeam()} />
              <TeamSummary />
            </If>
            <If when={loading()}>
              <PageLoading rows={6} shape="cards" cardLines={2} testID="team-loading" />
            </If>
            <If when={failed() && !loading()}>
              <If when={error()?.status === 403} else={<PageError
                title={t("teams.detail.error")}
                message={(error()?.status ?? 0) >= 500 ? t("common.serviceUnavailable") : error()?.message ?? ""}
                requestId={error()?.requestId}
                onRetry={() => void botAccess.loadTeam(id())}
                retrying={botAccess.teamDetailLoading()}
                testID="team-error"
              />}>
                <PagePermission
                  capability={capabilityLabel(error()?.requiredKey ?? "team_bot.read")}
                  capabilityKey={error()?.requiredKey ?? "team_bot.read"}
                />
              </If>
            </If>
            <If when={team() !== null && !failed()}>
              <If when={botAccess.teamNotice() !== null}>
                <StateNote tone="success" icon="check" text={botAccess.teamNotice() ?? ""} testID="team-notice" />
              </If>
              <If when={botAccess.teamStale()}>
                <View testID="team-stale" style={{ flexDirection: "column", gap: space.sm }}>
                  <StateNote tone="warning" icon="alert" text={t("teams.stale")} />
                  <View style={{ flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
                    <Button
                      variant="outline"
                      label={t("teams.stale.apply")}
                      accessibilityLabel={t("teams.stale.applyA11y")}
                      onPress={() => void botAccess.applyStaleTeam()}
                      style={touchStyle()}
                    />
                    <Button
                      variant="ghost"
                      label={t("teams.stale.keep")}
                      accessibilityLabel={t("teams.stale.keep")}
                      onPress={() => botAccess.keepStaleTeamDraft()}
                      style={touchStyle()}
                    />
                  </View>
                </View>
              </If>
              <If when={botAccess.teamActionError() !== null && !teamActionErrorSurfaceOpen()}>
                <StateNote tone="danger" icon="alert" text={botAccess.teamActionError() ?? ""} testID="team-action-error" />
              </If>
              <If when={botAccess.teamSaveError() !== null && !teamSaveErrorSurfaceOpen()}>
                <StateNote tone="danger" icon="alert" text={botAccess.teamSaveError() ?? ""} testID="team-save-error" />
              </If>
              <If when={team()?.archived === true}>
                <StateNote tone="warning" icon="lock" text={t("teams.archivedNote")} />
              </If>
              <BandHead
                testID="team-band-head"
                num={`03 / ${sectionNum(teamSection())}`}
                title={sectionLabel(teamSection())}
                right={
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
                    {teamSection() === "roster" ? tCount("teams.memberCount", "teams.memberCountOne", team()?.roster.length ?? 0) : ""}
                  </Text>
                }
              />
              <If when={teamSection() === "mission"}><TeamMissionSection /></If>
              <If when={teamSection() === "roster"}><TeamRosterSection /></If>
              <If when={teamSection() === "runs"}><TeamRunsSection /></If>
              <If when={teamSection() === "records"}><TeamRecordsSection /></If>
            </If>
          </View>
        </ScrollArea>
        <If when={!isMobile() && team() !== null && !failed() && botAccess.teamChanges().length > 0}>
          <View style={{ width: "100%", maxWidth: BOOK_PAPER_MAX_WIDTH_PX, alignSelf: "center", paddingHorizontal: space["2xl"] }}>
            <TeamSignoff />
          </View>
        </If>
        <If when={isMobile() && team() !== null && !failed()}>
          <TeamMobileBar canManage={canManage()} />
        </If>
      </View>
    </View>
  );
}

function TeamSummary() {
  const team = () => botAccess.teamDetail();
  const captain = () => botAccess.bots().find((bot) => bot.botId === captainSeat(team()?.roster ?? [])?.botId);
  const dirty = () => botAccess.teamChanges().length;
  const status = () => (team() ? teamStatus(team()!) : { label: "—", variant: "outline" as const });
  return (
    <View style={{ flexDirection: "column", gap: space.sm }}>
      <View
        style={{
          flexDirection: "column",
          gap: space.xs,
          padding: space.md,
          borderRadius: radius.md, ...corners(),
          borderWidth: 1,
          borderColor: color.border,
          backgroundColor: color.hoverFaint,
        }}
      >
        <Kicker icon="users" text={t("teams.detail.kicker")} />
        <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm }}>
          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {team()?.name ?? t("teams.title")}
          </Text>
          <Badge variant={status().variant} label={status().label} style={{ alignSelf: "flex-start" }} />
        </View>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
          {tCount("teams.summaryLine", "teams.summaryLineOne", team()?.roster.length ?? 0, { captain: captain()?.name ?? t("teams.captain.unsetShort"), run: latestRun(team()?.teamBotId ?? "") ? formatWhen(latestRun(team()?.teamBotId ?? "")?.startedAt) : t("teams.value.unrecorded") })}
        </Text>
        <View
          testID={team() ? `team-mission-summary-${team()!.teamBotId}` : undefined}
          accessibilityLabel={team()?.mission ?? ""}
        >
          <Tooltip content={team()?.mission ?? ""}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2, textOverflow: "ellipsis" }}>{team()?.mission}</Text>
          </Tooltip>
        </View>
      </View>
      <Segmented
        testID="team-segment"
        accessibilityLabel={t("teams.sectionsLabel")}
        style={{ alignSelf: "stretch" }}
        items={TEAM_SECTIONS.map((item) => ({
          id: item.id,
          label: t(item.labelKey as Parameters<typeof t>[0]),
          count: item.id === "roster" ? (team()?.roster.length ?? 0) : undefined,
          testID: `team-segment-${item.id}`,
        }))}
        value={teamSection()}
        onChange={(next) => teamSection.set(next as TeamSection)}
      />
    </View>
  );
}

function TeamMobileBar(props: { canManage: boolean }) {
  const team = () => botAccess.teamDetail();
  const dirty = () => botAccess.teamChanges().length > 0;
  return (
    <View
      testID="team-mobile-bar"
      // A fixed bottom bar over the page: opaque, matched to the floating
      // card's page face rather than the window background.
      style={{ flexDirection: "row", gap: space.sm, padding: space.md, borderTopWidth: 1, borderTopColor: color.border, ...pageSurface() }}
    >
      <Button
        variant="outline"
        size="lg"
        icon={dirty() ? "users" : "play"}
        label={dirty() ? t("teams.preflight.title") : t("teams.action.preflight")}
        accessibilityLabel={t("teams.action.preflight")}
        onPress={() => teamSection.set("roster")}
        style={[touchStyle(), { flex: 1 }]}
      />
      <If when={dirty()}>
        <Button
          size="lg"
          icon="check"
          label={t("teams.action.checkRegister")}
          accessibilityLabel={t("teams.action.checkRegister")}
          disabled={!props.canManage || team()?.archived === true}
          onPress={() => {
            teamConfirmHigh.set({});
            teamLedgerOpen.set(true);
          }}
          style={[touchStyle(), { flex: 1 }]}
        />
      </If>
    </View>
  );
}

// ---- mission --------------------------------------------------------------

function TeamMissionSection() {
  const team = () => botAccess.teamDetail();
  const draft = () => botAccess.teamDraft();
  const canManage = () => can("team_bot.manage", { archived: team()?.archived === true });
  return (
    <View testID="team-mission" style={{ flexDirection: "column", gap: space.md, maxWidth: column.panel }}>
      <StateNote
        tone="info"
        icon="info"
        text={t("teams.mission.note")}
      />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.section.mission")}</Text>
      <Textarea
        testID="team-mission-input"
        value={draft()?.mission ?? ""}
        onChange={(value) => botAccess.setTeamMission(value)}
        rows={8}
        maxLength={4000}
        disabled={!canManage()}
        placeholder={t("teams.mission.placeholder")}
        accessibilityLabel={t("teams.mission.label")}
      />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("teams.mission.counterHint", { count: draft()?.mission.length ?? 0 })}
      </Text>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("teams.mission.saveHint")}
      </Text>
      <If when={!canManage()}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.mission.readOnly")}</Text>
      </If>
    </View>
  );
}

// ---- roster/preflight -----------------------------------------------------

function TeamRosterSection() {
  const team = () => botAccess.teamDetail();
  const draft = () => botAccess.teamDraft();
  const roster = () => draft()?.roster ?? [];
  const captain = () => captainSeat(roster());
  const members = () => roster().filter((seat) => seat.botId !== captain()?.botId);
  const canManage = () => can("team_bot.manage", { archived: team()?.archived === true });
  const manageDraft = () => canManage() && team()?.archived !== true;
  return (
    <View testID="team-roster" style={{ flexDirection: "column", gap: space.lg }}>
      <StateNote
        tone="info"
        icon="info"
        text={t("teams.roster.note")}
      />
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md, flexWrap: "wrap" }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>
          {tCount("teams.memberCount", "teams.memberCountOne", roster().length)}
        </Text>
        <View style={{ marginLeft: "auto", flexDirection: "row", gap: space.sm, flexWrap: "wrap" }}>
          <Button
            testID="team-add-member"
            variant="outline"
            size={isMobile() ? "lg" : "sm"}
            icon="plus"
            label={t("teams.roster.add")}
            accessibilityLabel={t("teams.roster.add")}
            disabled={!manageDraft()}
            onPress={() => {
              teamMemberQuery.set("");
              teamAddMemberOpen.set(true);
            }}
            style={touchStyle()}
          />
          <Button
            testID="team-change-captain"
            variant="ghost"
            size={isMobile() ? "lg" : "sm"}
            label={t("teams.roster.captain")}
            accessibilityLabel={t("teams.roster.captain")}
            disabled={!manageDraft() || members().length === 0}
            onPress={() => {
              teamCaptainChoice.set("");
              teamCaptainOpen.set(true);
            }}
            style={touchStyle()}
          />
        </View>
      </View>
      <View style={{ flexDirection: isNarrow() ? "column" : "row", gap: space["2xl"], alignItems: "flex-start" }}>
        <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.md }}>
          <If
            when={roster().length > 0}
            else={
              <PageEmpty
                icon="users"
                title={t("teams.roster.emptyTitle")}
                description={t("teams.roster.emptyBody")}
                primaryLabel={manageDraft() ? t("teams.roster.add") : undefined}
                onPrimary={() => {
                  teamMemberQuery.set("");
                  teamAddMemberOpen.set(true);
                }}
              />
            }
          >
            <View style={{ flexDirection: "column" }}>
              <If when={captain() !== undefined}>
                <RosterRow seat={captain()!} captain canManage={manageDraft()} onRemove={() => undefined} />
              </If>
              <Each of={members()} key={(seat) => seat.botId}>
                {(seat) => (
                  <RosterRow seat={seat()} captain={false} canManage={manageDraft()} onRemove={() => botAccess.removeRosterMember(seat().botId)} />
                )}
              </Each>
            </View>
            <View
              style={{
                flexDirection: "row",
                alignItems: "center",
                gap: space.sm,
                minHeight: rowHeight.base,
                paddingHorizontal: space.sm,
                borderWidth: 1,
                borderStyle: "dashed",
                borderColor: color.border,
                borderRadius: radius.md, ...corners(),
              }}
            >
              <Icon name="plus" size={14} tint={color.mutedForeground} />
              <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.roster.pickHint")}</Text>
              <Button
                variant="ghost"
                size="sm"
                label={t("teams.roster.add")}
                accessibilityLabel={t("teams.roster.add")}
                disabled={!manageDraft()}
                onPress={() => {
                  teamMemberQuery.set("");
                  teamAddMemberOpen.set(true);
                }}
                style={{ marginLeft: "auto", ...touchStyle() }}
              />
            </View>
          </If>
        </View>
        <View
          style={{
            width: isNarrow() ? "100%" : column.attachment,
            flexShrink: 0,
            flexDirection: "column",
            gap: space.md,
            padding: isNarrow() ? 0 : space.md,
            borderWidth: isNarrow() ? 0 : 1,
            borderColor: color.border,
            borderRadius: radius.md, ...corners(),
            backgroundColor: isNarrow() ? undefined : color.hoverFaint,
          }}
        >
          <Preflight />
          <TeamStartPanel />
        </View>
      </View>
    </View>
  );
}

function RosterRow(props: { seat: RosterEntry; captain: boolean; canManage: boolean; onRemove: () => void }) {
  const bot = () => botAccess.bots().find((entry) => entry.botId === props.seat.botId);
  const availability = () => invocationOf(bot());
  const account = () => accountLabelOf(bot());
  const crossAccount = () => {
    const me = store.identity()?.accountId;
    return !!bot()?.accountId && !!me && bot()!.accountId !== me;
  };
  return (
    <View
      testID={`roster-row-${props.seat.botId}`}
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: space.md,
        minHeight: bandHeight.chapter,
        paddingVertical: space.sm,
        paddingHorizontal: space.sm,
        borderTopWidth: 1,
        borderTopColor: color.border,
      }}
    >
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flex: 1, minWidth: 0 }}>
        <BotMark avatar={bot()?.avatar} name={bot()?.name ?? props.seat.botId} />
        <View style={{ flexDirection: "column", minWidth: 0 }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.xs, flexWrap: "wrap" }}>
            <Text style={{ fontSize: typeScale.base, fontWeight: weight.medium, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
              {bot()?.name ?? t("teams.roster.botUnloaded")}
            </Text>
            <If when={props.captain}>
              <Badge variant="info" label={t("teams.column.captain")} />
            </If>
          </View>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
            {account()} · {modelKindLabel(bot()?.modelKind)}
            {crossAccount() ? ` · ${t("teams.roster.crossAccount")}` : ""}
          </Text>
        </View>
      </View>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexShrink: 0 }}>
        <Badge variant={availability().variant} label={availability().label} />
        <If when={!availability().invokable && !props.captain}>
          <Button
            variant="outline"
            size="sm"
            icon="copy"
            label={t("teams.roster.requestCopy")}
            accessibilityLabel={t("teams.roster.requestCopyA11y")}
            onPress={() => {
              void copyText(
                t("teams.roster.requestText", { name: bot()?.name ?? props.seat.botId, account: account() }),
              );
            }}
            style={touchStyle()}
          />
        </If>
        <If when={props.canManage && !props.captain}>
          <Button
            testID={`roster-remove-${props.seat.botId}`}
            variant="ghost"
            size="sm"
            icon="x"
            label={t("teams.roster.remove")}
            accessibilityLabel={t("teams.roster.removeA11y", { name: bot()?.name ?? props.seat.botId })}
            onPress={props.onRemove}
            style={touchStyle()}
          />
        </If>
        <If when={props.captain}>
          <Badge variant="outline" label={t("teams.roster.pinned")} />
        </If>
      </View>
    </View>
  );
}

function Preflight() {
  const rows = () => botAccess.preflight();
  const pass = () => botAccess.preflightPass();
  return (
    <View testID="team-preflight" style={{ flexDirection: "column", gap: space.sm, maxWidth: column.panel }}>
      <View style={{ flexDirection: "row", alignItems: "center", gap: space.md }}>
        <Text style={{ fontSize: typeScale.section, fontWeight: weight.semibold, color: color.foreground }}>{t("teams.preflight.title")}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {rows().filter((row) => row.ok).length} / {rows().length}
        </Text>
      </View>
      <View style={{ flexDirection: "column" }}>
        <Each of={rows()} key={(row) => row.id}>
          {(row) => <PreflightRowView row={row()} />}
        </Each>
      </View>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
        {pass() ? t("teams.preflight.pass") : t("teams.preflight.fail")}
      </Text>
    </View>
  );
}

function PreflightRowView(props: { row: PreflightRow }) {
  const row = () => props.row;
  return (
    <View
      testID={`preflight-${row().id}`}
      style={{
        flexDirection: "row",
        alignItems: "flex-start",
        gap: space.md,
        paddingVertical: space.sm,
        borderTopWidth: 1,
        borderTopColor: color.border,
      }}
    >
      <Icon name={row().ok ? "check" : "alert"} size={14} tint={row().ok ? color.success : color.warning} />
      <View style={{ flex: 1, minWidth: 0, flexDirection: "column", gap: space.xxs }}>
        <Text style={{ fontSize: typeScale.base, color: color.foreground }}>{row().title}</Text>
        <Text style={{ fontSize: typeScale.sm, lineHeight: Math.round(typeScale.sm * lineHeight.normal), color: color.mutedForeground }}>
          {row().detail}
        </Text>
      </View>
      <If when={!row().ok}>
        <Button
          variant="ghost"
          size="sm"
          label={t("teams.preflight.fix")}
          accessibilityLabel={t("teams.preflight.fixA11y", { title: row().title })}
          onPress={() => {
            if (row().id === "mission") teamSection.set("mission");
            else teamSection.set("roster");
          }}
          style={touchStyle()}
        />
      </If>
    </View>
  );
}

function TeamStartPanel() {
  const team = () => botAccess.teamDetail();
  const pass = () => botAccess.preflightPass();
  const canManage = () => can("team_bot.manage", { archived: team()?.archived === true });
  const reason = () => {
    if (team()?.archived) return t("teams.start.archived");
    if (!canManage()) return t("teams.start.permission");
    if (botAccess.teamChanges().length > 0) return t("teams.start.dirty");
    if (!pass()) return botAccess.blockingReason();
    return "";
  };
  return (
    <View style={{ flexDirection: "column", gap: space.sm, maxWidth: column.panel }}>
      <Button
        testID="team-start"
        size={isMobile() ? "lg" : "default"}
        icon="play"
        label={botAccess.teamStarting() ? t("teams.start.starting") : t("teams.start.action")}
        accessibilityLabel={t("teams.start.action")}
        loading={botAccess.teamStarting()}
        disabled={reason() !== "" || botAccess.teamStarting()}
        onPress={() => {
          teamConfirmHigh.set({});
          teamStartOpen.set(true);
        }}
        style={touchStyle()}
      />
      <If when={reason() !== ""}>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
          {reason()}
        </Text>
      </If>
      <View style={{ flexDirection: "column", gap: space.xs }}>
        <Text style={{ fontSize: typeScale.sm, fontWeight: weight.medium, color: color.foreground }}>{t("teams.start.what")}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.start.bullet1")}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.start.bullet2")}</Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.start.bullet3")}</Text>
      </View>
    </View>
  );
}

function TeamSignoff() {
  const changes = () => botAccess.teamChanges();
  const dirty = () => changes().length > 0;
  const high = () => changes().filter((change) => change.highRisk);
  const me = () => store.identity();
  return (
    <View
      testID="team-signoff"
      style={{ flexDirection: "row", alignItems: "center", gap: space.md, paddingTop: space.md, borderTopWidth: 1, borderTopColor: color.border, flexWrap: "wrap" }}
    >
      <View style={{ flexDirection: "column", minWidth: 0 }}>
        <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
          {t("teams.ledger.actorLine", { name: me()?.displayName || me()?.username || t("teams.ledger.yourAccount") })}
        </Text>
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.ledger.footer")}</Text>
      </View>
      <If when={dirty()}>
        <Badge variant="warning" label={t("teams.ledger.pending", { count: changes().length })} />
      </If>
      <If when={high().length > 0}>
        <Badge variant="destructive" label={t("teams.ledger.high", { count: high().length })} />
      </If>
      <View style={{ marginLeft: "auto", flexDirection: "row", alignItems: "center", gap: space.sm }}>
        <Button
          testID="team-discard"
          variant="ghost"
          size="sm"
          label={t("teams.ledger.discard")}
          accessibilityLabel={t("teams.ledger.discardA11y")}
          disabled={!dirty()}
          onPress={() => botAccess.discardTeamDraft()}
          style={touchStyle()}
        />
        <Button
          testID="team-save"
          size="field"
          icon="check"
          label={t("teams.action.checkRegister")}
          accessibilityLabel={t("teams.action.checkRegister")}
          disabled={!dirty() || !can("team_bot.manage", { archived: false })}
          onPress={() => {
            teamConfirmHigh.set({});
            teamLedgerOpen.set(true);
          }}
          style={touchStyle()}
        />
      </View>
    </View>
  );
}

// ---- runs -----------------------------------------------------------------

function TeamRunsSection() {
  const team = () => botAccess.teamDetail();
  const runs = () => botAccess.startedRuns()[team()?.teamBotId ?? ""] ?? [];
  return (
    <View testID="team-runs" style={{ flexDirection: "column", gap: space.md, maxWidth: column.matrix }}>
      <If
        when={runs().length > 0}
        else={
          <PageEmpty
            icon="play"
            title={t("teams.runs.emptyTitle")}
            description={t("teams.runs.emptyBody")}
            primaryLabel={t("teams.action.preflight")}
            onPrimary={() => teamSection.set("roster")}
            testID="team-runs-empty"
          />
        }
      >
        <View style={{ flexDirection: "column" }}>
          <Each of={runs()} key={(run) => run.start.sessionId}>
            {(run) => (
              <PressRow
                testID={`team-run-${run().start.sessionId}`}
                accessibilityLabel={t("teams.runs.openA11y", { id: run().start.sessionId })}
                onPress={() => store.openTeamRun(team()?.teamBotId ?? "", run().start.sessionId)}
              >
                <Icon name="activity" size={14} tint={color.mutedForeground} />
                <View style={{ flex: 1, minWidth: 0 }}>
                  <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                    {t("teams.runs.title", { id: run().start.sessionId.slice(0, 8) })}
                  </Text>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                    {t("teams.runs.started", { when: formatWhen(run().startedAt) })}
                  </Text>
                </View>
                <Icon name="chevron-right" size={12} tint={color.mutedForeground} />
              </PressRow>
            )}
          </Each>
        </View>
      </If>
      <StateNote
        tone="info"
        icon="info"
        text={t("teams.runs.boundary")}
      />
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, lineHeight: Math.round(typeScale.sm * lineHeight.normal) }}>
        {t("teams.runs.tech", { id: team()?.teamBotId || "{id}" })}
      </Text>
    </View>
  );
}

function TeamRecordsSection() {
  const team = () => botAccess.teamDetail();
  return (
    <View testID="team-records" style={{ flexDirection: "column", gap: space.md, maxWidth: column.prosePanel }}>
      <PageUnavailable
        icon="activity"
        title={t("teams.records.title")}
        description={t("teams.records.body")}
      >
        <Button
          testID="team-records-open"
          label={t("teams.records.action")}
          accessibilityLabel={t("teams.records.action")}
          onPress={() => {
            identityAccess.recordsQuery.set(team()?.name ?? "");
            store.openChapter("records");
          }}
          style={touchStyle()}
        />
      </PageUnavailable>
      <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
        {t("teams.records.hint")}
      </Text>
    </View>
  );
}

// ---- dialogs and sheets ---------------------------------------------------

export function TeamDialogs() {
  return (
    <>
      <TeamLedgerSheet />
      <TeamArchiveDialog />
      <TeamStartDialog />
      <TeamAddMemberDialog />
      <TeamCaptainDialog />
      <TeamCreateDialog />
    </>
  );
}

function TeamLedgerSheet() {
  const changes = () => botAccess.teamChanges();
  const high = () => changes().filter((change) => change.highRisk);
  const allTicked = () => high().every((change) => teamConfirmHigh()[`${change.kind}-${change.memberId ?? ""}`] === true);
  const me = () => store.identity();
  const close = () => teamLedgerOpen.set(false);
  const submit = async () => {
    const result = await botAccess.saveTeamDraft();
    if (result.ok) {
      teamLedgerOpen.set(false);
      teamConfirmHigh.set({});
    }
  };
  return (
    <Sheet
      testID="team-ledger-sheet"
      open={teamLedgerOpen()}
      side={isMobile() ? "bottom" : "right"}

      title={t("teams.ledger.confirmTitle", { count: changes().length })}
      description={t("teams.ledger.confirmBody")}
      onOpenChange={(open) => {
        if (!open) close();
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.cancel")} accessibilityLabel={t("teams.ledger.cancelA11y")} onPress={close} style={touchStyle()} />
          <Button
            testID="team-ledger-confirm"
            label={botAccess.teamSaving() ? t("teams.ledger.saving") : t("teams.ledger.confirm")}
            accessibilityLabel={t("teams.ledger.confirm")}
            loading={botAccess.teamSaving()}
            disabled={!allTicked() || botAccess.teamSaving()}
            onPress={() => void submit()}
            style={touchStyle()}
          />
        </>
      }
    >
      <ScrollArea maxHeight={overlayHeight.full}>
        <View style={{ flexDirection: "column", gap: space.md }}>
          <View style={{ flexDirection: "row", alignItems: "center", gap: space.sm, flexWrap: "wrap" }}>
            <If when={high().length > 0} else={<Badge variant="outline" label={t("teams.ledger.noHigh")} />}>
              <Badge variant="destructive" label={t("teams.ledger.high", { count: high().length })} />
            </If>
          </View>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("teams.ledger.actorLine", { name: me()?.displayName || me()?.username || t("teams.ledger.yourAccount") })}
          </Text>
          <Each of={changes()} key={(change) => `${change.kind}-${change.memberId ?? ""}`}>
            {(change) => (
              <View style={{ flexDirection: "row", alignItems: "flex-start", gap: space.md, minHeight: rowHeight.head, paddingVertical: space.xs, borderTopWidth: 1, borderTopColor: color.border }}>
                <View style={{ flex: 1, minWidth: 0 }}>
                  <Text style={{ fontSize: typeScale.base, color: color.foreground }}>
                    {change().label}
                    {change().memberId ? <Text style={{ fontFamily: font.mono, fontSize: typeScale.key, color: color.mutedForeground }}> {change().memberId}</Text> : null}
                  </Text>
                  <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 2 }}>
                    {change().from} → <Text style={{ color: color.foreground }}>{change().to}</Text>
                  </Text>
                </View>
                <If when={change().highRisk}>
                  <Badge variant="destructive" label={t("teams.ledger.highBadge")} />
                </If>
              </View>
            )}
          </Each>
          <StateNote tone="info" icon="info" text={t("teams.ledger.note")} />
          <Each of={high()} key={(change) => `${change.kind}-${change.memberId ?? ""}`}>
            {(change) => (
              <Checkbox
                testID={`team-high-risk-${change().kind}`}
                checked={teamConfirmHigh()[`${change().kind}-${change().memberId ?? ""}`] === true}
                onChange={(checked) =>
                  teamConfirmHigh.update((map) => ({ ...map, [`${change().kind}-${change().memberId ?? ""}`]: checked }))
                }
                label={t("teams.ledger.confirmCaptain", { name: change().to })}
              />
            )}
          </Each>
          <If when={high().length > 0 && !allTicked()}>
            <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.ledger.confirmHint")}</Text>
          </If>
          <If when={botAccess.teamSaveError() !== null}>
            <StateNote tone="danger" icon="alert" text={botAccess.teamSaveError() ?? ""} />
          </If>
        </View>
      </ScrollArea>
    </Sheet>
  );
}

function TeamArchiveDialog() {
  return (
    <AlertDialog
      testID="team-archive-dialog"
      open={teamArchiveOpen()}
      title={t("teams.archive.title")}
      description={t("teams.archive.body")}
      confirmLabel={t("teams.archive.confirm")}
      cancelLabel={t("common.cancel")}
      destructive
      onConfirm={() => {
        void botAccess.archiveTeam(botAccess.teamDetail()?.teamBotId ?? "").then((ok) => {
          if (ok) teamArchiveOpen.set(false);
        });
      }}
      onCancel={() => teamArchiveOpen.set(false)}
    />
  );
}

function TeamStartDialog() {
  const team = () => botAccess.teamDetail();
  const captain = () => botAccess.bots().find((bot) => bot.botId === captainSeat(team()?.roster ?? [])?.botId);
  return (
    <AlertDialog
      testID="team-start-dialog"
      open={teamStartOpen()}
      title={t("teams.start.confirmTitle")}
      description={t("teams.start.confirmBody", { name: captain()?.name ?? t("teams.captain.unsetShort") })}
      confirmLabel={t("teams.start.confirm")}
      cancelLabel={t("common.cancel")}
      onConfirm={() => {
        teamStartOpen.set(false);
        void botAccess.startTeam(team()?.teamBotId ?? "").then((result) => {
          if (result?.sessionId) store.openTeamRun(team()?.teamBotId ?? "", result.sessionId);
        });
      }}
      onCancel={() => teamStartOpen.set(false)}
    />
  );
}

function TeamAddMemberDialog() {
  const draft = () => botAccess.teamDraft();
  const rosterIds = () => new Set((draft()?.roster ?? []).map((seat) => seat.botId));
  const query = () => teamMemberQuery().trim().toLowerCase();
  const candidates = () =>
    botAccess
      .bots()
      .filter((bot) => !rosterIds().has(bot.botId))
      .filter((bot) => !query() || [bot.name, accountLabelOf(bot), bot.modelKind].some((part) => part.toLowerCase().includes(query())));
  return (
    <Sheet
      testID="team-add-member-sheet"
      open={teamAddMemberOpen()}
      side={isMobile() ? "bottom" : "right"}

      title={t("teams.roster.add")}
      description={t("teams.addMember.description")}
      onOpenChange={(open) => {
        if (!open) teamAddMemberOpen.set(false);
      }}
      footer={<Button variant="outline" label={t("common.done")} accessibilityLabel={t("teams.addMember.doneA11y")} onPress={() => teamAddMemberOpen.set(false)} style={touchStyle()} />}
    >
      <View style={{ flexDirection: "column", gap: space.md, flex: 1, minHeight: 0 }}>
        <Input
          testID="team-member-search"
          value={teamMemberQuery()}
          onChange={teamMemberQuery.set}
          placeholder={t("teams.addMember.search")}
          accessibilityLabel={t("teams.addMember.searchA11y")}
          size="field"
        />
        <If when={!can("bot.invoke")}>
          <StateNote
            tone="warning"
            icon="lock"
            text={t("teams.addMember.denied")}
          />
        </If>
        <ScrollArea maxHeight={overlayHeight.full}>
          <If
            when={candidates().length > 0}
            else={<Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("teams.addMember.empty")}</Text>}
          >
            <View style={{ flexDirection: "column" }}>
              <Each of={candidates()} key={(bot) => bot.botId}>
                {(bot) => {
                  const availability = () => invocationOf(bot());
                  const disabled = () => !can("bot.invoke") || bot().archived;
                  return (
                    <View
                      testID={`team-candidate-${bot().botId}`}
                      style={{ flexDirection: "row", alignItems: "center", gap: space.md, minHeight: bandHeight.chapter, paddingVertical: space.sm, borderTopWidth: 1, borderTopColor: color.border }}
                    >
                      <BotMark avatar={bot().avatar} name={bot().name} />
                      <View style={{ flex: 1, minWidth: 0 }}>
                        <Text style={{ fontSize: typeScale.base, color: color.foreground, numberOfLines: 1, textOverflow: "ellipsis" }}>{bot().name}</Text>
                        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground, numberOfLines: 1, textOverflow: "ellipsis" }}>
                          {accountLabelOf(bot())} · {modelKindLabel(bot().modelKind)}
                        </Text>
                      </View>
                      <Badge variant={availability().variant} label={availability().label} />
                      <Button
                        testID={`team-candidate-add-${bot().botId}`}
                        size={isMobile() ? "lg" : "sm"}
                        label={t("teams.addMember.join")}
                        accessibilityLabel={t("teams.addMember.joinA11y", { name: bot().name })}
                        disabled={disabled()}
                        onPress={() => {
                          botAccess.addRosterMember(bot().botId);
                          teamAddMemberOpen.set(false);
                        }}
                        style={touchStyle()}
                      />
                    </View>
                  );
                }}
              </Each>
            </View>
          </If>
        </ScrollArea>
        <If when={!can("bot.invoke")}>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
            {t("teams.addMember.note")}
          </Text>
        </If>
      </View>
    </Sheet>
  );
}

function TeamCaptainDialog() {
  const draft = () => botAccess.teamDraft();
  const captain = () => captainSeat(draft()?.roster ?? []);
  const others = () => (draft()?.roster ?? []).filter((seat) => seat.botId !== captain()?.botId);
  return (
    <Dialog
      testID="team-captain-dialog"
      open={teamCaptainOpen()}
      title={t("teams.roster.captain")}
      description={t("teams.captain.body")}
      onOpenChange={(open) => {
        if (!open) teamCaptainOpen.set(false);
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.cancel")} accessibilityLabel={t("teams.captain.cancelA11y")} onPress={() => teamCaptainOpen.set(false)} style={touchStyle()} />
          <Button
            testID="team-captain-confirm"
            label={t("teams.captain.confirm")}
            accessibilityLabel={t("teams.captain.confirmA11y")}
            disabled={teamCaptainChoice() === ""}
            onPress={() => {
              botAccess.setCaptain(teamCaptainChoice());
              teamCaptainOpen.set(false);
            }}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Select
          testID="team-captain-select"
          size="field"
          items={others().map((seat) => ({
            value: seat.botId,
            title: botAccess.botNameOf(seat.botId),
          }))}
          value={teamCaptainChoice()}
          onChange={(value) => teamCaptainChoice.set(value ?? "")}
          accessibilityLabel={t("teams.captain.pick")}
        />
        <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("teams.captain.note")}
        </Text>
      </View>
    </Dialog>
  );
}

function TeamCreateDialog() {
  const captainOptions = () =>
    botAccess.bots().filter((bot) => !bot.archived).map((bot) => ({
      value: bot.botId,
      title: `${bot.name} · ${accountLabelOf(bot)}`,
    }));
  return (
    <Dialog
      testID="team-create-dialog"
      open={teamCreateOpen()}
      title={t("teams.create")}
      description={t("teams.create.description")}
      size="lg"
      maxHeight={isMobile() ? overlay.sheet : overlay.dialog}
      onOpenChange={(open) => {
        if (!open) teamCreateOpen.set(false);
      }}
      footer={
        <>
          <Button variant="outline" label={t("common.cancel")} accessibilityLabel={t("teams.create.cancelA11y")} onPress={() => teamCreateOpen.set(false)} style={touchStyle()} />
          <Button
            testID="team-create-confirm"
            label={t("teams.create.confirm")}
            accessibilityLabel={t("teams.create.confirm")}
            disabled={teamCreateName().trim() === "" || teamCreateMission().trim() === "" || teamCreateCaptain() === "" || !can("bot.invoke")}
            onPress={() => {
              void botAccess.createTeam({
                name: teamCreateName().trim(),
                mission: teamCreateMission().trim(),
                roster: [{ botId: teamCreateCaptain(), role: "captain" }],
              }).then((created) => {
                if (!created) return;
                teamCreateOpen.set(false);
                store.openTeam(created.teamBotId);
              });
            }}
            style={touchStyle()}
          />
        </>
      }
    >
      <View style={{ flexDirection: "column", gap: space.md }}>
        <Field label={t("teams.create.name")}>
          <Input
            testID="team-create-name"
            value={teamCreateName()}
            onChange={teamCreateName.set}
            placeholder={t("teams.create.namePlaceholder")}
            accessibilityLabel={t("teams.create.name")}
            size="field"
          />
        </Field>
        <Field label={t("teams.section.mission")}>
          <Textarea
            testID="team-create-mission"
            value={teamCreateMission()}
            onChange={teamCreateMission.set}
            rows={5}
            placeholder={t("teams.create.missionPlaceholder")}
            accessibilityLabel={t("teams.mission.label")}
          />
        </Field>
        <Field label={t("teams.column.captain")}>
          <Combobox
            testID="team-create-captain"
            inputTestID="team-create-captain-input"
            size="field"
            items={captainOptions()}
            value={teamCreateCaptain() ? [teamCreateCaptain()] : []}
            onChange={(values) => teamCreateCaptain.set(values[0] ?? "")}
            cleanable={false}
            accessibilityLabel={t("teams.create.captainA11y")}
          />
        </Field>
        <If when={!can("bot.invoke")}>
          <StateNote tone="warning" icon="lock" text={t("teams.create.captainDenied")} />
        </If>
        <If when={botAccess.teamActionError() !== null}>
          <StateNote tone="danger" icon="alert" text={botAccess.teamActionError() ?? ""} />
        </If>
      </View>
    </Dialog>
  );
}
