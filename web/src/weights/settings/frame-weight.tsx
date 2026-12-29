// SettingsFrameWeight / SettingsGateWeight / SettingsScreenPage — the
// settings frame Weight and the Page-Content assembly example (issue #717,
// change keel-ui-composition).
//
// The Weight composes the production `SettingsFrame` / `SettingsScreen`
// through the domain bridge (`./sections.ts`) while the settings screens are
// being split; it holds no local signal — its state comes from the pure
// Frame/Gate machines and the store's real facts via
// `createDerivedWeightController`.
import type { JSX } from "nsh";
import { windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Card, CardContent, Empty, Skeleton, PANE_BREAKPOINT_WIDE_PX } from "../../ui/kit";
import { can as canPermission, permissionHint, permissionsLoaded } from "../../data/permissions";
import { store } from "../../data/store";
import { machine as frameMachine, resolveFrameState, type FrameEvent, type FrameFacts, type FrameState } from "./frame.machine";
import { machine as gateMachine, resolveGateState, type GateEvent, type GateFacts, type GateState } from "./gate.machine";
import { StateMarker, WeightRoot } from "./faces";
import { createDerivedWeightController } from "./runtime";
import {
  SettingsFrame,
  frameSheetOpen,
  settingsSectionEntry,
  type SettingsGroup,
  type SettingsSection,
} from "./sections";

export function SettingsFrameWeight(props: {
  activeSection: () => SettingsSection | null;
  activeGroup: () => SettingsGroup;
  onSelectSection: (section: SettingsSection) => void;
  onHome: () => void;
  onBack: () => void;
  breadcrumb: () => string[];
  children: JSX.Element;
  facts?: FrameFacts;
  testID?: string;
}) {
  const derived = (): FrameState =>
    resolveFrameState(
      props.facts ?? {
        viewportWidth: windowSize().width,
        hasSection: props.activeSection() !== null,
        sheetOpen: frameSheetOpen(),
      },
    );
  const port = {
    "open-sheet": () => frameSheetOpen.set(true),
    "close-sheet": () => frameSheetOpen.set(false),
  };
  const controller = createDerivedWeightController<FrameState, FrameEvent>(frameMachine, derived, port);
  const state = () => controller.state();
  const dispatch = (event: FrameEvent) => {
    controller.dispatch(event);
  };
  const select = (section: SettingsSection) => {
    dispatch({ type: "section/select" });
    props.onSelectSection(section);
  };
  return (
    <WeightRoot testID={props.testID ?? "weight-settings-frame"} title="SettingsFrame" state={state()}>
      <StateMarker testID={`weight-settings-frame-state-${state()}`} state={state()} />
      <SettingsFrame
        testID="settings-page"
        activeSection={props.activeSection}
        activeGroup={props.activeGroup}
        onSelectSection={select}
        onHome={() => {
          dispatch({ type: "home/select" });
          props.onHome();
        }}
        onBack={props.onBack}
        breadcrumb={props.breadcrumb}
      >
        {props.children}
      </SettingsFrame>
    </WeightRoot>
  );
}

/** The page-level permission gate Weight over a section body. Reads the key
 * from the one IA table (`settings-nav.ts`) — the gate never invents a second
 * vocabulary and never mounts a body behind a face. */
export function SettingsGateWeight(props: { section: SettingsSection; children: JSX.Element; facts?: GateFacts }) {
  const derived = (): GateState => {
    if (props.facts) return resolveGateState(props.facts);
    const key = settingsSectionEntry(props.section).permission;
    return resolveGateState({
      hasPermissionKey: key !== undefined,
      permissionsLoaded: permissionsLoaded(),
      allowed: key !== undefined && canPermission(key),
    });
  };
  const controller = createDerivedWeightController<GateState, GateEvent>(gateMachine, derived);
  const state = () => controller.state();
  const requiredKey = () => settingsSectionEntry(props.section).permission;
  return (
    <WeightRoot testID="weight-settings-gate" title="SettingsSectionGate" state={state()}>
      <StateMarker testID={`weight-settings-gate-state-${state()}`} state={state()} />
      <If when={state() === "loading"}>
        <Card testID="settings-section-loading">
          <CardContent>
            <Skeleton lines={3} accessibilityLabel={t("settings.page.permissionLoading")} />
          </CardContent>
        </Card>
      </If>
      <If when={state() === "permission"}>
        <Card testID="settings-section-permission">
          <CardContent>
            <Empty
              accessibilityLabel={t("settings.page.permissionTitle")}
              icon="lock"
              title={t("settings.page.permissionTitle")}
              description={permissionHint(requiredKey() ?? "")}
            />
          </CardContent>
        </Card>
      </If>
      <If when={state() === "ready"}>{props.children}</If>
    </WeightRoot>
  );
}
