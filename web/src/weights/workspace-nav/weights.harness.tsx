// TUI harness for the workspace-nav Weight faces (issue #717, Keel-Weight).
//
// Mounts one domain Weight face for a declared machine state. The state is
// never passed as a prop: `./fixtures.ts` supplies the state's input facts and
// the face derives its state through its pure machine (the production path).
// Every branch renders the real production face component.
import { host, mount, Text, View } from "nsh";
import { restoreAppearance } from "../../ui/appearance";
import { color, space } from "../../ui/kit";
import {
  ProjectBotGroupFace,
  ProjectCreateFace,
  RosterEntryFace,
  RosterFace,
  RowInteractionFace,
  SessionListFace,
  SessionSourceFace,
  SessionStatusPaneFace,
  WorkDraftPanelFace,
  WorkModeFace,
  WorkNavigationFace,
  WorkspaceColumnsFace,
  AppShellFace,
  SingleScreenFace,
  SidePaneFace,
  ToastsFace,
  WorkspaceWidthsFace,
} from "./faces";
import {
  PROJECT_BOT_GROUP_FACTS,
  PROJECT_CREATE_FACTS,
  ROSTER_ENTRY_FACTS,
  ROSTER_FACTS,
  ROW_INTERACTION_FACTS,
  SESSION_LIST_FACTS,
  SESSION_SOURCE_FACTS,
  STATUS_PANE_FACTS,
  WORK_DRAFT_PANEL_FACTS,
  WORK_MODE_FACTS,
  WORK_NAVIGATION_FACTS,
  WORKSPACE_COLUMNS_FACTS,
  APP_SHELL_FACTS,
  SINGLE_SCREEN_FACTS,
  SIDE_PANE_FACTS,
  TOASTS_FACTS,
  WORKSPACE_WIDTHS_FACTS,
} from "./fixtures";

void restoreAppearance();

function Body(props: { weight: string; state: string }) {
  const weight = () => props.weight;
  const state = () => props.state;
  if (weight() === "work-navigation") return <WorkNavigationFace facts={WORK_NAVIGATION_FACTS[state() as keyof typeof WORK_NAVIGATION_FACTS]} />;
  if (weight() === "roster") return <RosterFace facts={ROSTER_FACTS[state() as keyof typeof ROSTER_FACTS]} />;
  if (weight() === "roster-entry") return <RosterEntryFace facts={ROSTER_ENTRY_FACTS[state() as keyof typeof ROSTER_ENTRY_FACTS]} />;
  if (weight() === "work-mode") return <WorkModeFace facts={WORK_MODE_FACTS[state() as keyof typeof WORK_MODE_FACTS]} />;
  if (weight() === "project-create") return <ProjectCreateFace facts={PROJECT_CREATE_FACTS[state() as keyof typeof PROJECT_CREATE_FACTS]} />;
  if (weight() === "work-draft-panel") return <WorkDraftPanelFace facts={WORK_DRAFT_PANEL_FACTS[state() as keyof typeof WORK_DRAFT_PANEL_FACTS]} />;
  if (weight() === "session-list") return <SessionListFace facts={SESSION_LIST_FACTS[state() as keyof typeof SESSION_LIST_FACTS]} />;
  if (weight() === "session-source") return <SessionSourceFace facts={SESSION_SOURCE_FACTS[state() as keyof typeof SESSION_SOURCE_FACTS]} />;
  if (weight() === "session-status-pane") return <SessionStatusPaneFace facts={STATUS_PANE_FACTS[state() as keyof typeof STATUS_PANE_FACTS]} />;
  if (weight() === "workspace-columns") return <WorkspaceColumnsFace facts={WORKSPACE_COLUMNS_FACTS[state() as keyof typeof WORKSPACE_COLUMNS_FACTS]} />;
  if (weight() === "row-interaction") return <RowInteractionFace facts={ROW_INTERACTION_FACTS[state() as keyof typeof ROW_INTERACTION_FACTS]} />;
  if (weight() === "project-bot-group") return <ProjectBotGroupFace facts={PROJECT_BOT_GROUP_FACTS[state() as keyof typeof PROJECT_BOT_GROUP_FACTS]} />;
  if (weight() === "app-shell") return <AppShellFace facts={APP_SHELL_FACTS[state() as keyof typeof APP_SHELL_FACTS]} />;
  if (weight() === "single-screen") return <SingleScreenFace facts={SINGLE_SCREEN_FACTS[state() as keyof typeof SINGLE_SCREEN_FACTS]} />;
  if (weight() === "side-pane") return <SidePaneFace facts={SIDE_PANE_FACTS[state() as keyof typeof SIDE_PANE_FACTS]} />;
  if (weight() === "toasts") return <ToastsFace facts={TOASTS_FACTS[state() as keyof typeof TOASTS_FACTS]} />;
  if (weight() === "workspace-widths") return <WorkspaceWidthsFace facts={WORKSPACE_WIDTHS_FACTS[state() as keyof typeof WORKSPACE_WIDTHS_FACTS]} />;
  return <Text testID="weights-unknown">unknown weight</Text>;
}

function Harness() {
  return (
    <View testID="weights-harness" style={{ flex: 1, backgroundColor: color.background, padding: space.md }}>
      <Body weight={String(host.params.weight ?? "work-navigation")} state={String(host.params.state ?? "loading")} />
    </View>
  );
}

mount(Harness);
