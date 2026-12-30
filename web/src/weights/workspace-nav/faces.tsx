// Work-navigation domain Weight faces (#717, Keel-Weight).
//
// Each component here is a Keel-Weight assembled only from kit atoms and
// driven by its `./<name>.machine.ts` through the domain controller seam
// (`./runtime.ts`): no local `signal`, no reverse imports into screens, and no
// `state` prop bypass. A face takes the machine's input *facts* (a value or a
// getter) and derives its state through the pure resolver/machine — the same
// production path. The domain's Page-Content screens import these faces for
// their state branches and read `controller.state()` for the rest.
import { Text, View, type JSX } from "nsh";
import { t } from "nsh/i18n";
import { Button, Empty, Skeleton, color, space, typeScale, weight } from "../../ui/kit";
import { createDerivedWeightController } from "./runtime";
import { machine as workNavigationMachine, workNavigationStateOf, type WorkNavigationFacts } from "./work-navigation.machine";
import { machine as rosterMachine, rosterStateOf, type RosterFacts } from "./roster.machine";
import { machine as rosterEntryMachine, rosterEntryStateOf, type RosterEntryFacts } from "./roster-entry.machine";
import { machine as projectCreateMachine, projectCreateStateOf, type ProjectCreateFacts } from "./project-create.machine";
import { machine as workDraftPanelMachine, workDraftPanelStateOf, type WorkDraftPanelFacts } from "./work-draft-panel.machine";
import { machine as sessionListMachine, sessionListStateOf, type SessionListFacts } from "./session-list.machine";
import { machine as statusPaneMachine, statusPaneStateOf, type StatusPaneFacts } from "./session-status-pane.machine";
import { machine as workModeMachine, workModeStateOf, type WorkModeFacts } from "./work-mode.machine";
import { machine as sessionSourceMachine, sessionSourceStateOf, type SessionSourceFacts } from "./session-source.machine";
import { machine as columnsMachine, workspaceColumnsStateOf, type WorkspaceColumnsFacts } from "./workspace-columns.machine";
import { machine as rowInteractionMachine, rowInteractionStateOf, type RowInteractionFacts } from "./row-interaction.machine";
import { machine as projectBotGroupMachine, projectBotGroupStateOf, type ProjectBotGroupFacts } from "./project-bot-group.machine";
import { machine as appShellMachine, appShellStateOf, type AppShellFacts } from "./app-shell.machine";
import { machine as singleScreenMachine, singleScreenStateOf, type SingleScreenFacts } from "./single-screen.machine";
import { machine as sidePaneMachine, sidePaneStateOf, type SidePaneFacts } from "./side-pane.machine";
import { machine as toastsMachine, toastsStateOf, type ToastsFacts } from "./toasts.machine";
import { machine as widthsMachine, workspaceWidthsStateOf, type WorkspaceWidthsFacts } from "./workspace-widths.machine";

/** A facts value or a getter over live signals (production passes a getter so
 * the face tracks the same reactive facts the screen reads). */
export type FactSource<T> = T | (() => T);
function resolveFacts<T>(source: FactSource<T> | undefined, fallback: T): T {
  return source === undefined ? fallback : typeof source === "function" ? (source as () => T)() : source;
}

/** A zero-opacity marker: present to the a11y/layout host (TUI selectors can
 * assert the machine state) without painting anything or taking a band. */
export function StateMarker(props: { testID: string; state: string }) {
  return (
    <View
      testID={props.testID}
      accessibilityLabel={props.state}
      style={{ position: "absolute", top: 0, left: 0, width: space.xl, height: space.xl, opacity: 0 }}
    />
  );
}

const marker = (prefix: string, state: string, override?: string) => `${override ?? prefix}-${state}`;

export function WorkNavigationFace(props: {
  facts?: FactSource<WorkNavigationFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
  errorDescription?: string;
  onRetry?: () => void;
}) {
  const facts = () => resolveFacts(props.facts, { allowed: false, unavailable: false, error: false, loading: true, count: 0 });
  const controller = createDerivedWeightController(workNavigationMachine, () => workNavigationStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("work-navigation-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`work-navigation-face-${state()}`}>
      <StateMarker testID={marker("work-navigation-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "loading"}>
        <View testID="work-navigation-loading" accessibilityLabel={t("work.column.loadingA11y")} style={{ flexDirection: "column", gap: space.md, padding: space.md }}>
          <Skeleton width="40%" height={10} />
          <Skeleton lines={2} />
          <Skeleton lines={2} />
        </View>
      </If>
      <If when={state() === "denied"}>
        <Empty testID="work-permission" accessibilityLabel={t("work.column.permissionTitle")} icon="lock" title={t("work.column.permissionTitle")} description={t("work.column.permissionDescription")} />
      </If>
      <If when={state() === "error"}>
        <Empty
          testID="work-load-error"
          accessibilityLabel={t("work.column.loadErrorTitle")}
          icon="alert"
          title={t("work.column.loadErrorTitle")}
          description={props.errorDescription ?? ""}
          action={props.onRetry ? <Button variant="outline" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={props.onRetry} /> : undefined}
        />
      </If>
      <If when={state() === "unavailable"}>
        <Empty testID="projects-unavailable" accessibilityLabel={t("work.projects.unavailableTitle")} icon="layers" title={t("work.projects.unavailableTitle")} description={t("work.projects.unavailableDescription")} />
      </If>
    </View>
  );
}

export function RosterFace(props: {
  facts?: FactSource<RosterFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
  errorDescription?: string;
  onRetry?: () => void;
  emptyTitle?: string;
  emptyDescription?: string;
  emptyAction?: JSX.Element;
}) {
  const facts = () => resolveFacts(props.facts, { canRead: false, error: false, loading: true, count: 0, teamsReadable: true, teamsFailed: false, teamsSlow: false });
  const controller = createDerivedWeightController(rosterMachine, () => rosterStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("roster-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`roster-face-${state()}`}>
      <StateMarker testID={marker("roster-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "loading"}>
        <View testID="roster-loading" style={{ gap: space.sm, padding: space.md }}>
          <Skeleton lines={2} />
        </View>
      </If>
      <If when={state() === "denied"}>
        <Empty testID="work-roster-permission" accessibilityLabel={t("work.roster.permissionTitle")} icon="lock" title={t("work.roster.permissionTitle")} description={t("work.roster.permissionDescription")} />
      </If>
      <If when={state() === "empty"}>
        <Empty
          testID="work-roster-empty"
          accessibilityLabel={props.emptyTitle ?? t("work.roster.emptyTitle")}
          icon="bot"
          title={props.emptyTitle ?? t("work.roster.emptyTitle")}
          description={props.emptyDescription ?? t("work.roster.emptyBody")}
          action={props.emptyAction}
        />
      </If>
      <If when={state() === "error"}>
        <Empty testID="work-roster-error" accessibilityLabel={t("work.roster.errorTitle")} icon="alert" title={t("work.roster.errorTitle")} description={props.errorDescription ?? ""} action={props.onRetry ? <Button testID="work-roster-retry" variant="outline" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={props.onRetry} /> : undefined} />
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

export function RosterEntryFace(props: {
  facts?: FactSource<RosterEntryFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
  botId?: string;
  errorMessage?: string;
  onRetry?: () => void;
}) {
  const facts = () => resolveFacts(props.facts, { expanded: false, canRead: true, loading: false, error: false, count: 0 });
  const controller = createDerivedWeightController(rosterEntryMachine, () => rosterEntryStateOf(facts()));
  const state = () => controller.state();
  const prefix = (kind: string) => (props.botId ? `work-bot-group-${kind}-${props.botId}` : `work-bot-group-${kind}`);
  if (props.markerOnly) return <StateMarker testID={marker("roster-entry-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`roster-entry-face-${state()}`}>
      <StateMarker testID={marker("roster-entry-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "permission"}>
        <Text testID={prefix("permission")} style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted, paddingVertical: space.xs }}>
          {t("work.roster.sessionsPermission")}
        </Text>
      </If>
      <If when={state() === "loading"}>
        <View testID={prefix("loading")} style={{ flexDirection: "column", gap: space.xs, paddingVertical: space.sm }}>
          <Skeleton width={120} height={10} />
          <Skeleton width={180} height={10} />
        </View>
      </If>
      <If when={state() === "error"}>
        <View testID={prefix("error")} style={{ flexDirection: "row", alignItems: "center", gap: space.sm, paddingVertical: space.xs }}>
          <Text style={{ flex: 1, minWidth: 0, fontSize: typeScale.xs, color: color.danger }}>{props.errorMessage ?? ""}</Text>
          {props.onRetry ? <Button testID={prefix("retry")} variant="ghost" size="sm" icon="refresh" label={t("work.column.loadErrorRetry")} onPress={props.onRetry} /> : null}
        </View>
      </If>
      <If when={state() === "empty"}>
        <View testID={prefix("empty")} style={{ flexDirection: "column", gap: space.xxs, paddingVertical: space.sm }}>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>{t("work.roster.noSessions")}</Text>
          <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>{t("work.roster.noSessionsHint")}</Text>
        </View>
      </If>
    </View>
  );
}

export function WorkModeFace(props: { facts?: FactSource<WorkModeFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { mode: "bots" });
  const controller = createDerivedWeightController(workModeMachine, () => workModeStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("work-mode-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`work-mode-face-${state()}`} style={{ flexDirection: "row", gap: space.sm }}>
      <StateMarker testID={marker("work-mode-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
        {`${state() === "bots" ? t("work.column.mode.bots") : state() === "projects" ? t("work.column.mode.projects") : t("work.column.mode.sessions")}`}
      </Text>
    </View>
  );
}

export function ProjectCreateFace(props: { facts?: FactSource<ProjectCreateFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { open: false, submitting: false, error: false, iconAvailable: true });
  const controller = createDerivedWeightController(projectCreateMachine, () => projectCreateStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("project-create-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`project-create-face-${state()}`}>
      <StateMarker testID={marker("project-create-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "icon-unavailable"}>
        <Text testID="project-logo-unavailable" style={{ fontSize: typeScale.xs, color: color.danger }}>
          {t("identity.bots.avatar.unsupported")}
        </Text>
      </If>
      <If when={state() === "submitting"}>
        <Skeleton lines={2} />
      </If>
    </View>
  );
}

export function WorkDraftPanelFace(props: { facts?: FactSource<WorkDraftPanelFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { botId: null, submitting: false, error: false, createdSessionId: null, denyReason: null, abandonOpen: false });
  const controller = createDerivedWeightController(workDraftPanelMachine, () => workDraftPanelStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("work-draft-panel-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`work-draft-panel-face-${state()}`}>
      <StateMarker testID={marker("work-draft-panel-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "submitting"}>
        <Skeleton lines={2} />
      </If>
      <If when={state() === "denied"}>
        <Text testID="work-draft-permission-note" style={{ fontSize: typeScale.xs, color: color.shellMaterialMuted }}>
          {facts().denyReason === "archived"
            ? t("work.draft.archivedBlocked")
            : facts().denyReason === "decision"
              ? t("work.draft.decisionBlocked")
              : t("work.draft.permission", { keys: ["session.write", "bot.invoke"].join(" / ") })}
        </Text>
      </If>
    </View>
  );
}

export function SessionListFace(props: {
  facts?: FactSource<SessionListFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
  errorMessage?: string;
  retrying?: boolean;
  onRetry?: () => void;
  onNew?: () => void;
  onClearSearch?: () => void;
}) {
  const facts = () => resolveFacts(props.facts, { loading: true, error: false, denied: false, count: 0, query: "", refreshing: false });
  const controller = createDerivedWeightController(sessionListMachine, () => sessionListStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("session-list-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`session-list-face-${state()}`}>
      <StateMarker testID={marker("session-list-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "loading"}>
        <View style={{ gap: space.lg, padding: space.md }}>
          <Skeleton lines={2} accessibilityLabel={t("work.column.loadingA11y")} />
          <Skeleton lines={2} />
        </View>
      </If>
      <If when={state() === "error" || state() === "denied"}>
        <View style={{ padding: space.md }}>
          <Empty
            testID="session-list-error"
            accessibilityLabel={t("work.column.loadErrorTitle")}
            icon="alert"
            title={t("work.column.loadErrorTitle")}
            description={props.errorMessage ?? ""}
            action={<Button variant="outline" icon="refresh" label={t("work.column.loadErrorRetry")} loading={props.retrying} onPress={props.onRetry} testID="session-list-retry" />}
          />
        </View>
      </If>
      <If when={state() === "empty" || state() === "search-empty"}>
        <Empty
          testID="session-list-empty"
          icon="message"
          title={state() === "search-empty" ? t("work.column.emptySearchTitle") : t("work.column.emptyTitle")}
          description={state() === "search-empty" ? t("work.column.emptySearchDescription") : t("work.column.emptyDescription")}
          action={
            state() === "search-empty" ? (
              <Button variant="outline" icon="x" label={t("work.column.clearSearch")} onPress={props.onClearSearch} />
            ) : props.onNew ? (
              <Button icon="plus" label={t("work.column.new")} onPress={props.onNew} />
            ) : undefined
          }
        />
      </If>
    </View>
  );
}

export function SessionStatusPaneFace(props: {
  facts?: FactSource<StatusPaneFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
  onRetry?: () => void;
  onRefreshDeliverables?: () => void;
}) {
  const facts = () => resolveFacts(props.facts, { activeSessionId: null, pluginsPhase: "idle", deliverablesPhase: "unavailable", previewOpen: false });
  const controller = createDerivedWeightController(statusPaneMachine, () => statusPaneStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("session-status-pane-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`session-status-pane-face-${state()}`}>
      <StateMarker testID={marker("session-status-pane-face", state(), props.markerTestID)} state={state()} />
      <If when={state() === "empty"}>
        <View style={{ gap: space.xs }}>
          <Text style={{ fontSize: typeScale.sm, fontWeight: weight.semibold, color: color.foreground }}>{t("status.empty.title")}</Text>
          <Text style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>{t("status.empty.description")}</Text>
        </View>
      </If>
      <If when={state() === "plugins-loading"}>
        <View testID="session-status-plugins-loading" style={{ gap: space.xs }}>
          <Skeleton lines={2} accessibilityLabel={t("status.plugins.loading")} />
        </View>
      </If>
      <If when={state() === "deliverables-loading"}>
        <View testID="deliverables-loading" style={{ gap: space.xs }}>
          <Skeleton lines={3} accessibilityLabel={t("deliverable.loading")} />
        </View>
      </If>
      <If when={state() === "plugins-denied" || state() === "plugins-error"}>
        <View testID="session-status-plugins-error">
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {state() === "plugins-denied" ? t("status.plugins.deniedTitle") : t("status.plugins.errorTitle")}
          </Text>
          <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>
            {state() === "plugins-denied" ? t("status.plugins.deniedDescription") : t("status.plugins.errorDescription")}
          </Text>
          {state() === "plugins-error" && props.onRetry ? (
            <Button testID="session-status-plugins-retry" variant="outline" size="sm" label={t("status.plugins.retry")} onPress={props.onRetry} />
          ) : null}
        </View>
      </If>
      <If when={state() === "deliverables-denied" || state() === "deliverables-error"}>
        <View testID={state() === "deliverables-denied" ? "deliverables-permission" : "deliverables-error"}>
          <Text style={{ fontSize: typeScale.sm, color: color.foreground }}>
            {state() === "deliverables-denied" ? t("deliverable.permissionTitle") : t("deliverable.errorTitle")}
          </Text>
          {props.onRefreshDeliverables ? (
            <Button variant="outline" size="sm" label={t("deliverable.retry")} onPress={props.onRefreshDeliverables} />
          ) : null}
        </View>
      </If>
      <If when={state() === "deliverables-empty"}>
        <Text testID="deliverables-empty" style={{ fontSize: typeScale.sm, color: color.mutedForeground }}>
          {t("deliverable.empty")}
        </Text>
      </If>
    </View>
  );
}

export function SessionSourceFace(props: {
  facts?: FactSource<SessionSourceFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
}) {
  const facts = () => resolveFacts(props.facts, { source: "all" });
  const controller = createDerivedWeightController(sessionSourceMachine, () => sessionSourceStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("session-source-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`session-source-face-${state()}`}>
      <StateMarker testID={marker("session-source-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

export function WorkspaceColumnsFace(props: {
  facts?: FactSource<WorkspaceColumnsFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
}) {
  const facts = () => resolveFacts(props.facts, { singleColumn: false, sidePaneOpen: false, cardFits: false });
  const controller = createDerivedWeightController(columnsMachine, () => workspaceColumnsStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("workspace-columns-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`workspace-columns-face-${state()}`}>
      <StateMarker testID={marker("workspace-columns-face", state(), props.markerTestID)} state={state()} />
    </View>
  );
}

export function RowInteractionFace(props: {
  facts?: FactSource<RowInteractionFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
}) {
  const facts = () => resolveFacts(props.facts, { hovered: false, focused: false, menuOpen: false });
  const controller = createDerivedWeightController(rowInteractionMachine, () => rowInteractionStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("row-interaction-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`row-interaction-face-${state()}`} style={{ flexDirection: "row", gap: space.xs, padding: space.xs }}>
      <StateMarker testID={marker("row-interaction-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

export function ProjectBotGroupFace(props: {
  facts?: FactSource<ProjectBotGroupFacts>;
  markerOnly?: boolean;
  markerTestID?: string;
}) {
  const facts = () => resolveFacts(props.facts, { expanded: false, manuallyCollapsed: false, located: false });
  const controller = createDerivedWeightController(projectBotGroupMachine, () => projectBotGroupStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("project-bot-group-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`project-bot-group-face-${state()}`}>
      <StateMarker testID={marker("project-bot-group-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
      <If when={state() !== "collapsed"}>
        <Skeleton lines={2} />
      </If>
    </View>
  );
}

export function AppShellFace(props: { facts?: FactSource<AppShellFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts<AppShellFacts>(props.facts, { singleColumn: false, screen: "list", sidePaneOpen: false, sidePaneFits: false });
  const controller = createDerivedWeightController(appShellMachine, () => appShellStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("app-shell-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`app-shell-face-${state()}`}>
      <StateMarker testID={marker("app-shell-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

export function SingleScreenFace(props: { facts?: FactSource<SingleScreenFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { screen: "list" });
  const controller = createDerivedWeightController(singleScreenMachine, () => singleScreenStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("single-screen-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`single-screen-face-${state()}`}>
      <StateMarker testID={marker("single-screen-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

export function SidePaneFace(props: { facts?: FactSource<SidePaneFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { open: false });
  const controller = createDerivedWeightController(sidePaneMachine, () => sidePaneStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("side-pane-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`side-pane-face-${state()}`}>
      <StateMarker testID={marker("side-pane-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

export function ToastsFace(props: { facts?: FactSource<ToastsFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { count: 0 });
  const controller = createDerivedWeightController(toastsMachine, () => toastsStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("toasts-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`toasts-face-${state()}`}>
      <StateMarker testID={marker("toasts-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}

export function WorkspaceWidthsFace(props: { facts?: FactSource<WorkspaceWidthsFacts>; markerOnly?: boolean; markerTestID?: string }) {
  const facts = () => resolveFacts(props.facts, { shellMeasured: false, widthsRestored: false });
  const controller = createDerivedWeightController(widthsMachine, () => workspaceWidthsStateOf(facts()));
  const state = () => controller.state();
  if (props.markerOnly) return <StateMarker testID={marker("workspace-widths-face", state(), props.markerTestID)} state={state()} />;
  return (
    <View testID={`workspace-widths-face-${state()}`}>
      <StateMarker testID={marker("workspace-widths-face", state(), props.markerTestID)} state={state()} />
      <Text style={{ fontSize: typeScale.xs, color: color.mutedForeground }}>{state()}</Text>
    </View>
  );
}
