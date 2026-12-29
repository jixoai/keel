// TUI harness for the workspace-nav Weight faces (issue #717, Keel-Weight).
//
// Mounts one domain Weight face in the machine state named by `host.params` so
// the TUI tests prove the component renders the face declared by its state
// machine. Every branch renders the real production face component.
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
  SessionStatusPaneFace,
  WorkModeFace,
  WorkNavigationFace,
} from "./faces";

void restoreAppearance();

function Body(props: { weight: string; state: string }) {
  const weight = () => props.weight;
  const state = () => props.state;
  if (weight() === "work-navigation") return <WorkNavigationFace state={state() as never} testID="weights-work-navigation" />;
  if (weight() === "roster") return <RosterFace state={state() as never} testID="weights-roster-loading" />;
  if (weight() === "roster-entry") return <RosterEntryFace state={state() as never} testID={`weights-roster-entry-${state()}`} />;
  if (weight() === "work-mode") return <WorkModeFace state={state() as never} />;
  if (weight() === "project-create") return <ProjectCreateFace state={state() as never} testID={`weights-project-create-${state()}`} />;
  if (weight() === "session-list") return <SessionListFace state={state() as never} testID={`weights-session-list-${state()}`} />;
  if (weight() === "session-status-pane") return <SessionStatusPaneFace state={state() as never} testID={`weights-status-${state()}`} />;
  if (weight() === "row-interaction") return <RowInteractionFace state={state() as never} />;
  if (weight() === "project-bot-group") return <ProjectBotGroupFace state={state() as never} />;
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
