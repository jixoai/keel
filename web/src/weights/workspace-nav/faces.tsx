// Work-navigation domain Weight faces (#717, Keel-Weight).
//
// Each component here is a Keel-Weight assembled only from kit atoms and
// driven by its `./<name>.machine.ts` through `createWeightController`: no
// local `signal`, no reverse imports into screens. The domain's Page-Content
// screens (`screens/work-navigation.tsx`, `work-draft-panel.tsx`,
// `session-list.tsx`, `session-status-pane.tsx`, `workspace-columns.tsx`)
// compose these faces and consume the same machines' pure state functions.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Empty, Skeleton, color, space, typeScale, weight } from "../../ui/kit";
import { createWeightController } from "../runtime";
import type { WeightPort } from "../types";
import { machine as workNavigationMachine, type WorkNavigationEvent, type WorkNavigationState } from "./work-navigation.machine";
import { machine as rosterMachine, type RosterEvent, type RosterState } from "./roster.machine";
import { machine as rosterEntryMachine, type RosterEntryState } from "./roster-entry.machine";
import { machine as projectCreateMachine, projectCreateStateOf, type ProjectCreateState } from "./project-create.machine";
import { machine as sessionListMachine, type SessionListEvent, type SessionListState } from "./session-list.machine";
import { machine as statusPaneMachine, statusPaneStateOf, type StatusPaneFacts, type StatusPaneState } from "./session-status-pane.machine";
import { machine as rowInteractionMachine, rowInteractionFactsAfter, rowInteractionStateOf, type RowInteractionState } from "./row-interaction.machine";
import { machine as projectBotGroupMachine, projectBotGroupStateOf, type ProjectBotGroupState } from "./project-bot-group.machine";
import { machine as workModeMachine, type WorkModeState } from "./work-mode.machine";

/** The WorkNavigation column's visible face for a machine state. Production
 * reads the screen's live data; the fixture host drives `controller.state()`
 * directly. */
export function WorkNavigationFace(props: {
  state?: WorkNavigationState;
  port?: WeightPort;
  testID?: string;
}) {
  const controller = createWeightController<WorkNavigationState, WorkNavigationEvent>(workNavigationMachine, props.port);
  const state = () => props.state ?? controller.state();
  const loadingBlock = (
    <View testID={props.testID ?? "work-navigation-face"} accessibilityLabel={t("work.column.loadingA11y")} style={{ flexDirection: "column", gap: space.md, padding: space.md }}>
      <Skeleton width="40%" height={10} />
      <Skeleton lines={2} />
      <Skeleton lines={2} />
    </View>
  );
  return (
    <View testID={`work-navigation-face-${state()}`}>
      <Text testID="work-navigation-phase" style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
      <If when={state() === "loading"} else={
        <If when={state() === "denied"}>
          <Empty testID="work-permission" accessibilityLabel={t("work.column.permissionTitle")} icon="lock" title={t("work.column.permissionTitle")} description={t("work.column.permissionDescription")} />
        </If>
      }>{loadingBlock}</If>
    </View>
  );
}

/** Roster phase face: loading / empty / error / denied / teams degradation. */
export function RosterFace(props: { state?: RosterState; testID?: string }) {
  const controller = createWeightController<RosterState, RosterEvent>(rosterMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`roster-face-${state()}`}>
      <If when={state() === "loading"}>
        <View testID={props.testID ?? "roster-loading"} style={{ gap: space.sm, padding: space.md }}>
          <Skeleton lines={2} />
        </View>
      </If>
      <If when={state() === "denied"}>
        <Empty testID="work-roster-permission" accessibilityLabel={t("work.roster.permissionTitle")} icon="lock" title={t("work.roster.permissionTitle")} description={t("work.roster.permissionDescription")} />
      </If>
      <If when={state() === "empty"}>
        <Empty testID="work-roster-empty" accessibilityLabel={t("work.roster.emptyTitle")} icon="bot" title={t("work.roster.emptyTitle")} description={t("work.roster.emptyBody")} />
      </If>
      <If when={state() === "error"}>
        <Empty testID="work-roster-error" accessibilityLabel={t("work.roster.errorTitle")} icon="alert" title={t("work.roster.errorTitle")} description="" />
      </If>
      <If when={state() === "teams-unreadable" || state() === "teams-failed" || state() === "teams-slow"}>
        <Text
          testID={state() === "teams-unreadable" ? "work-roster-teams-permission" : state() === "teams-failed" ? "work-roster-teams-error" : "work-roster-teams-slow"}
          style={{ paddingHorizontal: space.xs, fontSize: typeScale.xs, color: color.shellMaterialMuted }}
        >
          {state() === "teams-unreadable" ? t("work.roster.teamsPermission") : state() === "teams-failed" ? t("work.roster.teamsError") : t("work.roster.teamsSlow")}
        </Text>
      </If>
    </View>
  );
}

/** One expanded roster employee's session-group face. */
export function RosterEntryFace(props: { state?: RosterEntryState; testID?: string }) {
  const controller = createWeightController<RosterEntryState, Parameters<typeof rosterEntryMachine.transition>[1]>(rosterEntryMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`roster-entry-face-${state()}`}>
      <If when={state() === "permission"}>
        <Text testID={props.testID ?? "work-bot-group-permission"} style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, paddingVertical: space.xs }}>
          {t("work.roster.sessionsPermission")}
        </Text>
      </If>
      <If when={state() === "loading"}>
        <View testID={props.testID ?? "work-bot-group-loading"} style={{ gap: space.xs, paddingVertical: space.sm }}>
          <Skeleton width={120} height={10} />
          <Skeleton width={180} height={10} />
        </View>
      </If>
      <If when={state() === "empty"}>
        <View testID={props.testID ?? "work-bot-group-empty"} style={{ gap: space.xxs, paddingVertical: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("work.roster.noSessions")}</Text>
          <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{t("work.roster.noSessionsHint")}</Text>
        </View>
      </If>
    </View>
  );
}

/** Work mode tabs' state face (bots / projects / sessions). */
export function WorkModeFace(props: { state?: WorkModeState; testID?: string }) {
  const controller = createWeightController<WorkModeState, Parameters<typeof workModeMachine.transition>[1]>(workModeMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`work-mode-face-${state()}`} style={{ flexDirection: "row", gap: space.sm }}>
      <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
        {`${state() === "bots" ? t("work.column.mode.bots") : state() === "projects" ? t("work.column.mode.projects") : t("work.column.mode.sessions")}`}
      </Text>
    </View>
  );
}

/** The New Project sheet's phase face: closed / open / submitting / error /
 * icon-unavailable. */
export function ProjectCreateFace(props: { state?: ProjectCreateState; testID?: string }) {
  const controller = createWeightController<ProjectCreateState, Parameters<typeof projectCreateMachine.transition>[1]>(projectCreateMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`project-create-face-${state()}`}>
      <If when={state() === "icon-unavailable"}>
        {/* The screen keeps the long icon-unavailable copy; the face names the phase. */}
        <Text testID={props.testID ?? "project-logo-unavailable"} style={{ fontSize: typeScale.xs, color: color.danger }}>
          {t("work.column.newProject")}
        </Text>
      </If>
      <If when={state() === "submitting"}>
        <Skeleton lines={2} />
      </If>
    </View>
  );
}

/** The SessionList screen's phase face. */
export function SessionListFace(props: { state?: SessionListState; onNew?: () => void; testID?: string }) {
  const controller = createWeightController<SessionListState, SessionListEvent>(sessionListMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`session-list-face-${state()}`}>
      <If when={state() === "loading"}>
        <View style={{ gap: space.lg, padding: space.md }}>
          <Skeleton lines={2} accessibilityLabel={t("work.column.loadingA11y")} />
          <Skeleton lines={2} />
        </View>
      </If>
      <If when={state() === "empty" || state() === "search-empty"}>
        <Empty
          testID={props.testID ?? "session-list-empty"}
          icon="message"
          title={state() === "search-empty" ? t("work.column.emptySearchTitle") : t("work.column.emptyTitle")}
          description={state() === "search-empty" ? t("work.column.emptySearchDescription") : t("work.column.emptyDescription")}
        />
      </If>
    </View>
  );
}

/** The SessionStatusPane's phase face. */
export function SessionStatusPaneFace(props: { state?: StatusPaneState; testID?: string }) {
  const controller = createWeightController<StatusPaneState, Parameters<typeof statusPaneMachine.transition>[1]>(statusPaneMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`session-status-pane-face-${state()}`}>
      <If when={state() === "empty"}>
        <View style={{ gap: space.xs }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{t("status.empty.title")}</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("status.empty.description")}</Text>
        </View>
      </If>
      <If when={state() === "plugins-loading" || state() === "deliverables-loading"}>
        <View testID={props.testID ?? "session-status-plugins-loading"} style={{ gap: space.xs }}>
          <Skeleton lines={2} accessibilityLabel={t("status.plugins.loading")} />
        </View>
      </If>
    </View>
  );
}

/** Row interaction face: rest / hover / focus / menu-open (fixture host). */
export function RowInteractionFace(props: { state?: RowInteractionState; facts?: { hovered: boolean; focused: boolean; menuOpen: boolean }; testID?: string }) {
  const controller = createWeightController<RowInteractionState, Parameters<typeof rowInteractionMachine.transition>[1]>(rowInteractionMachine);
  const state = () => props.state ?? (props.facts ? rowInteractionStateOf(props.facts) : controller.state());
  return (
    <View testID={`row-interaction-face-${state()}`} style={{ flexDirection: "row", gap: space.xs, padding: space.xs }}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

/** Project × Bot group face: collapsed / expanded / auto-expanded. */
export function ProjectBotGroupFace(props: { state?: ProjectBotGroupState; testID?: string }) {
  const controller = createWeightController<ProjectBotGroupState, Parameters<typeof projectBotGroupMachine.transition>[1]>(projectBotGroupMachine);
  const state = () => props.state ?? controller.state();
  return (
    <View testID={`project-bot-group-face-${state()}`}>
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
      <If when={state() !== "collapsed"}>
        <Skeleton lines={2} />
      </If>
    </View>
  );
}

// Exports kept referenced so the face modules stay tree-shaken/typed:
export type { StatusPaneFacts };
export { projectCreateStateOf, statusPaneStateOf, rowInteractionFactsAfter, projectBotGroupStateOf };
