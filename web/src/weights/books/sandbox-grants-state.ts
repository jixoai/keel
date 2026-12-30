// Sandbox grant panels state seam (#717 misc lane). The three panels' loaded
// records and the two sheet targets are controller inputs; each panel's
// visible face (idle / loading / permission / error / empty / ready) is derived
// by `sandbox-grants.machine`, and each sheet's open/closed face by
// `panel.machine`.
import type { BotSandboxView, ProjectSandboxGrantView, SandboxView, SessionSandboxView } from "../../data/sandboxes";
import { attachSet, createDerivedWeightController, createWeightController, createWeightInput } from "../runtime";
import { machine as grantsMachine, sandboxGrantsStateOf, type SandboxGrantsEvent, type SandboxGrantsState } from "./sandbox-grants.machine";
import { machine as panelMachine, type PanelEvent, type PanelState } from "./panel.machine";

export type PanelNotice = "permission" | "error" | null;

const reloadOps: {
  project: (target: ProjectGrantState) => void;
  bot: (target: BotGrantState) => void;
  session: (target: SessionGrantState) => void;
} = {
  project: () => {},
  bot: () => {},
  session: () => {},
};
/** Bind the panel reloads the machine retry effects run (the screen owns the
 * network loads; the target passed is the current one at retry time). */
export const bindSandboxGrantsReload = (ops: {
  project: (target: ProjectGrantState) => void;
  bot: (target: BotGrantState) => void;
  session: (target: SessionGrantState) => void;
}): void => {
  reloadOps.project = ops.project;
  reloadOps.bot = ops.bot;
  reloadOps.session = ops.session;
};

export interface ProjectGrantState {
  projectId: string;
  loading: boolean;
  rows: ProjectSandboxGrantView[];
  candidates: SandboxView[];
  notice: PanelNotice;
  candidatesReadable: boolean;
  pick: string;
  access: string;
  busy: boolean;
  actionError: string | null;
}

export interface BotGrantState {
  botId: string;
  loading: boolean;
  rows: BotSandboxView[];
  candidates: SandboxView[];
  notice: PanelNotice;
  pick: string;
  access: string;
  busy: boolean;
  actionError: string | null;
}

export interface SessionGrantState {
  sessionId: string;
  botId: string;
  loading: boolean;
  rows: SessionSandboxView[];
  candidates: SandboxView[];
  notice: PanelNotice;
  pick: string;
  busy: boolean;
  actionError: string | null;
}

export interface BotSheetTarget {
  readonly botId: string;
  readonly botName: string;
}

export interface SessionSheetTarget {
  readonly sessionId: string;
  readonly botId: string;
  readonly sessionTitle: string;
}

// ---- panels ----------------------------------------------------------------

function createGrantPanel<T>(
  machine: typeof grantsMachine,
  toFacts: (value: T | null) => { loaded: boolean; loading: boolean; notice: PanelNotice; rowCount: number },
  reload: (target: T | null) => void,
) {
  const input = createWeightInput<T | null>(null);
  const port: Record<string, () => void> = {
    "reload-sandbox-grants": () => reload(input()),
  };
  const controller = createDerivedWeightController<SandboxGrantsState, SandboxGrantsEvent>(
    machine,
    () => sandboxGrantsStateOf(toFacts(input())),
    port,
  );
  const store = attachSet(() => input(), (value: T | null) => {
    input.set(value);
    controller.dispatch({ type: "facts", facts: toFacts(value) });
  });
  return { store, state: () => controller.state(), dispatchRetry: () => controller.dispatch({ type: "retry" }) };
}

const projectPanel = createGrantPanel<ProjectGrantState>(
  grantsMachine,
  (value) => ({
    loaded: value !== null,
    loading: value?.loading === true,
    notice: value?.notice ?? null,
    rowCount: value?.rows.length ?? 0,
  }),
  (target) => {
    if (target !== null) reloadOps.project(target);
  },
);
const botPanel = createGrantPanel<BotGrantState>(
  grantsMachine,
  (value) => ({
    loaded: value !== null,
    loading: value?.loading === true,
    notice: value?.notice ?? null,
    rowCount: value?.rows.length ?? 0,
  }),
  (target) => {
    if (target !== null) reloadOps.bot(target);
  },
);
const sessionPanel = createGrantPanel<SessionGrantState>(
  grantsMachine,
  (value) => ({
    loaded: value !== null,
    loading: value?.loading === true,
    notice: value?.notice ?? null,
    rowCount: value?.rows.length ?? 0,
  }),
  (target) => {
    if (target !== null) reloadOps.session(target);
  },
);

export const projectGrantState = projectPanel.store;
export const botGrantState = botPanel.store;
export const sessionGrantState = sessionPanel.store;
export const projectGrantFace = () => projectPanel.state();
export const retryProjectGrants = () => projectPanel.dispatchRetry();
export const botGrantFace = () => botPanel.state();
export const retryBotGrants = () => botPanel.dispatchRetry();
export const sessionGrantFace = () => sessionPanel.state();
export const retrySessionGrants = () => sessionPanel.dispatchRetry();

// ---- sheets -----------------------------------------------------------------

const botSheetController = createWeightController<PanelState, PanelEvent>(panelMachine);
const botTargetInput = createWeightInput<BotSheetTarget | null>(null);
export const botTarget = attachSet(
  () => (botSheetController.state() === "open" ? botTargetInput() : null),
  (value: BotSheetTarget | null) => {
    botTargetInput.set(value);
    if (value !== null) {
      if (botSheetController.state() === "open") botSheetController.dispatch({ type: "close" });
      botSheetController.dispatch({ type: "open" });
    } else if (botSheetController.state() === "open") {
      botSheetController.dispatch({ type: "close" });
    }
  },
);

const sessionSheetController = createWeightController<PanelState, PanelEvent>(panelMachine);
const sessionTargetInput = createWeightInput<SessionSheetTarget | null>(null);
export const sessionTarget = attachSet(
  () => (sessionSheetController.state() === "open" ? sessionTargetInput() : null),
  (value: SessionSheetTarget | null) => {
    sessionTargetInput.set(value);
    if (value !== null) {
      if (sessionSheetController.state() === "open") sessionSheetController.dispatch({ type: "close" });
      sessionSheetController.dispatch({ type: "open" });
    } else if (sessionSheetController.state() === "open") {
      sessionSheetController.dispatch({ type: "close" });
    }
  },
);

/** Gate a panel's machine face on the target the component currently shows:
 * a stale record from another project/Bot/session reads as loading/idle, never
 * as the previous target's face. */
export function projectGrantFaceFor(projectId: string): SandboxGrantsState | null {
  const current = projectGrantState();
  if (current === null || current.projectId !== projectId) return null;
  return projectGrantFace() === "idle" ? "loading" : projectGrantFace();
}
export function botGrantFaceFor(botId: string): SandboxGrantsState | null {
  const current = botGrantState();
  if (current === null || current.botId !== botId) return null;
  return botGrantFace() === "idle" ? "loading" : botGrantFace();
}
export function sessionGrantFaceFor(sessionId: string): SandboxGrantsState | null {
  const current = sessionGrantState();
  if (current === null || current.sessionId !== sessionId) return null;
  return sessionGrantFace() === "idle" ? "loading" : sessionGrantFace();
}
